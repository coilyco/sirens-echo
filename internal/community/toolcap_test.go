package community

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// COI-6095, 3d1ce2c5: 67 find_trade calls in one turn filled the context.
func TestACallPastThePerToolCapIsNotRunAndWithdrawsTools(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	var toolsAfter atomic.Int32
	var capText atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body chatRequest
		_ = json.NewDecoder(request.Body).Decode(&body)
		writer.Header().Set("Content-Type", "application/json")
		if requests.Add(1) == 1 {
			calls := make([]string, 0, maxCallsPerTool+1)
			for index := range maxCallsPerTool + 1 {
				calls = append(calls, fmt.Sprintf(`{"id":"c%d","type":"function","function":`+
					`{"name":"eco__find_trade","arguments":"{\"item\":\"item%d\"}"}}`, index, index))
			}
			_, _ = writer.Write([]byte(`{"choices":[{"message":{"tool_calls":[` + strings.Join(calls, ",") + `]}}]}`))
			return
		}
		toolsAfter.Store(int32(len(body.Tools)))
		for _, message := range body.Messages {
			if text, _ := message.Content.(string); strings.Contains(text, "as often as it may") {
				capText.Store(true)
			}
		}
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"Item 0 sells at the mill."}}]}`))
	}))
	defer server.Close()
	calls := &atomic.Int32{}
	client := ProxyClient{
		BaseURL: server.URL, Model: "selected-model", AuditRole: "community",
		Tools:      findTradeSession{calls: calls},
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
	}
	if _, err := client.Complete(t.Context(), TurnPrompt{System: "s", Message: "u"}, "request"); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if int(calls.Load()) != maxCallsPerTool {
		t.Errorf("tool ran %d times, want the cap %d", calls.Load(), maxCallsPerTool)
	}
	if !capText.Load() {
		t.Error("the call past the cap was not answered with the cap text")
	}
	if toolsAfter.Load() != 0 {
		t.Errorf("%d tools offered after the cap, want none", toolsAfter.Load())
	}
}
