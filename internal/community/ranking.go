package community

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	ordinalClaim = regexp.MustCompile(
		`\b(second|third|fourth|fifth|2nd|3rd|4th|5th)[- ](?:biggest|largest|widest|most)\b`)
	rankHeading = regexp.MustCompile(
		`\b(?:biggest|largest|top|widest|most)\b[^\n]*\b(?:sellers?|stores?|shops?|suppliers?|vendors?)\b`)
	listEntry  = regexp.MustCompile(`^\s*(?:[-*+•]|\d+[.)])\s+`)
	itemsCount = regexp.MustCompile(`\b(\d+)\s+(?:different\s+)?(?:food\s+)?items?\b`)
	pricedLine = regexp.MustCompile(
		`(?i)(\d+(?:\.\d+)?)\s+(Nettyrium|[a-z]+ Credit)\b`)
	serverWide = regexp.MustCompile(
		`\b(?:on|across|in)\s+(?:the|this)\s+server\b|\bserver[- ]wide\b|\bacross\s+(?:all\s+)?(?:the\s+)?stores\b`)
)

var ordinalRank = map[string]int{
	"second": 2, "2nd": 2, "third": 3, "3rd": 3, "fourth": 4, "4th": 4, "fifth": 5, "5th": 5,
}

// rankSpan is where a store sits in a count ordering, ties included.
func rankSpan(rows []storeCount, count func(storeCount) int, named map[string]bool) (int, int, bool) {
	lowest, highest, found := 0, 0, false
	for _, row := range rows {
		if !named[row.store] {
			continue
		}
		above, level := 0, 0
		for _, other := range rows {
			switch {
			case count(other) > count(row):
				above++
			case count(other) == count(row):
				level++
			}
		}
		if !found || above+1 < lowest {
			lowest = above + 1
		}
		if !found || above+level > highest {
			highest = above + level
		}
		found = true
	}
	return lowest, highest, found
}

// rankingRefusal refuses an ordinal, ranked list or cheapest claim that byStore
// or the reply's own priced lines contradict (COI-6173).
func rankingRefusal(reply string, executed []ExecutedTool) error {
	read := readTrade(executed)
	var stores []string
	for _, row := range read.byStore {
		stores = append(stores, row.store)
	}
	for _, raw := range claimSentenceBreak.Split(reply, -1) {
		sentence := strings.ToLower(markup.Replace(raw))
		if reason, rule := ordinalMismatch(sentence, raw, read, stores); reason != "" {
			return checkRefusal{rule: rule, reason: reason}
		}
		if !categoryScope.MatchString(sentence) {
			continue
		}
		if reason := ownListPriceMismatch(sentence, reply); reason != "" {
			return checkRefusal{rule: replyCheckRanking, reason: reason}
		}
	}
	if reason := rankedListMismatch(reply, read, stores); reason != "" {
		return checkRefusal{rule: replyCheckRanking, reason: reason}
	}
	return nil
}

func ordinalMismatch(sentence, raw string, read tradeRead, stores []string) (string, string) {
	match := ordinalClaim.FindStringSubmatch(sentence)
	if match == nil {
		return "", ""
	}
	named := storesNamed(sentence, stores)
	if !read.hasCount {
		if possessive.MatchString(raw) {
			return "model ranked a store by items with no find_trade byStore count behind it",
				replyCheckSuperlativeUnsourced
		}
		return "", ""
	}
	if len(named) == 0 {
		return "", ""
	}
	wanted := buyingWords.MatchString(sentence)
	count := func(row storeCount) int {
		if wanted {
			return row.wanted
		}
		return row.forSale
	}
	lowest, highest, _ := rankSpan(read.byStore, count, named)
	if n := ordinalRank[match[1]]; n < lowest || n > highest {
		return fmt.Sprintf("model ranked a store %s but byStore puts it at %d to %d",
			match[1], lowest, highest), replyCheckRanking
	}
	return "", ""
}

// rankedListMismatch holds a "biggest sellers" list to byStore: own counts, in
// descending order, with no larger store left out.
func rankedListMismatch(reply string, read tradeRead, stores []string) string {
	if !read.hasCount {
		return ""
	}
	lines := strings.Split(reply, "\n")
	for at, line := range lines {
		if !rankHeading.MatchString(strings.ToLower(markup.Replace(line))) || itemsCount.MatchString(line) {
			continue
		}
		listed := map[string]bool{}
		previous, least := -1, -1
		entries := 0
		for _, entry := range lines[at+1:] {
			if !listEntry.MatchString(entry) {
				break
			}
			text := strings.ToLower(markup.Replace(entry))
			counted := itemsCount.FindStringSubmatch(text)
			named := storesNamed(text, stores)
			if counted == nil || len(named) == 0 {
				return ""
			}
			n, _ := strconv.Atoi(counted[1])
			own := false
			for _, row := range read.byStore {
				if named[row.store] && row.forSale == n {
					own, listed[row.store] = true, true
				}
			}
			if !own {
				return "model listed a store with an item count byStore does not give it"
			}
			if previous >= 0 && n > previous {
				return "model ranked a store with more items below one with fewer"
			}
			previous, entries = n, entries+1
			if least < 0 || n < least {
				least = n
			}
		}
		if entries < 2 {
			continue
		}
		for _, row := range read.byStore {
			if row.forSale > least && !listed[row.store] {
				return "model left a larger store out of a biggest-sellers list"
			}
		}
	}
	return ""
}

// ownListPriceMismatch holds a category claim ("cheapest food ... 0.22") to the
// priced lines in the reply. A per-row "cheapest 0.2 at <store>" is not one.
func ownListPriceMismatch(sentence, reply string) string {
	low := lowPrice.MatchString(sentence)
	if !low && !highPrice.MatchString(sentence) {
		return ""
	}
	claim := pricedLine.FindStringSubmatch(sentence)
	if claim == nil {
		return ""
	}
	claimed, _ := strconv.ParseFloat(claim[1], 64)
	for _, line := range strings.Split(strings.ToLower(markup.Replace(reply)), "\n") {
		if lowPrice.MatchString(line) || highPrice.MatchString(line) {
			continue
		}
		for _, priced := range pricedLine.FindAllStringSubmatch(line, -1) {
			value, _ := strconv.ParseFloat(priced[1], 64)
			if strings.EqualFold(priced[2], claim[2]) && better(low, value, claimed) {
				return fmt.Sprintf("model called %s the %s but its own list has %s",
					claim[1], map[bool]string{true: "cheapest", false: "highest price"}[low], priced[1])
			}
		}
	}
	return ""
}

// serverWideScopeRefusal refuses a server-wide question answered only from
// store-filtered find_trade reads, which show one owner's shelves.
func serverWideScopeRefusal(question string, executed []ExecutedTool) error {
	if !serverWide.MatchString(strings.ToLower(question)) {
		return nil
	}
	reads := 0
	for _, call := range executed {
		if call.Original != "find_trade" || call.Outcome != ToolOutcomeOK {
			continue
		}
		var arguments map[string]any
		if json.Unmarshal([]byte(call.Arguments), &arguments) != nil {
			return nil
		}
		if store, _ := arguments["store"].(string); strings.TrimSpace(store) == "" {
			return nil
		}
		reads++
	}
	if reads == 0 {
		return nil
	}
	return checkRefusal{
		rule:   replyCheckScope,
		reason: "model answered a server-wide question from store-filtered reads only",
	}
}
