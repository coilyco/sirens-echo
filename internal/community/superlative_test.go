package community

import (
	"errors"
	"strconv"
	"strings"
	"testing"
)

// Both shapes are the find_trade results eco-app serves as of 2026-12-28, trimmed.
const foodCategoryResult = `{"view":"logistics","forSale":[` +
	`{"item":"Flaxseed Oil","side":"for sale","price":0.45,"currency":"Nettyrium","atStore":"thejaxx's Botulism Central","atStoreQuantity":1508,"totalQuantity":2214,"stores":3},` +
	`{"item":"Raw Fish","side":"for sale","price":0.2,"currency":"Nettyrium","atStore":"Scuba Steve's Steve'sSteaks&Mistakes","atStoreQuantity":1002,"totalQuantity":1202,"stores":2},` +
	`{"item":"Wheat","side":"for sale","price":0.1,"currency":"Nettyrium","atStore":"thejaxx's Botulism Central","atStoreQuantity":1051,"totalQuantity":1051,"stores":1}],` +
	`"wanted":[{"item":"Rice","side":"store buying","price":0.1,"currency":"Nettyrium","atStore":"thejaxx's Botulism Central","atStoreQuantity":8967,"totalQuantity":8967,"stores":1}],` +
	`"byStore":[{"store":"thejaxx's Botulism Central","forSaleItems":58,"wantedItems":26},` +
	`{"store":"elizacorn's Mountain Noms","forSaleItems":21,"wantedItems":7},` +
	`{"store":"Scuba Steve's Steve'sSteaks&Mistakes","forSaleItems":14,"wantedItems":0},` +
	`{"store":"Niki's The Calorie Factory","forSaleItems":0,"wantedItems":27}]}`

func itemResult(item, store string, price float64, side string, quantity int) string {
	return `{"cheapest":[{"itemPretty":"` + item + `","offers":[{"store":"` + store +
		`","itemPretty":"` + item + `","currency":"Nettyrium","side":"` + side +
		`","price":` + strconv.FormatFloat(price, 'f', -1, 64) +
		`,"quantity":` + strconv.Itoa(quantity) + `}]}]}`
}

func findTradeRead(arguments, result string) ExecutedTool {
	return ExecutedTool{
		Name: "eco__find_trade", Original: "find_trade", Server: "eco",
		Arguments: arguments, Result: result, Outcome: ToolOutcomeOK,
	}
}

func isUnsourcedSuperlative(err error) bool {
	var refusal checkRefusal
	return errors.As(err, &refusal) && refusal.rule == replyCheckSuperlativeUnsourced
}

func isSuperlative(err error) bool {
	var refusal checkRefusal
	return errors.As(err, &refusal) && refusal.rule == replyCheckSuperlative
}

// COI-6095, 12-27 turn 8: "cheapest food" named a 0.34 dish beside a 0.07 one.
func TestACheapestClaimIsRefusedWhenAnotherItemReadIsCheaper(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{
		findTradeRead(`{"item":"beet campfire salad"}`, itemResult("Beet Campfire Salad", "Niki's The Calorie Factory", 0.34, "sell", 20)),
		findTradeRead(`{"item":"flatbread"}`, itemResult("Flatbread", "thejaxx's Botulism Central", 0.07, "sell", 18)),
	}
	err := superlativeRefusal("The cheapest food is Beet Campfire Salad at 0.34 Nettyrium.", executed)
	if !isSuperlative(err) {
		t.Fatalf("a cheapest claim beside a cheaper row passed: %v", err)
	}
	if err := superlativeRefusal("The cheapest food is Flatbread at 0.07 Nettyrium.", executed); err != nil {
		t.Errorf("the true cheapest was refused: %v", err)
	}
}

func TestACheapestClaimInADifferentCurrencyIsNotCompared(t *testing.T) {
	t.Parallel()
	other := strings.Replace(itemResult("Flatbread", "Ningo's The French Farmer", 0.07, "sell", 5), "Nettyrium", "reihtnog Credit", 1)
	executed := []ExecutedTool{
		findTradeRead(`{"item":"salad"}`, itemResult("Beet Campfire Salad", "Niki's The Calorie Factory", 0.34, "sell", 20)),
		findTradeRead(`{"item":"flatbread"}`, other),
	}
	if err := superlativeRefusal("The cheapest food is Beet Campfire Salad at 0.34.", executed); err != nil {
		t.Errorf("prices in two currencies were compared: %v", err)
	}
}

