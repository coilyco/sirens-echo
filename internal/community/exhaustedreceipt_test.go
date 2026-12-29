package community

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// cb1e67ba (COI-6356): two lookups ran, a voice refusal followed, and the repair
// round asked for a tool again, so the reply was empty and only the notice shipped.
func TestARepairThatAsksForAToolAfterLookupsRanEndsOnTheReceipt(t *testing.T) {
	t.Parallel()
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "eco-test", Version: "1"}, nil)
	// Read-only, as the trace's rule reads were, so an empty reply counts as silence.
	mcp.AddTool(mcpServer, &mcp.Tool{
		Name: "get_eco_server_status", Description: "Get current Eco server status.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "online"}}}, nil, nil
		})
	mcpHTTP := httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return mcpServer },
		&mcp.StreamableHTTPOptions{JSONResponse: true},
	))
	defer mcpHTTP.Close()

	const toolCall = `{"choices":[{"message":{"content":null,"tool_calls":[{"id":"c1","type":"function",` +
		`"function":{"name":"eco__get_eco_server_status","arguments":"{}"}}]}}]}`
	var round atomic.Int32
	proxyHTTP := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch round.Add(1) {
		case 1:
			_, _ = writer.Write([]byte(toolCall))
		case 2:
			_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"I can read the rules channel too. Want me to?"}}]}`))
		default:
			_, _ = writer.Write([]byte(toolCall))
		}
	}))
	defer proxyHTTP.Close()

	client := ProxyClient{
		BaseURL:       proxyHTTP.URL,
		Model:         "selected-model",
		ResponseStyle: ResponseStyleNeutral,
		HTTPClient:    &http.Client{Timeout: 2 * time.Second},
		Tools: &MCPProvider{
			Servers:    []MCPServerDefinition{{Name: "eco", URL: mcpHTTP.URL}},
			HTTPClient: &http.Client{Timeout: 2 * time.Second},
		},
	}
	_, err := client.Complete(context.Background(), TurnPrompt{System: "system", Message: "user"}, "request")

	var state *LimitState
	if !errors.As(err, &state) || len(state.Executed) != 1 {
		t.Fatalf("err = %v, want a limit state holding the one lookup", err)
	}
	if !errors.Is(err, ErrResponseRepairExhausted) || !errors.Is(err, ErrReplyBlocked) {
		t.Fatalf("err = %v, want the exhaustion carrying the blocked label", err)
	}
	if got := summaryReason(err); got != "response_repair_exhausted" {
		t.Errorf("reason = %q, want the existing label kept", got)
	}
	agent := limitedAgent(failingCompletionClient{})
	turn := &httpTurn{requestID: "exhausted-turn"}
	_ = agent.failTurn(t.Context(), turn, stageModel, err)
	if !strings.Contains(turn.reply, "blocked by a check") || !strings.Contains(turn.reply, "get_eco_server_status") {
		t.Errorf("reply = %q, want the notice and the receipt", turn.reply)
	}
}

func TestAnExhaustedRepairWithNoLookupsKeepsTheBareNotice(t *testing.T) {
	t.Parallel()
	_, err := completeWithReplies(t, "", "")
	if !errors.Is(err, ErrResponseRepairExhausted) || errors.Is(err, ErrReplyBlocked) {
		t.Fatalf("err = %v, want plain exhaustion", err)
	}
	var state *LimitState
	if errors.As(err, &state) {
		t.Fatal("a turn with no lookups gained a receipt state")
	}
}
