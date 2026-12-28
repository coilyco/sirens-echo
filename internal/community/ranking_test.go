package community

import (
	"errors"
	"strings"
	"testing"
)

// The byStore a find_trade item=food read gave at 11:32:43Z on 12-28, as brisk-whale's
// cases on COI-6173 quote it. The replies are the raw texts from those cases.
const caseByStore = `{"forSale":[],"byStore":[` +
	`{"store":"thejaxx's Botulism Central","forSaleItems":58,"wantedItems":26},` +
	`{"store":"elizacorn's Mountain Noms","forSaleItems":17,"wantedItems":7},` +
	`{"store":"Scuba Steve's Steve'sSteaks&Mistakes","forSaleItems":14,"wantedItems":0},` +
	`{"store":"Charlie's_Angels's Gaia's Embrace","forSaleItems":9,"wantedItems":1},` +
	`{"store":"Ningo-974's The French Farmer","forSaleItems":8,"wantedItems":0},` +
	`{"store":"Vaenna's food? where?!","forSaleItems":8,"wantedItems":0}]}`

func isRanking(err error) bool {
	var refusal checkRefusal
	return errors.As(err, &refusal) && refusal.rule == replyCheckRanking
}

// Case A, trace 88ca3cd6.
const caseA = "There are 90 food items for sale across 9 stores right now.\n\n" +
	"The biggest food seller is **thejaxx's Botulism Central** with 58 different food items. " +
	"**Ningo-974's The French Farmer** is the second biggest with 8 items."

func TestAnOrdinalMustMatchTheStoresByStoreRank(t *testing.T) {
	t.Parallel()
	with := []ExecutedTool{findTradeRead(`{"item":"food"}`, caseByStore)}
	if err := rankingRefusal(caseA, with); !isRanking(err) {
		t.Errorf("second biggest at rank 5 to 6 passed: %v", err)
	}
	for _, ok := range []string{
		"elizacorn's Mountain Noms is the second biggest with 17 items.",
		"Scuba Steve's Steve'sSteaks&Mistakes is the third largest with 14 items.",
		"Ningo-974's The French Farmer is the fifth biggest with 8 items.",
	} {
		if err := rankingRefusal(ok, with); err != nil {
			t.Errorf("%q was refused: %v", ok, err)
		}
	}
	none := []ExecutedTool{findTradeRead(`{"item":"fish"}`, itemResult("Raw Fish", "Scuba Steve's Steve'sSteaks&Mistakes", 0.2, "sell", 1002))}
	if err := rankingRefusal(caseA, none); !isUnsourcedSuperlative(err) {
		t.Errorf("an ordinal with no byStore read was not flagged as unsourced: %v", err)
	}
}

// Case D, trace 1d37dade: 58, 14, 8, 9 with elizacorn's 17 left out.
const caseD = "There are 89 food items for sale across 9 stores right now. Here are the highlights:\n\n" +
	"**Biggest sellers:**\n" +
	"- **thejaxx's Botulism Central** — 58 items, including Flaxseed Oil (0.45 Nettyrium)\n" +
	"- **Scuba Steve's Steve'sSteaks&Mistakes** — 14 items, including Raw Fish (0.2 Nettyrium)\n" +
	"- **Ningo-974's The French Farmer** — 8 items, including Beet, Corn\n" +
	"- **Charlie's_Angels's Gaia's Embrace** — 9 items, including Scrap Meat (0.11 Nettyrium)\n\n" +
	"**Notable items:**\n- **Protein Powder** — 0.1 Nettyrium at Shankar's (591 in stock)"

func TestARankedListMustFollowByStoreInOrderAndComplete(t *testing.T) {
	t.Parallel()
	with := []ExecutedTool{findTradeRead(`{"item":"food"}`, caseByStore)}
	if err := rankingRefusal(caseD, with); !isRanking(err) {
		t.Fatalf("a list out of order and missing a store passed: %v", err)
	}
	fixed := strings.NewReplacer(
		"- **Ningo-974's The French Farmer** — 8 items, including Beet, Corn\n"+
			"- **Charlie's_Angels's Gaia's Embrace** — 9 items, including Scrap Meat (0.11 Nettyrium)\n",
		"- **Charlie's_Angels's Gaia's Embrace** — 9 items, including Scrap Meat (0.11 Nettyrium)\n"+
			"- **Ningo-974's The French Farmer** — 8 items, including Beet, Corn\n",
		"- **Scuba Steve's Steve'sSteaks&Mistakes**",
		"- **elizacorn's Mountain Noms** — 17 items, including Corn\n- **Scuba Steve's Steve'sSteaks&Mistakes**",
	).Replace(caseD)
	if err := rankingRefusal(fixed, with); err != nil {
		t.Errorf("a correct ranked list was refused: %v", err)
	}
	if err := rankingRefusal("**Biggest sellers:**\n- **Wheat** — 3,012 total", with); err != nil {
		t.Errorf("a list of items was read as a store ranking: %v", err)
	}
}

