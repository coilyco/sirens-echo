package community

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var invalidProxyToolName = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// ToolDefinition is one MCP tool translated to the model backend's function schema.
type ToolDefinition struct {
	Name        string
	Server      string
	Original    string
	Description string
	InputSchema any
	// ReadOnly is the server's readOnlyHint. Unset means the call may have
	// spoken for the turn.
	ReadOnly bool
}

// ToolResult is one completed MCP tool call rendered for the model. Bounding
// text cannot corrupt a structure the way cutting a marshalled envelope did.
type ToolResult struct {
	Text    string
	IsError bool
	// Detail is a display value the session validated against its own closed
	// set, never argument text. See docs/sirens-echo-tool-markup.md.
	Detail string
	// Structured is the result's structuredContent, which a reply template reads.
	Structured any
	// Withdraw asks the tool loop to take every tool away for the rest of the
	// turn, for a session that has already refused this same request once.
	Withdraw bool
}

// GroundingDocument is one resource a server marked for the assistant, already
// read and bounded. See docs/sirens-echo-mcp.md.
type GroundingDocument struct {
	Server string
	URI    string
	Title  string
	Text   string
}

// ServerGuidance is one server's own statement of what it is for, taken from
// the MCP handshake. See docs/sirens-echo-mcp.md.
type ServerGuidance struct {
	Server string
	Text   string
}

// ToolSession is the per-turn MCP capability available to the model backend.
type ToolSession interface {
	Tools() []ToolDefinition
	Grounding() []GroundingDocument
	Guidance() []ServerGuidance
	Unavailable() []string
	Call(ctx context.Context, name string, arguments map[string]any) (ToolResult, error)
	Close() error
}

// ToolProvider opens the configured MCP roster for one model turn.
type ToolProvider interface {
	Open(ctx context.Context) (ToolSession, error)
}

const (
	// The one tool that belongs to the harness rather than a server. It is named
	// like any other so a collision is caught by the same rule.
	refreshToolServer = "harness"
	refreshToolTool   = "refresh_tools"
)

// refreshToolDescription is read by the model, so it states the bound rather
// than leaving the model to discover it. See docs/sirens-echo-tools.md.
const refreshToolDescription = "Re-read which tools every configured server " +
	"offers. Use it when a tool you expected is missing or a tool list looks " +
	"stale. The new list applies to your next turn and not this one, so do not " +
	"claim a tool is available until you can see it."

// MCPProvider supervises the configured MCP roster through the official Go SDK.
// An empty roster is a valid no-tool capability boundary.
type MCPProvider struct {
	Servers    []MCPServerDefinition
	HTTPClient *http.Client
	// RefreshInterval bounds staleness where notifications cannot arrive. Zero
	// uses defaultRosterRefresh.
	RefreshInterval time.Duration
	// CallTimeout bounds one tool call. Zero uses defaultCallTimeout.
	CallTimeout time.Duration
	// Telemetry traces discovery. Nil records nothing, which is what a
	// hand-built provider in a test gets unless it asks otherwise.
	Telemetry *Telemetry

	mu      sync.Mutex
	started bool
	root    context.Context
	cancel  context.CancelFunc
	entries []*supervisedServer
}

// supervisedServer holds one server's connection across turns, so a turn pays
// no handshake and a listing survives until something invalidates it.
type supervisedServer struct {
	definition MCPServerDefinition
	notifies   bool
	session    *mcp.ClientSession
	tools      []*mcp.Tool
	resources  []*mcp.Resource
	prompts    []*mcp.Prompt
	vocab      map[string]vocabCache
	refreshed  time.Time
	retryAfter time.Time
	backoff    time.Duration
	stale      atomic.Bool
}

// PromptMessage is one message from a server prompt, rendered to text. Prompts
// are user-controlled, so these enter a turn only when a caller names one.
type PromptMessage struct {
	Role string
	Text string
}

// transportNotifies reports whether a transport can deliver server-initiated
// messages. Streamable cannot while its standalone SSE stream stays disabled.
func transportNotifies(server MCPServerDefinition) bool {
	switch server.ResolvedTransport() {
	case MCPTransportStdio, MCPTransportSSE:
		return true
	}
	return false
}

type registeredMCPTool struct {
	serverName string
	toolName   string
	session    *mcp.ClientSession
	// readOnly is the server's readOnlyHint, so a failed call is safe to repeat.
	readOnly bool
}