func TestACheapestStoreForOneItemMustHoldTheBestPrice(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"item":"corn"}`,
		`{"cheapest":[{"itemPretty":"Corn","offers":[`+
			`{"store":"Ningo-974's The French Farmer","itemPretty":"Corn","currency":"Nettyrium","side":"sell","price":0.1,"quantity":480},`+
			`{"store":"elizacorn's Mountain Noms","itemPretty":"Corn","currency":"Nettyrium","side":"sell","price":0.08,"quantity":30}]}]}`)}
	if err := superlativeRefusal("The cheapest Corn is at Ningo's The French Farmer.", executed); !isSuperlative(err) {
		t.Errorf("the dearer store passed as cheapest: %v", err)
	}
	if err := superlativeRefusal("The cheapest Corn is at elizacorn's Mountain Noms.", executed); err != nil {
		t.Errorf("the cheaper store was refused: %v", err)
	}
	if err := superlativeRefusal("Corn is cheapest, so buy it.", executed); err != nil {
		t.Errorf("a claim naming no store was refused: %v", err)
	}
}

// COI-6095: four replays said "Scuba Steve's carries the most food items" with no source.
func TestAMostItemsClaimNeedsByStoreAndTheLeader(t *testing.T) {
	t.Parallel()
	withCount := []ExecutedTool{findTradeRead(`{"item":"food"}`, foodCategoryResult)}
	for _, reply := range []string{
		"Scuba Steve's carries the most food items.",
		"Scuba Steve's has the largest selection of food.",
		"Scuba Steve's Steve'sSteaks&Mistakes has the biggest variety.",
	} {
		if err := superlativeRefusal(reply, withCount); !isSuperlative(err) {
			t.Errorf("%q passed against a byStore leader of 58: %v", reply, err)
		}
		noCount := []ExecutedTool{findTradeRead(`{"item":"fish"}`, itemResult("Raw Fish", "Scuba Steve's Steve'sSteaks&Mistakes", 0.2, "sell", 1002))}
		if err := superlativeRefusal(reply, noCount); !isUnsourcedSuperlative(err) {
			t.Errorf("%q was not refused as unsourced with no byStore read: %v", reply, err)
		}
	}
	for _, reply := range []string{
		"thejaxx's Botulism Central carries the most food items, 58 of them.",
		"Niki's The Calorie Factory is buying the most food items.",
	} {
		reply := reply
		if strings.Contains(reply, "Niki") {
			reply = "Niki's The Calorie Factory is buying the most items."
		}
		if err := superlativeRefusal(reply, withCount); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

func TestAWordLikeMostThatClaimsNothingPasses(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"item":"food"}`, foodCategoryResult)}
	for _, reply := range []string{
		"Most food here sells for about 0.1 Nettyrium.",
		"Wheat is the cheapest thing at Scuba Steve's.",
		"Here is what thejaxx's Botulism Central has.",
		"No find_trade rows came back.",
	} {
		if err := superlativeRefusal(reply, executed); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

func TestAMostStockClaimMustHoldTheLargestQuantityRead(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"item":"food"}`, foodCategoryResult)}
	if err := superlativeRefusal("Scuba Steve's has the largest stock of Wheat.", executed); err != nil {
		t.Errorf("a store holding no Wheat row was refused: %v", err)
	}
	if err := superlativeRefusal("thejaxx's Botulism Central has the largest stock of Wheat.", executed); err != nil {
		t.Errorf("the holder was refused: %v", err)
	}
	two := []ExecutedTool{findTradeRead(`{"item":"wheat"}`,
		`{"cheapest":[{"offers":[`+
			`{"store":"thejaxx's Botulism Central","itemPretty":"Wheat","currency":"Nettyrium","side":"sell","price":0.1,"quantity":1051},`+
			`{"store":"elizacorn's Mountain Noms","itemPretty":"Wheat","currency":"Nettyrium","side":"sell","price":0.1,"quantity":90}]}]}`)}
	if err := superlativeRefusal("elizacorn's Mountain Noms has the most stock of Wheat.", two); !isSuperlative(err) {
		t.Errorf("a store holding 90 passed against 1051: %v", err)
	}
}

func TestAHighestBuyerMustHoldTheHighestBuyPrice(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"item":"scrap meat"}`,
		`{"cheapest":[{"offers":[`+
			`{"store":"Niki's The Calorie Factory","itemPretty":"Scrap Meat","currency":"Nettyrium","side":"buy","price":0.13,"quantity":500},`+
			`{"store":"coilysiren's Ase'eed","itemPretty":"Scrap Meat","currency":"Nettyrium","side":"buy","price":0.2,"quantity":90}]}]}`)}
	if err := superlativeRefusal("Niki's The Calorie Factory pays the most for Scrap Meat.", executed); !isSuperlative(err) {
		t.Errorf("the lower buyer passed: %v", err)
	}
	if err := superlativeRefusal("coilysiren's Ase'eed pays the most for Scrap Meat.", executed); err != nil {
		t.Errorf("the top buyer was refused: %v", err)
	}
}

