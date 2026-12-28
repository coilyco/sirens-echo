package community

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"syscall"
)

// A read-only fetch, bounded by an allowlist the deployment supplies. See
// docs/sirens-echo-fetch-tool.md.

const (
	fetchToolServer = "fetch"
	fetchToolName   = "fetch_url"
)

// FetchProvider exposes an HTTPS GET as a tool. An empty Hosts offers no tool
// at all, rather than a tool that refuses everything.
type FetchProvider struct {
	Hosts []string
	// LANHosts are exact hosts, a subset of Hosts in practice, that may dial a
	// private IPv4 address. See docs/sirens-echo-fetch-tool.md.
	LANHosts []string
	// UserAgent is sent on every request. Empty sends Go's default.
	UserAgent string
	Client    *http.Client
	// GatewayHosts are read through Gateway rather than dialled, for hosts whose
	// server challenges this pod. Each must also be in Hosts.
	GatewayHosts []string
	Gateway      FetchGateway
}

// Open needs no per-turn state. The bound is the allowlist, not the requester.
func (p *FetchProvider) Open(context.Context) (ToolSession, error) {
	if p == nil || len(p.Hosts) == 0 {
		return &fetchSession{}, nil
	}
	client := p.Client
	if client == nil {
		client = newFetchClient(p.LANHosts)
	}
	return &fetchSession{
		hosts: p.Hosts, client: client, userAgent: p.UserAgent,
		gateway: p.Gateway, gatewayHosts: p.GatewayHosts,
	}, nil
}

type fetchSession struct {
	hosts        []string
	client       *http.Client
	userAgent    string
	gateway      FetchGateway
	gatewayHosts []string
	// refused holds the hosts already turned away this turn. A second ask for
	// one is a model ignoring the refusal, which COI-5973 spent nine rounds on.
	mu       sync.Mutex
	refused  map[string]struct{}
	unusable map[string]int
	calls    int
}

// hostRefusedError is allowedURL's refusal of a host off the allowlist.
type hostRefusedError struct{ host string }

func (e hostRefusedError) Error() string {
	return fmt.Sprintf("%s is not a host this service may reach", e.host)
}