type mcpToolSession struct {
	tools       []ToolDefinition
	grounding   []GroundingDocument
	guidance    []ServerGuidance
	registered  map[string]registeredMCPTool
	sessions    []*mcp.ClientSession
	unavailable []string
	callTimeout time.Duration
	// telemetry logs a repeat. Nil logs nothing, as a hand-built session in a test.
	telemetry *Telemetry
	// retryPause overrides defaultToolRetryPause. Zero uses the default.
	retryPause time.Duration
	// refresh is the one tool that is not an MCP server's. Nil leaves it
	// unoffered. See docs/sirens-echo-mcp.md.
	refresh func() int
	// failed records the error each tool already reported this turn, so the
	// second call answers from it. See docs/sirens-echo-tools.md.
	mu     sync.Mutex
	failed map[string]string
	// toolFailures counts failed calls per tool, whatever their arguments.
	toolFailures map[string]int
}

// Open returns this turn's view over the supervised roster. It connects only
// what is not already connected and lists only what is stale or expired.
func (p *MCPProvider) Open(ctx context.Context) (ToolSession, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.startLocked()
	opened := &mcpToolSession{
		registered:  make(map[string]registeredMCPTool),
		callTimeout: p.callTimeout(),
		telemetry:   p.Telemetry,
	}
	now := time.Now()
	reached, listed, withheld := 0, 0, 0
	for _, entry := range p.entries {
		// A server that cannot answer contributes no tools and the turn goes on
		// with the rest. One transient outage must not cost every turn.
		touched, discovered, err := p.readyLocked(ctx, entry, now)
		if touched {
			reached++
		}
		if discovered {
			listed++
		}
		if err != nil {
			opened.unavailable = append(opened.unavailable, entry.definition.Name)
			continue
		}
		// A collision stays fatal. That is a roster mistake, and degrading past
		// it would silently drop whichever tool lost the race.
		offered := entry.tools
		if readOnlyToolsOnly(ctx) {
			var held int
			offered, held = readOnlyRoster(offered)
			withheld += held
		}
		if err := opened.register(entry.definition.Name, entry.session, offered); err != nil {
			return nil, err
		}
		opened.grounding = append(opened.grounding, p.readGrounding(p.turnTraced(ctx), entry)...)
		if guidance, ok := serverGuidance(entry.definition.Name, entry.session); ok {
			opened.guidance = append(opened.guidance, guidance)
		}
	}
	// Stated rather than inferred from the span's duration, and unavailable
	// tells a warm roster from a dead one.
	trace.SpanFromContext(ctx).SetAttributes(
		attribute.Int("mcp.tools.configured", len(p.entries)),
		attribute.Int("mcp.tools.reached", reached),
		attribute.Int("mcp.tools.listed", listed),
		attribute.Int("mcp.tools.unavailable", len(opened.unavailable)),
		attribute.Int("mcp.tools.registered", len(opened.registered)),
		attribute.Int("mcp.tools.withheld_non_read_only", withheld),
		attribute.Bool("mcp.tools.cached", len(p.entries) > 0 && reached == 0),
	)
	if len(p.entries) > 0 && len(opened.unavailable) == len(p.entries) {
		return nil, fmt.Errorf("no configured MCP server is reachable")
	}
	// An empty roster stays a no-tool boundary. Offering a refresh for nothing
	// would be a capability claim with no capability behind it.
	if len(p.entries) > 0 {
		if err := opened.registerRefresh(p.Refresh); err != nil {
			return nil, err
		}
	}
	return opened, nil
}

// refreshToolProxyName is the registered name, derived rather than written so
// it cannot drift from the one registerRefresh offered.
func refreshToolProxyName() string {
	name, _ := proxyToolName(refreshToolServer, refreshToolTool)
	return name
}

// callRefresh answers with what it did and what it did not do. A tool that
// implies the list already changed is the over-claiming defect in issue 211.
func (s *mcpToolSession) callRefresh() ToolResult {
	marked := s.refresh()
	return ToolResult{Text: fmt.Sprintf(
		"Marked %d configured server(s) for re-reading. This turn still sees the "+
			"tool list it started with.", marked,
	)}
}

// registerRefresh offers the roster's own refresh as a tool. A collision is
// fatal for the same reason a roster collision is: one of them would vanish.
func (s *mcpToolSession) registerRefresh(refresh func() int) error {
	name, err := proxyToolName(refreshToolServer, refreshToolTool)
	if err != nil {
		return err
	}
	if _, exists := s.registered[name]; exists {
		return fmt.Errorf("MCP tool name collision %q with the harness refresh", name)
	}
	s.refresh = refresh
	s.tools = append(s.tools, ToolDefinition{
		Name:        name,
		Server:      refreshToolServer,
		Original:    refreshToolTool,
		ReadOnly:    true,
		Description: refreshToolDescription,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	})
	return nil
}

