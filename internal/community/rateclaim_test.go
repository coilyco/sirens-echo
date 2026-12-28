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
