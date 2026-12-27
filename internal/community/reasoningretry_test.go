package community

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// COI-5359: traces 4b80fe30, 4ca0d069 and 9c956876 doubled the budget and
// each rung ended length, empty. See docs/sirens-echo-model-call.md.

// lengthFinish is that shape: finish_reason length, empty content, reasoning.
func lengthFinish(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/length-finish.response.json")
	if err != nil {
		t.Fatalf("read the length-finish fixture: %v", err)
	}
	return raw
}

func TestTheRecordedLengthFinishReadsAsTruncated(t *testing.T) {
	t.Parallel()
	var response chatResponse
	if err := json.Unmarshal(lengthFinish(t), &response); err != nil {
		t.Fatalf("decode the fixture: %v", err)
	}
	choice := chatChoice{
		Message:      response.Choices[0].Message,
		FinishReason: response.Choices[0].FinishReason,
	}
	if !choice.truncated() {
		t.Fatal("the recorded length finish is not read as truncated")
	}
}

// requestsSeen serves each scripted body in turn and keeps what was asked.
func requestsSeen(t *testing.T, bodies ...[]byte) (*httptest.Server, func() []map[string]any) {
	t.Helper()
	var (
		mutex sync.Mutex
		seen  []map[string]any
	)
	server := httptest.NewServer(http.HandlerFunc(
		func(writer http.ResponseWriter, request *http.Request) {
			raw, _ := io.ReadAll(request.Body)
			var fields map[string]any
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Errorf("decode request: %v", err)
			}
			mutex.Lock()
			index := len(seen)
			seen = append(seen, fields)
			mutex.Unlock()
			if index >= len(bodies) {
				index = len(bodies) - 1
			}
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write(bodies[index])
		}))
	t.Cleanup(server.Close)
	return server, func() []map[string]any {
		mutex.Lock()
		defer mutex.Unlock()
		return append([]map[string]any(nil), seen...)
	}
}

func completeOnce(server *httptest.Server) (CompletionResult, error) {
	client := ProxyClient{
		BaseURL:     server.URL,
		Model:       "reasoning-model",
		AuditRole:   "community",
		Attribution: "Sirens Echo",
		HTTPClient:  &http.Client{Timeout: time.Second},
	}
	return client.Complete(
		context.Background(), TurnPrompt{System: "system", Message: "user"}, "request",
	)
}

func TestATruncatedCompletionRetriesOnceAtTheSameBudgetWithLowReasoning(t *testing.T) {
	t.Parallel()
	answer := []byte(`{"choices":[{"finish_reason":"stop","message":{"content":"The Eco server is online."}}]}`)
	server, seen := requestsSeen(t, lengthFinish(t), answer)

	got, err := completeOnce(server)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got.Content != "The Eco server is online." {
		t.Fatalf("content = %q", got.Content)
	}
	requests := seen()
	if len(requests) != 2 {
		t.Fatalf("made %d model calls, want the first and one retry", len(requests))
	}
	if effort, present := requests[0]["reasoning_effort"]; present {
		t.Errorf("the first call carries reasoning_effort = %v", effort)
	}
	if requests[1]["reasoning_effort"] != reasoningEffortLow {
		t.Errorf("the retry carries reasoning_effort = %v, want %q",
			requests[1]["reasoning_effort"], reasoningEffortLow)
	}
	// COI-5973: the effort setting did not shorten a 10 KB deliberation twice.
	if raw, _ := json.Marshal(requests[1]["messages"]); !strings.Contains(string(raw), reasoningLoweredNotice) {
		t.Error("the retry carries no brevity notice")
	}
	// Same budget is the point: doubling it is what fed the reasoning.
	if requests[0]["max_tokens"] != requests[1]["max_tokens"] {
		t.Errorf("max_tokens moved from %v to %v across the retry",
			requests[0]["max_tokens"], requests[1]["max_tokens"])
	}
}

func TestARetryThatTruncatesAgainEndsTheTurnAsBudgetSpent(t *testing.T) {
	t.Parallel()
	server, seen := requestsSeen(t, lengthFinish(t))

	_, err := completeOnce(server)
	if !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("the turn failed as %v, want ErrBudgetExhausted", err)
	}
	if requests := seen(); len(requests) != 2 {
		t.Errorf("made %d model calls, want the first and one retry", len(requests))
	}
	if got := failureCause(err); got != causeBudgetSpent {
		t.Errorf("cause = %q, want %q", got, causeBudgetSpent)
	}
}
