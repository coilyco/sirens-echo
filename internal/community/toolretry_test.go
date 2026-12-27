package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A single failed read is repeated once, and a failed call that may have spoken
// for the turn never is (COI-2689).

// flakyServer fails its first failures calls, counts every call, and carries the
// read-only hint only when readOnly is set.
func flakyServer(t *testing.T, readOnly bool, failures int32, calls *atomic.Int32) string {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "eco-test", Version: "1"}, nil)
	mcp.AddTool(
		server,
		&mcp.Tool{
			Name:        "get_server_status",
			Description: "fixture tool",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly},
		},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			if calls.Add(1) <= failures {
				return &mcp.CallToolResult{
					IsError: true,
					Content: []mcp.Content{&mcp.TextContent{Text: "upstream hiccup"}},
				}, nil, nil
			}
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: "up"}},
			}, nil, nil
		},
	)
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{JSONResponse: true},
	))
	t.Cleanup(httpServer.Close)
	return httpServer.URL
}

func openFlaky(t *testing.T, readOnly bool, failures int32, calls *atomic.Int32) *mcpToolSession {
	t.Helper()
	provider := &MCPProvider{
		Servers:    []MCPServerDefinition{{Name: "eco", URL: flakyServer(t, readOnly, failures, calls)}},
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
	}
	t.Cleanup(func() { _ = provider.Close() })
	opened, err := provider.Open(context.Background())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	session := opened.(*mcpToolSession)
	session.retryPause = time.Millisecond
	return session
}

func TestAFailedReadIsRepeatedOnceAndRecovers(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	session := openFlaky(t, true, 1, &calls)

	result, err := session.Call(context.Background(), "eco__get_server_status", nil)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if result.IsError || result.Text != "up" {
		t.Errorf("result = %+v, want the repeat's answer", result)
	}
	if calls.Load() != 2 {
		t.Errorf("server saw %d calls, want 2", calls.Load())
	}
	if session.toolFailureCount("eco__get_server_status") != 0 {
		t.Error("a recovered call counted toward the failure breaker")
	}
}

func TestAReadThatFailsTwiceIsNotRepeatedAgain(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	session := openFlaky(t, true, 5, &calls)

	result, err := session.Call(context.Background(), "eco__get_server_status", nil)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if !result.IsError || !strings.Contains(result.Text, "upstream hiccup") {
		t.Errorf("result = %+v, want the tool's own failure", result)
	}
	if calls.Load() != 2 {
		t.Errorf("server saw %d calls, want exactly one repeat", calls.Load())
	}
}

func TestACallThatMayHaveActedIsNeverRepeated(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	session := openFlaky(t, false, 1, &calls)

	result, err := session.Call(context.Background(), "eco__get_server_status", nil)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if !result.IsError {
		t.Error("the failure was hidden")
	}
	if calls.Load() != 1 {
		t.Errorf("server saw %d calls, want 1 for a tool with no readOnlyHint", calls.Load())
	}
}

func TestAFailedLookupIsWordedAsOneAndLoggedWithItsText(t *testing.T) {
	t.Parallel()
	for _, want := range []string{"lookup failed", "not show", "unreachable"} {
		if !strings.Contains(toolLookupFailedNotice, want) {
			t.Errorf("the notice %q lacks %q", toolLookupFailedNotice, want)
		}
	}
	long := strings.Repeat("x ", 400)
	got := errorTextIf(ToolResult{IsError: true, Text: "Eco  server\nunreachable " + long})
	if !strings.HasPrefix(got, "Eco server unreachable x") {
		t.Errorf("error text %q was not flattened to one line", got)
	}
	if n := len([]rune(got)); n > toolErrorTextRunes {
		t.Errorf("error text is %d runes, bound is %d", n, toolErrorTextRunes)
	}
	if errorTextIf(ToolResult{Text: "fine"}) != "" {
		t.Error("a good result logged error text")
	}
}