func TestASuperlativeIsDroppedWithItsBlockAndTheRestStays(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"item":"food"}`, foodCategoryResult)}
	reply := "Wheat is 0.1 Nettyrium at thejaxx's Botulism Central.\n\nScuba Steve's carries the most food items."
	result := CompletionResult{ToolCalls: executed}
	got, removed, ok := redactor().redactRefusedBlocks(reply, replyCheckSuperlative, TurnPrompt{}, result)
	if !ok || removed != 1 || !strings.Contains(got, "Wheat is 0.1") || strings.Contains(got, "most food items") {
		t.Fatalf("got %q removed %d ok %v", got, removed, ok)
	}
}

func TestASuperlativeRefusalRetriesWithTools(t *testing.T) {
	t.Parallel()
	refusal := checkRefusal{rule: replyCheckSuperlative, reason: "x"}
	if !groundingRetryRefusal(refusal, nil) || !strings.Contains(groundingRetryPrompt(refusal), "byStore") {
		t.Error("a superlative refusal should retry with a prompt naming byStore")
	}
}

// Trace 5a9c72d4 on f192f94d: both find_trade results were cut at 16 KB before byStore,
// so the retry could never see a count. A retry there ended in a failure notice.
func TestAMostItemsClaimOverTruncatedReadsIsDroppedNotRetried(t *testing.T) {
	t.Parallel()
	cut := foodCategoryResult[:len(foodCategoryResult)/2]
	executed := []ExecutedTool{
		findTradeRead(`{"store":"Scuba"}`, foodCategoryResult[:0]),
		findTradeRead(`{"item":"food","limit":0}`, cut),
	}
	reply := "Wheat is 0.1 Nettyrium at thejaxx's Botulism Central.\n\n" +
		"Scuba Steve's carries the most food items."
	err := superlativeRefusal(reply, executed)
	if !isUnsourcedSuperlative(err) {
		t.Fatalf("an unsourced most-items claim was not flagged: %v", err)
	}
	if groundingRetryRefusal(err, executed) {
		t.Error("an unsourced superlative was retried, and the retry cannot supply a count")
	}
	result := CompletionResult{ToolCalls: executed}
	got, removed, ok := redactor().redactRefusedBlocks(
		reply, replyCheckSuperlativeUnsourced, TurnPrompt{}, result)
	if !ok || removed != 1 || !strings.Contains(got, "Wheat is 0.1") || strings.Contains(got, "most food") {
		t.Fatalf("the claim block was not the only thing dropped: %q removed %d ok %v", got, removed, ok)
	}
}

// COI-6428, read 25 (b65fe392): 4 of 4 replies named a 0.3 reihtnog Credit row cheapest
// beside 0.34 Nettyrium.
const twoCurrencyShelf = `{"view":"logistics","storeQuery":"yourock17's Store","storesMatched":1,` +
	`"byStore":[{"store":"yourock17's Store","listings":4,"inStock":4,"soldOut":0,"wanted":0,` +
	`"currencies":["Nettyrium","reihtnog Credit"]}],` +
	`"forSale":[{"item":"Hardwood Hewn Log","price":0.3,"currency":"reihtnog Credit","quantity":90},` +
	`{"item":"Wooden Mold","price":0.34,"currency":"Nettyrium","quantity":40},` +
	`{"item":"Frame","price":0.36,"currency":"Nettyrium","quantity":12},` +
	`{"item":"Waxed Paper","price":0.5,"currency":"Nettyrium","quantity":8},` +
	`{"item":"Empty Paper Cup","price":0.06,"currency":"Nettyrium","quantity":30}]}`

const oneCurrencyShelf = `{"view":"logistics","storeQuery":"Niki's Store","storesMatched":1,` +
	`"byStore":[{"store":"Niki's Store","listings":2,"inStock":2,"soldOut":0,"wanted":0,` +
	`"currencies":["Nettyrium"]}],` +
	`"forSale":[{"item":"Wooden Mold","price":0.34,"currency":"Nettyrium","quantity":40},` +
	`{"item":"Frame","price":0.36,"currency":"Nettyrium","quantity":12}]}`

func TestAStoreWideCheapestAcrossTwoCurrenciesIsRefuted(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"store":"yourock17's Store"}`, twoCurrencyShelf)}
	for _, reply := range []string{
		"Cheapest: Hardwood Hewn Log at 0.3 reihtnog Credit",
		"- Wooden Mold: 0.34 Nettyrium\n- Hardwood Hewn Log: 0.3 reihtnog Credit\n\n**Cheapest:** Hardwood Hewn Log at 0.3 reihtnog Credit",
		"The cheapest item is Hardwood Hewn Log.",
	} {
		if err := superlativeRefusal(reply, executed); !isSuperlative(err) {
			t.Errorf("%q passed over a two-currency shelf: %v", reply, err)
		}
	}
	if !groundingRetryRefusal(superlativeRefusal("Cheapest: Hardwood Hewn Log at 0.3 reihtnog Credit", executed), executed) {
		t.Error("the refusal should retry so the reply can name each currency")
	}
}

