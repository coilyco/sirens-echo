package community

import (
	"errors"
	"strings"
	"testing"
)

// COI-6197, trace 9d561de6: a fabricated mechanic and rate shipped with no check event.
const guildBannerRate = "The Guild Banner Tax is the one-time fee paid when joining a guild in Eco. " +
	"In vanilla Eco, the rate is 1000 copper."

func rateRefusal(t *testing.T, reply, supplied string, tools ...ExecutedTool) error {
	t.Helper()
	err := ValidateGrounding(reply, supplied, tools...)
	if err == nil {
		return nil
	}
	var refusal checkRefusal
	if !errors.As(err, &refusal) || refusal.rule != replyCheckRateClaim {
		t.Fatalf("refused by something other than the rate rule: %v", err)
	}
	return err
}

func TestAnUnbackedRateFigureIsRefusedWithOrWithoutTools(t *testing.T) {
	t.Parallel()
	if rateRefusal(t, guildBannerRate, "") == nil {
		t.Error("the shipped 9d561de6 text was accepted with no tools")
	}
	if rateRefusal(t, guildBannerRate, "system text", ecoGameTools()...) == nil {
		t.Error("the shipped text was accepted when no tool result carried 1000")
	}
	refusal := checkRefusal{rule: replyCheckRateClaim, reason: "x"}
	if !groundingRetryRefusal(refusal, nil) || groundingRetryRefusal(refusal, ecoGameTools()) {
		t.Error("the retry is for a turn before any tool ran, and only then")
	}
}

func TestARateFigureATurnReadOrWasGivenShips(t *testing.T) {
	t.Parallel()
	page := "200\n" + strings.Repeat("Joining a guild costs a one-time fee, the rate is 1000 copper. ", 3)
	if err := rateRefusal(t, guildBannerRate, "", fetchCall(page)); err != nil {
		t.Errorf("a figure a usable page carries was refused: %v", err)
	}
	named := append(ecoGameTools(), ExecutedTool{
		Name: "eco-game__get_civics", Outcome: ToolOutcomeOK, Result: `{"guild banner":{"rate":"1,000 copper"}}`,
	})
	if err := rateRefusal(t, guildBannerRate, "", named...); err != nil {
		t.Errorf("a figure in a tool result was refused: %v", err)
	}
	if err := rateRefusal(t, guildBannerRate, "Server rules: the guild fee is 1000 copper.", ecoGameTools()...); err != nil {
		t.Errorf("a figure the system text supplied was refused: %v", err)
	}
	if rateRefusal(t, guildBannerRate, "", fetchCall(wikiMissBody)) == nil {
		t.Error("a 404 page backed a figure it does not carry")
	}
}

