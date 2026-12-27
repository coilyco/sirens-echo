package community

import (
	"encoding/json"
	"regexp"
	"strings"
)

// categoryAbsenceClaim says nothing else is stocked, or that the named items are
// all there is: what a one-word find_trade filter cannot back.
var categoryAbsenceClaim = regexp.MustCompile(
	`(?i)\b(?:no|nothing|none|not|isn['’]t|aren['’]t|doesn['’]t|don['’]t)\b[^.!?\n]{0,60}` +
		`\b(?:listed|for sale|stocked|in stock|available|sold|on the shel(?:f|ves)|on offer|offered)\b` +
		`|\bno other\b[^.!?\n]{0,40}\b(?:food|items?|offers?|listings?|goods)\b` +
		`|\bnothing else\b` +
		`|\bthe only (?:one|item|food|thing|option|choice)s?\b` +
		`|\bonly (?:\w+ ){0,3}(?:one|two|three|four|[1-4])\b` +
		`|\bthere (?:are|is) (?:only |just )?(?:one|two|three|four|[1-4]) (?:\w+ ){0,3}(?:items?|offers?|listings?|options?)\b` +
		`|\b(?:one|two|three|four|[1-4]) (?:\w+ ){0,2}(?:items?|offers?|listings?)\b[^.!?\n]{0,30}` +
		`\b(?:for sale|stocked|listed|available|in stock|on offer)\b` +
		`|\bthat(?:['’]s| is) (?:all|everything|the (?:full|whole|only))\b` +
		`|\bthe only\b[^.!?\n]{0,50}\b(?:for sale|listed|stocked|available|in stock|on offer)\b` +
		`|\bonly\b[^.!?\n]{0,60}\b(?:are|is)\s+(?:currently\s+)?(?:for sale|listed|stocked|available|in stock|on offer)\b`,
)

// singleNameFilteredRead is a turn whose whole stock read was one find_trade item
// filter matching several items: a name match, never a category. See the grounding doc.
func singleNameFilteredRead(executed []ExecutedTool) bool {
	filters := map[string]struct{}{}
	for _, call := range executed {
		if call.Original != "find_trade" || call.Outcome != ToolOutcomeOK {
			continue
		}
		var arguments map[string]any
		if json.Unmarshal([]byte(call.Arguments), &arguments) != nil {
			return false
		}
		if store, _ := arguments["store"].(string); strings.TrimSpace(store) != "" {
			return false
		}
		item, _ := arguments["item"].(string)
		if strings.TrimSpace(item) == "" {
			return false
		}
		filters[strings.ToLower(strings.TrimSpace(item))] = struct{}{}
	}
	if len(filters) != 1 {
		return false
	}
	matched := map[string]struct{}{}
	for _, offer := range stockOffers(executed).offers {
		matched[offer.item] = struct{}{}
	}
	return len(matched) > 1
}

// categoryAbsenceRefusal refuses an absence or "that is all" claim made from
// one name-filtered find_trade. COI-6095.
func categoryAbsenceRefusal(reply string, executed []ExecutedTool) error {
	if !singleNameFilteredRead(executed) || !categoryAbsenceClaim.MatchString(reply) {
		return nil
	}
	return checkRefusal{
		rule:   replyCheckCategoryAbsence,
		reason: "model said a category is absent or complete from one find_trade item-name filter",
	}
}