func (p *MCPProvider) startLocked() {
	if p.started {
		return
	}
	p.started = true
	// Detached from any turn, because these connections outlive the turn that
	// first needed them.
	p.root, p.cancel = context.WithCancel(context.Background())
	for _, server := range p.Servers {
		p.entries = append(p.entries, &supervisedServer{
			definition: server,
			notifies:   transportNotifies(server),
		})
	}
}

// discoveryStage names where a round trip was when it failed, so a rejection is
// attributable without a request body.
const (
	discoveryStageConnect   = "connect"
	discoveryStageTools     = "tools"
	discoveryStageResources = "resources"
	discoveryStagePrompts   = "prompts"
)

// startDiscoverySpan names the server a round trip belongs to. Injected rather
// than global, so two tests recording spans cannot overwrite each other.
func (p *MCPProvider) startDiscoverySpan(
	ctx context.Context, server string,
) (context.Context, trace.Span) {
	return telemetryOrNoop(p.Telemetry).StartSpan(
		ctx,
		"mcp.server.discovery",
		attribute.String("mcp.server.name", server),
	)
}

// readyLocked connects and lists only what this turn needs. Reaching the
// network and completing a listing are different: a failed connect is neither.
func (p *MCPProvider) readyLocked(
	turnCtx context.Context,
	entry *supervisedServer,
	now time.Time,
) (reached, listed bool, err error) {
	base := p.turnTraced(turnCtx)
	connecting := entry.session == nil
	if connecting && now.Before(entry.retryAfter) {
		// Backing off spends no round trip, so it is neither.
		return false, false, fmt.Errorf(
			"MCP server %s is backing off", entry.definition.Name)
	}
	// needsTools consumes a list_changed notification, so it runs exactly once
	// on every path through this function.
	if !connecting && !entry.needsTools(p.refreshInterval(), now) {
		return false, false, nil
	}
	// From here a round trip happens, and it gets a span naming the server.
	discoveryCtx, span := p.startDiscoverySpan(base, entry.definition.Name)
	defer span.End()
	if connecting {
		span.SetAttributes(attribute.String("mcp.discovery.stage", discoveryStageConnect))
		if err := p.connectLocked(discoveryCtx, entry); err != nil {
			entry.penalise(now)
			return true, false, err
		}
		entry.backoff = 0
		if !entry.needsTools(p.refreshInterval(), now) {
			return true, false, nil
		}
	}
	listCtx, cancel := context.WithTimeout(discoveryCtx, mcpListTimeout)
	defer cancel()
	span.SetAttributes(attribute.String("mcp.discovery.stage", discoveryStageTools))
	discovered, err := discoverTools(listCtx, entry.session)
	if err != nil {
		entry.dropSession(now)
		return true, false, err
	}
	// A server may publish tools without resources, so an unsupported listing
	// is an empty one rather than a failure.
	span.SetAttributes(attribute.String("mcp.discovery.stage", discoveryStageResources))
	resources, err := discoverResources(listCtx, entry.session)
	if err != nil {
		entry.dropSession(now)
		return true, false, err
	}
	span.SetAttributes(attribute.String("mcp.discovery.stage", discoveryStagePrompts))
	prompts, err := discoverPrompts(listCtx, entry.session)
	if err != nil {
		entry.dropSession(now)
		return true, false, err
	}
	entry.tools = discovered
	entry.resources = resources
	entry.prompts = prompts
	entry.refreshed = now
	return true, true, nil
}

func (s *supervisedServer) dropSession(now time.Time) {
	if s.session != nil {
		_ = s.session.Close()
	}
	s.session = nil
	s.tools = nil
	s.resources = nil
	s.prompts = nil
	s.penalise(now)
}

// turnTraced cancels with the pool but carries the calling turn's span context,
// so a pooled connection outlives the turn while its traffic stays correlated.
func (p *MCPProvider) turnTraced(turnCtx context.Context) context.Context {
	return trace.ContextWithSpanContext(p.root, trace.SpanContextFromContext(turnCtx))
}

