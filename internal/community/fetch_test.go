package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

// An arbitrary-URL fetch runs inside the cluster, so the allowlist is the
// feature and the fetching is the easy part.

func fetchSessionFor(t *testing.T, hosts ...string) *fetchSession {
	t.Helper()
	session, err := (&FetchProvider{Hosts: hosts}).Open(t.Context())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return session.(*fetchSession)
}

// The property that makes this safe to land: no allowlist, no tool, so the
// prompt never mentions it and nothing can be talked into using it.
func TestNoAllowlistOffersNoTool(t *testing.T) {
	t.Parallel()
	session := fetchSessionFor(t)
	if tools := session.Tools(); len(tools) != 0 {
		t.Errorf("an unconfigured provider offered %d tools", len(tools))
	}
	if _, err := session.Call(t.Context(), fetchToolName, map[string]any{
		"url": "https://example.com",
	}); err == nil {
		t.Error("an unconfigured provider served a call")
	}
}

func TestAnAllowlistedHostIsAccepted(t *testing.T) {
	t.Parallel()
	session := fetchSessionFor(t, "eco.coilyco.ai")
	if _, err := session.allowedURL("https://eco.coilyco.ai/status"); err != nil {
		t.Errorf("an allowlisted host was refused: %v", err)
	}
	if tools := session.Tools(); len(tools) != 1 {
		t.Fatalf("offered %d tools, want 1", len(tools))
	}
	// The model reads the description, so it has to name the bound rather than
	// let the model discover it by being refused.
	if !strings.Contains(session.Tools()[0].Description, "eco.coilyco.ai") {
		t.Error("the tool description does not name the reachable hosts")
	}
}

// Every one of these is a way an allowlist gets defeated in practice.
func TestTheAllowlistRefusesEverythingElse(t *testing.T) {
	t.Parallel()
	session := fetchSessionFor(t, "eco.coilyco.ai")
	for name, raw := range map[string]string{
		"another host":       "https://evil.example/steal",
		"suffix lookalike":   "https://eco.coilyco.ai.evil.example/",
		"prefix lookalike":   "https://not-eco.coilyco.ai/",
		"plain http":         "http://eco.coilyco.ai/",
		"file scheme":        "file:///etc/passwd",
		"no scheme":          "eco.coilyco.ai",
		"cluster service":    "https://kubernetes.default.svc/api",
		"metadata address":   "https://169.254.169.254/latest/meta-data/",
		"loopback":           "https://127.0.0.1:8080/",
		"userinfo confusion": "https://eco.coilyco.ai@evil.example/",
	} {
		if _, err := session.allowedURL(raw); err == nil {
			t.Errorf("%s was allowed: %q", name, raw)
		}
	}
}

// The hostname check is not enough on its own: an allowlisted name can resolve
// to an internal address, deliberately or by accident.
func TestInternalAddressesAreRefusedAtDialTime(t *testing.T) {
	t.Parallel()
	for name, address := range map[string]string{
		"loopback":     "127.0.0.1:443",
		"private ten":  "10.1.2.3:443",
		"private 192":  "192.168.1.1:443",
		"private 172":  "172.16.5.4:443",
		"link local":   "169.254.169.254:443",
		"unspecified":  "0.0.0.0:443",
		"ipv6 loopack": "[::1]:443",
	} {
		if err := refusePrivateAddress(address); err == nil {
			t.Errorf("%s was dialled: %s", name, address)
		}
	}
	// A public address still works, or the tool does nothing at all.
	if err := refusePrivateAddress("93.184.216.34:443"); err != nil {
		t.Errorf("a public address was refused: %v", err)
	}
}

func TestTheAllowlistIsReadFromOneString(t *testing.T) {
	t.Parallel()
	hosts := fetchHosts(" eco.coilyco.ai , forgejo.coilysiren.me ,, ")
	if len(hosts) != 2 {
		t.Fatalf("parsed %d hosts, want 2: %v", len(hosts), hosts)
	}
	if len(fetchHosts("")) != 0 || len(fetchHosts("  ,  ")) != 0 {
		t.Error("an empty allowlist produced hosts")
	}
}

