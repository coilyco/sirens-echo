package community

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

const (
	replyNeedsRepair = `{"choices":[{"message":{"content":"Hey there! Happy to help."}}]}`
	replyGood        = `{"choices":[{"message":{"content":"Iron trades at 3."}}]}`
	replyCallOnly    = `{"choices":[{"message":{"content":null,"tool_calls":[{"id":"c9","type":"function",` +
		`"function":{"name":"eco__market","arguments":"{}"}}]}}]}`
	replyCallAndText = `{"choices":[{"message":{"content":"Iron trades at 3.","tool_calls":[{"id":"c9",` +
		`"type":"function","function":{"name":"eco__market","arguments":"{}"}}]}}]}`
)

// scripted answers each round in order and keeps what every request carried.
func scripted(t *testing.T, replies ...string) (*httptest.Server, func() []chatRequest) {
	t.Helper()
	var mu sync.Mutex
	var bodies []chatRequest
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		mu.Lock()
		bodies = append(bodies, body)
		round := len(bodies) - 1
		mu.Unlock()
		writer.Header().Set("Content-Type", "application/json")
		if round >= len(replies) {
			http.Error(writer, "unexpected model round", http.StatusInternalServerError)
			return
		}
		_, _ = writer.Write([]byte(replies[round]))
	}))
	t.Cleanup(server.Close)
	return server, func() []chatRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]chatRequest(nil), bodies...)
	}
}

func toolChoiceClient(url string) ProxyClient {
	return ProxyClient{
		BaseURL:    url,
		Model:      "selected-model",
		AuditRole:  "community",
		Tools:      twoServerSession{calls: &atomic.Int32{}},
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
	}
}

// wantSameToolsWithChoiceNone checks one round kept round 0's tools and forbade a call.
func wantSameToolsWithChoiceNone(t *testing.T, label string, first, round chatRequest) {
	t.Helper()
	if len(first.Tools) == 0 || first.ToolChoice != nil {
		t.Fatalf("round 0 tools = %d, tool_choice = %v", len(first.Tools), first.ToolChoice)
	}
	want, _ := json.Marshal(first.Tools)
	got, _ := json.Marshal(round.Tools)
	if string(want) != string(got) {
		t.Errorf("%s sent a different tools block:\n%s\nwant\n%s", label, got, want)
	}
	if round.ToolChoice != "none" {
		t.Errorf("%s tool_choice = %v, want none", label, round.ToolChoice)
	}
}

func TestARepairRoundKeepsTheToolsAndDiscardsACallForTheTextItReturned(t *testing.T) {
	t.Parallel()
	server, bodies := scripted(t, replyNeedsRepair, replyCallAndText)
	result, err := toolChoiceClient(server.URL).Complete(context.Background(), TurnPrompt{System: "s", Message: "u"}, "request")
	if err != nil {
		t.Fatalf("a call on a repair round failed the turn: %v", err)
	}
	if result.Content != "Iron trades at 3." {
		t.Fatalf("content = %q, want the repair round's text", result.Content)
	}
	sent := bodies()
	if len(sent) != 2 {
		t.Fatalf("model rounds = %d, want 2", len(sent))
	}
	wantSameToolsWithChoiceNone(t, "the repair round", sent[0], sent[1])
}

func TestARepairRoundThatReturnsOnlyACallCountsAsAnEmptyReply(t *testing.T) {
	t.Parallel()
	server, bodies := scripted(t, replyNeedsRepair, replyCallOnly)
	_, err := toolChoiceClient(server.URL).Complete(context.Background(), TurnPrompt{System: "s", Message: "u"}, "request")
	if err == nil || errors.Is(err, ErrRepairToolCall) || !errors.Is(err, ErrReplySilent) {
		t.Fatalf("error = %v, want the repair budget spent on an empty reply", err)
	}
	sent := bodies()
	if len(sent) != 2 {
		t.Fatalf("model rounds = %d, want 2", len(sent))
	}
	wantSameToolsWithChoiceNone(t, "the discarded round", sent[0], sent[1])
}

func TestASpentRoundKeepsTheToolsAndAsksAgainWhenTheRouteReturnsACall(t *testing.T) {
	t.Parallel()
	server, bodies := scripted(t, replyCallOnly, replyCallOnly, replyGood)
	ctx := withTurnBudget(context.Background(), 2)
	result, err := toolChoiceClient(server.URL).Complete(ctx, TurnPrompt{System: "s", Message: "u"}, "request")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if result.Content != "Iron trades at 3." {
		t.Fatalf("content = %q", result.Content)
	}
	sent := bodies()
	if len(sent) != 3 {
		t.Fatalf("model rounds = %d, want 3", len(sent))
	}
	wantSameToolsWithChoiceNone(t, "the spent round", sent[0], sent[1])
	wantSameToolsWithChoiceNone(t, "the round after a discarded call", sent[0], sent[2])
}

func TestADiscardedCallIsCountedOnTheTurnSpan(t *testing.T) {
	t.Parallel()
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	ctx, span := provider.Tracer("test").Start(context.Background(), "turn")
	server, _ := scripted(t, replyNeedsRepair, replyCallAndText)
	if _, err := toolChoiceClient(server.URL).Complete(ctx, TurnPrompt{System: "s", Message: "u"}, "request"); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	span.End()
	found := map[string]string{}
	for _, ended := range recorder.Ended() {
		for _, attr := range ended.Attributes() {
			found[string(attr.Key)] = attr.Value.Emit()
		}
	}
	if found["model.tool_calls.discarded"] != "1" || found["model.tool_calls.discarded_round"] != roundKindRepair {
		t.Errorf("span attributes = %v", found)
	}
}
