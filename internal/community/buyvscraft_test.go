package community

import (
	"strings"
	"testing"
)

// The iron bar turn of 12-27: a shop sells bars at 0.50 each and a craft of four
// costs 0.96 in ingredients, which Echo read as buying winning (COI-5873).
const ironBarRecipes = `{"recipes":[` +
	`{"displayName":"Iron Bar","product":{"item":"IronBarItem","displayName":"Iron Bar","quantity":4},` +
	`"cost":{"yield":4,"totalCost":1.0175,"ingredientCost":0.9575,"laborCost":0.06,"complete":true}},` +
	`{"displayName":"Smelt Iron","product":{"item":"IronBarItem","displayName":"Iron Bar","quantity":6},` +
	`"cost":{"yield":6,"totalCost":1.975,"ingredientCost":1.915,"laborCost":0.06,"complete":true}},` +
	`{"displayName":"Recycled Iron Bar","product":{"item":"IronBarItem","displayName":"Iron Bar","quantity":6},` +
	`"cost":{"yield":6,"totalCost":null,"complete":false}}],` +
	`"normContext":{"referenceCurrency":"reihtnog Credit"}}`

func ironBarShop(price string) string {
	return `{"cheapest":[{"item":"IronBarItem","itemPretty":"Iron Bar","currency":"reihtnog Credit","cheapest":` + price + `}]}`
}

func executedPair(recipes, trade string) []ExecutedTool {
	return []ExecutedTool{
		{Original: "find_trade", Result: trade},
		{Original: "price_recipe", Result: recipes},
	}
}

func TestACraftOfFourAtNinetySixCentsBeatsABarAtFifty(t *testing.T) {
	notices := buyVsCraftNotices(executedPair(ironBarRecipes, ironBarShop("0.5")), map[string]bool{})
	if len(notices) != 1 {
		t.Fatalf("notices = %d, want 1: %v", len(notices), notices)
	}
	for _, want := range []string{
		"Iron Bar", "0.50 each", "is 2.00 for 4", "Iron Bar recipe costs 1.02",
		"(ingredients 0.96, labor 0.06)", "0.25 each", "Crafting is cheaper by 0.25 each (49%)",
	} {
		if !strings.Contains(notices[0], want) {
			t.Errorf("notice lacks %q:\n%s", want, notices[0])
		}
	}
}

func TestBuyingWinsWhenTheShopPriceIsBelowTheCraftedUnit(t *testing.T) {
	notices := buyVsCraftNotices(executedPair(ironBarRecipes, ironBarShop("0.1")), map[string]bool{})
	if len(notices) != 1 || !strings.Contains(notices[0], "Buying is cheaper by 0.15 each (61%)") {
		t.Fatalf("notices = %v", notices)
	}
}

func TestAPriceInAnotherCurrencyIsNotCompared(t *testing.T) {
	trade := `{"cheapest":[{"item":"IronBarItem","itemPretty":"Iron Bar","currency":"other Credit","cheapest":0.5}]}`
	if notices := buyVsCraftNotices(executedPair(ironBarRecipes, trade), map[string]bool{}); len(notices) != 0 {
		t.Fatalf("compared across currencies: %v", notices)
	}
}

func TestNoNoticeWithOnlyOneSideAndOneNoticePerItem(t *testing.T) {
	if notices := buyVsCraftNotices(executedPair(ironBarRecipes, `{"cheapest":[]}`), map[string]bool{}); len(notices) != 0 {
		t.Fatalf("no shop price still compared: %v", notices)
	}
	announced := map[string]bool{}
	executed := executedPair(ironBarRecipes, ironBarShop("0.5"))
	if first := buyVsCraftNotices(executed, announced); len(first) != 1 {
		t.Fatalf("first = %v", first)
	}
	if again := buyVsCraftNotices(executed, announced); len(again) != 0 {
		t.Fatalf("announced twice: %v", again)
	}
}
