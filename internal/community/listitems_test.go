package community

import (
	"context"
	"reflect"
	"testing"
)

const unknownLine = "Couldn't match that to one Eco item with recorded trades."

func runListed(t *testing.T, message string) ([]string, bool, []map[string]any) {
	t.Helper()
	var got []map[string]any
	agent := testJevAgent(t)
	agent.cfg.JevDirectTools = true
	agent.completions = &noModelCompletions{}
	agent.tools = stagedServer(t, &got)
	replies, ok := agent.directToolReply(context.Background(), confidentPricePick(), message)
	return replies, ok, got
}

// COI-2477: a unique longest match used to answer one item and drop the rest.
func TestAListOfItemsOfUnequalFormLengthAnswersEachOne(t *testing.T) {
	cases := []struct {
		message string
		want    []string
		calls   []map[string]any
	}{
		{
			"price check on Iron Bar, Gold",
			[]string{"Iron Bar.", "Gold Bar."},
			[]map[string]any{{"item": "Iron Bar"}, {"item": "Gold Bar"}},
		},
		{
			"gold bar vs iron",
			[]string{"Gold Bar.", "Iron Bar."},
			[]map[string]any{{"item": "Gold Bar"}, {"item": "Iron Bar"}},
		},
		{
			"price check on Iron Bar, Gold & Copper at au3",
			[]string{"Iron Bar at Advanced 3.", "Gold Bar at Advanced 3.", "Copper Bar at Advanced 3."},
			[]map[string]any{
				{"item": "Iron Bar", "stage": "Advanced 3"},
				{"item": "Gold Bar", "stage": "Advanced 3"},
				{"item": "Copper Bar", "stage": "Advanced 3"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.message, func(t *testing.T) {
			replies, ok, calls := runListed(t, tc.message)
			if !ok || !reflect.DeepEqual(replies, tc.want) {
				t.Fatalf("directToolReply = %q, %v, want %q", replies, ok, tc.want)
			}
			if !reflect.DeepEqual(calls, tc.calls) {
				t.Errorf("price_by_stage calls = %v, want %v", calls, tc.calls)
			}
		})
	}
}

// A second item word with words between it and the first is one item and an
// incidental alias, so the single-item answer COI-2112 required stays.
func TestAnIncidentalAliasInAOneItemMessageStaysOneItem(t *testing.T) {
	for _, message := range []string{
		"how much should I sell iron bar for gold?",
		"what should I pay for a copper bar made from iron and coal",
		"iron bar price at au3",
	} {
		t.Run(message, func(t *testing.T) {
			replies, ok, calls := runListed(t, message)
			if !ok || len(replies) != 1 || len(calls) != 1 {
				t.Fatalf("directToolReply = %q, %v with calls %v, want one reply from one call", replies, ok, calls)
			}
		})
	}
}

func TestAnUnknownNameBesideAKnownOneGetsItsOwnNotFoundLine(t *testing.T) {
	cases := []struct {
		message string
		want    []string
		calls   []map[string]any
	}{
		{
			"Iron Bar & Unobtainium",
			[]string{"Iron Bar.", "unobtainium: " + unknownLine},
			[]map[string]any{{"item": "Iron Bar"}},
		},
		{
			"price check on unobtainium and gold, please",
			[]string{"unobtainium: " + unknownLine, "Gold Bar."},
			[]map[string]any{{"item": "Gold Bar"}},
		},
		{
			"price check on iron, dragon scales at au3",
			[]string{"Iron Bar at Advanced 3.", "dragon scales: " + unknownLine},
			[]map[string]any{{"item": "Iron Bar", "stage": "Advanced 3"}},
		},
		{
			"iron and copper & unobtainium",
			[]string{"Iron Bar.", "Copper Bar.", "unobtainium: " + unknownLine},
			[]map[string]any{{"item": "Iron Bar"}, {"item": "Copper Bar"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.message, func(t *testing.T) {
			replies, ok, calls := runListed(t, tc.message)
			if !ok || !reflect.DeepEqual(replies, tc.want) {
				t.Fatalf("directToolReply = %q, %v, want %q", replies, ok, tc.want)
			}
			if !reflect.DeepEqual(calls, tc.calls) {
				t.Errorf("price_by_stage calls = %v, want %v", calls, tc.calls)
			}
		})
	}
}

// Words after a known item name no second item unless a connector or separator
// joins them and they read as a name, so an ordinary question stays one item.
func TestWordsBesideAKnownItemAreNotAnUnknownItemWithoutAList(t *testing.T) {
	for _, message := range []string{
		"iron bar stats",
		"price check on iron bar please",
		"iron bar and the stage cap",
		"price check on iron bar and 5",
		"iron bar, what is it worth",
		"iron bar and a b c d",
	} {
		t.Run(message, func(t *testing.T) {
			replies, ok, calls := runListed(t, message)
			if !ok || len(replies) != 1 || len(calls) != 1 {
				t.Fatalf("directToolReply = %q, %v with calls %v, want the one item only", replies, ok, calls)
			}
		})
	}
}

// Past the cap the turn goes to the model, since an answer for some of the
// items is the partial this record is about.
func TestAListPastTheItemCapDeclines(t *testing.T) {
	defer func(was int) { maxDirectItems = was }(maxDirectItems)
	maxDirectItems = 2
	replies, ok, calls := runListed(t, "iron bar, gold & unobtainium")
	if ok || len(calls) != 0 {
		t.Fatalf("directToolReply = %q, %v with calls %v, want a decline and no calls", replies, ok, calls)
	}
}
