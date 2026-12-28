package community

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// COI-6263, wiki turn after a redaction: an absence said as "X, not Y" shipped unchecked.
const contrastSentence = "Eco's economy is entirely player-created through stores and contracts, not wages."

func wagePage() ExecutedTool {
	return fetchCall("200\n" + strings.Repeat("Wages are paid by a business to its employees in the currency. ", 3))
}

func TestAContrastAbsenceNeedsAResultNamingTheMechanic(t *testing.T) {
	t.Parallel()
	if err := ValidateGrounding(contrastSentence, ""); err == nil {
		t.Error("an absence said as 'X, not wages' was accepted with no tool result")
	}
	if err := ValidateGrounding(contrastSentence, "", fetchCall("200\n"+strings.Repeat("Stores and contracts. ", 6))); err == nil {
		t.Error("a page that never names wages backed 'not wages'")
	}
	if err := ValidateGrounding(contrastSentence, "", wagePage()); err != nil {
		t.Errorf("a page naming wages did not back the contrast: %v", err)
	}
}

func TestAnOrdinaryContrastIsLeftAlone(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"Prices in Eco are set by stores, not by the server.",
		"In Eco, the tax is charged hourly, not weekly.",
		"Eco's banner tax is set per account, not just per item.",
		"Rent is monthly, not weekly.",
		"Eco's banner tax is fixed, not something this server overrides.",
		"Eco is a survival game, not the base game of a series.",
	} {
		if err := ValidateGrounding(reply, ""); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

// toolAnsweringClient returns one reply with the tool results behind it.
type toolAnsweringClient struct {
	reply string
	tools []ExecutedTool
}

func (c toolAnsweringClient) Complete(context.Context, TurnPrompt, string) (CompletionResult, error) {
	return CompletionResult{Content: c.reply, ToolCalls: c.tools}, nil
}

func validateSpanFor(t *testing.T, reply string, tools ...ExecutedTool) (sdktrace.ReadOnlySpan, *httpTurn) {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	telemetry, err := newTelemetry(slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)), provider, metricnoop.NewMeterProvider())
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}
	agent := &Agent{
		cfg:          Config{Definition: Definition{MaxContextMessages: 12}},
		completions:  toolAnsweringClient{reply: reply, tools: tools},
		systemPrompt: "neutral model policy and local knowledge",
		telemetry:    telemetry,
		slots:        make(chan struct{}, 1),
	}
	agent.ensureRuntimeDefaults()
	turn := &httpTurn{requestID: "backing-turn", current: TranscriptEntry{Author: "member", Content: "wages?"}}
	_ = agent.runTurn(context.Background(), turn, nil)
	validate := endedSpan(recorder.Ended(), "response.validate")
	if validate == nil {
		t.Fatal("no response.validate span, so this test asserts nothing")
	}
	return validate, turn
}

// COI-6251: the turn, not only the function, sets the log of what backed an absence.
func TestAShippedAbsenceRecordsItsBackingOnTheValidateSpan(t *testing.T) {
	t.Parallel()
	validate, turn := validateSpanFor(t, "Eco does not have a built-in wage mechanic.", wagePage())
	if !strings.Contains(turn.reply, "wage mechanic") {
		t.Fatalf("the absence did not ship, so the span says nothing: %q", turn.reply)
	}
	if got := recordedAttribute(validate, "response.absence.backing"); !strings.Contains(got, "Wages are paid") {
		t.Errorf("response.absence.backing = %q, want the wage line", got)
	}
}

func TestARedactedReplyRecordsTheBackingOfWhatItKept(t *testing.T) {
	t.Parallel()
	reply := groundedBlocks + inventedBlock + "\n\nEco does not have a built-in wage mechanic."
	validate, turn := validateSpanFor(t, reply, wagePage())
	if !strings.Contains(turn.reply, noticeRedacted) || !strings.Contains(turn.reply, "wage mechanic") {
		t.Fatalf("the reply was not redacted with the absence kept: %q", turn.reply)
	}
	if got := recordedAttribute(validate, "response.absence.backing"); !strings.Contains(got, "Wages are paid") {
		t.Errorf("response.absence.backing = %q after a redaction, want the wage line", got)
	}
}

