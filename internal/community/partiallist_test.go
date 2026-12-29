package community

import (
	"strings"
	"testing"
)

// The thejaxx result is the recorded live find_trade store-filtered output, never a
// hand-built shape: its rows carry item, price, currency and quantity and no store.
const everyShelfItem = "What does thejaxx's Store sell? Give me every shelf item with its quantity and price, one per line."

func thejaxxShelf(t *testing.T) []ExecutedTool {
	t.Helper()
	return []ExecutedTool{ecoCall(t, "find_trade", "eco-find-trade-store-thejaxx")}
}

// Both replies shipped live on c6cdf4d with the 19 of 19 result in hand.
var partialShelfReplies = map[string]string{
	"878e028b": "jaxx's Store has 14 items in stock. Here are the ones returned: Clay Mold: 560 at 0.05 reihtnog " +
		"Credit, Charred Camas Bulb: 130 at 0.16 reihtnog Credit. The other 12 in-stock items aren't shown in this summary.",
	"9b6f06c9": "**thejaxx's Store** — in-stock items (2 of 19 shown; the tool shows the top 25 across all stores):\n\n" +
		"- **Clay Mold** — 560 at 0.05 reihtnog Credit\n- **Charred Camas Bulb** — 130 at 0.16 reihtnog Credit\n\n" +
		"The store has 19 in-stock items total, but only these two appear in the top-25 listing.",
	"ba6c2f34": "Here's what's on the shelf at **thejaxx's Store**:\n\n**In stock:**\n- Clay Mold: 560 at 0.05 reihtnog " +
		"Credit\n- Charred Camas Bulb: 130 at 0.16 reihtnog Credit\n\nThat's all that's currently in stock.",
}

func TestAShelfAnswerCutShortOverAWholeResultIsRefused(t *testing.T) {
	t.Parallel()
	executed := thejaxxShelf(t)
	for trace, reply := range partialShelfReplies {
		err := partialListRefusal(reply, everyShelfItem, executed)
		if err == nil || !strings.Contains(err.Error(), "17 more items") {
			t.Errorf("%s: err = %v, want the 17 unnamed in-stock items", trace, err)
		}
		if err != nil && !groundingRetryRefusal(err, executed) {
			t.Errorf("%s: a whole result can still cure the reply, so the retry must be offered", trace)
		}
	}
}

// The original defect shape: an open question, and a 2 of 19 reply calling that all.
func TestAnOpenRequestIsRefusedWhenTheReplyCallsAPartialShelfComplete(t *testing.T) {
	t.Parallel()
	executed := thejaxxShelf(t)
	for _, request := range []string{
		"What does thejaxx's Store sell?",
		"what's on thejaxx's shelf",
		"Tell me about thejaxx's Store",
	} {
		for trace, reply := range partialShelfReplies {
			if err := partialListRefusal(reply, request, executed); err == nil {
				t.Errorf("%q with the %s reply passed", request, trace)
			}
		}
	}
}

func TestAnAskedForSubsetIsToldApartFromAWholeListRequest(t *testing.T) {
	t.Parallel()
	executed := thejaxxShelf(t)
	reply := partialShelfReplies["ba6c2f34"]
	for _, request := range []string{
		"Just the top 5 items at thejaxx's Store",
		"What are the main things thejaxx's Store sells?",
		"Show me every cheapest item at thejaxx's Store",
	} {
		if err := partialListRefusal(reply, request, executed); err != nil {
			t.Errorf("%q: refused a subset or open request: %v", request, err)
		}
	}
}

func TestAnOmissionOverAnUncutResultIsKeptWhenItIsTrue(t *testing.T) {
	t.Parallel()
	reply := partialShelfReplies["ba6c2f34"]
	whole := thejaxxShelf(t)
	cut := whole[0]
	cut.Truncated = true
	byTool := whole[0]
	byTool.Result = strings.Replace(byTool.Result, `"19 of 19"`, `"19 of 40"`, 1)
	cases := map[string][]ExecutedTool{
		"the bound cut it":           {cut},
		"the tool cut its own list":  {byTool},
		"no stock read":              {{Original: "get_server_status", Result: "{}"}},
		"the iron bar offers shape":  {ecoCall(t, "find_trade", "eco-find-trade-iron-bar")},
		"the reply is not a partial": {whole[0]},
	}
	for name, executed := range cases {
		probe := reply
		if name == "the reply is not a partial" {
			probe = "Clay Mold, Charred Camas Bulb, Bannock, Camas Bulb Bake, Charred Mushrooms, Root Campfire Salad, " +
				"Tallow, Boiled Grains, Charred Sausage, Fried Salmon, Wild Stew, Root Campfire Stew, " +
				"Beet Campfire Salad, Baked Salmon, Flatbread, Baked Agave, Fried Fish, Fried Hearts Of Palm, " +
				"Taro Fries. That's all."
		}
		if err := partialListRefusal(probe, everyShelfItem, executed); err != nil {
			t.Errorf("%s: refused %v", name, err)
		}
	}
	// 183 lines would not have fitted the limit, so saying the rest is left out is true.
	long := strings.Repeat("- Clay Mold: 560 at 0.05 reihtnog Credit\n", 40) + "The rest aren't shown."
	if err := partialListRefusal(long, everyShelfItem, thejaxxShelf(t)); err != nil {
		t.Errorf("a reply with no room left was refused: %v", err)
	}
}

func TestThePartialListRuleRunsWithTheMemberRequest(t *testing.T) {
	t.Parallel()
	agent := redactor()
	result := CompletionResult{ToolCalls: thejaxxShelf(t)}
	_, rule, err := agent.runReplyChecks(partialShelfReplies["ba6c2f34"], TurnPrompt{Message: everyShelfItem}, result)
	if err == nil || rule != replyCheckPartialList {
		t.Fatalf("rule = %q, err = %v, want %s", rule, err, replyCheckPartialList)
	}
}
