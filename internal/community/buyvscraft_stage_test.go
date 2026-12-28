package community

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fixtures are raw eco tool results for iron bars from 2026-12-27 (COI-6106),
// the tools the live turns used when price_recipe was never called.

func ecoResult(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

func ecoCall(t *testing.T, tool, fixture string) ExecutedTool {
	return ExecutedTool{Original: tool, Result: ecoResult(t, fixture)}
}

func ironBarStagePrices(t *testing.T) []ExecutedTool {
	return []ExecutedTool{
		ecoCall(t, "price_by_stage", "eco-price-by-stage-iron-bar"),
		ecoCall(t, "price_by_stage", "eco-price-by-stage-iron-concentrate"),
		ecoCall(t, "price_by_stage", "eco-price-by-stage-clay-mold"),
	}
}

func wantAll(t *testing.T, notice string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(notice, want) {
			t.Errorf("notice lacks %q:\n%s", want, notice)
		}
	}
}

func TestARecipeWithNoCostIsPricedFromStagePricesAndComparedToAStagePrice(t *testing.T) {
	executed := append([]ExecutedTool{ecoCall(t, "get_recipes", "eco-get-recipes-iron-bar")}, ironBarStagePrices(t)...)
	notices := buyVsCraftNotices(executed, map[string]bool{})
	if len(notices) != 1 {
		t.Fatalf("notices = %d, want 1: %v", len(notices), notices)
	}
	wantAll(t, notices[0],
		"Iron Bar", "at the typical trade price, the middle of the stage medians (0.35 to 1.10), 0.69 each",
		"is 2.76 for 4", "Iron Bar recipe costs", "in ingredients at typical trade prices, with labor not priced (the recipe lists labor in calories, never seconds)",
		"which is 0.42 each", "Crafting is cheaper by 0.27 each (39%)",
		"The stage medians straddle the crafted cost, so the answer depends on the upgrade stage.")
}

func TestTheOrderOfTheCallsDoesNotChangeTheNote(t *testing.T) {
	forward := append([]ExecutedTool{ecoCall(t, "get_recipes", "eco-get-recipes-iron-bar")}, ironBarStagePrices(t)...)
	backward := append(ironBarStagePrices(t), ecoCall(t, "get_recipes", "eco-get-recipes-iron-bar"))
	first := buyVsCraftNotices(forward, map[string]bool{})
	second := buyVsCraftNotices(backward, map[string]bool{})
	if len(first) != 1 || len(second) != 1 || first[0] != second[0] {
		t.Fatalf("first = %v, second = %v", first, second)
	}
}

func TestARecipeWithAnUnpricedIngredientIsNotCompared(t *testing.T) {
	executed := []ExecutedTool{
		ecoCall(t, "get_recipes", "eco-get-recipes-iron-bar"),
		ecoCall(t, "price_by_stage", "eco-price-by-stage-iron-bar"),
		ecoCall(t, "price_by_stage", "eco-price-by-stage-clay-mold"),
	}
	if notices := buyVsCraftNotices(executed, map[string]bool{}); len(notices) != 0 {
		t.Fatalf("compared with no iron concentrate price: %v", notices)
	}
}

func TestAGetRecipesCostIsReadLikeAPriceRecipeCost(t *testing.T) {
	executed := []ExecutedTool{
		ecoCall(t, "get_recipes", "eco-get-recipes-iron-bar-cost"),
		ecoCall(t, "find_trade", "eco-find-trade-iron-bar"),
	}
	notices := buyVsCraftNotices(executed, map[string]bool{})
	if len(notices) != 1 {
		t.Fatalf("notices = %d, want 1: %v", len(notices), notices)
	}
	wantAll(t, notices[0],
		"at the cheapest sell offer, 0.50 each", "is 2.00 for 4", "Iron Bar recipe costs 0.97",
		"(ingredients 0.91, labor 0.06)", "which is 0.24 each", "Crafting is cheaper by 0.26 each (52%)")
	if strings.Contains(notices[0], "stage median") {
		t.Errorf("a shop price note spoke of stages:\n%s", notices[0])
	}
}

func TestACostedRecipeAgainstOnlyAStagePriceIsComparedAtEveryStage(t *testing.T) {
	executed := []ExecutedTool{
		ecoCall(t, "get_recipes", "eco-get-recipes-iron-bar-cost"),
		ecoCall(t, "price_by_stage", "eco-price-by-stage-iron-bar"),
	}
	notices := buyVsCraftNotices(executed, map[string]bool{})
	if len(notices) != 1 {
		t.Fatalf("notices = %d, want 1: %v", len(notices), notices)
	}
	wantAll(t, notices[0], "0.69 each", "is 2.76 for 4", "Iron Bar recipe costs 0.97",
		"Crafting is cheaper at every stage median.")
}

func TestAShopPriceBeatsAStagePriceWhenTheTurnHoldsBoth(t *testing.T) {
	executed := append([]ExecutedTool{
		ecoCall(t, "get_recipes", "eco-get-recipes-iron-bar-cost"),
		ecoCall(t, "find_trade", "eco-find-trade-iron-bar"),
	}, ironBarStagePrices(t)...)
	notices := buyVsCraftNotices(executed, map[string]bool{})
	if len(notices) != 1 || !strings.Contains(notices[0], "at the cheapest sell offer, 0.50 each") ||
		strings.Contains(notices[0], "typical") {
		t.Fatalf("notices = %v", notices)
	}
}

func TestAStageNamedByThePlayerGivesThatStagesMedian(t *testing.T) {
	bar := strings.Replace(ecoResult(t, "eco-price-by-stage-iron-bar"), `"liveStage":null`, `"liveStage":"Modern 1"`, 1)
	executed := []ExecutedTool{
		ecoCall(t, "get_recipes", "eco-get-recipes-iron-bar-cost"),
		{Original: "price_by_stage", Result: bar},
	}
	notices := buyVsCraftNotices(executed, map[string]bool{})
	if len(notices) != 1 {
		t.Fatalf("notices = %v", notices)
	}
	wantAll(t, notices[0], "at the Modern 1 median trade price, 0.35 each", "is 1.40 for 4",
		"Every figure here is at the Modern 1 stage, so state nothing about other stages.")
	if strings.Contains(notices[0], "stage medians") {
		t.Errorf("a named stage still spoke of the spread:\n%s", notices[0])
	}
}

func TestAStagePriceInAnotherCurrencyIsNotCompared(t *testing.T) {
	bar := strings.ReplaceAll(ecoResult(t, "eco-price-by-stage-iron-bar"), "reihtnog Credit", "other Credit")
	executed := []ExecutedTool{
		ecoCall(t, "get_recipes", "eco-get-recipes-iron-bar-cost"),
		{Original: "price_by_stage", Result: bar},
	}
	if notices := buyVsCraftNotices(executed, map[string]bool{}); len(notices) != 0 {
		t.Fatalf("compared across currencies: %v", notices)
	}
}

func TestAStagePriceThatOnlyEstimatesIsNotCompared(t *testing.T) {
	bar := strings.ReplaceAll(ecoResult(t, "eco-price-by-stage-iron-bar"), `"estimated":false`, `"estimated":true`)
	executed := []ExecutedTool{
		ecoCall(t, "get_recipes", "eco-get-recipes-iron-bar-cost"),
		{Original: "price_by_stage", Result: bar},
	}
	if notices := buyVsCraftNotices(executed, map[string]bool{}); len(notices) != 0 {
		t.Fatalf("compared on estimates alone: %v", notices)
	}
}
