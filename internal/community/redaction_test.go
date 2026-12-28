package community

import (
	"fmt"
	"strings"
	"testing"
)

// Removing the block rather than the message, for the reply in
// sirens-echo#796. The fixtures are in replyrepair_test.go.

// redactor is the checks as the runtime wires them, with no identity so the
// grounding rules are the only ones in play.
func redactor() *Agent {
	return &Agent{
		cfg:         Config{Definition: Definition{}},
		telemetry:   telemetryOrNoop(nil),
		identifiers: NewIdentifierGuard(Config{}, nil),
	}
}

// redact runs the refusal and the removal together, the way the turn does, so
// a test never has to name the rule the checks would have named.
func redact(t *testing.T, reply string) (string, int, bool) {
	t.Helper()
	agent := redactor()
	_, rule, err := agent.runReplyChecks(reply, TurnPrompt{}, CompletionResult{})
	if err == nil {
		t.Fatalf("the reply was accepted, so there is nothing to redact:\n%s", reply)
	}
	return agent.redactRefusedBlocks(reply, rule, TurnPrompt{}, CompletionResult{})
}

// The ask: eleven correct blocks are not lost to the twelfth.
func TestTheOffendingBlockGoesAndTheRestSurvives(t *testing.T) {
	t.Parallel()
	kept, blocks, ok := redact(t, groundedBlocks+inventedBlock)

	if !ok {
		t.Fatal("the reply was refused whole, so nothing was saved")
	}
	if blocks != 1 {
		t.Errorf("removed %d blocks, want 1", blocks)
	}
	if !strings.Contains(kept, "notifications/initialized: Bad Request") {
		t.Errorf("the outage report went with the invented channel:\n%s", kept)
	}
	if strings.Contains(kept, "#general") {
		t.Errorf("the invented channel survived the redaction:\n%s", kept)
	}
}

// A hole a member cannot see is worse than a refusal, so the removal is marked
// in the one shape model prose cannot forge.
func TestTheRemovalIsMarkedInTheHarnessShape(t *testing.T) {
	t.Parallel()
	kept, _, ok := redact(t, groundedBlocks+inventedBlock)

	if !ok {
		t.Fatal("the reply was refused whole, so there is no mark to read")
	}
	if !strings.Contains(kept, noticeRedacted) {
		t.Errorf("the redaction is unmarked:\n%s", kept)
	}
	marked := false
	for _, line := range strings.Split(kept, "\n") {
		if line == noticeRedacted {
			marked = noticeShape.MatchString(line)
		}
	}
	if !marked {
		t.Errorf("the mark is not a harness notice, so it reads as model prose:\n%s", kept)
	}
}

// The mark replaces the block it removed, so the reader sees where the gap is
// rather than a message that reads as complete.
func TestTheMarkStandsWhereTheBlockStood(t *testing.T) {
	t.Parallel()
	kept, _, ok := redact(t, groundedBlocks+inventedBlock)

	if !ok {
		t.Fatal("the reply was refused whole")
	}
	lines := strings.Split(kept, "\n")
	if len(lines) != 4 {
		t.Fatalf("want four lines, three kept and one mark, got %d:\n%s", len(lines), kept)
	}
	if lines[3] != noticeRedacted {
		t.Errorf("the mark is not where the removed block was:\n%s", kept)
	}
}

// The safety net. A block failing a different rule is not removed, so the
// second pass is what stops it being delivered.
func TestTheRemainderMustPassEveryCheckOnItsOwn(t *testing.T) {
	t.Parallel()
	_, _, ok := redact(t,
		groundedBlocks+inventedBlock+
			"\n- eco - answered, the service is now monitoring the queue.")

	if ok {
		t.Error("a remainder that still fails a check was delivered")
	}
}

// Two blocks carrying the same rule both go, because the cap is what bounds
// the removal and neither block is the message.
func TestTwoBlocksOnTheSameRuleBothGo(t *testing.T) {
	t.Parallel()
	kept, blocks, ok := redact(t,
		groundedBlocks+inventedBlock+
			"\n- eco - answered, the notice is pinned in #announcements.")

	if !ok {
		t.Fatal("two removable blocks were refused whole")
	}
	if blocks != 2 {
		t.Errorf("removed %d blocks, want 2", blocks)
	}
	if strings.Contains(kept, "#general") || strings.Contains(kept, "#announcements") {
		t.Errorf("an invented channel survived:\n%s", kept)
	}
}

// Past the cap this is not a message with a bad block in it, and the member is
// better served by the refusal than by a page of marks.
func TestRedactionStopsAtTheCap(t *testing.T) {
	t.Parallel()
	bad := ""
	for over := 0; over < maxRedactedBlocks+1; over++ {
		bad += fmt.Sprintf("\n- server - answered, posted in #channel%d.", over)
	}

	if _, _, ok := redact(t, groundedBlocks+bad); ok {
		t.Errorf("more than %d blocks were removed", maxRedactedBlocks)
	}
}

