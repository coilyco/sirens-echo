// Package seedsync reads a Discord forum of businesses into the SEED Notion
// workspace: request posts and category tags. See docs/sirens-echo-seed.md.
package seedsync

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// SyncKey marks the ledger's own freshness row, which no page lists.
const SyncKey = "last-sync"

var (
	trigger     = regexp.MustCompile(`(?i)i request from your business`)
	bullet      = regexp.MustCompile(`^[\s\p{Zs}]*[-*•][\s\p{Zs}]+(.+?)[\s\p{Zs}]*$`)
	counted     = regexp.MustCompile(`(?i)^(\d[\d,]*)[\s\p{Zs}]*x?[\s\p{Zs}]+(.+)$`)
	bracketed   = regexp.MustCompile(`\([^)]*\)`)
	categoryTag = regexp.MustCompile(`(?i)^(?:category|categories):\s*`)
)

// Item is one row of the Items database.
type Item struct{ ID, Name string }

// Line is one bulleted ask. Quantity is nil when the line names none.
type Line struct {
	Text     string
	Item     string
	Quantity *int
}

// Post is one request post.
type Post struct {
	ID, Business, Date string
	Lines              []Line
}

// Row is a ledger row as Notion holds it now.
type Row struct {
	ID, Key, Text, ItemID string
	Ignore                bool
}

// NewRow is a ledger row to create.
type NewRow struct {
	Key, Text, Business, Date, ItemID string
	Quantity                          *int
}

// Edit rewrites a row. Without Relined only the item is filled in.
type Edit struct {
	ID, Text, ItemID string
	Quantity         *int
	Relined          bool
}

// RequestPlan is every ledger write one read of the forum calls for.
type RequestPlan struct {
	Create    []NewRow
	Update    []Edit
	Ignore    []string
	Unmatched int
}

func singular(word string) string {
	switch {
	case strings.HasSuffix(word, "ies"):
		return strings.TrimSuffix(word, "ies") + "y"
	case strings.HasSuffix(word, "oes"):
		return strings.TrimSuffix(word, "es")
	case strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss"):
		return strings.TrimSuffix(word, "s")
	}
	return word
}

// ItemKey reads "Clean Water (750ml)" and "clean water" as one item.
func ItemKey(name string) string {
	bare := bracketed.ReplaceAllString(strings.ToLower(name), " ")
	words := strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsSpace(r) || r == '-' {
			return r
		}
		return ' '
	}, bare))
	if len(words) == 0 {
		return ""
	}
	words[len(words)-1] = singular(words[len(words)-1])
	return strings.Join(words, " ")
}

// MatchItem is the one item a line names. Two candidates is none.
func MatchItem(asked string, items []Item) (Item, bool) {
	exact := strings.ToLower(strings.TrimSpace(asked))
	for _, item := range items {
		if strings.ToLower(item.Name) == exact {
			return item, true
		}
	}
	key := ItemKey(asked)
	var near []Item
	for _, item := range items {
		if ItemKey(item.Name) == key {
			near = append(near, item)
		}
	}
	if len(near) != 1 {
		return Item{}, false
	}
	return near[0], true
}

// ParseRequest reads the bulleted lines under the request phrase. The bool is
// false for any other message.
func ParseRequest(content string) ([]Line, bool) {
	at := trigger.FindStringIndex(content)
	if at == nil {
		return nil, false
	}
	var lines []Line
	for _, raw := range strings.Split(content[at[0]:], "\n")[1:] {
		found := bullet.FindStringSubmatch(raw)
		if found == nil {
			continue
		}
		line := Line{Text: found[1], Item: found[1]}
		if parts := counted.FindStringSubmatch(line.Text); parts != nil {
			if n, err := strconv.Atoi(strings.ReplaceAll(parts[1], ",", "")); err == nil {
				line.Quantity, line.Item = &n, parts[2]
			}
		}
		lines = append(lines, line)
	}
	return lines, true
}

// keys gives each line a key that survives an edit to its quantity.
func keys(post Post) []string {
	seen := map[string]int{}
	out := make([]string, len(post.Lines))
	for i, line := range post.Lines {
		base := post.ID + ":" + ItemKey(line.Item)
		seen[base]++
		out[i] = base
		if seen[base] > 1 {
			out[i] += "#" + strconv.Itoa(seen[base])
		}
	}
	return out
}

// PlanRequests rewrites a row only when its source line changed, so a hand fix
// to Item or Quantity stays. A line edited out of its post is ignored.
func PlanRequests(posts []Post, items []Item, existing []Row) RequestPlan {
	known := map[string]Row{}
	for _, row := range existing {
		known[row.Key] = row
	}
	var plan RequestPlan
	seen, read := map[string]bool{}, map[string]bool{}
	for _, post := range posts {
		read[post.ID] = true
		for i, key := range keys(post) {
			line := post.Lines[i]
			seen[key] = true
			item, matched := MatchItem(line.Item, items)
			row, held := known[key]
			if !matched && row.ItemID == "" {
				plan.Unmatched++
			}
			switch {
			case !held:
				plan.Create = append(plan.Create, NewRow{
					Key: key, Text: line.Text, Quantity: line.Quantity,
					ItemID: item.ID, Business: post.Business, Date: post.Date,
				})
			case row.Text != line.Text:
				plan.Update = append(plan.Update, Edit{
					ID: row.ID, Relined: true, Text: line.Text,
					Quantity: line.Quantity, ItemID: item.ID,
				})
			case row.ItemID == "" && matched:
				plan.Update = append(plan.Update, Edit{ID: row.ID, ItemID: item.ID})
			}
		}
	}
	for _, row := range existing {
		source, _, _ := strings.Cut(row.Key, ":")
		if !row.Ignore && read[source] && !seen[row.Key] {
			plan.Ignore = append(plan.Ignore, row.ID)
		}
	}
	return plan
}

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