// refusal gives the plain reason once, then withdraws tools on a repeat of the
// same host, since another page there is the same refusal.
func (s *fetchSession) refusal(err error) ToolResult {
	var refused hostRefusedError
	if !errors.As(err, &refused) {
		return ToolResult{Text: err.Error(), IsError: true}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, again := s.refused[refused.host]; again {
		return ToolResult{
			Text: refused.host + " was refused already this turn and stays refused. " +
				"Answer from what the other tools returned and say what could not be checked.",
			IsError:  true,
			Withdraw: true,
		}
	}
	if s.refused == nil {
		s.refused = map[string]struct{}{}
	}
	s.refused[refused.host] = struct{}{}
	return ToolResult{Text: err.Error(), IsError: true}
}

func (s *fetchSession) Close() error { return nil }

// Grounding is empty: a fetch answers a question rather than volunteering
// reference material the way a server's resources do.
func (s *fetchSession) Grounding() []GroundingDocument { return nil }

// fetchedHead is the scrubbed head of a fetched page, the one tool result whose text
// backs a claim and is otherwise logged by size only (COI-6251).
func fetchedHead(tool, text string) string {
	if tool != fetchToolName {
		return ""
	}
	return replySnippet(text)
}

func (s *fetchSession) Guidance() []ServerGuidance { return nil }

func (s *fetchSession) Unavailable() []string { return nil }

func (s *fetchSession) Tools() []ToolDefinition {
	if len(s.hosts) == 0 {
		return nil
	}
	return []ToolDefinition{{
		Name:     fetchToolName,
		Original: fetchToolName,
		Server:   fetchToolServer,
		ReadOnly: true,
		Description: "Fetch a page over HTTPS and return its text. Only these hosts " +
			"are reachable: " + strings.Join(s.hosts, ", ") + ". Nothing else is.",
		InputSchema: scratchObjectSchema(map[string]any{
			"url": scratchStringProperty("Full https URL to fetch."),
		}, []string{"url"}),
	}}
}

func (s *fetchSession) Call(
	ctx context.Context,
	name string,
	arguments map[string]any,
) (ToolResult, error) {
	if len(s.hosts) == 0 || name != fetchToolName {
		return ToolResult{}, fmt.Errorf("model requested unavailable fetch tool %q", name)
	}
	target, err := s.allowedURL(scratchStringArg(arguments, "url"))
	if err != nil {
		return s.refusal(err), nil
	}
	if s.unusableAsked(target) {
		return unusableAgainResult(), nil
	}
	s.countCall()
	result := statusErrorResult(s.fetchOnce(ctx, target))
	s.recordUnusable(target, result.Text)
	result.Withdraw = result.Withdraw || s.stopAfter(result.Text)
	return result, nil
}

func (s *fetchSession) fetchOnce(ctx context.Context, target string) ToolResult {
	if s.viaGateway(target) {
		return s.callGateway(ctx, target)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return ToolResult{Text: "that url cannot be requested", IsError: true}
	}
	if s.userAgent != "" {
		request.Header.Set("User-Agent", s.userAgent)
	}
	response, err := s.client.Do(request)
	if err != nil {
		return ToolResult{Text: "that host did not answer", IsError: true}
	}
	defer func() { _ = response.Body.Close() }()
	// A media URL answers with the thing itself rather than a document, so it
	// is described instead of decoded. See docs/sirens-echo-fetch-tool.md.
	kind := response.Header.Get("Content-Type")
	if !fetchReadable(kind) {
		return ToolResult{Text: fetchMedia(response.StatusCode, kind, response.ContentLength)}
	}
	// One byte past the cap, so a page that fits is distinguishable from one
	// that does not. See docs/sirens-echo-fetch-tool.md.
	body, err := io.ReadAll(io.LimitReader(response.Body, int64(maxFetchBytes)+1))
	if err != nil {
		return ToolResult{Text: "that response could not be read", IsError: true}
	}
	return ToolResult{Text: fetchPageText(response.StatusCode, kind, body)}
}

// fetchReadable reports whether a content type is text the model can read. An
// absent type is read, because that is what a plain page used to send.
func fetchReadable(kind string) bool {
	base, _, _ := strings.Cut(kind, ";")
	base = strings.ToLower(strings.TrimSpace(base))
	if base == "" {
		return true
	}
	if strings.HasPrefix(base, "text/") {
		return true
	}
	// The structured types that are text underneath, by suffix rather than by
	// an enumeration a new vendor type would fall out of.
	return strings.HasSuffix(base, "+json") ||
		strings.HasSuffix(base, "+xml") ||
		base == "application/json" ||
		base == "application/xml" ||
		base == "application/javascript"
}

// fetchMedia states what the URL is rather than what it contains. A gif decoded
// as text is 32 KB of nothing, and what the caller needs is that it is a gif.
func fetchMedia(status int, kind string, length int64) string {
	base, _, _ := strings.Cut(kind, ";")
	base = strings.ToLower(strings.TrimSpace(base))
	if base == "" {
		base = "an unnamed type"
	}
	if length < 0 {
		return fmt.Sprintf(
			"%d\n[this url answers with %s of unstated length, not a page to read]",
			status, base,
		)
	}
	return fmt.Sprintf(
		"%d\n[this url answers with %s, %d bytes, not a page to read]",
		status, base, length,
	)
}

// fetchPageText is fetchText with the page's own words first. A client-rendered page
// has an empty body and puts its facts in the head. See docs/sirens-echo-fetch-tool.md.
func fetchPageText(status int, kind string, body []byte) string {
	text := fetchText(status, body)
	head := pageHead(kind, body)
	if head == "" {
		return text
	}
	prefix := fmt.Sprintf("%d\n", status)
	return prefix + head + strings.TrimPrefix(text, prefix)
}

var (
	metaTag  = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	metaAttr = regexp.MustCompile(`(?is)([a-z][a-z:_-]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	titleTag = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title>`)
)

// pageHead lists the preview tags first, because those are written for one URL and
// the plain description is often the site's boilerplate. Empty for anything not HTML.
func pageHead(kind string, body []byte) string {
	base, _, _ := strings.Cut(kind, ";")
	if !strings.Contains(strings.ToLower(base), "html") {
		return ""
	}
	text := string(body)
	if end := strings.Index(strings.ToLower(text), "</head>"); end >= 0 {
		text = text[:end]
	}
	found := map[string]string{}
	for _, tag := range metaTag.FindAllString(text, -1) {
		attrs := map[string]string{}
		for _, match := range metaAttr.FindAllStringSubmatch(tag, -1) {
			value := match[2]
			if value == "" {
				value = match[3]
			}
			attrs[strings.ToLower(match[1])] = value
		}
		key := strings.ToLower(attrs["property"])
		if key == "" {
			key = strings.ToLower(attrs["name"])
		}
		content := strings.TrimSpace(html.UnescapeString(attrs["content"]))
		if _, seen := found[key]; !seen && content != "" {
			found[key] = content
		}
	}
	if match := titleTag.FindStringSubmatch(text); match != nil {
		if title := strings.TrimSpace(html.UnescapeString(match[1])); title != "" {
			found["title"] = title
		}
	}
	var lines []string
	shown := map[string]bool{}
	for _, key := range []string{"og:title", "og:description", "title", "description"} {
		value, ok := found[key]
		if !ok || shown[value] {
			continue
		}
		shown[value] = true
		lines = append(lines, key+": "+value)
	}
	if len(lines) == 0 {
		return ""
	}
	return "[page head, the words this page puts in its own tags]\n" +
		strings.Join(lines, "\n") + "\n[end of page head]\n\n"
}

// fetchText marks a page that was cut, because a half document the model cannot
// tell from a whole one is answered from with ordinary confidence.
func fetchText(status int, body []byte) string {
	if len(body) <= maxFetchBytes {
		return fmt.Sprintf("%d\n%s", status, string(body))
	}
	// Cutting on a byte offset can split a rune, so the seam is repaired
	// rather than handed to the model broken.
	kept := strings.ToValidUTF8(string(body[:maxFetchBytes]), "")
	return fmt.Sprintf(
		"%d\n%s\n\n[truncated at %d bytes, this page is longer than that]",
		status, kept, maxFetchBytes,
	)
}

// allowedURL refuses anything the allowlist does not name. The host is matched
// exactly, so a lookalike domain cannot pass as a suffix.
func (s *fetchSession) allowedURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("that url cannot be parsed")
	}
	if parsed.Scheme != "https" {
		return "", fmt.Errorf("only https is available, not %q", parsed.Scheme)
	}
	host := strings.ToLower(parsed.Hostname())
	for _, allowed := range s.hosts {
		if hostAllowed(host, allowed) {
			return parsed.String(), nil
		}
	}
	return "", hostRefusedError{host: host}
}

