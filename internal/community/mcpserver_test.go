package community

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fixedCompletionClient answers every request, because an MCP turn generates
// its own request id and cannot be keyed by one.
type fixedCompletionClient struct{ reply string }

func (f fixedCompletionClient) Complete(
	context.Context,
	TurnPrompt,
	string,
) (CompletionResult, error) {
	return CompletionResult{Content: f.reply}, nil
}

func mcpServedAgent(t *testing.T, reply string) *mcp.ClientSession {
	t.Helper()
	agent := &Agent{
		cfg: Config{
			InstanceName: "sirens-echo",
			Definition:   Definition{Identity: "Sirens Echo", MaxContextMessages: 12},
		},
		completions:  fixedCompletionClient{reply: reply},
		systemPrompt: "neutral model policy and local knowledge",
		telemetry:    telemetryOrNoop(nil),
		slots:        make(chan struct{}, 1),
	}
	server := httptest.NewServer(agent.HTTPHandler())
	t.Cleanup(server.Close)

	client := mcp.NewClient(&mcp.Implementation{Name: "fleet-client", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:             server.URL + mcpServerPath,
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect to Echo over MCP: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestEchoServesItsTurnOverMCP(t *testing.T) {
	t.Parallel()
	session := mcpServedAgent(t, "Echo is ready.")

	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "turn" {
		t.Fatalf("tools = %#v, want one turn tool", tools.Tools)
	}

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "turn",
		Arguments: map[string]any{"author": "tester", "content": "Are you ready?"},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if result.IsError {
		t.Fatalf("result = %#v, want a successful turn", result)
	}
	if text := callResultText(result); !strings.Contains(text, "Echo is ready.") {
		t.Fatalf("reply = %q", text)
	}
}

func TestEchoMCPTurnReportsCallerErrorsAsToolData(t *testing.T) {
	t.Parallel()
	session := mcpServedAgent(t, "Echo is ready.")

	// A caller-fixable problem is data the calling model can see and correct,
	// not a protocol error.
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "turn",
		Arguments: map[string]any{"author": "tester", "content": "   "},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !result.IsError {
		t.Fatal("empty content was accepted")
	}
	if text := callResultText(result); !strings.Contains(text, "content is required") {
		t.Fatalf("error text = %q", text)
	}
}

func TestMCPPrincipalPrefersTheSharedCallerHeader(t *testing.T) {
	t.Parallel()
	header := http.Header{}
	header.Set("X-Sirens-Caller", "release-bot")
	withHeader := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: header}}
	if got := mcpPrincipal(withHeader); got != "mcp:release-bot" {
		t.Fatalf("principal = %q", got)
	}
	// No header and no session leaves one shared budget rather than none.
	if got := mcpPrincipal(&mcp.CallToolRequest{}); got != "mcp:anonymous" {
		t.Fatalf("principal = %q", got)
	}
}

// postMCP sends one JSON-RPC request the way a client with no SDK would.
func postMCP(t *testing.T, url, body string, headers map[string]string) (int, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	reply, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(reply)
}

func TestEchoMCPListsItsTurnForEveryClientGeneration(t *testing.T) {
	t.Parallel()
	agent := &Agent{cfg: Config{InstanceName: "sirens-echo"}, telemetry: telemetryOrNoop(nil)}
	server := httptest.NewServer(agent.mcpHandler())
	t.Cleanup(server.Close)

	const current = "2026-07-28"
	meta := `"_meta":{"io.modelcontextprotocol/protocolVersion":"` + current +
		`","io.modelcontextprotocol/clientInfo":{"name":"goose-cli","version":"1"},` +
		`"io.modelcontextprotocol/clientCapabilities":{}}`
	call := func(method, params string, headers map[string]string) (int, string) {
		return postMCP(t, server.URL, `{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":{`+params+`}}`, headers)
	}

	// goose discovers first, and lists nothing unless the current version is offered.
	status, body := call("server/discover", meta, map[string]string{"Mcp-Protocol-Version": current, "Mcp-Method": "server/discover"})
	if status != http.StatusOK || !strings.Contains(body, `"`+current+`"`) {
		t.Fatalf("discover = %d %s, want %s offered", status, body, current)
	}
	status, body = call("tools/list", meta, map[string]string{"Mcp-Protocol-Version": current, "Mcp-Method": "tools/list"})
	if status != http.StatusOK || !strings.Contains(body, `"turn"`) {
		t.Fatalf("current tools/list = %d %s", status, body)
	}

	// An older client initializes, then lists with no session id to present.
	status, body = call("initialize", `"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"older","version":"1"}`, nil)
	if status != http.StatusOK {
		t.Fatalf("initialize = %d %s", status, body)
	}
	status, body = call("tools/list", ``, map[string]string{"Mcp-Protocol-Version": "2025-06-18"})
	if status != http.StatusOK || !strings.Contains(body, `"turn"`) {
		t.Fatalf("older tools/list = %d %s", status, body)
	}
}

func TestMCPPrincipalNamesAnOlderClientByItsUserAgent(t *testing.T) {
	t.Parallel()
	header := http.Header{}
	header.Set("User-Agent", "claude-code/2.1 (cli)")
	request := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: header}}
	if got := mcpPrincipal(request); got != "mcp:claude-code" {
		t.Fatalf("principal = %q", got)
	}
}

