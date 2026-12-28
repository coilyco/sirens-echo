package community

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
)

// The three 3ea73a28 summaries that copied the results block to a member, as
// logged in summary_head (23:08Z to 23:11Z).
var echoedDrafts = map[string]string{
	"e3e4e2c3": "eco-game.get_stores (ok) {\"limit\": 20}\n**Store & trader directory** — 20 stores, 29 traders from 8,050 trades\n\n**Top stores by value:**\n- yourock17's Store (39 trades)",
	"66483b89": "I've checked 4 of 20 stores so far.\n\n**Step 5: thejaxx's Store**\n\nI'll call find_trade for thejaxx's Store.\n\neco-game.find_trade (ok) {\"store\": \"thejaxx's Store\"}\n**Store shelf.** thejaxx's Store: 25 listings\n\n**In stock** (22 of 22, most quantity first):\n-",
	"fd14416a": "eco-game.find_trade (ok) {\"store\": \"Scuba Steve's Store\", \"limit\": 0}\n**Store shelf.** Scuba Steve's Store: 10 listings, 8 in stock\n\n- Crushed Mixed Rock: 1,000 at 0.08 Nettyrium",
}

func TestACopiedResultLineIsRefused(t *testing.T) {
	t.Parallel()
	for trace, draft := range echoedDrafts {
		if err := ValidateNoToolResultEcho(draft); err == nil {
			t.Errorf("%s: the copied draft was accepted", trace)
		}
	}
	for _, reply := range []string{
		"1. eco.get_stores (empty)\nnothing",
		"eco__find_trade (failed) {\"store\":\"x\"}",
	} {
		if err := ValidateNoToolResultEcho(reply); err == nil {
			t.Errorf("%q was accepted", reply)
		}
	}
	for _, reply := range []string{
		"The shelf looks fine (ok) to me.",
		"Done (ok), the store listed 22 items.",
		"Hewn Log at 0.36 reihtnog Credit (698 qty), and the check came back ok.",
		"I looked at eco.coilysiren.me and the page failed to load (failed twice).",
	} {
		if err := ValidateNoToolResultEcho(reply); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

func TestACopiedResultLineGatesAndFallsBackToTheReceipt(t *testing.T) {
	t.Parallel()
	_, check, err := checkingAgent().runReplyChecks(echoedDrafts["fd14416a"], TurnPrompt{}, CompletionResult{})
	if err == nil || check != replyCheckResultEcho || !checkGates(check) {
		t.Fatalf("check = %q, err = %v, want a gating %s refusal", check, err, replyCheckResultEcho)
	}
	for trace, draft := range echoedDrafts {
		encoded, _ := json.Marshal(draft)
		server := newSummaryServer(t, rawAnswer(`{"choices":[{"finish_reason":"stop","message":{"content":`+string(encoded)+`}}]}`))
		client := withdrawnClient(server.URL)
		client.ValidateReply = checkingAgent().repairableReplyChecks

		got, err := client.SummarizeLimit(t.Context(), &LimitState{Err: ErrBudgetExhausted}, "request")

		var refusal summaryRefusal
		if got != "" || !errors.As(err, &refusal) || refusal.check != replyCheckResultEcho {
			t.Errorf("%s: summary = %q, err = %v, want a refusal by %s", trace, got, err, replyCheckResultEcho)
		}
		server.Close()
	}
}

// The same results as the e3e4e2c3 and 66483b89 turns, said in prose.
func TestAProseSummaryOfTheSameResultsShips(t *testing.T) {
	t.Parallel()
	draft := "I've checked 4 of the 20 stores so far. The cheapest in-stock item in yourock17's Store is " +
		"Hewn Log at 0.36 reihtnog Credit, and in Shankar's Store it is Paper at 0.1. Asking again will pick up from here."
	encoded, _ := json.Marshal(draft)
	server := newSummaryServer(t, rawAnswer(`{"choices":[{"finish_reason":"stop","message":{"content":`+string(encoded)+`}}]}`))
	defer server.Close()
	client := withdrawnClient(server.URL)
	client.ValidateReply = checkingAgent().repairableReplyChecks
	executed := []ExecutedTool{
		{Name: "eco__get_stores", Server: "eco", Original: "get_stores", ReadOnly: true, Outcome: ToolOutcomeOK, Result: "20 stores"},
	}
	for _, store := range []string{"yourock17", "reihtnog", "Shankar", "DesStalker"} {
		executed = append(executed, ExecutedTool{
			Name: "eco__find_trade", Server: "eco", Original: "find_trade", ReadOnly: true,
			Outcome: ToolOutcomeOK, Arguments: `{"store":"` + store + `'s Store"}`, Result: "Hewn Log",
		})
	}

	got, err := client.SummarizeLimit(t.Context(), &LimitState{Err: ErrBudgetExhausted, Executed: executed}, "request")

	if err != nil || got != draft {
		t.Fatalf("summary = %q, err = %v, want the prose draft shipped", got, err)
	}
}

func TestNoLimitNoticeOrResultsBlockCarriesAResultLine(t *testing.T) {
	t.Parallel()
	state := longTurn(3, 500)
	for _, text := range []string{
		summaryResults(state.Executed), limitSummaryNotice(ErrBudgetExhausted),
	} {
		if err := ValidateNoToolResultEcho(text); err != nil {
			t.Errorf("text the model reads would be refused if it copied it: %v", err)
		}
	}
	if notice := limitSummaryNotice(ErrBudgetExhausted); !strings.Contains(notice, "never copy") {
		t.Error("the limit notice no longer tells the model not to copy the results")
	}
}

func TestTheMeasuredEventLogsTheSummaryInputSize(t *testing.T) {
	t.Parallel()
	telemetry, _, logs := jobTelemetry(t)
	server := newSummaryServer(t, rawAnswer(`{"choices":[{"finish_reason":"stop","message":{"content":"Two clues."}}]}`))
	defer server.Close()
	client := withdrawnClient(server.URL)
	client.Telemetry = telemetry
	state := longTurn(3, 9000)

	if _, err := client.SummarizeLimit(t.Context(), state, "request"); err != nil {
		t.Fatal(err)
	}

	sent := server.last()
	want := messagesBytes(sent.Messages)
	if want < 3*limitSummaryResultBytes || want > 3*limitSummaryResultBytes+2000 {
		t.Fatalf("input = %d bytes, want about 3 results cut at %d", want, limitSummaryResultBytes)
	}
	if !strings.Contains(logs.String(), `"input_bytes":`+strconv.Itoa(want)) {
		t.Errorf("no input_bytes=%d on the measured event:\n%s", want, logs.String())
	}
}
