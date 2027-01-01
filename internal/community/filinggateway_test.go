package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type createIssueArguments struct {
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Team        map[string]any `json:"team"`
}

// The gateway stamps a record from this header and a missing one stamps
// nothing, so the test reads what reached the upstream rather than the client.
func TestLinearGatewaySendsItsOriginAndReadsTheReference(t *testing.T) {
	t.Parallel()
	var origin, team string
	server := mcp.NewServer(&mcp.Implementation{Name: "fake", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "CreateIssue"}, func(
		_ context.Context, request *mcp.CallToolRequest, arguments createIssueArguments,
	) (*mcp.CallToolResult, any, error) {
		origin = request.Extra.Header.Get("x-agent-origin")
		team, _ = arguments.Team["key"].(string)
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: `{"issue":{"identifier":"COI-9002"}}`},
		}}, nil, nil
	})
	upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server }, nil))
	defer upstream.Close()

	ref, err := linearGateway{endpoint: upstream.URL, team: "COI"}.
		File(context.Background(), "Door stuck", "It sticks.")
	if err != nil || ref != "COI-9002" {
		t.Fatalf("ref %q err %v", ref, err)
	}
	if origin != "sirens-echo" || team != "COI" {
		t.Errorf("upstream saw origin %q team %q", origin, team)
	}
}