func callResultText(result *mcp.CallToolResult) string {
	parts := make([]string, 0, len(result.Content))
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// queueBlockedAgent holds the only execution slot, so the next turn can never
// acquire it and must give up on the queue timeout.
func queueBlockedAgent(t *testing.T) *Agent {
	t.Helper()
	agent := &Agent{
		cfg: Config{
			Definition:   Definition{MaxContextMessages: 12},
			QueueTimeout: 10 * time.Millisecond,
			// The packaged policy, because a zero one disables the notify window
			// and would make the throttle assertion vacuous.
			RateLimit: defaultRateLimitPolicy,
		},
		completions:  fixedCompletionClient{reply: "Echo is ready."},
		systemPrompt: "neutral model policy and local knowledge",
		telemetry:    telemetryOrNoop(nil),
		slots:        make(chan struct{}, 1),
	}
	agent.ensureRuntimeDefaults()
	agent.slots <- struct{}{}
	t.Cleanup(func() { <-agent.slots })
	return agent
}

func TestQueueTimeoutTellsTheCallerInsteadOfReturningSilently(t *testing.T) {
	t.Parallel()
	agent := queueBlockedAgent(t)
	turn := &httpTurn{requestID: "queued", transport: transportHTTP}

	err := agent.runSerialized(context.Background(), turn)
	if err == nil {
		t.Fatal("a turn that never got the slot must still fail")
	}
	// The regression: this reply was empty, so a queued caller learned nothing.
	if turn.reply != noticeQueueTimeout {
		t.Fatalf("reply = %q, want the queue timeout notice", turn.reply)
	}
}

func TestEveryDroppedTurnIsToldRegardlessOfHowManyDropTogether(t *testing.T) {
	t.Parallel()

	// Replaces a test that pinned the opposite. #939 measured the throttle's
	// cost: three drops in one second, one told, two silent. See that issue.
	for _, transport := range []string{transportDiscord, transportHTTP} {
		t.Run(transport, func(t *testing.T) {
			t.Parallel()
			agent := queueBlockedAgent(t)
			for attempt := 0; attempt < 3; attempt++ {
				turn := &httpTurn{requestID: "queued", transport: transport}
				if err := agent.runSerialized(context.Background(), turn); err == nil {
					t.Fatal("expected a queue timeout")
				}
				if turn.reply != noticeQueueTimeout {
					t.Fatalf(
						"drop %d on %s replied %q, want the queue timeout notice",
						attempt, transport, turn.reply)
				}
			}
		})
	}
}