// A rule about the whole reply cannot be answered by removing part of it, and
// identifier disclosure reads across block boundaries.
func TestAWholeReplyRuleIsRefusedWhole(t *testing.T) {
	t.Parallel()
	agent := redactor()
	for _, rule := range []string{
		replyCheckParse,
		replyCheckIdentifiers,
		replyCheckIdentityClaim,
		replyCheckResponseStyle,
	} {
		t.Run(rule, func(t *testing.T) {
			t.Parallel()
			_, _, ok := agent.redactRefusedBlocks(
				groundedBlocks+inventedBlock, rule, TurnPrompt{}, CompletionResult{},
			)
			if ok {
				t.Errorf("%s was answered by removing a block", rule)
			}
		})
	}
}

// One block is the whole message. Removing it and marking the hole delivers
// nothing but the mark.
func TestASingleBlockReplyIsRefusedWhole(t *testing.T) {
	t.Parallel()
	if _, _, ok := redact(t, "The roster is posted in #invented-room each cycle."); ok {
		t.Error("a one-block reply was redacted down to its own mark")
	}
}

// End to end, because every assertion above is about a function rather than
// about what a member gets. The turn is the thing sirens-echo#796 measured.
func TestAMemberReceivesTheRedactedReply(t *testing.T) {
	t.Parallel()
	spans, turn := recordedTurn(t, groundedBlocks+inventedBlock)

	if !strings.Contains(turn.reply, "notifications/initialized: Bad Request") {
		t.Errorf("the member got no outage report:\n%s", turn.reply)
	}
	if strings.Contains(turn.reply, "#general") {
		t.Errorf("the member got the invented channel:\n%s", turn.reply)
	}
	if !strings.Contains(turn.reply, noticeRedacted) {
		t.Errorf("the member got an unmarked hole:\n%s", turn.reply)
	}
	validate := endedSpan(spans, "response.validate")
	if validate == nil {
		t.Fatal("no response.validate span, so this test asserts nothing")
	}
	if got := recordedAttribute(validate, "response.check"); got != replyCheckInventedChannel {
		t.Errorf("response.check = %q, want %q", got, replyCheckInventedChannel)
	}
}

// A reply nothing refused says so, so a redaction is never read into a clean
// turn. The count is on every turn rather than only the redacted ones.
func TestACleanReplyRecordsNoRedaction(t *testing.T) {
	t.Parallel()
	spans, _ := recordedTurn(t, "Twelve rows are listed.")

	validate := endedSpan(spans, "response.validate")
	if validate == nil {
		t.Fatal("no response.validate span, so this test asserts nothing")
	}
	if got := recordedAttribute(validate, "response.redacted.blocks"); got != "0" {
		t.Errorf("response.redacted.blocks = %q, want 0 on a clean turn", got)
	}
}

// Splitting has to be lossless, or a kept block reaches the member reshaped.
func TestKeepingEveryBlockRebuildsTheReply(t *testing.T) {
	t.Parallel()
	for name, reply := range map[string]string{
		"bulleted":  groundedBlocks + inventedBlock,
		"prose":     "First paragraph, two lines.\nStill the first.\n\nSecond paragraph.",
		"numbered":  "1. one\n2. two\n3. three",
		"mixed":     "Lead line.\n\n- one\n- two\n\nClosing line.",
		"one block": "A single sentence.",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			blocks := splitReplyBlocks(reply)
			keep := make([]bool, len(blocks))
			for index := range keep {
				keep[index] = true
			}
			if got := keptText(blocks, keep); got != reply {
				t.Errorf("round trip changed the reply:\n%q\nwant:\n%q", got, reply)
			}
		})
	}
}

// COI-6096, trace 38795582: the block after the removal said "the above".
func TestABlockThatLeansOnTheRemovedOneGoesWithIt(t *testing.T) {
	t.Parallel()
	reply := groundedBlocks + inventedBlock + "\n\n...so the above is from general knowledge."
	kept, blocks, ok := redact(t, reply)

	if !ok {
		t.Fatal("the reply was refused whole")
	}
	if blocks != 2 {
		t.Errorf("removed %d blocks, want the invented one and the one leaning on it", blocks)
	}
	if strings.Contains(kept, "the above") {
		t.Errorf("a reference to the removed block survived:\n%s", kept)
	}
	if !strings.Contains(kept, "forgejo - answered") {
		t.Errorf("a grounded block was lost:\n%s", kept)
	}
}

func TestABlockThatStandsAloneAfterTheRemovalStays(t *testing.T) {
	t.Parallel()
	reply := groundedBlocks + inventedBlock + "\n\nPlaywright needs a restart before the next pass."
	kept, blocks, ok := redact(t, reply)

	if !ok || blocks != 1 {
		t.Fatalf("ok = %v, removed = %d, want one block removed", ok, blocks)
	}
	if !strings.Contains(kept, "needs a restart") {
		t.Errorf("an independent block was removed:\n%s", kept)
	}
}

