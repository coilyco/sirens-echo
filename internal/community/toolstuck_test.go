package community

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// stuckServer repeats one identical call until told the tools are withdrawn,
// then answers. COI-5347 had a model do this for eight rounds.
func stuckServer(t *testing.T, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		calls.Add(1)
		withdrawn := false
		for _, message := range body.Messages {
			if text, ok := message.Content.(string); ok && strings.Contains(text, "keeps being repeated") {
				withdrawn = true
			}
		}
		if withdrawn && body.ToolChoice != toolChoiceNone {
			t.Errorf("tool_choice after the withdrawal = %v, want none", body.ToolChoice)
		}
		writer.Header().Set("Content-Type", "application/json")
		if withdrawn {
			_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"Answered from what was gathered."}}]}`))
			return
		}
		_, _ = writer.Write([]byte(
			`{"choices":[{"message":{"tool_calls":[{"id":"c1","type":"function",` +
				`"function":{"name":"probe__look","arguments":"{\"item\":\"x\"}"}}]}}]}`,
		))
	}))
}

func TestARepeatedCallWithdrawsToolsInsteadOfSpendingTheBudget(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	server := stuckServer(t, &calls)
	defer server.Close()

	result, err := withdrawnClient(server.URL).Complete(
		context.Background(), TurnPrompt{System: "s", Message: "u"}, "request")
	if err != nil {
		t.Fatalf("a model repeating one call failed the turn: %v", err)
	}
	if !strings.Contains(result.Content, "Answered from what was gathered") {
		t.Errorf("reply = %q, want the answer given after the withdrawal", result.Content)
	}
	// One call that ran, maxStuckRounds repeats, then the answer.
	if got, want := int(calls.Load()), maxStuckRounds+2; got != want {
		t.Errorf("model calls = %d, want %d", got, want)
	}
	if len(result.ToolCalls) != 1 {
		t.Errorf("tool calls run = %d, want 1: the repeats never run", len(result.ToolCalls))
	}
}
