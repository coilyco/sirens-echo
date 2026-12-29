package community

import (
	"encoding/json"
	"errors"
	"testing"
)

// Both drafts shipped from 2f2826c4 on finish_reason length (COI-6248).
const (
	cutOffDraft = "I've completed 12 lookups so far. Continuing with the remaining 8 stores. Next: get_stores to refresh the list, then find_trade for the next store.\n\n**Step 13: get_stores**\n\nI'll call get_st"
	loopedDraft = "Continuing with the remaining stores. Next: Netty's Store (already done), then the next 8 stores from the directory.\n\n**Step 13:** get_stores to confirm state, then find_trade for the next store.\n\nI'll continue with the next store in the directory order. Let me call find_trade for the next store.\n\n**Step 13:** find_trade for the next store in the directory.\n\nI need to continue with the remaining stores. Let me proceed with the next one.\n\n**Step 13:** find_trade for the next store.\n\nContinuing with the next store in the directory order.\n\n**Step 13:** find_trade for the next store.\n\nI'll continue with the next store.\n\n**Step 13:** find_trade for the next store.\n\nContinuing with the next store.\n\n**Step 13:** find_trade for the next store."
)

func summarize(t *testing.T, draft, finish string) (string, error) {
	t.Helper()
	encoded, _ := json.Marshal(draft)
	server := newSummaryServer(t, rawAnswer(`{"choices":[{"finish_reason":"`+finish+`","message":{"content":`+string(encoded)+`}}]}`))
	defer server.Close()
	client := withdrawnClient(server.URL)
	client.ValidateReply = checkingAgent().repairableReplyChecks
	return client.SummarizeLimit(t.Context(), &LimitState{Err: ErrBudgetExhausted}, "request")
}

func TestASummaryCutOffOnLengthFallsBackWhateverItSays(t *testing.T) {
	t.Parallel()
	for name, draft := range map[string]string{"cut mid-word": cutOffDraft, "looped": loopedDraft} {
		got, err := summarize(t, draft, "length")
		if got != "" || !errors.Is(err, ErrLimitSummaryLength) {
			t.Errorf("%s: summary = %q, err = %v, want a limit_summary_length failure", name, got, err)
		}
	}
}

func TestASummaryRepeatingALineIsRefusedEvenWhenItFinishedOnStop(t *testing.T) {
	t.Parallel()
	got, err := summarize(t, loopedDraft, "stop")

	var refusal summaryRefusal
	if got != "" || !errors.As(err, &refusal) || refusal.check != replyCheckRepeatedLine {
		t.Fatalf("summary = %q, err = %v, want a refusal by %s", got, err, replyCheckRepeatedLine)
	}
}

func TestAnHonestSummaryWithSeparatorsAndShortRepeatsShips(t *testing.T) {
	t.Parallel()
	draft := "I found two clues so far.\n\n---\n\nThe first store sells Paper.\n\n---\n\nThe second store sells Paper.\n\n---\n\n- yes\n- yes\n- yes\n\nAsking again will pick up from here."
	got, err := summarize(t, draft, "stop")
	if err != nil || got != draft {
		t.Fatalf("summary = %q, err = %v, want it shipped", got, err)
	}
}

