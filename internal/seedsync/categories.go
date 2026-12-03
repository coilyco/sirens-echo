// Package seedsync reads a Discord forum of businesses into the SEED Notion
// workspace as category tags. See docs/sirens-echo-seed.md.
package seedsync

import (
	"regexp"
	"sort"
	"strings"
)

var categoryTag = regexp.MustCompile(`(?i)^(?:category|categories):\s*`)

// Thread is one forum post with its tag names.
type Thread struct {
	ID, Name string
	Tags     []string
}

// Category is one Industries row.
type Category struct{ ID, Name, ForumTag, Status string }

// Business is one Businesses row.
type Business struct {
	ID, Name, ThreadID string
	CategoryIDs        []string
}

// CategoryChange sets one business to exactly these categories.
type CategoryChange struct {
	ID, Name    string
	CategoryIDs []string
	Categories  []string
}

// CategoryPlan is the writes, and everything that matched no row.
type CategoryPlan struct {
	Changes          []CategoryChange
	UnmatchedTags    []string
	UnmatchedThreads []Thread
}

// MatchCategory maps a tag to the row whose Forum tag it is, else whose name
// follows the prefix. A retired row takes none.
func MatchCategory(tag string, categories []Category) (Category, bool) {
	wanted := strings.ToLower(strings.TrimSpace(tag))
	bare := categoryTag.ReplaceAllString(wanted, "")
	var byName *Category
	for i, row := range categories {
		if row.Status == "retired" {
			continue
		}
		if strings.ToLower(strings.TrimSpace(row.ForumTag)) == wanted {
			return row, true
		}
		if byName == nil && strings.ToLower(strings.TrimSpace(row.Name)) == bare {
			byName = &categories[i]
		}
	}
	if byName == nil {
		return Category{}, false
	}
	return *byName, true
}

// BusinessFor is the row linking the post, else the one sharing its name.
func BusinessFor(thread Thread, businesses []Business) (Business, bool) {
	for _, row := range businesses {
		if row.ThreadID == thread.ID {
			return row, true
		}
	}
	name := strings.ToLower(strings.TrimSpace(thread.Name))
	for _, row := range businesses {
		if strings.ToLower(strings.TrimSpace(row.Name)) == name {
			return row, true
		}
	}
	return Business{}, false
}

func sameSet(a, b []string) bool {
	held := map[string]bool{}
	for _, id := range b {
		held[id] = true
	}
	if len(a) != len(held) {
		return false
	}
	for _, id := range a {
		if !held[id] {
			return false
		}
	}
	return true
}

// PlanCategories gives each tagged business exactly its tags. A post with no
// mapping tag leaves its business alone, so a missing tag never empties a row.
func PlanCategories(threads []Thread, businesses []Business, categories []Category) CategoryPlan {
	var plan CategoryPlan
	unmatched := map[string]bool{}
	for _, thread := range threads {
		var tags []string
		for _, name := range thread.Tags {
			if categoryTag.MatchString(name) {
				tags = append(tags, name)
			}
		}
		if len(tags) == 0 {
			continue
		}
		var ids, names []string
		taken := map[string]bool{}
		for _, tag := range tags {
			row, ok := MatchCategory(tag, categories)
			switch {
			case !ok:
				unmatched[tag] = true
			case !taken[row.ID]:
				taken[row.ID] = true
				ids, names = append(ids, row.ID), append(names, row.Name)
			}
		}
		business, ok := BusinessFor(thread, businesses)
		if !ok {
			plan.UnmatchedThreads = append(plan.UnmatchedThreads, thread)
			continue
		}
		if len(ids) == 0 || sameSet(ids, business.CategoryIDs) {
			continue
		}
		plan.Changes = append(plan.Changes, CategoryChange{
			ID: business.ID, Name: business.Name, CategoryIDs: ids, Categories: names,
		})
	}
	for tag := range unmatched {
		plan.UnmatchedTags = append(plan.UnmatchedTags, tag)
	}
	sort.Strings(plan.UnmatchedTags)
	return plan
}
