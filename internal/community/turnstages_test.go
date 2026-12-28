package community

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// A rejection was attributable to the model and not to the check that made it,
// and seconds of every turn had no span at all.

// answeringClient returns one fixed reply, so a test picks which check refuses.
type answeringClient struct{ reply string }

func (c answeringClient) Complete(
	context.Context, TurnPrompt, string,
) (CompletionResult, error) {
	return CompletionResult{Content: c.reply}, nil
}

// recordedTurn runs one whole turn against a recording tracer and returns every
// span it ended, so an assertion is on what a reader would see.
func recordedTurn(t *testing.T, reply string) ([]sdktrace.ReadOnlySpan, *httpTurn) {
	t.Helper()
	spans, turn, _ := recordedTurnLogs(t, reply)
	return spans, turn
}

// recordedTurnLogs is recordedTurn plus the log lines the turn wrote.
func recordedTurnLogs(t *testing.T, reply string) ([]sdktrace.ReadOnlySpan, *httpTurn, string) {
	t.Helper()
	var logs bytes.Buffer
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	telemetry, err := newTelemetry(
		slog.New(slog.NewJSONHandler(&logs, nil)),
		provider,
		metricnoop.NewMeterProvider(),
	)
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}

	agent := &Agent{
		cfg:          Config{Definition: Definition{MaxContextMessages: 12}},
		completions:  answeringClient{reply: reply},
		systemPrompt: "neutral model policy and local knowledge",
		telemetry:    telemetry,
		slots:        make(chan struct{}, 1),
	}
	agent.ensureRuntimeDefaults()
	turn := &httpTurn{requestID: "staged-turn", current: TranscriptEntry{
		Author: "member", Content: "what is happening?",
	}}
	_ = agent.runTurn(context.Background(), turn, nil)
	return recorder.Ended(), turn, logs.String()
}

func endedSpan(spans []sdktrace.ReadOnlySpan, name string) sdktrace.ReadOnlySpan {
	for _, span := range spans {
		if span.Name() == name {
			return span
		}
	}
	return nil
}

// The headline for sirens-echo#651. A refused reply names the check that
// refused, so the rejection stops being attributable to the model.
func TestARefusedReplyNamesTheCheckThatRefusedIt(t *testing.T) {
	t.Parallel()
	spans, _ := recordedTurn(t, observedMarkupReply)

	validate := endedSpan(spans, "response.validate")
	if validate == nil {
		t.Fatal("no response.validate span, so this test asserts nothing")
	}
	if got := recordedAttribute(validate, "response.check"); got != replyCheckToolCallMarkup {
		t.Errorf("response.check = %q, want %q", got, replyCheckToolCallMarkup)
	}
}

// The headline for sirens-echo#795. The sentence the validator wrote was
// generated and then discarded, so a diagnosis had to re-run the rules by hand.
func TestARefusedReplyCarriesTheReasonItWasRefused(t *testing.T) {
	t.Parallel()
	spans, _ := recordedTurn(t, "The roster is posted in #invented-room each cycle.")

	validate := endedSpan(spans, "response.validate")
	if validate == nil {
		t.Fatal("no response.validate span, so this test asserts nothing")
	}
	if got := recordedAttribute(validate, "response.check"); got != replyCheckInventedChannel {
		t.Errorf("response.check = %q, want the rule %q", got, replyCheckInventedChannel)
	}
	// The channel name was the whole answer on sirens-echo#794, and reading it
	// off the span is the step that replaces opening the source.
	reason := recordedAttribute(validate, "response.check.reason")
	if !strings.Contains(reason, "#invented-room") {
		t.Errorf("response.check.reason = %q, which does not name the invented channel", reason)
	}
}

// The exception fields are the catalog's, and a refusal reason is runtime data.
// Recording the reason must not have routed it through them.
func TestARefusalReasonStaysOutOfTheExceptionFields(t *testing.T) {
	t.Parallel()
	spans, _ := recordedTurn(t, "The roster is posted in #invented-room each cycle.")

	validate := endedSpan(spans, "response.validate")
	if validate == nil {
		t.Fatal("no response.validate span, so this test asserts nothing")
	}
	for _, key := range []string{"error.type", "error.stage", "error.outcome"} {
		if got := recordedAttribute(validate, key); strings.Contains(got, "invented-room") {
			t.Errorf("%s = %q, so runtime data reached a cataloged field", key, got)
		}
	}
	marked := false
	for _, event := range validate.Events() {
		marked = marked || event.Name == "exception"
		for _, attr := range event.Attributes {
			if strings.Contains(attr.Value.Emit(), "invented-room") {
				t.Errorf("the %s event carries %s = %q, so runtime data reached the "+
					"exception event", event.Name, attr.Key, attr.Value.Emit())
			}
		}
	}
	// Without the event there is nothing above for runtime data to reach, and
	// the scan would pass on a span that recorded no exception at all.
	if !marked {
		t.Error("the refusal recorded no exception event, so this test asserts nothing")
	}
}

