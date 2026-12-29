package community

import (
	"errors"
	"strings"
	"testing"
)

// 89a4bd07 (COI-6096): a one-block wage claim was refused whole and the member
// read only "reply blocked by response check, rephrase".
var wageRefusal = errors.New("model said the game has a core mechanic no tool result names")

// repairLookups is the lookups the receipt tests list.
var repairLookups = []ExecutedTool{{
	Name:   "find_trade",
	Result: `{"byStore":[{"store":"yourock17's Rock and Saw Co.","listings":279}],"forSale":[{"item":"Dowel","price":0.02}]}`,
}}

func TestABlockedReplyAfterLookupsEndsOnTheReceipt(t *testing.T) {
	t.Parallel()
	agent := limitedAgent(failingCompletionClient{})
	turn := &httpTurn{requestID: "blocked-turn"}

	err := agent.failTurn(t.Context(), turn, stageValidation,
		blockedAfterLookups(wageRefusal, replyCheckPresentMechanic, repairLookups))

	for _, want := range []string{"blocked by a check", "find_trade"} {
		if !strings.Contains(turn.reply, want) {
			t.Errorf("reply = %q, want it to hold %q", turn.reply, want)
		}
	}
	if !errors.Is(err, ErrReplyBlocked) || !errors.Is(err, wageRefusal) {
		t.Errorf("the cause was lost: %v", err)
	}
	if got := summaryReason(err); got != "reply_blocked" {
		t.Errorf("reason = %q, want reply_blocked", got)
	}
}

func TestABlockedReplyWithNoLookupsOrAParseFailureKeepsTheBareNotice(t *testing.T) {
	t.Parallel()
	for name, cause := range map[string]error{
		"no lookups": blockedAfterLookups(wageRefusal, replyCheckPresentMechanic, nil),
		"parse":      blockedAfterLookups(wageRefusal, replyCheckParse, repairLookups),
	} {
		agent := limitedAgent(failingCompletionClient{})
		turn := &httpTurn{requestID: "blocked-turn"}
		_ = agent.failTurn(t.Context(), turn, stageValidation, cause)
		if turn.reply != noticeReplyBlocked {
			t.Errorf("%s: reply = %q, want the bare notice", name, turn.reply)
		}
	}
}
