package community

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// COI-6110: a Cloudflare-fronted host is read through the web fetch service,
// and every other host keeps the direct dial.

type stubGateway struct {
	calls atomic.Int32
	urls  []string
	reply func(target string) (int, string, bool, error)
}

func (g *stubGateway) Fetch(_ context.Context, target string, _ int) (int, string, bool, error) {
	g.calls.Add(1)
	g.urls = append(g.urls, target)
	return g.reply(target)
}

type countingTransport struct{ calls atomic.Int32 }

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.calls.Add(1)
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{"text/plain"}},
		Body:       io.NopCloser(strings.NewReader("direct body")),
	}, nil
}

func gatewaySession(t *testing.T, gateway FetchGateway, direct *countingTransport) *fetchSession {
	t.Helper()
	provider := &FetchProvider{
		Hosts:        []string{"wiki.play.eco", "play.eco", "example.com"},
		GatewayHosts: []string{"play.eco", "wiki.play.eco"},
		Gateway:      gateway,
		Client:       &http.Client{Transport: direct},
	}
	session, err := provider.Open(t.Context())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return session.(*fetchSession)
}

func TestAGatewayHostIsReadThroughTheGatewayAndNeverDialled(t *testing.T) {
	t.Parallel()
	gateway := &stubGateway{reply: func(string) (int, string, bool, error) {
		return 200, "# Eco Wiki\nWELCOME", false, nil
	}}
	direct := &countingTransport{}
	result, err := gatewaySession(t, gateway, direct).Call(t.Context(), fetchToolName,
		map[string]any{"url": "https://wiki.play.eco/en/Eco_Wiki"})
	if err != nil || result.IsError {
		t.Fatalf("call: %v %+v", err, result)
	}
	if result.Text != "200\n# Eco Wiki\nWELCOME" {
		t.Errorf("text = %q", result.Text)
	}
	if direct.calls.Load() != 0 || gateway.calls.Load() != 1 {
		t.Errorf("direct=%d gateway=%d, want 0 and 1", direct.calls.Load(), gateway.calls.Load())
	}
}

func TestAnotherHostKeepsTheDirectDial(t *testing.T) {
	t.Parallel()
	gateway := &stubGateway{reply: func(string) (int, string, bool, error) {
		return 200, "gateway body", false, nil
	}}
	direct := &countingTransport{}
	result, err := gatewaySession(t, gateway, direct).Call(t.Context(), fetchToolName,
		map[string]any{"url": "https://example.com/page"})
	if err != nil || result.IsError {
		t.Fatalf("call: %v %+v", err, result)
	}
	if !strings.Contains(result.Text, "direct body") {
		t.Errorf("text = %q", result.Text)
	}
	if direct.calls.Load() != 1 || gateway.calls.Load() != 0 {
		t.Errorf("direct=%d gateway=%d, want 1 and 0", direct.calls.Load(), gateway.calls.Load())
	}
}

func TestAGatewayHostOffTheAllowlistIsStillRefused(t *testing.T) {
	t.Parallel()
	gateway := &stubGateway{}
	provider := &FetchProvider{
		Hosts: []string{"example.com"}, GatewayHosts: []string{"play.eco"}, Gateway: gateway,
		Client: &http.Client{Transport: &countingTransport{}},
	}
	opened, err := provider.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	result, err := opened.(*fetchSession).Call(t.Context(), fetchToolName,
		map[string]any{"url": "https://play.eco/"})
	if err != nil || !result.IsError || gateway.calls.Load() != 0 {
		t.Errorf("result=%+v err=%v gateway calls=%d", result, err, gateway.calls.Load())
	}
}

func TestAGatewayFailureIsAToolErrorAndNeverFallsBackToTheDial(t *testing.T) {
	t.Parallel()
	gateway := &stubGateway{reply: func(string) (int, string, bool, error) {
		return 0, "", false, errors.New("down")
	}}
	direct := &countingTransport{}
	result, err := gatewaySession(t, gateway, direct).Call(t.Context(), fetchToolName,
		map[string]any{"url": "https://play.eco/"})
	if err != nil || !result.IsError {
		t.Fatalf("want a tool error, got %+v %v", result, err)
	}
	if direct.calls.Load() != 0 {
		t.Error("a gateway failure fell back to the direct dial")
	}
}

func TestTheMCPGatewayCallsTheWebFetchToolAndReadsItsPage(t *testing.T) {
	t.Parallel()
	var seen map[string]any
	server := mcp.NewServer(&mcp.Implementation{Name: "web-test", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "fetch", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			_ = json.Unmarshal(request.Params.Arguments, &seen)
			page, _ := json.Marshal(map[string]any{
				"content": "# Eco Wiki", "status": 200, "truncated": true, "total_chars": 99999,
			})
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(page)}}}, nil
		})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{JSONResponse: true},
	))
	t.Cleanup(httpServer.Close)
	session := gatewaySession(t, NewMCPFetchGateway(httpServer.URL, nil), &countingTransport{})
	result, err := session.Call(t.Context(), fetchToolName,
		map[string]any{"url": "https://wiki.play.eco/en/Eco_Wiki"})
	if err != nil || result.IsError {
		t.Fatalf("call: %v %+v", err, result)
	}
	if !strings.HasPrefix(result.Text, "200\n# Eco Wiki") || !strings.Contains(result.Text, "[truncated") {
		t.Errorf("text = %q", result.Text)
	}
	if seen["url"] != "https://wiki.play.eco/en/Eco_Wiki" || seen["max_chars"] != float64(maxFetchBytes) {
		t.Errorf("tool arguments = %v", seen)
	}
}