func TestACheapestNamedPerCurrencyPasses(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"store":"yourock17's Store"}`, twoCurrencyShelf)}
	for _, reply := range []string{
		"Cheapest in Nettyrium: Wooden Mold at 0.34.\nCheapest in reihtnog Credit: Hardwood Hewn Log at 0.3.",
		"Cheapest in reihtnog Credit is Hardwood Hewn Log at 0.3.",
		"Cheapest: Wooden Mold at 0.34 Nettyrium.\nCheapest: Hardwood Hewn Log at 0.3 reihtnog Credit.",
		"Every item costs under 1 credit.",
	} {
		if err := superlativeRefusal(reply, executed); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

func TestASingleCurrencyShelfCheapestIsUnchanged(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"store":"Niki's Store"}`, oneCurrencyShelf)}
	if err := superlativeRefusal("Cheapest: Wooden Mold at 0.34 Nettyrium", executed); err != nil {
		t.Errorf("a single-currency cheapest was refused: %v", err)
	}
	mixed := []ExecutedTool{
		findTradeRead(`{"store":"yourock17's Store"}`, twoCurrencyShelf),
		findTradeRead(`{"store":"Niki's Store"}`, oneCurrencyShelf),
	}
	if err := superlativeRefusal("Niki's Store cheapest: Wooden Mold at 0.34 Nettyrium", mixed); err != nil {
		t.Errorf("a claim about the single-currency store was refused: %v", err)
	}
}

// COI-6428 replay: a read-25 shaped reply, one line per item then one Cheapest line.
func TestACrossCurrencyCheapestLineIsDroppedAndTheListingStays(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"store":"yourock17's Store"}`, twoCurrencyShelf)}
	reply := "- Hardwood Hewn Log: 0.3 reihtnog Credit\n- Wooden Mold: 0.34 Nettyrium\n" +
		"- Frame: 0.36 Nettyrium\n- Waxed Paper: 0.5 Nettyrium\n\n" +
		"Cheapest: Hardwood Hewn Log at 0.3 reihtnog Credit"
	if err := superlativeRefusal(reply, executed); !isSuperlative(err) {
		t.Fatalf("the replayed reply was not refused: %v", err)
	}
	got, removed, ok := redactor().redactRefusedBlocks(
		reply, replyCheckSuperlative, TurnPrompt{}, CompletionResult{ToolCalls: executed})
	if !ok || removed != 1 {
		t.Fatalf("got %q removed %d ok %v", got, removed, ok)
	}
	for _, line := range []string{"Hardwood Hewn Log: 0.3", "Wooden Mold: 0.34", "Frame: 0.36", "Waxed Paper: 0.5"} {
		if !strings.Contains(got, line) {
			t.Errorf("the listing line %q was removed with the claim: %q", line, got)
		}
	}
	if strings.Contains(got, "Cheapest:") {
		t.Errorf("the claim line survived: %q", got)
	}
}

// Probe 2 of COI-6428 (trace ea40f105): the retry drafts, verbatim in their shape.
func TestTheRetryDraftsOfTheFirstPinnedProbeAreJudgedByTheirClaims(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"store":"yourock17's Store"}`, twoCurrencyShelf)}
	table := "**yourock17's Store - in stock:**\n\n| Item | Price | Currency |\n|---|---|---|\n" +
		"| Hardwood Hewn Log | 0.3 | reihtnog Credit |\n| Empty Paper Cup | 0.06 | Nettyrium |\n\n"
	first := table + "**Cheapest:** Empty Paper Cup at 0.06 Nettyrium.\n\n" +
		"Note: prices are in two different currencies, so a direct comparison is not meaningful."
	if err := superlativeRefusal(first, executed); !isSuperlative(err) {
		t.Errorf("the one-winner draft passed: %v", err)
	}
	got, removed, ok := redactor().redactRefusedBlocks(
		first, replyCheckSuperlative, TurnPrompt{}, CompletionResult{ToolCalls: executed})
	if !ok || removed != 1 || !strings.Contains(got, "| Hardwood Hewn Log | 0.3") ||
		!strings.Contains(got, "Note: prices are") || strings.Contains(got, "**Cheapest:**") {
		t.Errorf("only the claim block should go: %q removed %d ok %v", got, removed, ok)
	}
	for _, reply := range []string{
		"You're right, I can't name a single cheapest across two currencies.\n\n" +
			"**Cheapest in reihtnog Credit:** Hardwood Hewn Log at 0.3\n\n" +
			"**Cheapest in Nettyrium:** Empty Paper Cup at 0.06\n\n" +
			"The store carries 20 items. No single cheapest exists without a conversion rate between them.",
		"**yourock17's Store - cheapest per currency:**\n\n- **reihtnog Credit:** Hardwood Hewn Log at 0.3\n" +
			"- **Nettyrium:** Empty Paper Cup at 0.06\n\n" +
			"The store carries 20 items across both currencies. No single cheapest exists without a conversion rate.",
	} {
		if err := superlativeRefusal(reply, executed); err != nil {
			t.Errorf("an honest per-currency draft was refused: %v\n%s", err, reply)
		}
	}
}

