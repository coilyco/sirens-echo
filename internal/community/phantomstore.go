package community

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// absentStoreClaim: a reply saying a quoted store does not exist, with or without
// "name", "named" or "called" before the quote (COI-6399).
var absentStoreClaim = regexp.MustCompile(
	`(?i)\bstore(?:\s+(?:name|named|called))?\s+["“` + "`" + `]([^"”` + "`" + `\n]{2,80})["”` + "`" + `]\s+(?:does\s+not|doesn['’]t|did\s+not|didn['’]t)\s+exist` +
		`|\bno\s+store\s+(?:is\s+)?(?:named|called)\s+["“` + "`" + `]([^"”` + "`" + `\n]{2,80})["”` + "`" + `]`,
)

// blamedInputClaim: a reply putting the miss on what the member typed or meant.
var blamedInputClaim = regexp.MustCompile(
	`(?i)\byou\s+typed\b|\byour\s+(?:spelling|input)\b` +
		`|\b(?:does\s+not|doesn['’]t)\s+match\s+exactly\b|\byou\s+mean(?:t)?\b`,
)

// blamedInputMarker lets the retry prompt tell the two refusals apart.
const blamedInputMarker = "model blamed the member's input"

// foldName keeps letters and digits, so a possessive never splits two spellings.
func foldName(text string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(text) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// phantomStoreRefusal refuses "store X does not exist" for an X the member never wrote
// while a shelf was read. COI-6355, docs/sirens-echo-partial-list.md.
func phantomStoreRefusal(reply, member string, executed []ExecutedTool) error {
	claim := absentStoreClaim.FindStringSubmatch(reply)
	if claim == nil {
		return blamedInputRefusal(reply, member, executed)
	}
	name := strings.TrimSpace(claim[1] + claim[2])
	folded := foldName(name)
	if folded == "" || strings.Contains(foldName(member), folded) {
		return nil
	}
	if !shelfWasRead(executed) {
		return nil
	}
	return checkRefusal{
		rule: replyCheckPhantomStore,
		reason: fmt.Sprintf(
			"model told the member store %q does not exist, a name they never wrote, "+
				"while a store shelf was read", name),
	}
}

// blamedInputRefusal refuses "you typed" style blame when the member wrote the
// store the shelf returned. Docs: sirens-echo-partial-list.md.
func blamedInputRefusal(reply, member string, executed []ExecutedTool) error {
	phrase := blamedInputClaim.FindString(reply)
	if phrase == "" {
		return nil
	}
	for _, store := range shelfStores(executed) {
		if memberWrote(member, store) {
			return checkRefusal{
				rule: replyCheckPhantomStore,
				reason: fmt.Sprintf(
					"%s (%q) although they wrote the store %q the shelf read returned",
					blamedInputMarker, phrase, store),
			}
		}
	}
	return nil
}

// blamedInput is true for a refusal blamedInputRefusal made.
func blamedInput(err error) bool {
	return strings.Contains(err.Error(), blamedInputMarker)
}

// memberWrote is true when the member's text holds the store name whole, or its
// owner handle as a word of its own, so "itemyourock17" does not count as yourock17.
func memberWrote(member, store string) bool {
	if folded := foldName(store); folded != "" && strings.Contains(foldName(member), folded) {
		return true
	}
	handle, _, found := strings.Cut(strings.ReplaceAll(store, "’", "'"), "'s ")
	handle = foldName(handle)
	if !found || handle == "" {
		return false
	}
	for _, word := range strings.Fields(strings.ReplaceAll(member, "’", "'")) {
		if foldName(strings.TrimSuffix(strings.ToLower(word), "'s")) == handle {
			return true
		}
	}
	return false
}

// shelfStores lists the store names a find_trade result returned in byStore.
func shelfStores(executed []ExecutedTool) []string {
	var names []string
	for _, call := range executed {
		if call.Original != "find_trade" {
			continue
		}
		for _, line := range strings.Split(call.Result, "\n") {
			var doc struct {
				ByStore []struct {
					Store string `json:"store"`
				} `json:"byStore"`
			}
			if json.Unmarshal([]byte(strings.TrimSpace(line)), &doc) != nil {
				continue
			}
			for _, row := range doc.ByStore {
				if row.Store != "" {
					names = append(names, row.Store)
				}
			}
		}
	}
	return names
}

// shelfWasRead is true when a find_trade result holds shelf rows, so the store exists.
func shelfWasRead(executed []ExecutedTool) bool {
	for _, call := range executed {
		if call.Original != "find_trade" {
			continue
		}
		for _, line := range strings.Split(call.Result, "\n") {
			var doc map[string]any
			if json.Unmarshal([]byte(strings.TrimSpace(line)), &doc) != nil {
				continue
			}
			for _, side := range []string{"forSale", "wanted"} {
				if rows, _ := doc[side].([]any); len(rows) > 0 {
					return true
				}
			}
		}
	}
	return false
}