// The tailnet is carrier-grade NAT, which IsPrivate does not cover, so it read
// as public to every predicate in the guard.
func TestTheTailnetRangeIsRefused(t *testing.T) {
	t.Parallel()
	for _, address := range []string{
		"100.64.0.1:443",
		"100.100.100.100:443",
		"100.127.255.254:443",
		// The mapped form works only because Contains normalises through To4.
		// A resolver may hand back either, so the guard has to hold for both.
		"[::ffff:100.64.0.1]:443",
	} {
		if err := refusePrivateAddress(address); err == nil {
			t.Errorf("%s was dialled, so the fetch tool reaches the tailnet", address)
		}
	}
}

// The ranges that were already covered stay covered, and a public address still
// dials. A guard that refuses everything is not a fix.
func TestTheGuardKeepsItsExistingReachAndRefusals(t *testing.T) {
	t.Parallel()
	for _, address := range []string{
		"10.0.0.1:443",
		"192.168.1.1:443",
		"172.16.0.1:443",
		"127.0.0.1:443",
		"169.254.169.254:443",
		"[::1]:443",
	} {
		if err := refusePrivateAddress(address); err == nil {
			t.Errorf("%s was dialled and should not have been", address)
		}
	}
	// 100.63 and 100.128 sit either side of the range, so an off-by-one in the
	// mask shows up here rather than as a silently widened block.
	for _, address := range []string{
		"93.184.216.34:443",
		"100.63.255.255:443",
		"100.128.0.0:443",
	} {
		if err := refusePrivateAddress(address); err != nil {
			t.Errorf("%s was refused, so the guard blocks public destinations: %v", address, err)
		}
	}
}

// A page cut at the cap used to come back looking whole, so the model answered
// from a document whose ending it never saw.
func TestATruncatedPageSaysSo(t *testing.T) {
	t.Parallel()
	oversized := []byte(strings.Repeat("a", maxFetchBytes+1))
	got := fetchText(200, oversized)
	if !strings.Contains(got, "truncated at") {
		t.Error("an oversize page came back with no sign it was cut")
	}
	// The body is still delivered. Refusing outright would waste a request that
	// succeeded, and a page is usually front-loaded.
	if !strings.Contains(got, "aaa") {
		t.Error("the page was discarded rather than truncated")
	}
}

func TestAPageThatFitsIsUnchanged(t *testing.T) {
	t.Parallel()
	got := fetchText(200, []byte("hello"))
	if got != "200\nhello" {
		t.Errorf("body = %q, want it untouched", got)
	}
	if strings.Contains(got, "truncated") {
		t.Error("a page within the cap was marked as truncated")
	}
	// Exactly at the cap is not over it.
	exact := fetchText(200, []byte(strings.Repeat("b", maxFetchBytes)))
	if strings.Contains(exact, "truncated") {
		t.Error("a page exactly at the cap was marked as truncated")
	}
}

// Cutting on a byte offset can split a rune, and a broken character at the seam
// is a different defect from the one being fixed.
func TestTruncationDoesNotSplitARune(t *testing.T) {
	t.Parallel()
	// Multi-byte characters arranged so the cap lands mid-rune.
	body := []byte(strings.Repeat("a", maxFetchBytes-1) + "日本語")
	got := fetchText(200, body)
	if !utf8.ValidString(got) {
		t.Error("truncation produced invalid UTF-8 at the seam")
	}
	if !strings.Contains(got, "truncated at") {
		t.Error("the oversize page was not marked")
	}
}

// Two gaps in the wildcard, both found by probing rather than reading.

// A host whose first label is empty carries the suffix and names nothing, so
// the allowlist must not be the stage that says yes to it.
func TestAnEmptyFirstLabelIsNotASubdomain(t *testing.T) {
	t.Parallel()
	for _, host := range []string{".mozilla.com", "..mozilla.com"} {
		if hostAllowed(host, "*.mozilla.com") && host == ".mozilla.com" {
			t.Errorf("hostAllowed(%q, \"*.mozilla.com\") = true, which is a host that does not exist", host)
		}
	}
	// The shortest real subdomain still matches, so the guard bounds nothing else.
	if !hostAllowed("a.mozilla.com", "*.mozilla.com") {
		t.Error("a one-character subdomain was refused, so the guard is too tight")
	}
}