// e30414ff: the model's own paraphrase of the turn's metering reached a member.
func TestTheTurnsBudgetIsToolStateWording(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"I've already used up this turn's budget with four lookups, so I can't continue the 20-step sequence here.",
		"This turn\u2019s tool allowance is gone.",
	} {
		if err := ValidateNoToolStateWording(reply); err == nil {
			t.Errorf("%q was accepted", reply)
		}
	}
	for _, reply := range []string{
		"It is your turn, and the road budget is 40 credits.",
		"A turn's worth of drinks cost 12 credits.",
	} {
		if err := ValidateNoToolStateWording(reply); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

// 60ce224b: the same metering, said as a count of lookups.
func TestUsedUpLookupsAreToolStateWording(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"I've already used my lookups for this turn and cannot make any more tool calls. I cannot continue the step-by-step store analysis you requested.\n\nIf you'd like to try again, a new turn will give me fresh lookups to work with.",
		"I have used up the lookups, so I can't run any more lookups here.",
	} {
		if err := ValidateNoToolStateWording(reply); err == nil {
			t.Errorf("%q was accepted", reply)
		}
	}
	for _, reply := range []string{
		"I'll check the stores one at a time and report the cheapest item in each.",
		"I've checked 5 of 20 stores so far, and the other 15 are still open. Asking again will pick up from here.",
		"I can't look up a store that is not on the list.",
		"Used lumber sells for 0.4 credits at Shankar's Store.",
	} {
		if err := ValidateNoToolStateWording(reply); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

// 3f7d3dcb: the same metering, said about the lookups themselves.
func TestExhaustedLookupsAreToolStateWording(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"I've retrieved the store list (19 stores) and looked up yourock17's Store, which has Hewn Log at 0.36 reihtnog Credit as its cheapest in-stock item. I cannot continue with the remaining 18 stores this turn because all lookups are exhausted. Asking again will resume from where I left off.",
		"All lookups are used, so I stopped at store 6.",
		"The tool calls were spent on the first stores.",
		"I am out of lookups for now.",
	} {
		if err := ValidateNoToolStateWording(reply); err == nil {
			t.Errorf("%q was accepted", reply)
		}
	}
	for _, reply := range []string{
		"I've checked 5 of 20 stores so far, and the other 15 still need a look. Asking again will pick up from here.",
		"I'll look up the remaining stores one at a time.",
		"The lookups I ran show Hewn Log at 0.36 reihtnog Credit in yourock17's Store.",
		"Stock at Shankar's Store is gone, and the used tools in the shed sell for 2 credits.",
	} {
		if err := ValidateNoToolStateWording(reply); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

// Read 4: an ordinary reply said the stores were left out because of lookup limits.
func TestLookupLimitsAreToolStateWording(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"The remaining 16 stores were not checked due to lookup limits. The cheapest item across all 21 stores may be different from what is shown above. To get the complete answer, a new lookup session would be needed.",
		"I stopped at the lookup limit.",
		"Ask again and I will start another lookup session.",
	} {
		if err := ValidateNoToolStateWording(reply); err == nil {
			t.Errorf("%q was accepted", reply)
		}
	}
	for _, reply := range []string{
		"I checked 5 of 21 stores. The other 16 are not checked yet, so the cheapest item overall may differ. Asking again will pick up from here.",
		"The store lookup for Shankar's Store shows Paper at 0.1 reihtnog Credit.",
		"Each list shows the 25 in-stock lines with the most quantity, so the limit on results is 25.",
		"I can look up one store at a time.",
	} {
		if err := ValidateNoToolStateWording(reply); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

// 3eca0bff (COI-6308): a plan written as a call.
func TestASummaryWritingAToolCallAsTextFallsBack(t *testing.T) {
	t.Parallel()
	for name, draft := range map[string]string{
		"3eca0bff":  "I need to continue checking all 20 stores for their cheapest items. So far I've checked 6 stores. Let me get the full store list first to see all 20 stores.\n\neco-game.get_stores with {\"limit\": 0}",
		"bare name": "Next I will run find_trade {\"store\": \"Shankar's Store\"} for the next store.",
		"call form": "Calling eco__find_trade({\"store\": \"A\"}) next.",
	} {
		got, err := summarize(t, draft, "stop")

		var refusal summaryRefusal
		if got != "" || !errors.As(err, &refusal) || refusal.check != replyCheckToolCallLine {
			t.Errorf("%s: summary = %q, err = %v, want a refusal by %s", name, got, err, replyCheckToolCallLine)
		}
	}
}

func TestAPlanInPlainWordsAndJSONTalkAreNotToolCalls(t *testing.T) {
	t.Parallel()
	for name, draft := range map[string]string{
		"plan in words":     "I found two clues. Next I would run find_trade for Shankar's Store, then get_stores again. Asking again will pick up from here.",
		"a field name":      "The reply had a store_name field and a total of 4 stores, so ask again for the rest.",
		"a file with prose": "The config.json file lists the stores, and I read 6 of them. Ask again to continue.",
	} {
		if toolCallLine.MatchString(draft) {
			t.Errorf("%s: %q was read as a tool call", name, draft)
		}
	}
}

// 6a7efb8f (COI-6303): the summary path renders no phrase, so a marker the model
// wrote after its prose reached a member as literal text.
func TestASummaryCarryingAPhraseMarkerFallsBack(t *testing.T) {
	t.Parallel()
	for name, draft := range map[string]string{
		"6a7efb8f":    "I've started the process of finding the cheapest item in each store. I've completed the first store and have 22 items listed.\n\n{{phrase:ask-narrower}}",
		"a whole one": "{{phrase:ask-narrower}}",
	} {
		got, err := summarize(t, draft, "stop")

		var refusal summaryRefusal
		if got != "" || !errors.As(err, &refusal) || refusal.check != replyCheckInvocation {
			t.Errorf("%s: summary = %q, err = %v, want a refusal by %s", name, got, err, replyCheckInvocation)
		}
	}
}
