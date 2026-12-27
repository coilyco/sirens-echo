package community

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FetchGateway reads a page for a host that turns this pod's own requests away,
// through the fleet web fetch service (COI-6110).
type FetchGateway interface {
	Fetch(ctx context.Context, target string, maxChars int) (status int, text string, truncated bool, err error)
}

// mcpFetchGateway calls the web service's fetch tool. It opens no tool of its own
// for the model, since only fetch_url can send a URL here.
type mcpFetchGateway struct {
	endpoint string
	client   *http.Client
}

// NewMCPFetchGateway reaches the web service's /mcp endpoint, which takes no
// login inside the cluster. A nil client uses the default.
func NewMCPFetchGateway(endpoint string, client *http.Client) FetchGateway {
	return &mcpFetchGateway{endpoint: endpoint, client: client}
}

func (g *mcpFetchGateway) Fetch(
	ctx context.Context,
	target string,
	maxChars int,
) (int, string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchGatewayTimeout)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "sirens-echo", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             g.endpoint,
		HTTPClient:           g.client,
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return 0, "", false, fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = session.Close() }()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "fetch",
		Arguments: map[string]any{"url": target, "max_chars": maxChars},
	})
	if err != nil {
		return 0, "", false, fmt.Errorf("call: %w", err)
	}
	text, err := toolResultText(result)
	if err != nil {
		return 0, "", false, err
	}
	if result.IsError {
		return 0, "", false, errors.New("the fetch service refused the url")
	}
	var page struct {
		Content   string `json:"content"`
		Status    int    `json:"status"`
		Truncated bool   `json:"truncated"`
	}
	if err := json.Unmarshal([]byte(text), &page); err != nil || page.Status == 0 {
		return 0, "", false, errors.New("the fetch service answered in an unreadable shape")
	}
	return page.Status, page.Content, page.Truncated, nil
}

// viaGateway reports whether a URL's host is one the gateway reads.
func (s *fetchSession) viaGateway(target string) bool {
	if s.gateway == nil || len(s.gatewayHosts) == 0 {
		return false
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return false
	}
	host := parsed.Hostname()
	for _, entry := range s.gatewayHosts {
		if hostAllowed(host, entry) {
			return true
		}
	}
	return false
}

func (s *fetchSession) callGateway(ctx context.Context, target string) ToolResult {
	status, content, truncated, err := s.gateway.Fetch(ctx, target, maxFetchBytes)
	if err != nil {
		return ToolResult{Text: "that host did not answer", IsError: true}
	}
	text := fetchText(status, []byte(content))
	if truncated && !strings.Contains(text, "[truncated") {
		text += "\n\n[truncated, this page is longer than the fetch service returned]"
	}
	return ToolResult{Text: text}
}
