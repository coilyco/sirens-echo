package community

import (
	"strings"
	"testing"
)

func thejaxxShelf(t *testing.T) []ExecutedTool {
	t.Helper()
	return []ExecutedTool{ecoCall(t, "find_trade", "eco-find-trade-store-thejaxx")}
}

const yourockRequest = "List every item yourock17's Store has for sale, one line each with price, and tell me which is cheapest."

// Delivered live on f7793a3a (trace 2ceec6f5): the model's own wrong argument.
const phantomStoreReply = `Store "itemyrock17's Store" does not exist. The closest match is **yourock17's Store**, ` +
	"which has 15 items in stock:\n\n- Clay Mold: 560 at 0.05 reihtnog Credit\n- Charred Camas Bulb: 130 at 0.16 reihtnog Credit"

func TestAStoreNameTheMemberNeverWroteIsRefusedWhenAShelfWasRead(t *testing.T) {
	t.Parallel()
	executed := thejaxxShelf(t)
	err := phantomStoreRefusal(phantomStoreReply, yourockRequest, executed)
	if err == nil || !strings.Contains(err.Error(), "itemyrock17's Store") {
		t.Fatalf("err = %v, want the invented store name", err)
	}
	if !groundingRetryRefusal(err, executed) {
		t.Error("a shelf in hand cures the reply, so the retry must be offered")
	}
	if prompt := groundingRetryPrompt(err); !strings.Contains(prompt, "member named a different store") {
		t.Errorf("retry prompt = %q", prompt)
	}
}

func TestAStoreTheMemberDidNameMayBeCalledAbsent(t *testing.T) {
	t.Parallel()
	executed := thejaxxShelf(t)
	for _, member := range []string{
		"Is itemyrock17's Store open?",
		"is ITEMYROCK17S store any good",
		"history: earlier you mentioned itemyrock17's Store. What does it sell?",
	} {
		if err := phantomStoreRefusal(phantomStoreReply, member, executed); err != nil {
			t.Errorf("%q: %v", member, err)
		}
	}
}

func TestAStoreMissIsTrueWhenNoShelfWasRead(t *testing.T) {
	t.Parallel()
	miss := []ExecutedTool{{Original: "find_trade", Result: `{"view":"logistics","forSale":[],"wanted":[],"storesMatched":0}`}}
	if err := phantomStoreRefusal(phantomStoreReply, yourockRequest, miss); err != nil {
		t.Errorf("a real miss was refused: %v", err)
	}
	if err := phantomStoreRefusal(phantomStoreReply, yourockRequest, nil); err != nil {
		t.Errorf("no lookup was refused: %v", err)
	}
}

func TestOtherStoreWordingIsLeftAlone(t *testing.T) {
	t.Parallel()
	executed := thejaxxShelf(t)
	for _, reply := range []string{
		"yourock17's Store has 15 items in stock.",
		"I could not find a store like that, but thejaxx's Store has 28 items.",
		"The store does not exist in the list I read.",
	} {
		if err := phantomStoreRefusal(reply, yourockRequest, executed); err != nil {
			t.Errorf("%q: %v", reply, err)
		}
	}
}

func TestThePhantomStoreRuleRunsWithTheMemberRequest(t *testing.T) {
	t.Parallel()
	agent := redactor()
	result := CompletionResult{ToolCalls: thejaxxShelf(t)}
	_, rule, err := agent.runReplyChecks(phantomStoreReply, TurnPrompt{Message: yourockRequest}, result)
	if err == nil || rule != replyCheckPhantomStore {
		t.Fatalf("rule = %q, err = %v, want %s", rule, err, replyCheckPhantomStore)
	}
}

func TestTheAbsentStoreWordingsAreAllRefused(t *testing.T) {
	t.Parallel()
	executed := thejaxxShelf(t)
	for _, reply := range []string{
		`The store name "itemyrock17's Store" does not exist. yourock17's Store has 15 items.`,
		`The store named "itemyrock17's Store" doesn't exist. Did you mean yourock17's Store?`,
		`A store called "itemyrock17's Store" did not exist in the list.`,
		`No store named "itemyrock17's Store" exists here.`,
	} {
		err := phantomStoreRefusal(reply, yourockRequest, executed)
		if err == nil || !strings.Contains(err.Error(), "itemyrock17's Store") {
			t.Errorf("%q: err = %v, want the invented store name", reply, err)
		}
	}
}

func TestAMemberTypedStoreNameIsKeptInEveryWording(t *testing.T) {
	t.Parallel()
	executed := thejaxxShelf(t)
	for _, reply := range []string{
		`The store name "yourock17's Store" does not exist.`,
		`The store named "yourock17's Store" doesn't exist.`,
	} {
		if err := phantomStoreRefusal(reply, yourockRequest, executed); err != nil {
			t.Errorf("%q: %v", reply, err)
		}
	}
}

func TestBlamingTheMembersSpellingOfAStoreTheyWroteIsRefused(t *testing.T) {
	t.Parallel()
	executed := thejaxxShelf(t)
	for _, reply := range []string{
		"The store name you typed doesn't match exactly. thejaxx's Store has 19 items in stock.",
		"I found a store, but your spelling is off. thejaxx's Store has 19 items in stock.",
		"No exact match. Did you mean thejaxx's Store? It has 19 items in stock.",
		"That does not match exactly, but you meant thejaxx's Store, which has 19 items.",
	} {
		for _, member := range []string{
			"what does thejaxx's Store sell?",
			"what is for sale at THEJAXX?",
			"show me the Thejaxx's store shelf",
		} {
			err := blamedInputRefusal(reply, member, executed)
			if err == nil || !blamedInput(err) {
				t.Errorf("%q / %q: err = %v, want a blamed input refusal", reply, member, err)
			}
		}
	}
	err := phantomStoreRefusal("The store name you typed doesn't match exactly.", "what does thejaxx's Store sell?", executed)
	if err == nil || !groundingRetryRefusal(err, executed) {
		t.Fatalf("err = %v, want a retried phantom_store refusal", err)
	}
	if prompt := groundingRetryPrompt(err); !strings.Contains(prompt, "blames the member's spelling") {
		t.Errorf("retry prompt = %q", prompt)
	}
}

func TestBlamingASpellingTheMemberDidGetWrongIsKept(t *testing.T) {
	t.Parallel()
	executed := thejaxxShelf(t)
	reply := "The store name you typed doesn't match exactly. Did you mean thejaxx's Store?"
	for _, member := range []string{
		"what does itemthejaxx sell?",
		"what does thejax's store sell?",
		"what does the other store sell?",
	} {
		if err := blamedInputRefusal(reply, member, executed); err != nil {
			t.Errorf("%q: %v", member, err)
		}
	}
	if err := blamedInputRefusal(reply, "what does thejaxx's Store sell?", nil); err != nil {
		t.Errorf("no shelf was read: %v", err)
	}
	plain := "thejaxx's Store has 19 items in stock."
	if err := blamedInputRefusal(plain, "what does thejaxx's Store sell?", executed); err != nil {
		t.Errorf("no blame in the reply: %v", err)
	}
}
