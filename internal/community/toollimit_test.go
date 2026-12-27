package community

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// argRecorder keeps the arguments a tool call actually arrived with.
type argRecorder struct {
	twoServerSession
	mu   sync.Mutex
	seen map[string]any
}

func (r *argRecorder) Open(context.Context) (ToolSession, error) { return r, nil }

func (r *argRecorder) Call(_ context.Context, _ string, arguments map[string]any) (ToolResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = arguments
	return ToolResult{Text: "{}"}, nil
}

func callWithArguments(t *testing.T, arguments string) map[string]any {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if requests.Add(1) == 1 {
			encoded, _ := json.Marshal(arguments)
			_, _ = writer.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"id":"c1","type":"function",` +
				`"function":{"name":"eco__market","arguments":` + string(encoded) + `}}]}}]}`))
			return
		}
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"Done."}}]}`))
	}))
	defer server.Close()
	recorder := &argRecorder{twoServerSession: twoServerSession{calls: &atomic.Int32{}}}
	client := ProxyClient{
		BaseURL: server.URL, Model: "selected-model", AuditRole: "community",
		Tools: recorder, HTTPClient: &http.Client{Timeout: 5 * time.Second},
	}
	if _, err := client.Complete(context.Background(), TurnPrompt{System: "s", Message: "u"}, "request"); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	return recorder.seen
}

// COI-3373: limit 0 means every row to an eco tool, and one turn read 124054 bytes of it.
func TestAModelSentLimitOfZeroIsDroppedBeforeTheToolRuns(t *testing.T) {
	t.Parallel()
	got := callWithArguments(t, `{"item":"food","limit":0}`)
	if _, present := got["limit"]; present {
		t.Errorf("limit reached the tool: %v", got)
	}
	if got["item"] != "food" {
		t.Errorf("another argument was lost: %v", got)
	}
}

func TestAnExplicitSmallLimitPassesThroughUntouched(t *testing.T) {
	t.Parallel()
	got := callWithArguments(t, `{"item":"food","limit":3}`)
	if got["limit"] != float64(3) {
		t.Errorf("limit = %v, want 3", got["limit"])
	}
}