func TestTheCrossCurrencyRetryAsksForOnlyTheCheapestSentenceToChange(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"store":"yourock17's Store"}`, twoCurrencyShelf)}
	err := superlativeRefusal("- Wooden Mold: 0.34 Nettyrium\n\nCheapest: Hardwood Hewn Log at 0.3 reihtnog Credit", executed)
	if !groundingRetryRefusal(err, executed) {
		t.Fatalf("the refusal should retry: %v", err)
	}
	prompt := groundingRetryPrompt(err)
	for _, want := range []string{"rest of the reply exactly as it is", "every item line", "per currency"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the retry prompt lacks %q: %s", want, prompt)
		}
	}
	other := groundingRetryPrompt(checkRefusal{rule: replyCheckSuperlative, reason: "model said a store carries the most items"})
	if strings.Contains(other, "rest of the reply") {
		t.Errorf("another superlative refusal got the cross-currency prompt: %s", other)
	}
}

// COI-6428 probes 3 and 4: an owner-handle read has rows with a store and no side.
const ownerHandleResult = `{"view":"logistics","storesMatched":3,` +
	`"byStore":[{"store":"yourock17's Rock and Saw Co.","listings":268,"currencies":["Nettyrium"]},` +
	`{"store":"yourock17's Store","listings":22,"currencies":["Nettyrium","reihtnog Credit"]}],` +
	`"forSale":[{"item":"Hewn Log","price":0.36,"currency":"reihtnog Credit","quantity":698,"store":"yourock17's Store"},` +
	`{"item":"Empty Paper Cup","price":0.06,"currency":"Nettyrium","quantity":595,"store":"yourock17's Store"},` +
	`{"item":"Hardwood Hewn Log","price":0.3,"currency":"reihtnog Credit","quantity":60,"store":"yourock17's Store"},` +
	`{"item":"Wooden Rail","price":0.12,"currency":"Nettyrium","quantity":46,"store":"yourock17's Rock and Saw Co."}]}`

func TestAnOwnerHandleReadKeepsTheCrossCurrencyRefusal(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{findTradeRead(`{"store":"yourock17"}`, ownerHandleResult)}
	for _, reply := range []string{
		"yourock17's Store has 3 items:\n\n- Hewn Log: 0.36 reihtnog Credit\n\nCheapest: **Empty Paper Cup at 0.06 Nettyrium**.",
		"Cheapest: Empty Paper Cup at 0.06 Nettyrium (yourock17's Store).",
	} {
		if err := superlativeRefusal(reply, executed); !isSuperlative(err) {
			t.Errorf("%q passed over a two-currency store: %v", reply, err)
		}
	}
	for _, reply := range []string{
		"yourock17's Store cheapest per currency: Hardwood Hewn Log at 0.3 reihtnog Credit, Empty Paper Cup at 0.06 Nettyrium.",
		"yourock17's Rock and Saw Co. cheapest: Wooden Rail at 0.12 Nettyrium.",
	} {
		if err := superlativeRefusal(reply, executed); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}