// COI-6197, trace 43d7e8b7: the rate under a removed mechanic claim went with it.
const bannerClaim = "The Guild Banner Tax is a vanilla Eco mechanic, not something this server overrides."

func TestARateAboutARemovedClaimsTermsGoesWithIt(t *testing.T) {
	t.Parallel()
	reply := bannerClaim + "\n\nThe default rate is **10%** (0.1) of the total value of items in the banner.\n\n" +
		"The relevant wiki page for this mechanic is: https://wiki.play.eco/en/index.php?title=Economy"
	kept, blocks, ok := redact(t, reply)
	if !ok || blocks != 2 {
		t.Fatalf("ok=%v blocks=%d, want the claim and its rate removed:\n%s", ok, blocks, kept)
	}
	if strings.Contains(kept, "10%") || !strings.Contains(kept, "wiki.play.eco") {
		t.Errorf("the rate stayed or the wiki line went:\n%s", kept)
	}
}

func TestARateWithNoTermOfTheRemovedClaimStays(t *testing.T) {
	t.Parallel()
	reply := bannerClaim + "\n\nPlants regrow at 5% per day in a mild climate.\n\nThe wiki has more."
	result := CompletionResult{ToolCalls: []ExecutedTool{{
		Name: "eco-game__get_climate", Outcome: ToolOutcomeOK, Result: `{"regrowth":"5% per day"}`,
	}}}
	agent := redactor()
	_, rule, err := agent.runReplyChecks(reply, TurnPrompt{}, result)
	if err == nil {
		t.Fatal("the banner claim was accepted")
	}
	kept, blocks, ok := agent.redactRefusedBlocks(reply, rule, TurnPrompt{}, result)
	if !ok || blocks != 1 || !strings.Contains(kept, "5% per day") {
		t.Errorf("ok=%v blocks=%d, an unrelated rate was removed:\n%s", ok, blocks, kept)
	}
}

func TestABackedClaimAndItsRateAreLeftAlone(t *testing.T) {
	t.Parallel()
	reply := bannerClaim + "\n\nThe default rate is **10%** (0.1) of the total value of items in the banner."
	backed := ExecutedTool{
		Name: "eco-game__get_civics", Outcome: ToolOutcomeOK, Result: `{"guild banner":"tax 10% (0.1)"}`,
	}
	if err := ValidateGrounding(reply, "", backed); err != nil {
		t.Errorf("a claim the tool named was refused: %v", err)
	}
}

// COI-6237, trace 44e2fe9b: the claim and rate went, "the default rate applies" stayed.
const bannerDraft = "The Guild Banner Tax is a vanilla Eco mechanic that deducts a percentage of guild revenue.\n\n" +
	"The default rate is 10% of the guild's income. This can be configured by the server admin.\n\n" +
	"The server rules file does not list this as an override, so the default rate applies unless the admin changed it."

func TestAReplyWhoseOnlyRemainderPresupposesTheRemovedRateIsRefusedWhole(t *testing.T) {
	t.Parallel()
	kept, blocks, ok := redact(t, bannerDraft)
	if ok {
		t.Errorf("a sentence presupposing the removed rate shipped (%d blocks):\n%s", blocks, kept)
	}
}

func TestADanglingRateGoesWithItsClaimWhenThereIsRoomToRemoveIt(t *testing.T) {
	t.Parallel()
	reply := "The Guild Banner Tax is a vanilla Eco mechanic that deducts a percentage of guild revenue.\n\n" +
		"The server rules file does not list this as an override, so the default rate applies.\n\n" +
		"The wiki page for the economy is https://wiki.play.eco/en/index.php?title=Economy."
	kept, blocks, ok := redact(t, reply)
	if !ok || blocks != 2 || strings.Contains(kept, "default rate") || !strings.Contains(kept, "wiki.play.eco") {
		t.Errorf("ok=%v blocks=%d:\n%s", ok, blocks, kept)
	}
}

func TestARateBlockWithItsOwnFigureOrNoRemovalBeforeItStays(t *testing.T) {
	t.Parallel()
	reply := "The wiki page for the economy is https://wiki.play.eco/en/index.php?title=Economy.\n\n" +
		bannerClaim + "\n\nThe tax rate listed by the rules file is 5%."
	result := CompletionResult{ToolCalls: []ExecutedTool{{
		Name: "eco-game__get_civics", Outcome: ToolOutcomeOK, Result: `{"tax rate":"5%"}`,
	}}}
	agent := redactor()
	_, rule, err := agent.runReplyChecks(reply, TurnPrompt{}, result)
	if err == nil {
		t.Fatal("the banner claim was accepted")
	}
	kept, _, ok := agent.redactRefusedBlocks(reply, rule, TurnPrompt{}, result)
	if !ok || !strings.Contains(kept, "5%") || !strings.Contains(kept, "wiki.play.eco") {
		t.Errorf("ok=%v, a block with its own figure was removed:\n%s", ok, kept)
	}
}
