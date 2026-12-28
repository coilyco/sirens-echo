package community

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

// The 22:04Z reply to a limit-shaped question repeated the harness's account of
// its own metering (COI-6298).
func TestAReplyRepeatingToolStateWordingIsRefused(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"This request would require 41 tool calls, which exceeds the tool budget of 6 rounds per turn.",
		"Tools are now withdrawn, so I cannot look that up.",
		"The tools were withdrawn for the rest of this turn.",
		"That took more tool rounds than I can run.",
	} {
		if err := ValidateNoToolStateWording(reply); err == nil {
			t.Errorf("%q was accepted", reply)
		}
	}
	for _, reply := range []string{
		"Three rounds of drinks went to the tavern.",
		"The store withdrew its Paper listing yesterday.",
		"Funds withdrawn from the market are held for a day.",
		"The budget for the road project is 40 credits.",
		"Rounds of toasts were poured, and the power tool stayed in the shed.",
	} {
		if err := ValidateNoToolStateWording(reply); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

func TestToolStateWordingGatesAnOrdinaryReply(t *testing.T) {
	t.Parallel()
	_, check, err := checkingAgent().runReplyChecks(
		"That would exceed the tool budget of 6 rounds per turn.", TurnPrompt{}, CompletionResult{})
	if err == nil || check != replyCheckToolState {
		t.Fatalf("check = %q, err = %v, want the tool_state_wording refusal", check, err)
	}
	if !checkGates(check) {
		t.Error("a tool-state refusal shipped, so a member would read the harness's wording")
	}
}

func TestASummaryRepeatingToolStateWordingFallsBack(t *testing.T) {
	t.Parallel()
	draft := "Tools are now withdrawn for the rest of this turn, so I could not finish the 20 stores."
	server := newSummaryServer(t, rawAnswer(`{"choices":[{"finish_reason":"stop","message":{"content":"`+draft+`"}}]}`))
	defer server.Close()
	client := withdrawnClient(server.URL)
	client.ValidateReply = checkingAgent().repairableReplyChecks

	got, err := client.SummarizeLimit(t.Context(), &LimitState{Err: ErrBudgetExhausted}, "request")

	var refusal summaryRefusal
	if got != "" || !errors.As(err, &refusal) || refusal.check != replyCheckToolState {
		t.Fatalf("summary = %q, err = %v, want a refusal by %s", got, err, replyCheckToolState)
	}
}

// A notice the model reads is wording the model repeats, so none may carry any.
func TestNoNoticeCarriesTheWordingTheCheckRefuses(t *testing.T) {
	t.Parallel()
	notices := []string{
		toolBudgetSpentNotice, toolStuckNotice, toolRefusedNotice, toolWithdrawnNotice,
		limitSummaryNotice(ErrToolRoundsExhausted), limitSummaryNotice(context.DeadlineExceeded),
		limitSummaryNotice(ErrBudgetExhausted),
	}
	for _, notice := range notices {
		if err := ValidateNoToolStateWording(notice); err != nil {
			t.Errorf("a notice carries tool-state wording: %v\n%s", err, notice)
		}
	}
}

func TestArgumentNamesCarryNoValues(t *testing.T) {
	t.Parallel()
	got := argumentNames(map[string]any{"store": "yourock17", "item": "Paper", "limit": 5})
	if got != "item,limit,store" {
		t.Errorf("argumentNames = %q, want the sorted names", got)
	}
}

func TestARepeatedCallEventNamesItsArgumentsAndNeverTheirValues(t *testing.T) {
	t.Parallel()
	telemetry, _, logs := jobTelemetry(t)
	var calls atomic.Int32
	server := stuckServer(t, &calls)
	defer server.Close()
	client := withdrawnClient(server.URL)
	client.Telemetry = telemetry

	if _, err := client.Complete(context.Background(), TurnPrompt{System: "s", Message: "u"}, "request"); err != nil {
		t.Fatalf("turn failed: %v", err)
	}

	logged := logs.String()
	if !strings.Contains(logged, `"msg":"mcp.tool.call.repeated"`) || !strings.Contains(logged, `"arguments":"item"`) {
		t.Errorf("the repeated event lacks the argument names:\n%s", logged)
	}
	if strings.Contains(logged, `item\":\"x`) {
		t.Error("an argument value reached the log")
	}
}

// What a member reads is logged, scrubbed and capped like a fetched page's head.
func TestAShippedSummaryIsLoggedScrubbedAndCapped(t *testing.T) {
	t.Parallel()
	draft := "Asked by @someone about 5 of 20 stores. " + strings.Repeat("é", replySnippetRunes)
	server := newSummaryServer(t, rawAnswer(`{"choices":[{"finish_reason":"stop","message":{"content":"`+draft+`"}}]}`))
	defer server.Close()
	telemetry, _, logs := jobTelemetry(t)
	client := withdrawnClient(server.URL)
	client.Telemetry = telemetry

	got, err := client.SummarizeLimit(t.Context(), &LimitState{Err: ErrBudgetExhausted}, "request")
	if err != nil || got == "" {
		t.Fatalf("summary = %q, err = %v, want it shipped", got, err)
	}

	logged := logs.String()
	if !strings.Contains(logged, `"summary_head":"Asked by @user about 5 of 20 stores.`) {
		t.Errorf("the shipped summary's head is not logged scrubbed:\n%s", logged)
	}
	if strings.Contains(logged, "@someone") {
		t.Error("a mention reached the log")
	}
}
