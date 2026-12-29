package community

import (
	"errors"
	"strings"
	"testing"
)

// e828486f (COI-6330): the draft looped one shelf line, and the cut of it shipped.
func loopedReply() string {
	lines := []string{"**1. Netty's Store** (51 trades)", "- Brick: 490 at 0.62 Nettyrium"}
	for range 6 {
		lines = append(lines, "- Iron Ore: 1,420 at 0.0767 Nettyrium")
	}
	return strings.Join(lines, "\n")
}

func TestALoopedReplyIsRefusedAndRepaired(t *testing.T) {
	t.Parallel()
	result, err := completeWithReplies(t, loopedReply(),
		"Netty's Store: Brick at 0.62 Nettyrium. Iron Ore at 0.0767 Nettyrium.")
	if err != nil || !strings.Contains(result.Content, "Brick at 0.62") {
		t.Fatalf("content = %q, err = %v, want the repaired reply", result.Content, err)
	}
}

func TestAReplyThatLoopsAfterRepairFailsToTheReceipt(t *testing.T) {
	t.Parallel()
	_, err := completeWithReplies(t, loopedReply(), loopedReply())
	if !errors.Is(err, ErrReplyLooped) || !errors.Is(err, ErrResponseRepairExhausted) {
		t.Fatalf("err = %v, want the loop refusal after repair", err)
	}
	if !isLimitCause(err) {
		t.Fatal("the loop cause earns no receipt")
	}
	got := limitFallback(err, repairLookups)
	if !strings.Contains(got, "repeated itself") || !strings.Contains(got, "find_trade") {
		t.Fatalf("fallback = %q, want the notice and the receipt", got)
	}
}

func TestADistinctOrTwiceRepeatedReplyIsNotALoop(t *testing.T) {
	t.Parallel()
	for name, reply := range map[string]string{
		"twice": "- Iron Ore: 1,420 at 0.0767 Nettyrium\n- Iron Ore: 1,420 at 0.0767 Nettyrium\n- Brick: 490 at 0.62 Nettyrium",
		"distinct": "- Iron Ore: 1,420 at 0.0767 Nettyrium\n- Iron Ore: 1,000 at 0.0767 Nettyrium\n" +
			"- Iron Ore: 500 at 0.0767 Nettyrium\n- Iron Ore: 250 at 0.0767 Nettyrium",
	} {
		if line := repeatedLine(reply); line != "" {
			t.Errorf("%s: %q was read as a loop", name, line)
		}
		if result, err := completeWithReplies(t, reply); err != nil || result.Content == "" {
			t.Errorf("%s: content = %q, err = %v, want it shipped", name, result.Content, err)
		}
	}
}