// The match lowercases both ends itself. A caller that forgets would otherwise
// refuse a valid host, and the function reads as self-contained.
func TestTheMatchDoesNotDependOnItsCallerForCase(t *testing.T) {
	t.Parallel()
	for _, pair := range [][2]string{
		{"WWW.MOZILLA.COM", "*.mozilla.com"},
		{"MOZILLA.COM", "mozilla.com"},
		{"www.mozilla.com", "*.MOZILLA.COM"},
	} {
		if !hostAllowed(pair[0], pair[1]) {
			t.Errorf("hostAllowed(%q, %q) = false, want true", pair[0], pair[1])
		}
	}
}

// The cluster pins eco.coilyco.ai to kserv's LAN address, so the one host that
// answers there is the one the private-address guard has to let through.
func TestAListedLANHostMayDialAPrivateIPv4Address(t *testing.T) {
	t.Parallel()
	d := newFetchDialers([]string{"eco.coilyco.ai"})
	lan := d.pick("eco.coilyco.ai:443")
	if lan != d.lan {
		t.Fatal("the listed host did not get the LAN dialer")
	}
	for _, address := range []string{"192.168.1.108:443", "10.0.0.5:443", "93.184.216.34:443"} {
		if err := lan.Control("tcp", address, nil); err != nil {
			t.Errorf("the LAN dialer refused %s: %v", address, err)
		}
	}
	if err := d.guarded.Control("tcp", "192.168.1.108:443", nil); err == nil {
		t.Error("the guarded dialer let a private address through")
	}
}

// What the exemption must not buy: loopback, cloud metadata, the tailnet in both
// families, and any IPv6 private address stay refused even for the listed host.
func TestTheLANDialerStillRefusesEveryOtherInternalRange(t *testing.T) {
	t.Parallel()
	d := newFetchDialers([]string{"eco.coilyco.ai"})
	for _, address := range []string{
		"127.0.0.1:443",
		"[::1]:443",
		"169.254.169.254:80",
		"[fe80::1]:443",
		"0.0.0.0:443",
		"100.100.100.100:443",
		"[fd7a:115c:a1e0::1]:443",
		"[fc00::1]:443",
	} {
		if err := d.lan.Control("tcp", address, nil); err == nil {
			t.Errorf("the LAN dialer reached %s", address)
		}
	}
}

// A sibling subdomain, a lookalike, a wildcard entry and a host with no list all
// keep the guard, so the exemption is one name and never a pattern.
func TestOnlyAnExactListedHostEarnsTheLANDialer(t *testing.T) {
	t.Parallel()
	d := newFetchDialers([]string{"eco.coilyco.ai", "*.coilyco.dev", " "})
	for _, address := range []string{
		"accounts.coilyco.ai:443",
		"coilyco.ai:443",
		"eco.coilyco.ai.evil.example:443",
		"noteco.coilyco.ai:443",
		"app.coilyco.dev:443",
		"eco.coilyco.ai",
	} {
		if d.pick(address) != d.guarded {
			t.Errorf("%s earned the LAN dialer", address)
		}
	}
	if got := newFetchDialers(nil); got.pick("eco.coilyco.ai:443") != got.guarded {
		t.Error("an empty list exempted a host")
	}
	if d.pick("ECO.Coilyco.AI:443") != d.lan {
		t.Error("the match depends on the caller's case")
	}
}

func TestTheLANHostListIsReadFromOneString(t *testing.T) {
	t.Parallel()
	got := fetchHosts(" eco.coilyco.ai , ,accounts.coilyco.ai")
	if len(got) != 2 || got[0] != "eco.coilyco.ai" || got[1] != "accounts.coilyco.ai" {
		t.Errorf("fetchHosts read %v", got)
	}
}

