package community

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const newestLegacyProtocol = "2025-11-25"

// legacyRosterServer stands for a roster server that predates 2026-07-28, as the
// Python SDK does: it answers 400 to any request naming a newer version.
func legacyRosterServer(t *testing.T) string {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "legacy", Version: "1"}, nil)
	mcp.AddTool(
		server,
		&mcp.Tool{Name: "ping", Description: "Answers."},
		func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: "pong"}},
			}, nil, nil
		},
	)
	server.AddResource(
		&mcp.Resource{URI: "eco://vocab/stores", Name: "stores"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
				URI: "eco://vocab/stores", Text: `{"entries":[{"id":"mint","name":"Mint"}]}`,
			}}}, nil
		},
	)
	handler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{JSONResponse: true},
	)
	httpServer := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Mcp-Protocol-Version") > newestLegacyProtocol {
				http.Error(w, "Bad Request: Unsupported protocol version", http.StatusBadRequest)
				return
			}
			handler.ServeHTTP(w, r)
		},
	))
	t.Cleanup(httpServer.Close)
	return httpServer.URL
}

// A turn that arrives over MCP carries the caller's protocol version on its
// context, and that must not reach a server that negotiated an older one.
func TestMCPTurnDoesNotLendItsProtocolVersionToARosterCall(t *testing.T) {
	t.Parallel()
	provider := &MCPProvider{Servers: []MCPServerDefinition{{Name: "eco", URL: legacyRosterServer(t)}}}
	t.Cleanup(func() { _ = provider.Close() })

	inbound := mcp.NewServer(&mcp.Implementation{Name: "echo", Version: "1"}, nil)
	var unavailable []string
	var reply string
	var callErr, readErr error
	var words int
	mcp.AddTool(
		inbound,
		&mcp.Tool{Name: "turn", Description: "Calls the roster on the turn's context."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ map[string]any) (*mcp.CallToolResult, any, error) {
			session, err := provider.Open(ctx)
			if err != nil {
				return nil, nil, err
			}
			defer func() { _ = session.Close() }()
			unavailable = session.Unavailable()
			var entries []VocabEntry
			entries, readErr = provider.Vocabulary(ctx, "eco", "eco://vocab/stores")
			words = len(entries)
			for _, tool := range session.Tools() {
				if tool.Name == "eco__ping" {
					var result ToolResult
					result, callErr = session.Call(ctx, tool.Name, map[string]any{})
					reply = result.Text
				}
			}
			return &mcp.CallToolResult{}, nil, nil
		},
	)
	front := httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return inbound },
		&mcp.StreamableHTTPOptions{Stateless: true},
	))
	t.Cleanup(front.Close)

	client := mcp.NewClient(&mcp.Implementation{Name: "fleet-client", Version: "1"}, nil)
	caller, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:             front.URL,
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = caller.Close() })
	if _, err := caller.CallTool(context.Background(), &mcp.CallToolParams{Name: "turn"}); err != nil {
		t.Fatalf("turn: %v", err)
	}

	if len(unavailable) != 0 {
		t.Fatalf("unavailable = %v", unavailable)
	}
	if readErr != nil || words != 1 {
		t.Fatalf("roster read: %d entries, %v", words, readErr)
	}
	if callErr != nil {
		t.Fatalf("roster call: %v", callErr)
	}
	if reply != "pong" {
		t.Fatalf("reply = %q, want pong", reply)
	}
}

func TestOutboundContextEndsWithTheTurnAndDropsItsValues(t *testing.T) {
	t.Parallel()
	type inboundKey struct{}
	turn, cancelTurn := context.WithCancel(context.WithValue(context.Background(), inboundKey{}, "set"))
	outbound, cancel := outboundContext(turn, time.Minute)
	defer cancel()
	if outbound.Value(inboundKey{}) != nil {
		t.Fatal("the turn's values reached the outbound context")
	}
	cancelTurn()
	select {
	case <-outbound.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("cancelling the turn left the outbound call running")
	}

	short, cancelShort := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancelShort()
	bounded, done := outboundContext(short, time.Minute)
	defer done()
	<-bounded.Done()
	if !errors.Is(bounded.Err(), context.DeadlineExceeded) {
		t.Fatalf("an expired turn reported %v", bounded.Err())
	}
}
