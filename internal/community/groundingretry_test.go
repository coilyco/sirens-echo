package community

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// COI-2064: a mechanic claim made before any tool ran is sent back with tools
// still offered, because a repair round carries none.
func TestAnUngroundedMechanicClaimBeforeAnyToolRetriesWithToolsOffered(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	var offered atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		round := calls.Add(1)
		writer.Header().Set("Content-Type", "application/json")
		if round == 1 {
			_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"Eco has a wage system."}}]}`))
			return
		}
		if round == 2 {
			offered.Store(int32(len(body.Tools)))
			_, _ = writer.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"id":"c1","type":"function",` +
				`"function":{"name":"fetch_url","arguments":"{\"url\":\"https://wiki.play.eco/x\"}"}}]}}]}`))
			return
		}
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"The wiki could not be checked."}}]}`))
	}))
	defer server.Close()

	client := ProxyClient{
		BaseURL: server.URL, Model: "selected-model", AuditRole: "community",
		Attribution: "Sirens Echo", HTTPClient: &http.Client{Timeout: 5 * time.Second},
		Tools: &FetchProvider{Hosts: []string{"eco.coilyco.ai"}},
		ValidateReply: func(reply string, _ TurnPrompt, executed []ExecutedTool) error {
			return ValidateGrounding(reply, "", executed...)
		},
	}
	result, err := client.Complete(context.Background(), TurnPrompt{System: "s", Message: "u"}, "request")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if offered.Load() == 0 {
		t.Error("the retry offered no tools, so the model could not ground the claim")
	}
	if !strings.Contains(result.Content, "could not be checked") {
		t.Errorf("reply = %q, want the answer given after the tool round", result.Content)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("model calls = %d, want 3: the claim, the tool call, the answer", got)
	}
}