// Wikimedia refuses Go's default agent, and eco-app gives a request that names
// itself a bot the long wait for its market facts. See COI-5111 and COI-5346.
func TestTheConfiguredUserAgentIsSentAndAnEmptyOneIsNot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, set, want string }{
		{"configured", "sirens-echo-bot/1.0 (+https://example.test)", "sirens-echo-bot/1.0 (+https://example.test)"},
		{"unset", "", "Go-http-client/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			seen := make(chan string, 1)
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen <- r.Header.Get("User-Agent")
				_, _ = w.Write([]byte("ok"))
			}))
			t.Cleanup(server.Close)
			host, _, _ := strings.Cut(strings.TrimPrefix(server.URL, "https://"), ":")
			session, err := (&FetchProvider{
				Hosts: []string{host}, UserAgent: tc.set, Client: server.Client(),
			}).Open(context.Background())
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			if _, err := session.Call(context.Background(), fetchToolName,
				map[string]any{"url": server.URL}); err != nil {
				t.Fatalf("call: %v", err)
			}
			if got := <-seen; !strings.HasPrefix(got, tc.want) {
				t.Errorf("User-Agent = %q, want prefix %q", got, tc.want)
			}
		})
	}
}

const clientRenderedShell = `<!doctype html><html><head>
<title>Item market and recipes | Eco via Sirens</title>
<meta name="description" content="One item on the Eco via Sirens server: its market." />
<meta property="og:title" content="Corn: typical past price 0.06 credits per unit // 957 wanted" />
<meta property="og:description" content="best offer 0.1 from thejaxx, it&#x27;s 589 past sales" />
<script>var x = "<meta name='description' content='not a tag'>"</script>
</head><body><div id="root"></div></body></html>`

// A client-rendered page puts its facts in the og tags, and the generic
// description was what Echo quoted about half the time (COI-5380).
func TestAHtmlPageLeadsWithItsOwnPreviewTags(t *testing.T) {
	t.Parallel()
	got := fetchPageText(200, "text/html; charset=utf-8", []byte(clientRenderedShell))
	want := []string{"og:title: Corn: typical", "og:description: best offer 0.1 from thejaxx, it's 589"}
	last := -1
	for _, line := range want {
		at := strings.Index(got, line)
		if at < 0 || at < last {
			t.Fatalf("%q is missing or out of order in:\n%s", line, got)
		}
		last = at
	}
	if strings.Index(got, "description: One item") < strings.Index(got, "og:description:") {
		t.Errorf("the generic description came before the preview tags:\n%s", got)
	}
	if !strings.HasPrefix(got, "200\n[page head") || !strings.Contains(got, "<div id=\"root\">") {
		t.Errorf("the status line must lead and the body must follow unchanged:\n%s", got)
	}
}

func TestAPageHeadIsLeftAloneWhenThereIsNothingToLead(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ kind, body string }{
		"json":      {"application/json", `{"og:title": "x"}`},
		"plain":     {"text/plain", "<meta property=\"og:title\" content=\"x\">"},
		"no tags":   {"text/html", "<html><body>hello</body></html>"},
		"no type":   {"", "<meta property=\"og:title\" content=\"x\">"},
		"empty tag": {"text/html", `<meta property="og:title" content="">`},
	} {
		if got := fetchPageText(200, tc.kind, []byte(tc.body)); got != fetchText(200, []byte(tc.body)) {
			t.Errorf("%s: got %q, want the page unchanged", name, got)
		}
	}
}

func TestAPageHeadShowsASharedTitleOnceAndIgnoresTagsInsideScripts(t *testing.T) {
	t.Parallel()
	body := `<head><title>Same</title><meta property="og:title" content="Same"></head>` +
		`<script>"<meta property='og:description' content='fake'>"</script>`
	got := fetchPageText(200, "text/html", []byte(body))
	if strings.Count(got, "Same") != 3 {
		t.Errorf("a shared value should be listed once beside the raw body: %s", got)
	}
	if strings.Contains(got, "og:description:") {
		t.Errorf("a tag after </head> was read: %s", got)
	}
}
