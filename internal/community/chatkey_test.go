package community

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// LiteLLM answers 200 before it knows the stream will fail, so the frame is
// the only failure signal left. A fragment must not be delivered as the reply.
func TestAnErrorFrameFailsTheStreamInsteadOfReturningAFragment(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, frame string
		status      int
		retry       bool
	}{
		{"rate limit", `{"error":{"message":"x","code":"429"}}`, 429, true},
		{"server error", `{"error":{"message":"x","code":"500"}}`, 500, false},
		{"numeric code", `{"error":{"code":503}}`, 503, true},
		{"no code", `{"error":{"message":"x"}}`, 502, true},
		{"crash labelled 400", `{"error":{"type":"invalid_request_error","code":"400"}}`, 502, true},
	} {
		choice, err := readModelStream(context.Background(), streamOf(
			`data: {"choices":[{"delta":{"content":"half an ans"}}]}`,
			"data: "+test.frame,
			"data: [DONE]",
		), time.Second, nil)
		var status modelHTTPError
		if !errors.As(err, &status) || status.Status != test.status {
			t.Fatalf("%s: err = %v", test.name, err)
		}
		if choice.Message.Content.Text != "" {
			t.Fatalf("%s: delivered the fragment %q", test.name, choice.Message.Content.Text)
		}
		if retryableModel(err) != test.retry {
			t.Fatalf("%s: retryable = %v", test.name, !test.retry)
		}
	}
}

func TestChatSendsTheKeyOnlyWhenOneIsSet(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]string{"": "", "example-key": "Bearer example-key"} {
		var got string
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			got = request.Header.Get("Authorization")
			writer.Header().Set("Content-Type", "text/event-stream")
			_, _ = writer.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
		}))
		client := ProxyClient{BaseURL: server.URL, APIKey: key, HTTPClient: server.Client()}
		if _, err := client.completeOnce(context.Background(), chatRequest{}, "request", 1); err != nil {
			t.Fatalf("key %q: %v", key, err)
		}
		server.Close()
		if got != want {
			t.Fatalf("key %q: Authorization = %q", key, got)
		}
	}
}

func TestReadyzWithAKeyLooksForTheRouteInTheModelList(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		status int
		body   string
		want   readinessOutcome
	}{
		{"listed", 200, `{"data":[{"id":"sirens-echo/default"}]}`, readinessReady},
		{"not listed", 200, `{"data":[{"id":"other/route"}]}`, readinessUnknownRoute},
		{"refused key", 401, `{"error":{}}`, readinessDependencyError},
		{"not a list", 200, `<html>`, readinessInvalidResponse},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.URL.Path != "/v1/models" || request.Header.Get("Authorization") != "Bearer example-key" {
				t.Errorf("request = %s %q", request.URL.Path, request.Header.Get("Authorization"))
			}
			writer.WriteHeader(test.status)
			_, _ = writer.Write([]byte(test.body))
		}))
		endpoint, err := chatReadinessEndpoint(server.URL, "sirens-echo/default", "example-key")
		if err != nil {
			t.Fatal(err)
		}
		agent, _, _, _ := newHealthTestAgent(t, server.Client(), time.Second)
		agent.readinessEndpoint, agent.readinessKey = endpoint, "example-key"
		agent.readinessRoute = "sirens-echo/default"
		if got := agent.checkRouteReadiness(context.Background()); got != test.want {
			t.Fatalf("%s: outcome = %s", test.name, got)
		}
		server.Close()
	}
}
