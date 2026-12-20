package community

import (
	"strings"
	"testing"
)

// The footer is the receipt for the tools a turn ran, and assembly owns the
// budget it shares with the prefill note.

func marketCall() ExecutedTool { return ran("eco.get_market", ToolOutcomeOK) }

// A reply at the ceiling still carries its footer, and the answer is what yields.
func TestAReplyAtTheCeilingKeepsItsFooter(t *testing.T) {
	t.Parallel()
	for _, answerRunes := range []int{1900, 1920, 1921, 1950, 1990, 2500} {
		answer := strings.Repeat("a", answerRunes)
		sent := AssembleReply(answer, discordReplyLimit, marketCall())

		if got := runeLen(sent); got > discordReplyLimit {
			t.Errorf("answer=%d: %d runes, over the %d budget",
				answerRunes, got, discordReplyLimit)
		}
		if !strings.Contains(sent, "`eco.get_market`") {
			t.Errorf("answer=%d: the footer was lost", answerRunes)
		}
		if !strings.HasPrefix(sent, "aaa") {
			t.Errorf("answer=%d: the answer was discarded rather than shortened",
				answerRunes)
		}
	}
}

// The send boundary is where the guarantee has to hold, because truncateRunes
// is what reaches Discord. A budget function cannot catch this class.
func TestAnAssembledReplyIsUnchangedByTheTransportCut(t *testing.T) {
	t.Parallel()
	for _, answerRunes := range []int{10, 1000, 1920, 1990, 2500} {
		sent := AssembleReply(
			strings.Repeat("a", answerRunes), discordReplyLimit, marketCall(),
		)
		if truncateRunes(sent, discordReplyLimit) != sent {
			t.Errorf("answer=%d: the transport cut still changes the reply, "+
				"so assembly did not own the budget", answerRunes)
		}
	}
}

// A reply that already fits is what it was before assembly owned the budget.
func TestAReplyThatFitsIsAppendedExactlyAsBefore(t *testing.T) {
	t.Parallel()
	answer := "Copper is 2.4c."
	before := AppendToolDisclosure(answer, marketCall())
	if got := AssembleReply(answer, discordReplyLimit, marketCall()); got != before {
		t.Errorf("assembly changed a reply that already fits:\n%q\nvs\n%q", got, before)
	}
}

// Whatever converges, terminates. The bound is reached rather than assumed
// unreachable.
func TestAssemblyAtItsPassBoundStillFits(t *testing.T) {
	t.Parallel()
	answer := strings.Repeat("a", 2100)
	for _, passes := range []int{0, 1, 2, maxAssemblyPasses} {
		sent := assembleReplyWithin(
			answer, discordReplyLimit, passes,
			serviceFacts{executed: []ExecutedTool{marketCall()}},
		)
		if got := runeLen(sent); got > discordReplyLimit {
			t.Errorf("passes=%d: %d runes, over the %d budget",
				passes, got, discordReplyLimit)
		}
	}
}

// Across every budget around the footer's own width, the footer arrives whole
// or not at all, and the reply never exceeds the budget.
func TestTheFooterArrivesWholeOrNotAtAll(t *testing.T) {
	t.Parallel()
	for limit := 10; limit <= 60; limit++ {
		sent := AssembleReply("an answer", limit, marketCall())
		if got := runeLen(sent); got > limit {
			t.Errorf("limit %d: %d runes, over budget", limit, got)
		}
		if strings.Contains(sent, "> ") && !strings.Contains(sent, "`eco.get_market`") {
			t.Errorf("limit %d: a half-rendered receipt survived:\n%q", limit, sent)
		}
	}
}

// A transport with no ceiling keeps everything.
func TestAnUnboundedTransportKeepsTheFooter(t *testing.T) {
	t.Parallel()
	answer := strings.Repeat("a", 3000)
	sent := AssembleReply(answer, 0, marketCall())

	if !strings.HasPrefix(sent, answer) {
		t.Error("an unbounded transport shortened the answer")
	}
	if !strings.Contains(sent, "`eco.get_market`") {
		t.Error("an unbounded transport dropped the footer")
	}
}

// A further suffix is one entry in the order and does not re-decide the trade
// between the two that exist.
func TestTheSuffixOrderIsThePreferenceOrder(t *testing.T) {
	t.Parallel()
	at := map[string]int{}
	for index, suffix := range serviceSuffixOrder() {
		at[suffix.name] = index
	}
	for _, want := range []string{"prefill truncation", "tool disclosure"} {
		if _, present := at[want]; !present {
			t.Fatalf("the order lost %q: %v", want, at)
		}
	}
	// The last entry is cut first, so a note about missing context outranks the
	// receipt.
	if at["prefill truncation"] > at["tool disclosure"] {
		t.Error("the truncation note must outrank the receipt")
	}
}
