package community

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// impliesRest says the reply holds the whole list or that the rest is hidden.
var impliesRest = regexp.MustCompile(
	`(?i)(?:\bnot|n['’]t)\s+(?:been\s+)?(?:shown|listed|displayed|included|returned)\b` +
		`|\b(?:omitted|left out|cut off|made the cut)\b` +
		`|\b\d+\s+of\s+\d+\b[^.\n]{0,20}\b(?:shown|listed|displayed)\b` +
		`|\bonly\s+(?:these|those)\b|\bonly\s+(?:the\s+)?(?:two|three|four|five|\d+)\s+(?:items?|lines?|listings?)\b` +
		`|\btop[- ]\d+\b|\bnothing\s+else\b|\bthat(?:['’]s|\s+is)\s+(?:all|everything)\b` +
		`|\b(?:to see|ask for)\s+the\s+(?:rest|others|remaining)\b`,
)

// wholeListRequest and subsetRequest tell a member who asked for everything from one
// who asked for a few. A request holding both words is a subset.
var (
	wholeListRequest = regexp.MustCompile(`(?i)\b(?:every|all|whole|full|entire|complete|everything)\b`)
	subsetRequest    = regexp.MustCompile(
		`(?i)\b(?:top|main|first|few|some|cheapest|priciest|best|biggest|largest|most|just|only|highlights?)\b`)
)

// lineCost is what one shelf row costs as a reply line, separators included.
func lineCost(name string, row map[string]any) int {
	currency, _ := row["currency"].(string)
	return runeLen(name) + runeLen(currency) + len(fmt.Sprint(row["quantity"])) + len(fmt.Sprint(row["price"])) + 8
}

// shelfSides collects the item names of one find_trade shelf view per side, with the
// shelf's own "N of M" shown counts. A shelf the tool itself cut reports shown < total.
func shelfSides(executed []ExecutedTool) (sides map[string]map[string]int, cutByTool bool) {
	sides = map[string]map[string]int{}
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
				rows, _ := doc[side].([]any)
				for _, row := range rows {
					fields, _ := row.(map[string]any)
					if name, _ := fields["item"].(string); name != "" {
						if sides[side] == nil {
							sides[side] = map[string]int{}
						}
						sides[side][strings.ToLower(plainName(name))] = lineCost(name, fields)
					}
				}
				var shown, total int
				text, _ := doc[side+"Shown"].(string)
				if n, _ := fmt.Sscanf(text, "%d of %d", &shown, &total); n == 2 && shown < total {
					cutByTool = true
				}
			}
		}
	}
	return sides, cutByTool
}

// partialListRefusal refuses a part-named whole shelf claiming all, or hiding the rest.
// COI-6354, docs/sirens-echo-partial-list.md.
func partialListRefusal(reply, request string, executed []ExecutedTool) error {
	if !wholeListRequest.MatchString(request) || subsetRequest.MatchString(request) ||
		!impliesRest.MatchString(reply) {
		return nil
	}
	for _, call := range executed {
		if call.Truncated {
			return nil
		}
	}
	sides, cutByTool := shelfSides(executed)
	if cutByTool {
		return nil
	}
	lowered := strings.ToLower(reply)
	missing, cost := 0, 0
	for _, items := range sides {
		named := 0
		for item := range items {
			if strings.Contains(lowered, item) {
				named++
			}
		}
		// A side the reply never touches is a side the member did not get asked about.
		if named == 0 {
			continue
		}
		for item, lineRunes := range items {
			if !strings.Contains(lowered, item) {
				missing++
				cost += lineRunes
			}
		}
	}
	if missing < 1 {
		return nil
	}
	// The rows' own rendered cost, so the fit test adds no new size cap.
	if runeLen(reply)+cost > max(1800-receiptRunes(executed), 400) {
		return nil
	}
	return checkRefusal{
		rule: replyCheckPartialList,
		reason: fmt.Sprintf(
			"model named part of a whole list and said the rest was hidden or absent, "+
				"but the result held %d more items and they fit", missing),
	}
}
