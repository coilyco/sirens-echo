package community

import (
	"context"
	"testing"
)

// The store vocabulary eco-app publishes leaves a one-word name out and keeps its
// owner form, so "Ase'eed" is only ever there as "coilysiren's Ase'eed".
func oneWordStoreServer(t *testing.T, calls *[]map[string]any) *Agent {
	t.Helper()
	agent := testJevAgent(t)
	agent.cfg.JevDirectTools = true
	agent.tools = storeLookupServerWith(t, calls, []VocabEntry{
		{ID: "coilysiren's Ase'eed", Name: "coilysiren's Ase'eed"},
		{ID: "wrenhollow's Food Coming Soon", Name: "wrenhollow's Food Coming Soon"},
		{ID: "ada's Limestone", Name: "ada's Limestone"},
	})
	return agent
}

func TestAMessageThatIsOnlyAOneWordStoreNameIsThatStoresShelf(t *testing.T) {
	// The 12-18 and 12-19 messages (COI-5347, traces 5409fde3 and 84580aec), and the
	// spellings a member sends the same follow-up in.
	for _, message := range []string{"What about Ase'eed ?", "what about ase'eed?", "and ase'eed", "Ase'eed", "How about Ase'eed", "<@1234567890123456789> what about Ase'eed ?"} {
		t.Run(message, func(t *testing.T) {
			var calls []map[string]any
			agent := oneWordStoreServer(t, &calls)

			got, ok := directReplyText(agent, confidentTradePick(), message)

			if !ok || len(calls) != 1 || calls[0]["store"] != "Ase'eed" || len(calls[0]) != 1 {
				t.Fatalf("directToolReply = %q, %v, calls %v, want one find_trade(store=Ase'eed)", got, ok, calls)
			}
		})
	}
}

func TestABareNameLeavesEveryOtherMessageAlone(t *testing.T) {
	for _, message := range []string{
		"Ase'eed prices are weird",      // the name inside a sentence
		"what about Ase'eed and Corn",   // more than the name
		"what about limestone",          // an item word, which is no store here
		"what about the weather",        // no store at all
		"what about food coming soon ?", // a multi-word store keeps the existing path
	} {
		t.Run(message, func(t *testing.T) {
			var calls []map[string]any
			agent := oneWordStoreServer(t, &calls)

			if got, ok := directReplyText(agent, confidentTradePick(), message); ok && len(calls) > 0 && calls[0]["store"] == "Ase'eed" {
				t.Fatalf("directToolReply = %q, calls %v: %q was read as the Ase'eed shelf", got, calls, message)
			}
		})
	}
}

func TestAnItemNameStaysTheItemEvenWhenAnOwnerFormEndsInIt(t *testing.T) {
	var calls []map[string]any
	agent := oneWordStoreServer(t, &calls)

	// "Limestone" is an item here and the tail of "ada's Limestone".
	if hit, ok := agent.bareNameHit(context.Background(), "what about limestone"); ok {
		t.Fatalf("bareNameHit = %+v, want none: the item vocabulary holds the word", hit)
	}
}

func TestABareNameBecomesTheToolPickWhateverJevAnswered(t *testing.T) {
	var calls []map[string]any
	agent := oneWordStoreServer(t, &calls)
	decision := RouteDecision{Ran: true, ToolServer: "eco", Tool: "find_trade", ToolProb: 0}
	decision.fellBackTo(RouteFamilyTool, jevFallbackCallFailed)

	agent.routeBareName(context.Background(), &decision, "What about Ase'eed ?")
	server, tool, ok := decision.DirectTool()

	if !ok || server != "eco" || tool != "find_trade" {
		t.Fatalf("DirectTool = %q %q %v, want eco find_trade after a bare store name", server, tool, ok)
	}
}

func TestBareNamesAreTheOneWordTailsOfOwnerForms(t *testing.T) {
	got := bareNames([]VocabEntry{
		{Name: "coilysiren's Ase'eed"},
		{Name: "wrenhollow's Food Coming Soon"},
		{Name: "Recycle Mania"},
		{Name: "ada’s Limestone"},
		{Name: "bo's Ase'eed"},
	})
	if len(got) != 2 || got[0] != "Ase'eed" || got[1] != "Limestone" {
		t.Fatalf("bareNames = %v, want [Ase'eed Limestone]", got)
	}
}