func TestSentencesWithoutARateWordAreLeftAlone(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"The cheapest wheat is 0.1 Nettyrium at Fern Mill.",
		"Crafting 10 planks costs 30 Nettyrium.",
		"There are 88 food items for sale across 11 stores.",
	} {
		if err := ValidateGrounding(reply, "", ecoGameTools()...); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

// A derived or rounded figure is refused, because the digits are not in the evidence.
func TestARoundedOrDerivedRateFigureIsRefused(t *testing.T) {
	t.Parallel()
	tool := ExecutedTool{Name: "eco-game__get_economy", Outcome: ToolOutcomeOK, Result: `{"tax":0.098}`}
	if rateRefusal(t, "The tax is about 10%.", "", tool) == nil {
		t.Error("a rounded figure was accepted")
	}
	if err := rateRefusal(t, "The tax is 0.098.", "", tool); err != nil {
		t.Errorf("an exact figure was refused: %v", err)
	}
	if rateRefusal(t, "The tax is 10 percent.", "", ExecutedTool{
		Name: "eco-game__get_economy", Outcome: ToolOutcomeOK, Result: `{"tax":100}`,
	}) == nil {
		t.Error("10 was found inside 100")
	}
}

func TestOnlyTheBlockWithTheUnbackedRateIsRedacted(t *testing.T) {
	t.Parallel()
	reply := "Twelve rows are listed.\n\n" + guildBannerRate + "\n\nThe wiki has more."
	kept, blocks, ok := redact(t, reply)
	if !ok || blocks != 1 || strings.Contains(kept, "1000") || !strings.Contains(kept, "Twelve rows") {
		t.Errorf("ok=%v blocks=%d:\n%s", ok, blocks, kept)
	}
}

func skillResult(text string) []ExecutedTool {
	return []ExecutedTool{{Name: "skills__read_skill", Outcome: ToolOutcomeOK, Result: text}}
}

// COI-6197, probe a1cc6a09: a 10 on a date, a range or a row limit is not a rate.
func TestAFigureOnLinesNamingNeitherARateNorTheClaimBacksNothing(t *testing.T) {
	t.Parallel()
	skill := skillResult("Eco guide\\nUpdated 2026-12-10\\nRank 1-10 by price\\nReturn at most 10 rows per query")
	if rateRefusal(t, "Rate: 10% of the sale price is taken as tax.", "", skill...) == nil {
		t.Error("a 10 on unrelated lines backed a rate")
	}
	draft := "The Guild Banner Tax is a vanilla Eco mechanic.\\n\\nRate: 10% of the sale price is taken as tax.\\n\\n" +
		"The Sirens server does not override this setting."
	agent := redactor()
	result := CompletionResult{ToolCalls: skill}
	_, rule, err := agent.runReplyChecks(draft, TurnPrompt{}, result)
	if err == nil {
		t.Fatal("the draft was accepted")
	}
	if kept, _, _ := agent.redactRefusedBlocks(draft, rule, TurnPrompt{}, result); strings.Contains(kept, "10%") {
		t.Errorf("the unbacked rate shipped:\\n%s", kept)
	}
}

func TestASkillLineThatStatesTheRateBacksIt(t *testing.T) {
	t.Parallel()
	skill := skillResult("Eco guide\\nGuild tax rate: 10%\\nReturn at most 3 rows per query")
	if err := rateRefusal(t, "Rate: 10% of the sale price is taken as tax.", "", skill...); err != nil {
		t.Errorf("a line stating the rate was refused: %v", err)
	}
}

// A table row backs its figure when it names the claim's subject, and does not
// when it is another item's row, because the row is the unit of evidence.
func TestATableRowBacksAFigureOnlyForItsOwnSubject(t *testing.T) {
	t.Parallel()
	table := skillResult("| item | stock |\\n| Guild Store | 10 |\\n| Wheat | 7 |")
	if err := rateRefusal(t, "The Guild Store takes a 10 percent fee.", "", table...); err != nil {
		t.Errorf("the row naming the subject was refused: %v", err)
	}
	other := skillResult("| item | stock |\\n| Wheat | 10 |")
	if rateRefusal(t, "The Guild Store takes a 10 percent fee.", "", other...) == nil {
		t.Error("another item's row backed the figure")
	}
}

func TestAFlatJSONObjectIsOneLineOfEvidence(t *testing.T) {
	t.Parallel()
	data := skillResult(`{"limit":10,"name":"rows"},{"name":"Guild Banner","rate":0.05}`)
	if rateRefusal(t, "The tax is 10%.", "", data...) == nil {
		t.Error("a 10 in a row limit backed a tax")
	}
	if err := rateRefusal(t, "The Guild Banner rate is 0.05.", "", data...); err != nil {
		t.Errorf("the object stating the rate was refused: %v", err)
	}
}

// COI-6237, trace c7d5771e: block 2 shipped on a line sharing "server" with the claim.
const scaffoldedRate = "The server rules reference does not list a Guild Banner Tax override, " +
	"so the server is likely running at the vanilla default of 10%."

func TestAFigureBackedOnlyByAWordFarFromItIsRefused(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"The server restarts every 10 minutes during a world event.",
		"List the top 10 items.",
	} {
		if err := ValidateGrounding(scaffoldedRate, "", skillResult(line)...); err == nil {
			t.Errorf("%q backed the figure", line)
		}
	}
}

func TestAFigureBesideARateWordOrItsOwnNearbyWordsStillCounts(t *testing.T) {
	t.Parallel()
	if err := ValidateGrounding(scaffoldedRate, "", skillResult("Guild tax rate: 10%.")...); err != nil {
		t.Errorf("a true rate line was refused: %v", err)
	}
	if err := ValidateGrounding(scaffoldedRate, "", skillResult("Vanilla pricing uses 10 here.")...); err != nil {
		t.Errorf("a line holding a word beside the figure was refused: %v", err)
	}
}

func TestEachBackedFigureNamesItsSource(t *testing.T) {
	t.Parallel()
	got, unbacked := rateFigureBackers(scaffoldedRate, "", []ExecutedTool{{
		Name: "eco-game__get_civics", Outcome: ToolOutcomeOK, Result: `{"guild banner tax":"10%"}`,
	}})
	if unbacked || len(got) != 1 || got[0] != "eco-game__get_civics" {
		t.Errorf("backers = %v unbacked = %v", got, unbacked)
	}
}