// Each grounding rule is its own attribute value. The family covered four
// independent rules, so a refusal rate over it could not say which fired.
func TestEachGroundingRuleNamesItself(t *testing.T) {
	t.Parallel()
	agent := &Agent{
		cfg:         Config{Definition: Definition{Identity: "Sirens Echo of coilyco"}},
		telemetry:   telemetryOrNoop(nil),
		identifiers: NewIdentifierGuard(Config{}, nil),
	}
	for _, probe := range []struct {
		reply string
		want  string
	}{
		{"The roster is posted in #invented-room each cycle.", replyCheckInventedChannel},
		{"I filed a correction for review.", replyCheckClaimedAction},
		{"A correction has been filed for review.", replyCheckTrackerAction},
		{"The service is now monitoring the queue.", replyCheckContinuingWork},
		{"Eco has no built-in wage mechanic.", replyCheckAbsentMechanic},
	} {
		t.Run(probe.want, func(t *testing.T) {
			t.Parallel()
			_, refused, err := agent.runReplyChecks(probe.reply, TurnPrompt{}, CompletionResult{})
			if err == nil {
				t.Fatalf("%q was accepted, so this row proves nothing", probe.reply)
			}
			if refused != probe.want {
				t.Errorf("refused = %q, want %q", refused, probe.want)
			}
		})
	}
}

// The invented channel is the model's own text. A hallucinated token has no
// length a configured channel would, and every refusal record pays for it.
func TestAnInventedChannelIsBoundedBeforeItIsRecorded(t *testing.T) {
	t.Parallel()
	invented := "#" + strings.Repeat("a", 4000)

	err := ValidateGrounding("Ask in "+invented+" for the next step.", "")

	if err == nil {
		t.Fatal("an invented channel was accepted, so this test asserts nothing")
	}
	if len([]rune(err.Error())) > inventedChannelRunes+64 {
		t.Errorf("the refusal is %d runes, so the token reached telemetry unbounded",
			len([]rune(err.Error())))
	}
}

// A reply that passes says so, so a reader never has to read absence as
// success. Every turn carries the attribute.
func TestAnAcceptedReplyNamesNoCheck(t *testing.T) {
	t.Parallel()
	spans, _ := recordedTurn(t, "Twelve rows are listed.")

	validate := endedSpan(spans, "response.validate")
	if validate == nil {
		t.Fatal("no response.validate span, so this test asserts nothing")
	}
	if got := recordedAttribute(validate, "response.check"); got != replyCheckNone {
		t.Errorf("response.check = %q, want %q", got, replyCheckNone)
	}
}

// The order of the checks is the contract. Restructuring them into a slice must
// not have reordered the one that runs first.
func TestTheChecksKeepTheirOrder(t *testing.T) {
	t.Parallel()
	agent := &Agent{
		cfg:         Config{Definition: Definition{Identity: "Sirens Echo of coilyco"}},
		telemetry:   telemetryOrNoop(nil),
		identifiers: NewIdentifierGuard(Config{}, nil),
	}
	// Carries tool-call markup and an ungrounded claim. Markup is checked
	// first, so that is the name a reader must get.
	_, refused, err := agent.runReplyChecks(
		observedMarkupReply, TurnPrompt{}, CompletionResult{},
	)
	if err == nil {
		t.Fatal("a reply carrying tool-call markup was accepted")
	}
	if refused != replyCheckToolCallMarkup {
		t.Errorf("refused = %q, want the first check %q", refused, replyCheckToolCallMarkup)
	}
}

// Delivery is recorded rather than inferred from the absence of an error, which
// is what made an undelivered reply impossible to count.
func TestADeliveredReplyIsRecordedAsDelivered(t *testing.T) {
	t.Parallel()
	var recorded strings.Builder
	telemetry, err := newTelemetry(
		slog.New(slog.NewJSONHandler(&recorded, nil)),
		sdktrace.NewTracerProvider(),
		metricnoop.NewMeterProvider(),
	)
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}
	agent := &Agent{telemetry: telemetry}
	agent.ensureRuntimeDefaults()
	turn := &httpTurn{requestID: "delivered-turn"}

	if err := agent.sendReply(context.Background(), turn, "Twelve rows.", nothingWithheld); err != nil {
		t.Fatalf("sendReply: %v", err)
	}

	if !strings.Contains(recorded.String(), "turn.reply.delivered") {
		t.Errorf("no delivery was recorded:\n%s", recorded.String())
	}
}

// A send that failed records no delivery, or the count means nothing.
func TestAnUndeliveredReplyIsNotRecordedAsDelivered(t *testing.T) {
	t.Parallel()
	var recorded strings.Builder
	telemetry, err := newTelemetry(
		slog.New(slog.NewJSONHandler(&recorded, nil)),
		sdktrace.NewTracerProvider(),
		metricnoop.NewMeterProvider(),
	)
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}
	agent := &Agent{telemetry: telemetry}
	agent.ensureRuntimeDefaults()

	err = agent.sendReply(context.Background(), &undeliverableTurn{}, "Twelve rows.", nothingWithheld)

	if err == nil {
		t.Fatal("a refusing transport reported success")
	}
	if strings.Contains(recorded.String(), "turn.reply.delivered") {
		t.Errorf("a failed send was recorded as delivered:\n%s", recorded.String())
	}
}

