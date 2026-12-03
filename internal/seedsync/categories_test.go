package seedsync

import (
	"reflect"
	"testing"
)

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
