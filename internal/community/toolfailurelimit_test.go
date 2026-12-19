package community

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A tool that fails on every call is run maxToolFailures times and then answered with a
// notice, whatever arguments the model tries (COI-5385, nine different failing URLs).
func TestAToolThatKeepsFailingStopsBeingCalledWhateverItsArguments(t *testing.T) {
	var mu sync.Mutex
	runs := map[string]int{}
	server := mcp.NewServer(&mcp.Implementation{Name: "fetch-test", Version: "1"}, nil)
	for _, name := range []string{"fetch_url", "other"} {
		server.AddTool(
			&mcp.Tool{Name: name, Description: name, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				mu.Lock()
				runs[req.Params.Name]++
				mu.Unlock()
				return &mcp.CallToolResult{
					IsError: req.Params.Name == "fetch_url",
					Content: []mcp.Content{&mcp.TextContent{Text: "unreachable"}},
				}, nil
			},
		)
	}
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{JSONResponse: true},
	))
	t.Cleanup(httpServer.Close)
	provider := &MCPProvider{Servers: []MCPServerDefinition{{Name: "fetch", URL: httpServer.URL}}}
	t.Cleanup(func() { _ = provider.Close() })
	session, err := provider.Open(context.Background())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	fetch, _ := proxyToolName("fetch", "fetch_url")
	other, _ := proxyToolName("fetch", "other")

	var last ToolResult
	for i := range maxToolFailures + 4 {
		last, err = session.Call(context.Background(), fetch, map[string]any{"url": "https://wiki.example/page" + string(rune('a'+i))})
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	otherResult, err := session.Call(context.Background(), other, map[string]any{"q": "x"})
	if err != nil || otherResult.IsError {
		t.Fatalf("a different tool = %+v, %v, want it to run", otherResult, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if runs["fetch_url"] != maxToolFailures {
		t.Errorf("fetch_url ran %d times, want %d", runs["fetch_url"], maxToolFailures)
	}
	if !last.IsError || !strings.Contains(last.Text, "not called again") {
		t.Errorf("last result = %+v, want the failure-limit notice", last)
	}
	if _, err := json.Marshal(last); err != nil {
		t.Fatal(err)
	}
}