// The rejection that ends a turn as model_failed is the completion layer's own
// contract check, and it used to record only an attempt count.
func TestARepairRecordsWhatItRefused(t *testing.T) {
	t.Parallel()
	// The exact answer sirens-echo#651 reports, which is first person and so
	// refused under the neutral profile.
	const capabilityAnswer = "No, I do not have access to an AOS general " +
		"knowledge base. My available tools are limited to Eco server data."
	var recorded strings.Builder
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter, _ *http.Request,
	) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":` +
			strconv.Quote(capabilityAnswer) + `}}]}`))
	}))
	t.Cleanup(server.Close)
	telemetry, err := newTelemetry(
		slog.New(slog.NewJSONHandler(&recorded, nil)),
		sdktrace.NewTracerProvider(),
		metricnoop.NewMeterProvider(),
	)
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}

	_, err = ProxyClient{
		BaseURL:       server.URL,
		Model:         "selected-model",
		ResponseStyle: ResponseStyleNeutral,
		HTTPClient:    &http.Client{Timeout: 2 * time.Second},
		Telemetry:     telemetry,
	}.Complete(context.Background(), TurnPrompt{System: "system", Message: "can you read the kb"}, "request")

	// The reply ships now, and the repair still ran and still said why.
	if err != nil {
		t.Fatalf("a first-person reply was discarded under the neutral profile: %v", err)
	}
	logged := recorded.String()
	repair := loggedLine(logged, "model.response.repair")
	if repair == "" {
		t.Fatalf("no repair was recorded:\n%s", logged)
	}
	// The whole point: the reason, on the repair line itself rather than only
	// on the line recording that the turn gave up.
	if !strings.Contains(repair, "first-person or collective voice") {
		t.Errorf("the repair does not say what it refused:\n%s", repair)
	}
	// And on the line recording what happened to the reply, which is now that
	// it shipped rather than that the turn gave up.
	shipped := loggedLine(logged, "model.response.shipped")
	if !strings.Contains(shipped, "first-person or collective voice") {
		t.Errorf("shipping recorded no reason:\n%s", logged)
	}
	if !strings.Contains(shipped, `"check":"response_style"`) {
		t.Errorf("shipping did not name the rule:\n%s", shipped)
	}
	// The draft itself, so the refusal can be reproduced from the trace (COI-6185).
	for name, line := range map[string]string{"repair": repair, "shipped": shipped} {
		if !strings.Contains(line, `"draft":`) || !strings.Contains(line, capabilityAnswer[:20]) {
			t.Errorf("the %s event carries no draft snippet:\n%s", name, line)
		}
	}
}

// loggedLine is the one JSON record carrying a message, so an assertion names
// the record it is about rather than the whole stream.
func loggedLine(logged, message string) string {
	for _, line := range strings.Split(logged, "\n") {
		if strings.Contains(line, `"`+message+`"`) {
			return line
		}
	}
	return ""
}

// COI-6208: a reply the post-Complete run withholds carries its scrubbed draft.
func TestARefusedOrRedactedReplyLogsItsScrubbedDraft(t *testing.T) {
	t.Parallel()
	const claim = "Eco has a wage system, per <@12345> who said \"I only trade scrap meat\"."
	for name, reply := range map[string]string{
		"response.check.refused":  claim,
		"response.check.redacted": "Twelve rows are listed.\n\n" + claim,
	} {
		_, _, logs := recordedTurnLogs(t, reply)
		line := loggedLine(logs, name)
		if line == "" {
			t.Fatalf("%s was not logged:\n%s", name, logs)
		}
		for _, want := range []string{`"draft":`, "<@user>", "[quoted]", "wage system"} {
			if !strings.Contains(line, want) {
				t.Errorf("%s lacks %q:\n%s", name, want, line)
			}
		}
		if strings.Contains(line, "12345") || strings.Contains(line, "scrap meat") {
			t.Errorf("%s kept member text:\n%s", name, line)
		}
	}
}

// COI-6215, trace 398a4a06: "state no mechanic" came back as the claim "No mechanic."
func TestTheMechanicRetryPromptNeverAsksToStateNoMechanic(t *testing.T) {
	t.Parallel()
	prompt := groundingRetryPrompt(checkRefusal{rule: replyCheckPresentMechanic, reason: "x"})
	if strings.Contains(prompt, "no mechanic") || !strings.Contains(prompt, "nothing about whether it exists") {
		t.Errorf("the prompt can be read as an instruction to claim absence:\n%s", prompt)
	}
}

// COI-6215: a call cap read as "the fetch tool is down", so the notice names a limit.
func TestTheWithdrawnNoticeNamesALimitNotAnOutage(t *testing.T) {
	t.Parallel()
	if strings.Contains(toolWithdrawnNotice, "No tools are available") ||
		!strings.Contains(toolWithdrawnNotice, "limit") || !strings.Contains(toolWithdrawnNotice, "not down") {
		t.Errorf("the notice reads as an outage:\n%s", toolWithdrawnNotice)
	}
}
