package seedsync

import (
	"reflect"
	"testing"
)

const requestPost = `<@1> I request from your business the following stocks, per the production inventory

_a note in italics_

- 1,000 iron nails
- 25 ceramic tile
- clean water

inventory is taken daily ish`

var testItems = []Item{
	{ID: "i-nails", Name: "Iron Nails"},
	{ID: "i-tiles", Name: "Ceramic Tiles"},
	{ID: "i-water", Name: "Clean Water (750ml)"},
}

func count(n int) *int { return &n }

func TestParseRequestReadsEachBulletWithItsQuantity(t *testing.T) {
	t.Parallel()
	lines, ok := ParseRequest(requestPost)
	want := []Line{
		{Text: "1,000 iron nails", Item: "iron nails", Quantity: count(1000)},
		{Text: "25 ceramic tile", Item: "ceramic tile", Quantity: count(25)},
		{Text: "clean water", Item: "clean water"},
	}
	if !ok || !reflect.DeepEqual(lines, want) {
		t.Fatalf("lines = %+v, ok = %v", lines, ok)
	}
	if _, ok := ParseRequest("- 5 iron nails, anyone?"); ok {
		t.Fatal("a bullet without the request phrase read as a request")
	}
}

func TestMatchItemReadsThroughPluralsAndABracketedSize(t *testing.T) {
	t.Parallel()
	for asked, want := range map[string]string{
		"ceramic tile": "i-tiles", "clean water": "i-water", "iron nail": "i-nails", "gold bar": "",
	} {
		if got, _ := MatchItem(asked, testItems); got.ID != want {
			t.Errorf("MatchItem(%q) = %q, want %q", asked, got.ID, want)
		}
	}
	twins := []Item{{ID: "a", Name: "Water (1l)"}, {ID: "b", Name: "Water (2l)"}}
	if _, ok := MatchItem("water", twins); ok {
		t.Error("two candidates matched")
	}
}

// The keys already in the ledger were written by this rule, so it cannot move.
func TestItemKeyIsStable(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"👥 Clean Water (750ml)": "clean water", "Berries": "berry", "Tomatoes": "tomato",
		"Glass": "glass", "Iron Nails": "iron nail", "T-Shirts": "t-shirt",
	} {
		if got := ItemKey(name); got != want {
			t.Errorf("ItemKey(%q) = %q, want %q", name, got, want)
		}
	}
}

func ask(bullets ...string) []Post {
	content := "I request from your business"
	for _, line := range bullets {
		content += "\n" + line
	}
	lines, _ := ParseRequest(content)
	return []Post{{ID: "m1", Business: "Rei Industries", Date: "2026-12-02", Lines: lines}}
}

func held(edit func(*Row)) []Row {
	row := Row{ID: "r1", Key: "m1:iron nail", Text: "400 iron nails", ItemID: "i-nails"}
	if edit != nil {
		edit(&row)
	}
	return []Row{row}
}

func TestPlanRequestsCreatesOnceAndKeepsAHandFix(t *testing.T) {
	t.Parallel()
	first := PlanRequests(ask("- 400 iron nails"), testItems, nil)
	if len(first.Create) != 1 || first.Create[0].Key != "m1:iron nail" || first.Create[0].ItemID != "i-nails" {
		t.Fatalf("first read = %+v", first)
	}
	for name, rows := range map[string][]Row{
		"unchanged": held(nil), "hand fixed": held(func(r *Row) { r.ItemID = "i-other" }),
	} {
		plan := PlanRequests(ask("- 400 iron nails"), testItems, rows)
		if len(plan.Create)+len(plan.Update)+len(plan.Ignore) != 0 {
			t.Errorf("%s row was rewritten: %+v", name, plan)
		}
	}
}

func TestPlanRequestsFollowsAnEditToThePost(t *testing.T) {
	t.Parallel()
	edited := PlanRequests(ask("- 500 iron nails"), testItems, held(nil))
	if len(edited.Update) != 1 || !edited.Update[0].Relined || *edited.Update[0].Quantity != 500 {
		t.Fatalf("edited = %+v", edited)
	}
	removed := PlanRequests(ask("- 25 ceramic tile"), testItems, held(nil))
	if !reflect.DeepEqual(removed.Ignore, []string{"r1"}) {
		t.Fatalf("removed = %+v", removed)
	}
}

func TestPlanRequestsCountsAnUnmatchedLineAndFillsItLater(t *testing.T) {
	t.Parallel()
	plan := PlanRequests(ask("- 4 gold bars"), testItems, nil)
	if plan.Unmatched != 1 || plan.Create[0].ItemID != "" {
		t.Fatalf("plan = %+v", plan)
	}
	later := PlanRequests(ask("- 4 gold bars"),
		append([]Item{{ID: "i-gold", Name: "Gold Bar"}}, testItems...),
		held(func(r *Row) { r.Key, r.Text, r.ItemID = "m1:gold bar", "4 gold bars", "" }))
	if !reflect.DeepEqual(later.Update, []Edit{{ID: "r1", ItemID: "i-gold"}}) {
		t.Fatalf("later = %+v", later)
	}
}

func TestPlanRequestsKeepsTwoLinesForOneItemApart(t *testing.T) {
	t.Parallel()
	plan := PlanRequests(ask("- 1 iron nail", "- 2 iron nails"), testItems, nil)
	if len(plan.Create) != 2 || plan.Create[1].Key != "m1:iron nail#2" {
		t.Fatalf("plan = %+v", plan)
	}
}

var testCategories = []Category{
	{ID: "c-metals", Name: "Metals", ForumTag: "category:metals"},
	{ID: "c-machines", Name: "Machines", ForumTag: "categories:machines"},
	{ID: "c-old", Name: "Mining", ForumTag: "category:mining", Status: "retired"},
}

func TestPlanCategoriesSetsExactlyTheTags(t *testing.T) {
	t.Parallel()
	businesses := []Business{{ID: "b1", Name: "Mage Systems", ThreadID: "t1", CategoryIDs: []string{"c-old"}}}
	tagged := []Thread{{ID: "t1", Name: "Mage Systems", Tags: []string{
		"category:metals", "categories:machines", "category:mining", "category:glass", "event",
	}}}
	plan := PlanCategories(tagged, businesses, testCategories)
	if len(plan.Changes) != 1 || !reflect.DeepEqual(plan.Changes[0].CategoryIDs, []string{"c-metals", "c-machines"}) {
		t.Fatalf("changes = %+v", plan.Changes)
	}
	if !reflect.DeepEqual(plan.UnmatchedTags, []string{"category:glass", "category:mining"}) {
		t.Fatalf("unmatched tags = %v", plan.UnmatchedTags)
	}
}

func TestPlanCategoriesNeverEmptiesOrCreatesARow(t *testing.T) {
	t.Parallel()
	businesses := []Business{{ID: "b1", Name: "Mage Systems", CategoryIDs: []string{"c-metals"}}}
	for name, thread := range map[string]Thread{
		"untagged":        {ID: "t1", Name: "Mage Systems"},
		"unmapped tag":    {ID: "t1", Name: "Mage Systems", Tags: []string{"category:glass"}},
		"already exact":   {ID: "t1", Name: "mage systems", Tags: []string{"category:metals"}},
		"no business row": {ID: "t9", Name: "Nobody", Tags: []string{"category:metals"}},
	} {
		if plan := PlanCategories([]Thread{thread}, businesses, testCategories); len(plan.Changes) != 0 {
			t.Errorf("%s changed a row: %+v", name, plan.Changes)
		}
	}
}
