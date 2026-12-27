package community

import "testing"

// A base below the model's reasoning floor makes the first call structurally
// unable to succeed, so the turn pays for two.

// The measured floor: raises reported 4138, 4219, and 4374 bytes of reasoning
// before any content, which is on the order of a thousand tokens.
const observedReasoningBytes = 4374

func TestTheBaseBudgetClearsTheObservedReasoningFloor(t *testing.T) {
	t.Parallel()
	// Four bytes per token is the conservative end of the usual ratio, so this
	// under-counts the reasoning rather than flattering the budget.
	floor := observedReasoningBytes / 4
	if baseCompletionTokens <= floor {
		t.Errorf(
			"base %d is at or below the observed reasoning floor of about %d tokens",
			baseCompletionTokens, floor,
		)
	}
}