func (p *MCPProvider) connectLocked(base context.Context, entry *supervisedServer) error {
	// One client per server, so its notification handler needs no way to map a
	// request back to which server sent it.
	client := mcp.NewClient(
		&mcp.Implementation{Name: "sirens-echo", Version: "1"},
		&mcp.ClientOptions{
			ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
				entry.stale.Store(true)
			},
			ResourceListChangedHandler: func(context.Context, *mcp.ResourceListChangedRequest) {
				entry.stale.Store(true)
			},
			PromptListChangedHandler: func(context.Context, *mcp.PromptListChangedRequest) {
				entry.stale.Store(true)
			},
		},
	)
	transport, err := clientTransport(base, entry.definition, p.HTTPClient)
	if err != nil {
		return err
	}
	connectCtx, cancel := context.WithTimeout(base, mcpConnectTimeout)
	defer cancel()
	session, err := client.Connect(connectCtx, transport, nil)
	if err != nil {
		return err
	}
	entry.session = session
	entry.tools = nil
	entry.stale.Store(false)
	return nil
}

// Refresh marks every rostered server stale, so the next turn re-lists instead
// of waiting out the interval. It dials nothing itself.
func (p *MCPProvider) Refresh() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, entry := range p.entries {
		entry.stale.Store(true)
	}
	return len(p.entries)
}

func (p *MCPProvider) refreshInterval() time.Duration {
	if p.RefreshInterval > 0 {
		return p.RefreshInterval
	}
	return defaultRosterRefresh
}

func (p *MCPProvider) callTimeout() time.Duration {
	if p.CallTimeout > 0 {
		return p.CallTimeout
	}
	return defaultCallTimeout
}

// needsTools is true on a first listing, on a list_changed notification, and on
// expiry for a transport that cannot send one.
func (s *supervisedServer) needsTools(interval time.Duration, now time.Time) bool {
	if s.tools == nil || s.stale.Swap(false) {
		return true
	}
	return !s.notifies && now.Sub(s.refreshed) >= interval
}

func (s *supervisedServer) penalise(now time.Time) {
	if s.backoff == 0 {
		s.backoff = mcpBackoffMin
	} else if s.backoff < mcpBackoffMax {
		s.backoff *= 2
	}
	if s.backoff > mcpBackoffMax {
		s.backoff = mcpBackoffMax
	}
	s.retryAfter = now.Add(s.backoff)
}

// Close shuts down every supervised connection. A stdio child exits with the
// root context rather than outliving the process that started it.
func (p *MCPProvider) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	errs := make([]error, 0, len(p.entries))
	for _, entry := range p.entries {
		if entry.session == nil {
			continue
		}
		if err := entry.session.Close(); err != nil {
			errs = append(errs, err)
		}
		entry.session = nil
	}
	if p.cancel != nil {
		p.cancel()
	}
	p.entries = nil
	p.started = false
	return errors.Join(errs...)
}

// clientTransport builds the transport one roster entry asks for. Validation
// has already rejected an entry whose fields do not match its transport.
func clientTransport(
	ctx context.Context,
	server MCPServerDefinition,
	httpClient *http.Client,
) (mcp.Transport, error) {
	switch server.ResolvedTransport() {
	case MCPTransportStreamable:
		return &mcp.StreamableClientTransport{
			Endpoint:             server.URL,
			HTTPClient:           headerClient(httpClient, server.Headers),
			DisableStandaloneSSE: true,
		}, nil
	case MCPTransportSSE:
		return &mcp.SSEClientTransport{
			Endpoint:   server.URL,
			HTTPClient: headerClient(httpClient, server.Headers),
		}, nil
	case MCPTransportStdio:
		// Bound to the caller's context, so the child dies with the session
		// rather than outliving it.
		command := exec.CommandContext(ctx, server.Command, server.Args...)
		command.Env = environSlice(server.Env)
		return &mcp.CommandTransport{Command: command}, nil
	}
	return nil, fmt.Errorf(
		"MCP server %s has unsupported transport %q",
		server.Name,
		server.ResolvedTransport(),
	)
}

// headerClient adds an entry's declared headers to its requests. One client is
// shared by the roster, so a declaring entry gets a copy rather than mutating.
func headerClient(base *http.Client, headers map[string]string) *http.Client {
	if len(headers) == 0 {
		return base
	}
	if base == nil {
		base = http.DefaultClient
	}
	inner := base.Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	copied := *base
	copied.Transport = &headerRoundTripper{inner: inner, headers: headers}
	return &copied
}

// headerRoundTripper clones before writing, because a RoundTripper must not
// modify the request it is given and the SDK reuses one across a retry.
type headerRoundTripper struct {
	inner   http.RoundTripper
	headers map[string]string
}

func (h *headerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	for name, value := range h.headers {
		cloned.Header.Set(name, value)
	}
	return h.inner.RoundTrip(cloned)
}