// hostAllowed matches an entry against a hostname. A leading *. covers
// subdomains and nothing else. See docs/sirens-echo-fetch-tool.md.
func hostAllowed(host, allowed string) bool {
	// Both ends, rather than trusting the caller. This decides whether a request
	// leaves the process, so it must not depend on where it is called from.
	host = strings.ToLower(strings.TrimSpace(host))
	allowed = strings.ToLower(strings.TrimSpace(allowed))
	if host == "" || allowed == "" {
		return false
	}
	suffix, wildcard := strings.CutPrefix(allowed, "*.")
	if !wildcard {
		return host == allowed
	}
	// A bare "*." or a pattern with another star is a typo. Refusing beats
	// matching everything, which is what a suffix test would do here.
	if suffix == "" || strings.Contains(suffix, "*") {
		return false
	}
	// The dot is part of the comparison, so notmozilla.com cannot match
	// *.mozilla.com and the apex is a separate entry.
	if !strings.HasSuffix(host, "."+suffix) {
		return false
	}
	// Every label before the suffix has to be a label. Naming the bad shapes
	// one at a time left nine standing.
	prefix := host[:len(host)-len(suffix)-1]
	if prefix == "" {
		return false
	}
	for _, label := range strings.Split(prefix, ".") {
		if !validHostLabel(label) {
			return false
		}
	}
	return true
}

