package community

import (
	"fmt"
	"regexp"
	"strings"
)

// absentStoreClaim: a reply saying a quoted store does not exist.
var absentStoreClaim = regexp.MustCompile(
	`(?i)\bstore\s+["“` + "`" + `]([^"”` + "`" + `\n]{2,80})["”` + "`" + `]\s+(?:does\s+not|doesn['’]t|did\s+not|didn['’]t)\s+exist` +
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
	if sides, _ := shelfSides(executed); len(sides) == 0 {
		return nil
	}
	return checkRefusal{
		rule: replyCheckPhantomStore,
		reason: fmt.Sprintf(
			"model told the member store %q does not exist, a name they never wrote, "+
				"while a store shelf was read", name),
	}
}