// environSlice renders the roster's declared environment for a stdio child.
// Echo's own variables are never inherited, so nothing rides along by accident.
func environSlice(env map[string]string) []string {
	pairs := make([]string, 0, len(env))
	for key, value := range env {
		pairs = append(pairs, key+"="+value)
	}
	sort.Strings(pairs)
	return pairs
}

func discoverTools(ctx context.Context, session *mcp.ClientSession) ([]*mcp.Tool, error) {
	discovered := make([]*mcp.Tool, 0)
	cursor := ""
	for {
		result, err := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		discovered = append(discovered, result.Tools...)
		if result.NextCursor == "" {
			return discovered, nil
		}
		cursor = result.NextCursor
	}
}

func discoverResources(
	ctx context.Context,
	session *mcp.ClientSession,
) ([]*mcp.Resource, error) {
	// A server without the resources capability answers nothing here, which the
	// SDK surfaces as an error rather than an empty list.
	if session.InitializeResult().Capabilities.Resources == nil {
		return nil, nil
	}
	discovered := make([]*mcp.Resource, 0)
	cursor := ""
	for {
		result, err := session.ListResources(ctx, &mcp.ListResourcesParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		discovered = append(discovered, result.Resources...)
		if result.NextCursor == "" {
			return discovered, nil
		}
		cursor = result.NextCursor
	}
}

// groundingCandidate reports whether a server marked this resource for the
// assistant, so a large catalogue does not reach the prompt by default.
func groundingCandidate(resource *mcp.Resource) bool {
	if resource == nil || resource.Annotations == nil {
		return false
	}
	for _, role := range resource.Annotations.Audience {
		if role == "assistant" {
			return true
		}
	}
	return false
}

func resourcePriority(resource *mcp.Resource) float64 {
	if resource.Annotations == nil {
		return 0
	}
	return resource.Annotations.Priority
}

// serverGuidance reads the server's own instructions off the handshake.
// See docs/sirens-echo-mcp.md.
func serverGuidance(name string, session *mcp.ClientSession) (ServerGuidance, bool) {
	if session == nil {
		return ServerGuidance{}, false
	}
	result := session.InitializeResult()
	if result == nil {
		return ServerGuidance{}, false
	}
	text, ok := boundGuidanceText(result.Instructions)
	if !ok {
		return ServerGuidance{}, false
	}
	return ServerGuidance{Server: name, Text: text}, true
}

// boundGuidanceText trims and bounds a server's instructions. A blank one is
// absent rather than a named empty section.
func boundGuidanceText(raw string) (string, bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", false
	}
	// truncateRunes marks the cut with an ellipsis, the existing convention.
	for len(text) > maxServerGuidanceBytes {
		text = truncateRunes(text, len([]rune(text))-1)
	}
	return text, true
}

// readGrounding reads one server's marked resources in priority order. The
// bounds are per server rather than per turn. See docs/sirens-echo-mcp.md.
func (p *MCPProvider) readGrounding(
	base context.Context,
	entry *supervisedServer,
) []GroundingDocument {
	candidates := make([]*mcp.Resource, 0, len(entry.resources))
	for _, resource := range entry.resources {
		if groundingCandidate(resource) {
			candidates = append(candidates, resource)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if resourcePriority(candidates[i]) != resourcePriority(candidates[j]) {
			return resourcePriority(candidates[i]) > resourcePriority(candidates[j])
		}
		return candidates[i].URI < candidates[j].URI
	})
	documents := make([]GroundingDocument, 0, len(candidates))
	// Per server, so a roster of eleven admits eleven of these.
	budget := maxGroundingBytes
	for _, resource := range candidates {
		if len(documents) >= maxGroundingDocuments || budget <= 0 {
			break
		}
		readCtx, cancel := context.WithTimeout(base, mcpListTimeout)
		result, err := entry.session.ReadResource(
			readCtx,
			&mcp.ReadResourceParams{URI: resource.URI},
		)
		cancel()
		if err != nil {
			continue
		}
		text := resourceText(result)
		if text == "" {
			continue
		}
		if len(text) > budget {
			text = text[:runeBoundary(text, budget)] + "\n[truncated by the runtime]"
		}
		budget -= len(text)
		documents = append(documents, GroundingDocument{
			Server: entry.definition.Name,
			URI:    resource.URI,
			Title:  resourceTitle(resource),
			Text:   text,
		})
	}
	return documents
}