// validHostLabel accepts what a hostname label may be, rather than refusing
// what it may not.
func validHostLabel(label string) bool {
	// 63 octets is the label limit, and an empty label is the doubled dot.
	if len(label) == 0 || len(label) > 63 {
		return false
	}
	// A hyphen may sit inside a label and at neither end.
	if label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for i := 0; i < len(label); i++ {
		c := label[i]
		// No uppercase arm: hostAllowed lowercases first. A test holds that
		// ordering, because losing it would refuse every capitalised host.
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'z') && c != '-' {
			return false
		}
	}
	return true
}

// newFetchClient refuses a private destination at dial time. Checking the
// hostname is not enough. See docs/sirens-echo-fetch-tool.md.
func newFetchClient(lanHosts []string) *http.Client {
	dialers := newFetchDialers(lanHosts)
	return &http.Client{
		Timeout:   fetchTimeout,
		Transport: &http.Transport{DialContext: dialers.dial},
		CheckRedirect: func(request *http.Request, _ []*http.Request) error {
			// A redirect is a second destination the allowlist never saw.
			return fmt.Errorf("refusing a redirect to %s", request.URL.Hostname())
		},
	}
}

// fetchDialers holds the two dial guards. Control sees only the resolved IP, so
// the host that earns the looser one is chosen before the dial.
type fetchDialers struct {
	guarded  *net.Dialer
	lan      *net.Dialer
	lanHosts []string
}

func newFetchDialers(lanHosts []string) fetchDialers {
	return fetchDialers{
		guarded: &net.Dialer{
			Timeout: fetchTimeout,
			Control: func(_, address string, _ syscall.RawConn) error {
				return refusePrivateAddress(address)
			},
		},
		lan: &net.Dialer{
			Timeout: fetchTimeout,
			Control: func(_, address string, _ syscall.RawConn) error {
				return refuseBeyondLAN(address)
			},
		},
		lanHosts: lanHosts,
	}
}

// pick returns the LAN dialer for an exact listed host and the guarded one for
// everything else, so a sibling subdomain never inherits the exemption.
func (d fetchDialers) pick(address string) *net.Dialer {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return d.guarded
	}
	host = strings.ToLower(strings.TrimSpace(host))
	for _, listed := range d.lanHosts {
		listed = strings.ToLower(strings.TrimSpace(listed))
		if listed != "" && !strings.Contains(listed, "*") && host == listed {
			return d.lan
		}
	}
	return d.guarded
}

func (d fetchDialers) dial(ctx context.Context, network, address string) (net.Conn, error) {
	return d.pick(address).DialContext(ctx, network, address)
}

// tailnetRange is carrier-grade NAT, which Tailscale assigns from and which
// IsPrivate does not cover. See docs/sirens-echo-fetch-tool.md.
var tailnetRange = func() *net.IPNet {
	_, network, _ := net.ParseCIDR("100.64.0.0/10")
	return network
}()

// refusePrivateAddress rejects loopback, link-local, and private ranges, which
// is where a cluster keeps everything worth reaching.
func refusePrivateAddress(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("unreadable address %q", address)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("unresolved address %q", host)
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() ||
		tailnetRange.Contains(ip) {
		return fmt.Errorf("refusing an internal address")
	}
	return nil
}

// refuseBeyondLAN lets a LAN host dial private IPv4 only. IPv6 private stays refused,
// as the tailnet's range sits inside it.
func refuseBeyondLAN(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("unreadable address %q", address)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("unresolved address %q", host)
	}
	if v4 := ip.To4(); v4 != nil && v4.IsPrivate() && !tailnetRange.Contains(v4) {
		return nil
	}
	return refusePrivateAddress(address)
}

// fetchHosts reads the deployment's allowlist. Empty offers no tool.
func fetchHosts(raw string) []string {
	hosts := make([]string, 0)
	for _, field := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(field); trimmed != "" {
			hosts = append(hosts, trimmed)
		}
	}
	return hosts
}

// sourceAliases reads "name=host,name=host". A name may repeat to give several hosts.
func sourceAliases(raw string) map[string][]string {
	aliases := map[string][]string{}
	for _, field := range strings.Split(raw, ",") {
		name, host, ok := strings.Cut(strings.TrimSpace(field), "=")
		name, host = strings.ToLower(strings.TrimSpace(name)), strings.ToLower(strings.TrimSpace(host))
		if ok && name != "" && host != "" {
			aliases[name] = append(aliases[name], host)
		}
	}
	return aliases
}