// Case C, trace e1d3e371: "cheapest ... 0.22" over a list holding Fish Stick at 0.16.
const caseC = "**thejaxx's Botulism Central** (in stock):\n" +
	"- Fried Tomatoes — 175 units at 0.22 Nettyrium\n- Fish Stick — 150 units at 0.16 Nettyrium\n" +
	"- Shark Fillet Soup — 133 units at 4.36 Nettyrium\n\n**thejaxx's Store** (in stock):\n" +
	"- Charred Camas Bulb — 130 units at 0.16 reihtnog Credit\n\n" +
	"The cheapest food items are the fried ones (Tomatoes and Taro all at 0.22 Nettyrium). " +
	"The most expensive is Shark Fillet Soup at 4.36 Nettyrium."

func TestACheapestClaimMustNotBeBeatenByTheRepliesOwnList(t *testing.T) {
	t.Parallel()
	if err := rankingRefusal(caseC, nil); !isRanking(err) {
		t.Fatalf("0.22 as cheapest passed over a 0.16 line: %v", err)
	}
	right := strings.Replace(caseC, "the fried ones (Tomatoes and Taro all at 0.22 Nettyrium)",
		"Fish Stick at 0.16 Nettyrium", 1)
	if err := rankingRefusal(right, nil); err != nil {
		t.Errorf("a true cheapest was refused: %v", err)
	}
}

func TestAServerWideQuestionNeedsAnItemReadNotOnlyOneStore(t *testing.T) {
	t.Parallel()
	question := "what food is for sale on the server right now"
	store := []ExecutedTool{findTradeRead(`{"store":"thejaxx"}`, caseByStore)}
	err := serverWideScopeRefusal(question, store)
	var refusal checkRefusal
	if !errors.As(err, &refusal) || refusal.rule != replyCheckScope {
		t.Fatalf("a server-wide question answered from one store passed: %v", err)
	}
	if !groundingRetryRefusal(err, store) || !strings.Contains(groundingRetryPrompt(err), "item=food") {
		t.Error("a scope refusal should retry with tools and name the item read")
	}
	both := append(store, findTradeRead(`{"item":"food"}`, caseByStore))
	for name, executed := range map[string][]ExecutedTool{"an item read too": both, "no stock read": nil} {
		if err := serverWideScopeRefusal(question, executed); err != nil {
			t.Errorf("%s was refused: %v", name, err)
		}
	}
	if err := serverWideScopeRefusal("what does thejaxx sell", store); err != nil {
		t.Errorf("a one-store question was refused: %v", err)
	}
}

// Two blocked cb08b5a2 turns (COI-6173, drafts not logged): a row with "cheapest 0.2"
// beside rows holding a lower price without the word.
const perRowCheapest = "**Prepared & other food** (77 items):\n" +
	"- **Raw Fish** — 1,535 total, cheapest 0.2 Nettyrium at Scuba Steve's Steve'sSteaks&Mistakes\n" +
	"- **Scrap Meat** — 826 total, 0.11 Nettyrium at Charlie's_Angels's Gaia's Embrace\n" +
	"- **Huckleberries** — 822 total, 0.01 Nettyrium at Nyuu's For Rest Forest Inc."

func TestAPerRowCheapestPriceIsNotACategoryClaim(t *testing.T) {
	t.Parallel()
	if err := rankingRefusal(perRowCheapest, nil); err != nil {
		t.Errorf("a per-row cheapest price was refused: %v", err)
	}
	if err := rankingRefusal(caseC, nil); !isRanking(err) {
		t.Errorf("the category claim over a cheaper line stopped being refused: %v", err)
	}
}
