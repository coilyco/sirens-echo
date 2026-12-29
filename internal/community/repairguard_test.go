package community

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// edf36519 (COI-6329): the draft asked the member a question, the voice check
// refused it, and the repair left an instruction in its place.
const (
	repairDraft    = "I'd be happy to respond to a message in #eco-chat for you. Could you clarify which message you'd like me to respond to, and what you'd like me to say?"
	repairInstruct = "Respond to a message in #eco-chat. Specify which message and what to say."
)

var repairLookups = []ExecutedTool{{
	Name:   "find_trade",
	Result: `{"byStore":[{"store":"yourock17's Rock and Saw Co.","listings":279}],"forSale":[{"item":"Dowel","price":0.02}]}`,
}}

func TestARepairThatTurnedAQuestionIntoAnInstructionIsGuarded(t *testing.T) {
	t.Parallel()
	if !repairLostQuestion(repairDraft, repairInstruct, repairLookups) {
		t.Fatal("the edf36519 pair was kept")
	}
	if !repairLostQuestion(repairDraft, repairInstruct, nil) {
		t.Fatal("the pair was kept when no lookup ran")
	}
}

func TestARepairThatStillAnswersOrAsksIsKept(t *testing.T) {
	t.Parallel()
	const ask = "I'd check Shankar's Store for you. Want the cheapest item there?"
	for name, repaired := range map[string]string{
		"a number":          "Cheapest at Shankar's Store: Paper at 0.1 reihtnog Credit.",
		"a looked-up name":  "Dowel is the cheapest item.",
		"still a question":  "Which message should be answered?",
		"asks with answers": "Paper is 0.1. Which store next?",
	} {
		if repairLostQuestion(ask, repaired, repairLookups) {
			t.Errorf("%s: %q was guarded", name, repaired)
		}
	}
	if repairLostQuestion("I cannot help with that.", "Cannot help with that.", repairLookups) {
		t.Error("a repaired statement was guarded")
	}
}

// The repair pass runs on the neutral profile, so a first-person draft is refused once.
func completeWithReplies(t *testing.T, replies ...string) (CompletionResult, error) {
	t.Helper()
	var served atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		reply := replies[min(int(served.Add(1))-1, len(replies)-1)]
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":` + strconv.Quote(reply) + `}}]}`))
	}))
	t.Cleanup(server.Close)
	telemetry, err := newTelemetry(
		slog.New(slog.NewJSONHandler(&strings.Builder{}, nil)),
		sdktrace.NewTracerProvider(),
		metricnoop.NewMeterProvider(),
	)
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}
	return ProxyClient{
		BaseURL:       server.URL,
		Model:         "selected-model",
		ResponseStyle: ResponseStyleNeutral,
		HTTPClient:    &http.Client{Timeout: 2 * time.Second},
		Telemetry:     telemetry,
	}.Complete(context.Background(), TurnPrompt{System: "system", Message: "walk the stores"}, "request")
}

func TestARepairedInstructionFailsTheTurnInsteadOfShipping(t *testing.T) {
	t.Parallel()
	_, err := completeWithReplies(t, repairDraft, repairInstruct)
	if !errors.Is(err, ErrRepairLostQuestion) || !errors.Is(err, ErrResponseRepairExhausted) {
		t.Fatalf("err = %v, want the repair guard", err)
	}
}

func TestARepairedAnswerShipsAsBefore(t *testing.T) {
	t.Parallel()
	result, err := completeWithReplies(t,
		"I checked Shankar's Store for you. Want the cheapest item there?",
		"Cheapest at Shankar's Store: Paper at 0.1 reihtnog Credit.")
	if err != nil || !strings.Contains(result.Content, "Paper at 0.1") {
		t.Fatalf("content = %q, err = %v, want the repaired answer", result.Content, err)
	}
}

func TestAGuardedRepairFallsBackToTheReceipt(t *testing.T) {
	t.Parallel()
	cause := fmt.Errorf("%w: %w", ErrResponseRepairExhausted, ErrRepairLostQuestion)
	got := limitFallback(cause, repairLookups)
	if !strings.Contains(got, "could not write up a usable answer") || !strings.Contains(got, "find_trade") {
		t.Fatalf("fallback = %q, want the notice and the receipt", got)
	}
	if !isLimitCause(cause) {
		t.Fatal("the guard cause earns no limit state")
	}
}
