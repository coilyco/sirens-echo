package community

import (
	"fmt"
	"regexp"
	"strings"
)

// omissionClaim says part of what the lookup returned is not in the reply.
var omissionClaim = regexp.MustCompile(
	`(?i)(?:\bnot|n['’]t)\s+(?:been\s+)?(?:shown|listed|displayed|included|returned)\b` +
		`|\b(?:omitted|left out|cut off)\b`,
)

// partialListRefusal refuses "the rest is not shown" over a whole result when listing it
// would have fitted. COI-6354, docs/sirens-echo-partial-list.md.
func partialListRefusal(reply string, executed []ExecutedTool) error {
	if !omissionClaim.MatchString(reply) {
		return nil
	}
	for _, call := range executed {
		if call.Truncated {
			return nil
		}
	}
	items := map[string]struct{}{}
	for _, offer := range stockOffers(executed).offers {
		items[offer.item] = struct{}{}
	}
	lowered := strings.ToLower(reply)
	listed := 0
	for item := range items {
		if strings.Contains(lowered, item) {
			listed++
		}
	}
	missing := len(items) - listed
	if missing < 1 {
		return nil
	}
	// The reply's own cost per listed item, so the test needs no new size cap.
	used := runeLen(reply)
	perItem := used / max(listed, 1)
	if used+missing*perItem > max(1800-receiptRunes(executed), 400) {
		return nil
	}
	return checkRefusal{
		rule: replyCheckPartialList,
		reason: fmt.Sprintf(
			"model said part of the list is not shown, but the result held %d more items and they fit",
			missing),
	}
}
