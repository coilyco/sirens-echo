package community

import (
	"fmt"
	"strings"
	"testing"
)

func shelfCall(items int, truncated bool) ExecutedTool {
	var offers []string
	for index := range items {
		offers = append(offers, fmt.Sprintf(
			`{"store":"jaxx","itemPretty":"Item%c","quantity":%d}`, 'A'+index, 10+index))
	}
	return ExecutedTool{
		Name: "eco__find_trade", Original: "find_trade", Server: "eco", Outcome: ToolOutcomeOK,
		Arguments: `{"store":"jaxx"}`, Truncated: truncated,
		Result: `{"offers":[` + strings.Join(offers, ",") + `]}`,
	}
}

// 878e028b (COI-6354): 2 of 14 listed, "aren't shown in this summary", result whole.
const partialShelfReply = "jaxx's Store has 14 items in stock. Here are the ones returned: " +
	"ItemA: 10, ItemB: 11. The other 12 in-stock items aren't shown in this summary."

func TestAShelfCutShortWhileTheResultWasWholeIsRefused(t *testing.T) {
	t.Parallel()
	err := partialListRefusal(partialShelfReply, []ExecutedTool{shelfCall(14, false)})
	if err == nil || !strings.Contains(err.Error(), "12 more items") {
		t.Fatalf("err = %v, want the 12 unlisted items named", err)
	}
	if wired := validateGroundingAs(partialShelfReply, "", nil, []ExecutedTool{shelfCall(14, false)}); wired == nil {
		t.Error("the grounding check does not run the rule")
	}
	if !groundingRetryRefusal(err, []ExecutedTool{shelfCall(14, false)}) {
		t.Error("a whole result can still cure the reply, so the retry must be offered")
	}
}

func TestAnOmissionClaimIsLeftAloneWhenItIsTrue(t *testing.T) {
	t.Parallel()
	cases := map[string][]ExecutedTool{
		"the result was cut": {shelfCall(14, true)},
		"every item listed":  {shelfCall(2, false)},
		"no stock read":      {{Name: "eco__get_server_status", Original: "get_server_status", Outcome: ToolOutcomeOK}},
	}
	for name, executed := range cases {
		if err := partialListRefusal(partialShelfReply, executed); err != nil {
			t.Errorf("%s: refused %v", name, err)
		}
	}
	// The rest would not have fitted, so saying it was left out is the honest reply.
	long := strings.Repeat("ItemA: 10, ItemB: 11, ", 80) + "The rest aren't shown."
	if err := partialListRefusal(long, []ExecutedTool{shelfCall(14, false)}); err != nil {
		t.Errorf("a reply with no room left was refused: %v", err)
	}
	if err := partialListRefusal("ItemA: 10, ItemB: 11.", []ExecutedTool{shelfCall(14, false)}); err != nil {
		t.Errorf("a reply that claims nothing was refused: %v", err)
	}
}