// resourceText keeps the readable parts. A blob has no meaning to the model.
func resourceText(result *mcp.ReadResourceResult) string {
	parts := make([]string, 0, len(result.Contents))
	for _, contents := range result.Contents {
		if contents != nil && contents.Text != "" {
			parts = append(parts, contents.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func resourceTitle(resource *mcp.Resource) string {
	if resource.Title != "" {
		return resource.Title
	}
	return resource.Name
}

func (s *mcpToolSession) register(
	serverName string,
	session *mcp.ClientSession,
	discovered []*mcp.Tool,
) error {
	for _, tool := range discovered {
		name, err := proxyToolName(serverName, tool.Name)
		if err != nil {
			return err
		}
		if _, exists := s.registered[name]; exists {
			return fmt.Errorf("MCP tool name collision %q", name)
		}
		s.registered[name] = registeredMCPTool{
			serverName: serverName,
			toolName:   tool.Name,
			session:    session,
			readOnly:   tool.Annotations != nil && tool.Annotations.ReadOnlyHint,
		}
		s.tools = append(s.tools, ToolDefinition{
			Name:        name,
			Server:      serverName,
			Original:    tool.Name,
			Description: tool.Description,
			InputSchema: tool.InputSchema,
			ReadOnly:    tool.Annotations != nil && tool.Annotations.ReadOnlyHint,
		})
	}
	return nil
}

func (s *mcpToolSession) Tools() []ToolDefinition {
	return append([]ToolDefinition(nil), s.tools...)
}

func (s *mcpToolSession) Grounding() []GroundingDocument {
	return append([]GroundingDocument(nil), s.grounding...)
}

// Guidance is what each reachable server said it is for.
func (s *mcpToolSession) Guidance() []ServerGuidance {
	return append([]ServerGuidance(nil), s.guidance...)
}

// Unavailable names the configured servers that did not answer this turn.
func (s *mcpToolSession) Unavailable() []string {
	return append([]string(nil), s.unavailable...)
}

func (s *mcpToolSession) Call(
	ctx context.Context,
	name string,
	arguments map[string]any,
) (ToolResult, error) {
	if s.refresh != nil && name == refreshToolProxyName() {
		return s.callRefresh(), nil
	}
	tool, exists := s.registered[name]
	if !exists {
		return ToolResult{}, fmt.Errorf("model requested unavailable MCP tool %q", name)
	}
	// One failure per identical call per turn. Keyed on the arguments too, so a
	// corrected retry still runs. See docs/sirens-echo-tools.md.
	attempt := callKey(name, arguments)
	if recorded, spent := s.alreadyFailed(attempt); spent {
		return ToolResult{Text: repeatedFailureNotice(recorded), IsError: true}, nil
	}
	if count := s.toolFailureCount(name); count >= maxToolFailures {
		return ToolResult{Text: toolFailureLimitNotice(count), IsError: true}, nil
	}
	// Bounded below the turn budget, so a server that never answers fails as a
	// tool failure with time left to report it. See docs/sirens-echo-tools.md.
	bound := s.callTimeout
	if bound <= 0 {
		bound = defaultCallTimeout
	}
	callCtx, cancel := outboundContext(ctx, bound)
	defer cancel()
	invoke := func() (*mcp.CallToolResult, error) {
		return tool.session.CallTool(callCtx, &mcp.CallToolParams{
			Name:      tool.toolName,
			Arguments: arguments,
		})
	}
	result, err := invoke()
	// One repeat of a read, since one fast failure read as an outage (COI-2689).
	// A call that may have spoken for the turn is never repeated.
	if tool.readOnly && (err != nil || result.IsError) && ctx.Err() == nil {
		firstFailure := failureText(result, err)
		select {
		case <-time.After(s.retryDelay()):
		case <-ctx.Done():
		}
		if ctx.Err() == nil {
			result, err = invoke()
			recovered := err == nil && !result.IsError
			s.noteRetry(ctx, tool, firstFailure, recovered)
		}
	}
	if err != nil {
		return ToolResult{}, fmt.Errorf(
			"call MCP tool %s/%s: %w", tool.serverName, tool.toolName, err,
		)
	}
	text, err := toolResultText(result)
	if err != nil {
		return ToolResult{}, fmt.Errorf(
			"render MCP tool result %s/%s: %w", tool.serverName, tool.toolName, err,
		)
	}
	if result.IsError {
		s.recordFailure(attempt, text)
		s.countToolFailure(name)
	}
	return ToolResult{Text: text, IsError: result.IsError, Structured: result.StructuredContent}, nil
}

func (s *mcpToolSession) retryDelay() time.Duration {
	if s.retryPause > 0 {
		return s.retryPause
	}
	return defaultToolRetryPause
}

// failureText is what a failed call said, whichever way it failed.
func failureText(result *mcp.CallToolResult, err error) string {
	if err != nil {
		return err.Error()
	}
	text, _ := toolResultText(result)
	return text
}

// noteRetry logs the failure the repeat followed, with its text, so the first
// error is not lost when the repeat succeeds.
func (s *mcpToolSession) noteRetry(ctx context.Context, tool registeredMCPTool, first string, recovered bool) {
	telemetryOrNoop(s.telemetry).Info(
		ctx,
		"mcp.tool.retried",
		slog.String("server", tool.serverName),
		slog.String("tool", tool.toolName),
		slog.Bool("recovered", recovered),
		slog.String("first_error", boundedErrorText(first)),
	)
}

// boundedErrorText is a tool's error on one log line, cut short.
func boundedErrorText(text string) string {
	return truncateRunes(strings.Join(strings.Fields(text), " "), toolErrorTextRunes)
}

// callKey identifies one attempt. Arguments that will not marshal fall back to
// the tool alone, which breaks wider rather than not at all.
func callKey(name string, arguments map[string]any) string {
	encoded, err := json.Marshal(arguments)
	if err != nil {
		return name
	}
	sum := sha256.Sum256(append([]byte(name+"\x00"), encoded...))
	return hex.EncodeToString(sum[:16])
}

// alreadyFailed reports the error this exact call gave earlier in the turn.
func (s *mcpToolSession) alreadyFailed(name string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	recorded, spent := s.failed[name]
	return recorded, spent
}

// recordFailure remembers the first failure only, since it is the one the
// breaker replays and a later one would describe a call that never ran.
func (s *mcpToolSession) recordFailure(name, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed == nil {
		s.failed = make(map[string]string, 1)
	}
	if _, seen := s.failed[name]; !seen {
		s.failed[name] = text
	}
}

func (s *mcpToolSession) toolFailureCount(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.toolFailures[name]
}

func (s *mcpToolSession) countToolFailure(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.toolFailures == nil {
		s.toolFailures = make(map[string]int, 1)
	}
	s.toolFailures[name]++
}

// toolFailureLimitNotice tells the model a tool that kept failing is done for the turn.
func toolFailureLimitNotice(failures int) string {
	return fmt.Sprintf(
		"This tool failed %d times this turn and was not called again. Answer from the "+
			"results already gathered and say plainly what could not be checked.", failures)
}

// repeatedFailureNotice hands back the recorded error and says the call was not
// made, so the model can answer the part that does not need the tool.
func repeatedFailureNotice(recorded string) string {
	notice := "This tool already failed this turn and was not called again."
	if strings.TrimSpace(recorded) == "" {
		return notice
	}
	return notice + " It reported: " + recorded
}

// toolResultText renders a result as text. A non-text part keeps its JSON form
// rather than being dropped, which would read to the model as an empty answer.
func toolResultText(result *mcp.CallToolResult) (string, error) {
	parts := make([]string, 0, len(result.Content))
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			parts = append(parts, text.Text)
			continue
		}
		if notice, binary := withheldNotice(content); binary {
			parts = append(parts, notice)
			continue
		}
		raw, err := content.MarshalJSON()
		if err != nil {
			return "", err
		}
		parts = append(parts, string(raw))
	}
	if len(parts) == 0 && result.StructuredContent != nil {
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			return "", err
		}
		parts = append(parts, string(raw))
	}
	return strings.Join(parts, "\n"), nil
}

// binaryNotice replaces a part the model cannot read. Its base64 form is cut by
// the result bound into a fragment that reads as content.
const binaryNotice = "[%s withheld by the runtime, %d bytes of %q: it cannot be " +
	"read here, so nothing it shows is known]"

// withheldNotice reports the parts that carry bytes rather than text.
func withheldNotice(content mcp.Content) (string, bool) {
	switch typed := content.(type) {
	case *mcp.ImageContent:
		return fmt.Sprintf(binaryNotice, "image", len(typed.Data), typed.MIMEType), true
	case *mcp.AudioContent:
		return fmt.Sprintf(binaryNotice, "audio", len(typed.Data), typed.MIMEType), true
	case *mcp.EmbeddedResource:
		if resource := typed.Resource; resource != nil && len(resource.Blob) > 0 {
			return fmt.Sprintf(binaryNotice, "file", len(resource.Blob), resource.MIMEType), true
		}
	}
	return "", false
}

func (s *mcpToolSession) Close() error {
	errs := make([]error, 0, len(s.sessions))
	for _, session := range s.sessions {
		if err := session.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func proxyToolName(server, tool string) (string, error) {
	// Checked before composing. Trimming the separator leaves the other half
	// standing, so an empty half passes the test below.
	if strings.TrimSpace(server) == "" || strings.TrimSpace(tool) == "" {
		return "", fmt.Errorf("MCP tool %q/%q is missing a server or tool name", server, tool)
	}
	name := invalidProxyToolName.ReplaceAllString(server+"__"+tool, "_")
	name = strings.Trim(name, "_")
	if name == "" {
		return "", fmt.Errorf("MCP tool %q/%q has no usable proxy name", server, tool)
	}
	if len(name) > maxProxyToolNameBytes {
		return "", fmt.Errorf(
			"MCP tool proxy name %q exceeds %d bytes",
			name,
			maxProxyToolNameBytes,
		)
	}
	return name, nil
}

// runeBoundary returns the largest offset at or below limit that does not split
// a rune, so a bounded document stays valid UTF-8.
func runeBoundary(value string, limit int) int {
	if limit >= len(value) {
		return len(value)
	}
	for limit > 0 && !utf8.RuneStart(value[limit]) {
		limit--
	}
	return limit
}

func discoverPrompts(ctx context.Context, session *mcp.ClientSession) ([]*mcp.Prompt, error) {
	if session.InitializeResult().Capabilities.Prompts == nil {
		return nil, nil
	}
	discovered := make([]*mcp.Prompt, 0)
	cursor := ""
	for {
		result, err := session.ListPrompts(ctx, &mcp.ListPromptsParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		discovered = append(discovered, result.Prompts...)
		if result.NextCursor == "" {
			return discovered, nil
		}
		cursor = result.NextCursor
	}
}

// PromptRequestError marks a prompt failure the caller can fix, so its text is
// safe to return. Transport failures stay generic to keep endpoints out of a body.
type PromptRequestError struct{ Message string }

func (e PromptRequestError) Error() string { return e.Message }

// Prompt retrieves a named server prompt. It is reached only when a caller
// selected one, because prompts are user-controlled by design.
func (p *MCPProvider) Prompt(
	ctx context.Context,
	server, name string,
	arguments map[string]string,
) ([]PromptMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.startLocked()
	entry := p.entryLocked(server)
	if entry == nil {
		return nil, PromptRequestError{fmt.Sprintf("MCP server %q is not in the roster", server)}
	}
	if _, _, err := p.readyLocked(ctx, entry, time.Now()); err != nil {
		return nil, fmt.Errorf("MCP server %s is unavailable: %w", server, err)
	}
	declared := findPrompt(entry.prompts, name)
	if declared == nil {
		return nil, PromptRequestError{fmt.Sprintf("MCP server %s publishes no prompt %q", server, name)}
	}
	// Checked here so a missing argument names itself rather than surfacing as
	// whatever the server decides to return.
	for _, argument := range declared.Arguments {
		if argument.Required && strings.TrimSpace(arguments[argument.Name]) == "" {
			return nil, PromptRequestError{
				fmt.Sprintf("prompt %s/%s requires argument %q", server, name, argument.Name),
			}
		}
	}
	getCtx, cancel := context.WithTimeout(p.turnTraced(ctx), mcpListTimeout)
	defer cancel()
	result, err := entry.session.GetPrompt(getCtx, &mcp.GetPromptParams{
		Name:      name,
		Arguments: arguments,
	})
	if err != nil {
		return nil, fmt.Errorf("get prompt %s/%s: %w", server, name, err)
	}
	messages := make([]PromptMessage, 0, len(result.Messages))
	for _, message := range result.Messages {
		text := promptContentText(message.Content)
		if text == "" {
			continue
		}
		messages = append(messages, PromptMessage{Role: string(message.Role), Text: text})
	}
	return messages, nil
}

func (p *MCPProvider) entryLocked(server string) *supervisedServer {
	for _, entry := range p.entries {
		if entry.definition.Name == server {
			return entry
		}
	}
	return nil
}

func findPrompt(prompts []*mcp.Prompt, name string) *mcp.Prompt {
	for _, prompt := range prompts {
		if prompt != nil && prompt.Name == name {
			return prompt
		}
	}
	return nil
}

// promptContentText renders a prompt message. An embedded resource carries its
// text, which is the part a model can read.
func promptContentText(content mcp.Content) string {
	switch typed := content.(type) {
	case *mcp.TextContent:
		return typed.Text
	case *mcp.EmbeddedResource:
		if typed.Resource != nil {
			return typed.Resource.Text
		}
	}
	return ""
}
