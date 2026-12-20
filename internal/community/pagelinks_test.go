package community

import (
	"reflect"
	"strings"
	"testing"
)

const testEcoApp = "https://eco.example.test"

func lookup(name, arguments string) ExecutedTool {
	return ExecutedTool{Name: "eco-game__" + name, Arguments: arguments, Outcome: ToolOutcomeOK}
}

func TestATopicMapsToItsPage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		topic string
		call  ExecutedTool
		want  string
	}{
		{"a price check", lookup("price_by_stage", `{"item":"Iron Bar"}`), "/find?q=Iron+Bar"},
		{"an item in the real world", lookup("explain_item", `{"name":"Basalt"}`), "/find?q=Basalt"},
		{"a recipe by product", lookup("get_recipes", `{"product":"Steel Axe"}`), "/find?q=Steel+Axe"},
		{"a recipe cost by item id", lookup("price_recipe", `{"product":"SteelAxeItem"}`), "/item?id=SteelAxe"},
		{"where to buy an item", lookup("find_trade", `{"item":"Corn"}`), "/find?q=Corn"},
		{"the market with no item", lookup("get_market", `{}`), "/trade"},
		{"a store's shelf", lookup("find_trade", `{"store":"Fern & Co"}`), "/trade"},
		{"recipes with no product", lookup("get_recipes", `{"station":"Anvil"}`), "/recipes"},
		{"the crafting atlas", lookup("get_crafting_atlas", ``), "/crafting"},
		{"server status", lookup("get_server_status", `{}`), "/"},
	}
	for _, tc := range cases {
		got := pageLinks(testEcoApp, []ExecutedTool{tc.call})
		if want := []string{testEcoApp + tc.want}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", tc.topic, got, want)
		}
	}
}

func TestOnlyASuccessfulEcoLookupEarnsALink(t *testing.T) {
	t.Parallel()
	failed := lookup("price_by_stage", `{"item":"Iron"}`)
	failed.Outcome = ToolOutcomeFailed
	empty := lookup("price_by_stage", `{"item":"Iron"}`)
	empty.Outcome = ToolOutcomeEmpty
	for name, calls := range map[string][]ExecutedTool{
		"a failed call":      {failed},
		"an empty result":    {empty},
		"another server":     {{Name: "discord__list_channel-message", Arguments: `{"item":"Iron"}`, Outcome: ToolOutcomeOK}},
		"unparseable args":   {lookup("price_by_stage", `{not json`)},
		"a missing argument": {lookup("explain_item", `{}`)},
	} {
		if got := pageLinks(testEcoApp, calls); len(got) != 0 {
			t.Errorf("%s produced %v", name, got)
		}
	}
	if got := pageLinks("", []ExecutedTool{lookup("get_market", `{}`)}); got != nil {
		t.Errorf("an empty base produced %v", got)
	}
}

func TestLinksAreOnceEachCappedAndInCallOrder(t *testing.T) {
	t.Parallel()
	calls := []ExecutedTool{
		lookup("price_by_stage", `{"item":"Iron"}`),
		lookup("price_by_stage", `{"item":"Iron"}`),
		lookup("price_by_stage", `{"item":"Gold"}`),
		lookup("get_crafting_atlas", `{}`),
		lookup("get_civics", `{}`),
	}
	want := []string{testEcoApp + "/find?q=Iron", testEcoApp + "/find?q=Gold", testEcoApp + "/crafting"}
	if got := pageLinks(testEcoApp+"/", calls); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAPageBaseMustBeAWebAddress(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"", "https://eco.example.test", "http://localhost:8080"} {
		if err := validatePageBase(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"eco.example.test", "ftp://eco.example.test", "https://", "/relative"} {
		if validatePageBase(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// Links are the first thing a tight budget gives up, and the answer and receipt
// are never cut to make room for one.
func TestLinksYieldToTheAnswerAndTheReceipt(t *testing.T) {
	t.Parallel()
	calls := []ExecutedTool{lookup("price_by_stage", `{"item":"Iron"}`)}
	facts := serviceFacts{executed: calls, links: pageLinks(testEcoApp, calls)}
	link := facts.links[0]

	whole := assembleReplyFacts("Iron is 4.20.", unboundedReply, facts)
	if !strings.HasSuffix(whole, "\n\n"+link) || !strings.Contains(whole, "Iron is 4.20.") {
		t.Fatalf("unbounded reply lacks the link at its tail:\n%s", whole)
	}

	withoutLink := assembleReplyFacts("Iron is 4.20.", unboundedReply, serviceFacts{executed: calls})
	tight := assembleReplyFacts("Iron is 4.20.", runeLen(withoutLink), facts)
	if strings.Contains(tight, link) {
		t.Errorf("a budget that fits only the receipt still carried the link:\n%s", tight)
	}
	if tight != withoutLink {
		t.Errorf("the receipt or answer changed to make room:\ngot  %q\nwant %q", tight, withoutLink)
	}
}
