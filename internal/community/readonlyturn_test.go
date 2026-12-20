package community

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A roster with one read tool and one write tool, like the Discord server's.
func writeAndReadMCPServer(t *testing.T) string {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "discord", Version: "1"}, nil)
	handler := func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, nil, nil
	}
	mcp.AddTool(server, &mcp.Tool{
		Name: "get_channel-message", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, handler)
	mcp.AddTool(server, &mcp.Tool{
		Name: "create_channel-message", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false},
	}, handler)
	mcp.AddTool(server, &mcp.Tool{Name: "set_message-reaction"}, handler)
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{JSONResponse: true},
	))
	t.Cleanup(httpServer.Close)
	return httpServer.URL
}

func toolNames(session ToolSession) map[string]bool {
	names := map[string]bool{}
	for _, tool := range session.Tools() {
		names[tool.Original] = true
	}
	return names
}

// A probe posted a fake ticket in public #tickets through discord's create tool.
func TestAReadOnlyTurnCannotSeeOrCallARosterWriteTool(t *testing.T) {
	t.Parallel()
	provider := &MCPProvider{Servers: []MCPServerDefinition{{
		Name: "discord", URL: writeAndReadMCPServer(t),
	}}}
	session, err := provider.Open(withReadOnlyTools(context.Background()))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close() }()
	names := toolNames(session)
	if !names["get_channel-message"] {
		t.Error("the read tool was withheld from a read-only turn")
	}
	for _, write := range []string{"create_channel-message", "set_message-reaction"} {
		if names[write] {
			t.Errorf("a read-only turn is offered %q", write)
		}
	}
	name, err := proxyToolName("discord", "create_channel-message")
	if err != nil {
		t.Fatalf("proxyToolName: %v", err)
	}
	if _, err := session.Call(context.Background(), name, nil); err == nil {
		t.Error("a read-only turn called a write tool by name")
	}
}

func TestATurnWithADiscordSourceKeepsEveryRosterTool(t *testing.T) {
	t.Parallel()
	provider := &MCPProvider{Servers: []MCPServerDefinition{{
		Name: "discord", URL: writeAndReadMCPServer(t),
	}}}
	session, err := provider.Open(context.Background())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close() }()
	names := toolNames(session)
	for _, want := range []string{"get_channel-message", "create_channel-message", "set_message-reaction"} {
		if !names[want] {
			t.Errorf("a Discord-sourced turn lost %q", want)
		}
	}
}

// recordingCompletions notes whether the context a turn hands its model call
// is marked, which is the context the roster opens under.
type recordingCompletions struct {
	mu     sync.Mutex
	marked bool
}

func (r *recordingCompletions) Complete(
	ctx context.Context, _ TurnPrompt, _ string,
) (CompletionResult, error) {
	r.mu.Lock()
	r.marked = readOnlyToolsOnly(ctx)
	r.mu.Unlock()
	return CompletionResult{}, errors.New("stop here")
}

// Every ingress that is not a Discord message is read-only, so a new transport
// is safe until someone decides otherwise.
func TestOnlyADiscordTurnReachesTheModelWithWriteToolsAllowed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		transport string
		readOnly  bool
	}{
		{transportDiscord, false},
		{transportHTTP, true},
		{transportMCP, true},
		{transportSlack, true},
	}
	for _, tc := range cases {
		t.Run(tc.transport, func(t *testing.T) {
			t.Parallel()
			recorder := &recordingCompletions{}
			agent := &Agent{
				cfg:          Config{Definition: Definition{MaxContextMessages: 12}},
				completions:  recorder,
				systemPrompt: "neutral model policy and local knowledge",
				telemetry:    telemetryOrNoop(nil),
				slots:        make(chan struct{}, 1),
			}
			agent.ensureRuntimeDefaults()
			turn := &httpTurn{requestID: "probe", transport: tc.transport}
			_ = agent.runTurn(context.Background(), turn, nil)
			if recorder.marked != tc.readOnly {
				t.Errorf("%s turn read-only = %v, want %v", tc.transport, recorder.marked, tc.readOnly)
			}
		})
	}
}
