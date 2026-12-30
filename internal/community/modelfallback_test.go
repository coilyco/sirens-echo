package community

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// The read 23 prompt: 4 of 4 turns ended in an error frame after a 200, and the
// same route was retried 4 times.
const shelfPrompt = "List every item yourock17's Store has for sale, one line each with price, and tell me which is cheapest."

const (
	diedMidStream   = "data: {\"error\":{\"message\":\"malformed tool call\",\"code\":\"400\"}}\n\ndata: [DONE]\n\n"
	emptyStreamBody = "data: [DONE]\n\n"
	fallbackAnswer  = "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
)

// routeServer answers each route by name and records the order they were called.
func routeServer(t *testing.T, bodies map[string]string) (*httptest.Server, *[]string) {
	t.Helper()
	var (
		mu    sync.Mutex
		calls []string
	)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		raw, _ := io.ReadAll(request.Body)
		var body struct{ Model string }
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		calls = append(calls, body.Model)
		mu.Unlock()
		writer.Header().Set("Content-Type", "text/event-stream")
		_, _ = writer.Write([]byte(bodies[body.Model]))
	}))
	t.Cleanup(server.Close)
	return server, &calls
}

func shelfRequest(model string) chatRequest {
	return chatRequest{
		Model:    model,
		Messages: []chatMessage{{Role: "user", Content: shelfPrompt}},
	}
}

func TestAnErroredStreamRetriesOnceOnTheFallbackRoute(t *testing.T) {
	t.Parallel()
	server, calls := routeServer(t, map[string]string{"primary": diedMidStream, "fallback": fallbackAnswer})
	client := ProxyClient{BaseURL: server.URL, HTTPClient: server.Client(), FallbackModel: "fallback"}
	choice, err := client.completeWithRetry(context.Background(), shelfRequest("primary"), "request", 1)
	if err != nil || choice.Message.Content.Text != "ok" {
		t.Fatalf("choice = %q, err = %v", choice.Message.Content.Text, err)
	}
	if len(*calls) != 2 || (*calls)[0] != "primary" || (*calls)[1] != "fallback" {
		t.Fatalf("calls = %v, want one primary then one fallback", *calls)
	}
}

func TestAnEmptyStreamRetriesOnceOnTheFallbackRoute(t *testing.T) {
	t.Parallel()
	server, calls := routeServer(t, map[string]string{"primary": emptyStreamBody, "fallback": fallbackAnswer})
	client := ProxyClient{BaseURL: server.URL, HTTPClient: server.Client(), FallbackModel: "fallback"}
	choice, err := client.completeWithRetry(context.Background(), shelfRequest("primary"), "request", 1)
	if err != nil || choice.Message.Content.Text != "ok" || len(*calls) != 2 {
		t.Fatalf("choice = %q, err = %v, calls = %v", choice.Message.Content.Text, err, *calls)
	}
}

// One extra call at most: a second failure is the turn's failure.
func TestAFailingFallbackIsNotRetried(t *testing.T) {
	t.Parallel()
	server, calls := routeServer(t, map[string]string{"primary": diedMidStream, "fallback": diedMidStream})
	client := ProxyClient{BaseURL: server.URL, HTTPClient: server.Client(), FallbackModel: "fallback"}
	if _, err := client.completeWithRetry(context.Background(), shelfRequest("primary"), "request", 1); err == nil {
		t.Fatal("a failing fallback returned no error")
	}
	if len(*calls) != 2 {
		t.Fatalf("calls = %v, want exactly 2", *calls)
	}
}

// Without a second route the same-route ladder is unchanged.
func TestWithoutAFallbackTheSameRouteLadderRuns(t *testing.T) {
	t.Parallel()
	server, calls := routeServer(t, map[string]string{"primary": diedMidStream})
	client := ProxyClient{BaseURL: server.URL, HTTPClient: server.Client()}
	if _, err := client.completeWithRetry(context.Background(), shelfRequest("primary"), "request", 1); err == nil {
		t.Fatal("an errored stream returned no error")
	}
	if len(*calls) != modelRetryAttempts {
		t.Fatalf("calls = %d, want the %d-attempt ladder", len(*calls), modelRetryAttempts)
	}
}

// A fallback naming the primary route would repeat the failure.
func TestAFallbackNamingThePrimaryRouteIsIgnored(t *testing.T) {
	t.Parallel()
	server, calls := routeServer(t, map[string]string{"primary": diedMidStream})
	client := ProxyClient{BaseURL: server.URL, HTTPClient: server.Client(), FallbackModel: "primary"}
	_, _ = client.completeWithRetry(context.Background(), shelfRequest("primary"), "request", 1)
	if len(*calls) != modelRetryAttempts {
		t.Fatalf("calls = %d, want the plain ladder", len(*calls))
	}
}

// An answer or a tool call is a reply, however short.
func TestAnAnswerIsNeverTreatedAsEmpty(t *testing.T) {
	t.Parallel()
	server, calls := routeServer(t, map[string]string{"primary": fallbackAnswer, "fallback": diedMidStream})
	client := ProxyClient{BaseURL: server.URL, HTTPClient: server.Client(), FallbackModel: "fallback"}
	if _, err := client.completeWithRetry(context.Background(), shelfRequest("primary"), "request", 1); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %v, want only the primary", *calls)
	}
}

// A status before any frame is availability on the route, so the ladder keeps
// its meaning and the fallback is for streams that die after a 200.
func TestAPreStreamStatusKeepsTheLadder(t *testing.T) {
	t.Parallel()
	var count int
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		count++
		mu.Unlock()
		writer.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	client := ProxyClient{BaseURL: server.URL, HTTPClient: server.Client(), FallbackModel: "fallback"}
	_, _ = client.completeWithRetry(context.Background(), shelfRequest("primary"), "request", 1)
	if count != modelRetryAttempts {
		t.Fatalf("calls = %d, want the %d-attempt ladder", count, modelRetryAttempts)
	}
}
