package community

import (
	"errors"
	"testing"
)

func read(name string, outcome ToolOutcome) ExecutedTool {
	return ExecutedTool{Name: "srv__" + name, Original: name, ReadOnly: true, Outcome: outcome}
}

// "I checked <object>" needs a completed read that matches the object. A bare
// "I checked" names nothing, so any completed read backs it (COI-6278).
func TestACheckedClaimIsPairedWithTheReadThatLookedAtItsObject(t *testing.T) {
	t.Parallel()
	stores := []ExecutedTool{read("get_stores", ToolOutcomeOK)}
	for _, probe := range []struct {
		name     string
		reply    string
		executed []ExecutedTool
		refused  bool
	}{
		{"519b8f7b shape", "I checked get_stores and it only returned 5 of 20 stores due to response size limits.", stores, false},
		{"8e520348 shape", "I checked the Eco game server's store directory and found 4 of 20 stores.", stores, false},
		{"prices to a trade read", "I checked prices for Paper.", []ExecutedTool{read("find_trade", ToolOutcomeEmpty)}, false},
		{"the wiki after only a store read", "I checked the wiki.", stores, true},
		{"the wiki after a page fetch", "I checked the wiki.", []ExecutedTool{read("fetch_url", ToolOutcomeOK)}, false},
		{"the wiki after a failed fetch", "I checked the wiki.", []ExecutedTool{read("fetch_url", ToolOutcomeFailed)}, true},
		{"issues after a tracker search", "I checked the issues.", []ExecutedTool{read("search_issues", ToolOutcomeOK)}, false},
		{"issues after only a store read", "I checked the issues.", stores, true},
		{"stores and the wiki after only stores", "I checked the stores and the wiki.", stores, true},
		{"stores and the wiki after both", "I checked the stores and the wiki.",
			[]ExecutedTool{read("get_stores", ToolOutcomeOK), read("fetch_url", ToolOutcomeOK)}, false},
		{"a bare claim after any read", "I checked, and the list is long.", stores, false},
		{"a bare claim with no tool", "I checked, and the list is long.", nil, true},
		{"the stores with no tool", "I checked the stores and they are open.", nil, true},
		{"a store claim after a call that may change state", "I checked the stores.",
			[]ExecutedTool{{Name: "srv__get_stores", Original: "get_stores", Outcome: ToolOutcomeOK}}, true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateGrounding(probe.reply, "", probe.executed...)
			var refusal checkRefusal
			if probe.refused && (!errors.As(err, &refusal) || refusal.rule != replyCheckClaimedAction) {
				t.Fatalf("%q with executed tools %v: err = %v, want the claimed_action refusal",
					probe.reply, probe.executed, err)
			}
			if !probe.refused && err != nil {
				t.Fatalf("%q was refused with executed tools %v: %v", probe.reply, probe.executed, err)
			}
		})
	}
}

// A read cannot file, close or comment, so the other verbs still need their tool.
func TestAReadDoesNotGroundAClaimToHaveChangedSomething(t *testing.T) {
	t.Parallel()
	stores := read("get_stores", ToolOutcomeOK)
	for _, reply := range []string{
		"I filed an issue for the store list.",
		"I closed the issue about the store list.",
		"I commented on the issue about the store list.",
	} {
		if err := ValidateGrounding(reply, "", stores); err == nil {
			t.Errorf("%q was accepted after only a read", reply)
		}
	}
}

// The contraction is the same claim, and both apostrophes are written (COI-6288).
func TestAContractedClaimIsCheckedLikeTheFullForm(t *testing.T) {
	t.Parallel()
	stores := read("get_stores", ToolOutcomeOK)
	for _, apostrophe := range []string{"'", "’"} {
		have := "I" + apostrophe + "ve"
		for _, probe := range []struct {
			reply    string
			executed []ExecutedTool
			refused  bool
		}{
			{have + " checked the stores so far.", []ExecutedTool{stores}, false},
			{have + " checked the wiki.", []ExecutedTool{stores}, true},
			{"So far " + have + " checked 9 stores.", nil, true},
			{have + " filed an issue for the store list.", []ExecutedTool{stores}, true},
			{have + " just closed the issue.", []ExecutedTool{stores}, true},
		} {
			err := ValidateGrounding(probe.reply, "", probe.executed...)
			var refusal checkRefusal
			if probe.refused && (!errors.As(err, &refusal) || refusal.rule != replyCheckClaimedAction) {
				t.Errorf("%q: err = %v, want the claimed_action refusal", probe.reply, err)
			}
			if !probe.refused && err != nil {
				t.Errorf("%q was refused: %v", probe.reply, err)
			}
		}
	}
}

func storeRead(name, store string) ExecutedTool {
	call := read(name, ToolOutcomeOK)
	call.Arguments = `{"store": "` + store + `"}`
	return call
}

// 79b6fe5e shipped "I've checked 10 of 20 stores" after 6 store reads, because any
// get_stores read backed the word "stores" (COI-6278).
func TestACheckedCountIsHeldToTheStoresReadOneAtATime(t *testing.T) {
	t.Parallel()
	six := []ExecutedTool{read("get_stores", ToolOutcomeOK)}
	for _, store := range []string{"A", "B", "C", "D", "E", "F"} {
		six = append(six, storeRead("find_trade", store+"'s Store"), read("get_stores", ToolOutcomeOK))
	}
	sameStore := []ExecutedTool{storeRead("find_trade", "A"), storeRead("find_trade", "a"), storeRead("find_trade", "A")}
	for _, probe := range []struct {
		name     string
		reply    string
		executed []ExecutedTool
		refused  bool
	}{
		{"79b6fe5e", "I've checked 10 of 20 stores so far. Here's what I found.", six, true},
		{"6 of 20 after 6 stores", "I've checked 6 of the 20 stores so far.", six, false},
		{"fewer than read", "I've checked 4 of 20 stores so far.", six, false},
		{"the same store read 3 times", "I've checked 3 stores.", sameStore, true},
		{"a listing only", "I've checked 20 stores.", []ExecutedTool{read("get_stores", ToolOutcomeOK)}, false},
		{"a count of something else", "I checked the wiki, 10 pages of it.", append([]ExecutedTool{read("fetch_url", ToolOutcomeOK)}, six...), false},
		{"a failed store read does not count", "I've checked 2 stores.",
			[]ExecutedTool{storeRead("find_trade", "A"), func() ExecutedTool {
				call := storeRead("find_trade", "B")
				call.Outcome = ToolOutcomeFailed
				return call
			}()}, true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateGrounding(probe.reply, "", probe.executed...)
			var refusal checkRefusal
			if probe.refused && (!errors.As(err, &refusal) || refusal.rule != replyCheckClaimedAction) {
				t.Fatalf("%q: err = %v, want the claimed_action refusal", probe.reply, err)
			}
			if !probe.refused && err != nil {
				t.Fatalf("%q was refused: %v", probe.reply, err)
			}
		})
	}
}
