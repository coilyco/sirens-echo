package community

import (
	"errors"
	"strings"
	"testing"
)

// COI-3373, c52a6934 food turn 5: the rewrite was told only the limit and came
// back at 1981 against 1712 after 2024.
func TestALengthRefusalNamesATargetUnderTheLimit(t *testing.T) {
	t.Parallel()
	_, err := ParseReplyWithin(strings.Repeat("a", 2024), []ExecutedTool{tradeCall("{}")})
	var tooLong replyTooLongError
	if !errors.As(err, &tooLong) {
		t.Fatalf("err = %v, want replyTooLongError", err)
	}
	prompt := responseRepairPrompt(ResponseStyleNeutral, err)
	for _, want := range []string{"The reply was 2024 characters", "narrower question"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("repair prompt lacks %q:\n%s", want, prompt)
		}
	}
	target := tooLong.limit - (tooLong.got - tooLong.limit)
	if target >= tooLong.limit || !strings.Contains(prompt, "at most "+itoa(target)+" characters") {
		t.Errorf("target %d is not named under limit %d:\n%s", target, tooLong.limit, prompt)
	}
}

func TestAFarTooLongReplyIsToldToBeFarShorterWithoutANegativeTarget(t *testing.T) {
	t.Parallel()
	_, err := ParseReplyWithin(strings.Repeat("a", 5000), nil)
	if prompt := responseRepairPrompt(ResponseStyleNeutral, err); !strings.Contains(prompt, "far shorter") {
		t.Errorf("repair prompt = %s", prompt)
	}
}