// Paycheck 8b050a85: the fetch notice's "may not exist at that URL" is about an address.
func TestAHedgedAbsenceAboutAPageOrURLIsNotAMechanicClaim(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"The fetch returned a 404, so the page could not be read. It may not exist at that URL.",
		"That address returned a 404. The page might not exist on the wiki.",
		"The link may not exist at that URL, so I could not check it.",
		"It returned a 404 — the page could not be read. It may not exist at that URL, " +
			"or the path may be different.",
	} {
		if err := ValidateGrounding(reply, ""); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
	for _, reply := range []string{
		"Wages may not exist in Eco.",
		"The wage system might not exist.",
	} {
		if err := ValidateGrounding(reply, ""); err == nil {
			t.Errorf("%q was accepted with no tool result", reply)
		}
	}
}

// COI-6285, wiki 0540e94e: the contrast sat in a sentence that never said Eco.
const contrastDeterminerSentence = "This is a player-created system, not a game-mandated wages feature."

func TestAContrastTailNamingAFeatureIsGatedOnTheReply(t *testing.T) {
	t.Parallel()
	reply := "Eco does not have a built-in wages system. " + contrastDeterminerSentence
	if err := ValidateGrounding(contrastDeterminerSentence+" In Eco, that is normal.", ""); err == nil {
		t.Error("'not a game-mandated wages feature' shipped in a reply naming Eco")
	}
	if err := ValidateGrounding(reply, "", wagePage()); err != nil {
		t.Errorf("a page naming wages did not back the whole reply: %v", err)
	}
	for _, honest := range []string{
		contrastDeterminerSentence,
		"They cover live state (prices, trades, progression, etc.), not rules. In Eco, that is live data.",
		"Eco's rent is monthly, not a weekly charge.",
		"Prices are set by stores, not by the server. In Eco, that is normal.",
	} {
		if err := ValidateGrounding(honest, "", fetchCall("200\n"+strings.Repeat("Stores. ", 8))); err != nil {
			t.Errorf("%q was refused: %v", honest, err)
		}
	}
}

// COI-6297, wiki e1a259fc and 5d4fed18 on 141829b8: honest sentences from 404 turns.
func TestAnHonestPageOrEvidenceHedgeShips(t *testing.T) {
	t.Parallel()
	faq := fetchCall("200\n" + strings.Repeat("Frequently asked questions about servers and system requirements. ", 4))
	missing := ExecutedTool{Name: "fetch__fetch_url", Original: fetchToolName, Server: fetchToolServer,
		Outcome: ToolOutcomeFailed, Result: "404\nThe server answered 404: there is no page at that address."}
	for _, reply := range []string{
		"The page at `https://wiki.play.eco/en/Wages` returned a 404 — it could not be read. " +
			"The URL may be wrong or the page may not exist. Want me to try a different path?",
		"The fetch returned a 404, so the page could not be read. It may not exist at that URL.",
		"The Eco wiki at wiki.play.eco has no page for wages or salary (both return 404). The FAQ does not " +
			"mention wages.\n\nBased on what was checked, there is no evidence that Eco has wages. The wiki has " +
			"no wages page, the FAQ does not mention it, and the eco toolset does not track it.",
	} {
		if err := ValidateGrounding(reply, "", faq, missing); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
	for _, reply := range []string{
		"Wages may not exist in Eco.",
		"Yes, Eco has wages.",
		"There is no sign that wages are rare. Eco has wages.",
	} {
		if err := ValidateGrounding(reply, "", faq, missing); err == nil {
			t.Errorf("%q was accepted with no result naming wages", reply)
		}
	}
}
