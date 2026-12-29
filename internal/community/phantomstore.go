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
		return nil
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
