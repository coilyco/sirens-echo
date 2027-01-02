package community

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// tradeOffer is one priced line a find_trade result carried, on either shape: the
// per-item cheapest[].offers[] rows and the category forSale[] and wanted[] rows.
type tradeOffer struct {
	item, store, currency string
	price                 float64
	qty                   int
	sell                  bool
}

// storeCount is one byStore row: distinct items a store sells and wants.
type storeCount struct {
	store           string
	forSale, wanted int
}

// shelfCurrencies is the currencies list a store-shelf byStore row carries.
type shelfCurrencies struct {
	store      string
	currencies []string
}

type tradeRead struct {
	offers   []tradeOffer
	byStore  []storeCount
	shelves  []shelfCurrencies
	shelf    []string
	hasCount bool
}

func readTrade(executed []ExecutedTool) tradeRead {
	var read tradeRead
	for _, call := range executed {
		if call.Original != "find_trade" || call.Outcome != ToolOutcomeOK {
			continue
		}
		for _, line := range strings.Split(call.Result, "\n") {
			line = strings.TrimSpace(line)
			var doc any
			if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &doc) != nil {
				continue
			}
			collectTrade(doc, &read)
		}
	}
	return read
}

func stringField(node map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, _ := node[key].(string); value != "" {
			return value
		}
	}
	return ""
}

func collectTrade(node any, read *tradeRead) {
	switch value := node.(type) {
	case map[string]any:
		if price, ok := value["price"].(float64); ok {
			side := strings.ToLower(stringField(value, "side"))
			item := stringField(value, "itemPretty", "item")
			store := stringField(value, "store", "atStore")
			quantity, _ := value["quantity"].(float64)
			if at, ok := value["atStoreQuantity"].(float64); ok {
				quantity = at
			}
			if item != "" && store == "" && side == "" {
				read.shelf = append(read.shelf, strings.ToLower(plainName(item)))
			}
			if item != "" && store != "" && (strings.Contains(side, "sell") ||
				strings.Contains(side, "for sale") || strings.Contains(side, "buy")) {
				read.offers = append(read.offers, tradeOffer{
					item: strings.ToLower(plainName(item)), store: strings.ToLower(plainName(store)),
					currency: stringField(value, "currency"), price: price,
					qty: int(quantity + 0.5), sell: !strings.Contains(side, "buy"),
				})
			}
		}
		if rows, ok := value["byStore"].([]any); ok {
			for _, row := range rows {
				fields, _ := row.(map[string]any)
				name := stringField(fields, "store")
				if listed, ok := fields["currencies"].([]any); ok {
					shelf := shelfCurrencies{store: strings.ToLower(plainName(name))}
					for _, entry := range listed {
						if currency, _ := entry.(string); currency != "" {
							shelf.currencies = append(shelf.currencies, strings.ToLower(plainName(currency)))
						}
					}
					shelf.currencies = distinct(shelf.currencies)
					read.shelves = append(read.shelves, shelf)
				}
				forSale, okSale := fields["forSaleItems"].(float64)
				wanted, okWanted := fields["wantedItems"].(float64)
				if name != "" && okSale && okWanted {
					read.hasCount = true
					read.byStore = append(read.byStore, storeCount{
						store: strings.ToLower(plainName(name)), forSale: int(forSale), wanted: int(wanted),
					})
				}
			}
		}
		for _, child := range value {
			collectTrade(child, read)
		}
	case []any:
		for _, child := range value {
			collectTrade(child, read)
		}
	}
}

var (
	claimSentenceBreak = regexp.MustCompile(`(?:[!?]+|\.(?:\s|$)|\n)+`)
	markup             = strings.NewReplacer("*", "", "_", "", "`", "", "|", " ")
	numberToken        = regexp.MustCompile(`\d+(?:\.\d+)?`)
	possessive         = regexp.MustCompile(`[A-Z][\w-]*['’]s\b`)

	lowPrice = regexp.MustCompile(
		`\b(?:cheapest|lowest[- ]priced|lowest price|least expensive)\b`)
	highPrice = regexp.MustCompile(
		`\b(?:most expensive|priciest|highest[- ]priced|highest price)\b`)
	categoryScope = regexp.MustCompile(
		`\b(?:cheapest|lowest[- ]priced|least expensive|most expensive|priciest|highest[- ]priced)` +
			`\s+(?:\w+\s+){0,2}?(?:foods?|meals?|dish(?:es)?|items?|things?|options?|ingredients?|` +
			`snacks?|bites?|edibles?|crops?)\b`)
	// genericScope is a cheapest claim whose noun names no category ("cheapest item").
	genericScope = regexp.MustCompile(
		`\b(?:cheapest|lowest[- ]priced|least expensive)\s+(?:items?|things?|options?)\b`)
	paysMost = regexp.MustCompile(
		`\b(?:pays? the most|paying the most|best[- ]paying|highest (?:buy|bid|offer|paying)|` +
			`buys? (?:it |them )?for the most)`)
	mostStock = regexp.MustCompile(
		`\b(?:most|largest|biggest|highest|greatest)\s+(?:\w+\s+){0,2}(?:stock|quantity|supply|amount)\b`)
	mostItems = regexp.MustCompile(
		`\b(?:carr(?:y|ies|ying)|has|have|sells?|selling|stocks?|stocking|offers?|lists?)\s+the\s+` +
			`(?:most|largest|biggest|widest|greatest)\b` +
			`|\b(?:most|largest|biggest|widest|greatest)\s+(?:\w+\s+){0,2}` +
			`(?:selection|variety|range|assortment|inventory|catalog)\b` +
			`|\bthe\s+(?:most|largest|biggest|widest|greatest)\s+(?:\w+\s+){0,2}` +
			`(?:items?|foods?|dish(?:es)?|products|goods|listings|offers|options)\b`)
	buyingWords = regexp.MustCompile(`\b(?:buy|buys|buying|wants?|wanted|bids?)\b`)
)

type nameAt struct {
	name       string
	start, end int
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9'
}

// mentionsOf finds names in text, longest first and without overlap, on word edges.
func mentionsOf(text string, names []string) []nameAt {
	ordered := append([]string(nil), names...)
	sort.Slice(ordered, func(i, j int) bool { return len(ordered[i]) > len(ordered[j]) })
	var found []nameAt
	taken := make([]bool, len(text))
	for _, name := range ordered {
		if len(name) < 3 {
			continue
		}
		for from := 0; from < len(text); {
			at := strings.Index(text[from:], name)
			if at < 0 {
				break
			}
			start, end := from+at, from+at+len(name)
			from = end
			if start > 0 && isWordByte(text[start-1]) || end < len(text) && isWordByte(text[end]) {
				continue
			}
			overlap := false
			for i := start; i < end; i++ {
				overlap = overlap || taken[i]
			}
			if overlap {
				continue
			}
			for i := start; i < end; i++ {
				taken[i] = true
			}
			found = append(found, nameAt{name, start, end})
		}
	}
	return found
}

// storeKeys are the ways a reply names one store: whole, owner, or shop name.
func storeKeys(store string) []string {
	keys := []string{store}
	if owner, shop, ok := strings.Cut(store, "'s "); ok {
		keys = append(keys, owner, shop)
	}
	return keys
}

// storesNamed returns the data stores a sentence names by any of their keys.
func storesNamed(sentence string, stores []string) map[string]bool {
	byKey := map[string][]string{}
	var keys []string
	for _, store := range stores {
		for _, key := range storeKeys(store) {
			if byKey[key] == nil {
				keys = append(keys, key)
			}
			byKey[key] = append(byKey[key], store)
		}
	}
	named := map[string]bool{}
	for _, found := range mentionsOf(sentence, keys) {
		for _, store := range byKey[found.name] {
			named[store] = true
		}
	}
	return named
}

func nearestItem(sentence string, near int, items []string) string {
	best, bestGap := "", -1
	for _, found := range mentionsOf(sentence, items) {
		gap := found.start - near
		if gap < 0 {
			gap = near - found.end
			if gap < 0 {
				gap = 0
			}
		}
		if bestGap < 0 || gap < bestGap {
			best, bestGap = found.name, gap
		}
	}
	return best
}

func distinct(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

// better reports whether price a beats b for the claimed direction.
func better(low bool, a, b float64) bool {
	const margin = 0.005
	if low {
		return a < b-margin
	}
	return a > b+margin
}

// superlativeRefusal refuses a superlative the turn's find_trade fields contradict
// or, for most items, no byStore backs. COI-6095. See docs/sirens-echo-superlatives.md.
func superlativeRefusal(reply string, executed []ExecutedTool) error {
	read := readTrade(executed)
	var items, stores []string
	for _, offer := range read.offers {
		items = append(items, offer.item)
		stores = append(stores, offer.store)
	}
	for _, row := range read.byStore {
		stores = append(stores, row.store)
	}
	items, stores = distinct(items), distinct(stores)
	for _, raw := range claimSentenceBreak.Split(reply, -1) {
		sentence := strings.ToLower(markup.Replace(raw))
		var reason string
		rule := replyCheckSuperlative
		switch {
		case lowPrice.MatchString(sentence):
			reason = priceClaim(sentence, lowPrice, true, read, items, stores)
		case highPrice.MatchString(sentence):
			reason = priceClaim(sentence, highPrice, false, read, items, stores)
		case paysMost.MatchString(sentence):
			reason = buyerClaim(sentence, read, items, stores)
		case mostStock.MatchString(sentence):
			reason = stockClaim(sentence, read, items, stores)
		case mostItems.MatchString(sentence):
			reason, rule = itemCountClaim(sentence, raw, read, stores)
		}
		if reason != "" {
			return checkRefusal{rule: rule, reason: reason}
		}
	}
	if reason := crossCurrencyCheapest(reply, read, items); reason != "" {
		return checkRefusal{rule: replyCheckSuperlative, reason: reason}
	}
	return nil
}

// crossCurrencyReason opens the reason that routes a refusal to its own retry prompt.
const crossCurrencyReason = "model named one cheapest across a shelf priced in"

// crossCurrencyCheapest refuses one store-wide cheapest over a shelf priced in two
// currencies. COI-6428. Only a sentence naming a shelf item claims a winner.
func crossCurrencyCheapest(reply string, read tradeRead, items []string) string {
	var shelfStores []string
	for _, shelf := range read.shelves {
		shelfStores = append(shelfStores, shelf.store)
	}
	text := strings.ToLower(markup.Replace(reply))
	named := storesNamed(text, shelfStores)
	var currencies []string
	for _, shelf := range read.shelves {
		if len(shelf.currencies) > 1 && (len(named) == 0 || named[shelf.store]) {
			currencies = append(currencies, shelf.currencies...)
		}
	}
	currencies = distinct(currencies)
	if len(currencies) < 2 {
		return ""
	}
	shelf := distinct(read.shelf)
	covered, unscoped := map[string]bool{}, 0
	for _, raw := range claimSentenceBreak.Split(reply, -1) {
		sentence := strings.ToLower(markup.Replace(raw))
		at := lowPrice.FindStringIndex(sentence)
		if at == nil || categoryScope.MatchString(sentence) && !genericScope.MatchString(sentence) ||
			nearestItem(sentence, at[0], items) != "" {
			continue
		}
		if len(mentionsOf(sentence, shelf)) == 0 {
			continue
		}
		scoped := false
		for _, found := range mentionsOf(sentence, currencies) {
			covered[found.name] = true
			before := strings.TrimRight(sentence[:found.start], " ")
			priceUnit := before != "" && before[len(before)-1] >= '0' && before[len(before)-1] <= '9'
			scoped = scoped || !priceUnit
		}
		if !scoped {
			unscoped++
		}
	}
	if unscoped == 0 || len(covered) > 1 {
		return ""
	}
	return fmt.Sprintf("%s %d currencies", crossCurrencyReason, len(currencies))
}

func offersOf(read tradeRead, item string, sell bool) []tradeOffer {
	var out []tradeOffer
	for _, offer := range read.offers {
		if offer.item == item && offer.sell == sell {
			out = append(out, offer)
		}
	}
	return out
}

// priceClaim holds a cheapest or priciest claim to the offers read, by category
// or by store. Anything the read cannot decide passes.
func priceClaim(
	sentence string, phrase *regexp.Regexp, low bool, read tradeRead, items, stores []string,
) string {
	at := phrase.FindStringIndex(sentence)[0]
	item := nearestItem(sentence, at, items)
	if item == "" {
		return ""
	}
	own := offersOf(read, item, true)
	if len(own) == 0 {
		return ""
	}
	named := storesNamed(sentence, stores)
	word := map[bool]string{true: "cheapest", false: "most expensive"}[low]
	if categoryScope.MatchString(sentence) {
		claimed, currency := own[0].price, own[0].currency
		for _, offer := range own {
			if better(low, offer.price, claimed) {
				claimed, currency = offer.price, offer.currency
			}
		}
		for _, token := range numberToken.FindAllString(sentence, -1) {
			value, _ := strconv.ParseFloat(token, 64)
			for _, offer := range own {
				if offer.price == value && (len(named) == 0 || named[offer.store]) {
					claimed, currency = value, offer.currency
				}
			}
		}
		for _, offer := range read.offers {
			if !offer.sell || offer.item == item || offer.currency != currency ||
				len(named) > 0 && !named[offer.store] {
				continue
			}
			if better(low, offer.price, claimed) {
				return fmt.Sprintf("model said %s is the %s but %s is %s at %s",
					boundInvented(item), word, boundInvented(offer.item),
					strconv.FormatFloat(offer.price, 'f', -1, 64), boundInvented(offer.store))
			}
		}
		return ""
	}
	return bestStoreClaim(word, item, own, named, low)
}

func bestStoreClaim(word, item string, own []tradeOffer, named map[string]bool, low bool) string {
	currencies := map[string]bool{}
	for _, offer := range own {
		currencies[offer.currency] = true
	}
	if len(currencies) != 1 || len(named) == 0 {
		return ""
	}
	best := own[0].price
	for _, offer := range own {
		if better(low, offer.price, best) {
			best = offer.price
		}
	}
	holds := false
	for _, offer := range own {
		if named[offer.store] {
			holds = true
			if !better(low, best, offer.price) {
				return ""
			}
		}
	}
	if !holds {
		return ""
	}
	return fmt.Sprintf("model named a store as the %s for %s but another store has the better price",
		word, boundInvented(item))
}

// buyerClaim holds a "pays the most for X" claim to the buy-side rows read.
func buyerClaim(sentence string, read tradeRead, items, stores []string) string {
	at := paysMost.FindStringIndex(sentence)[0]
	item := nearestItem(sentence, at, items)
	named := storesNamed(sentence, stores)
	if item == "" || len(named) == 0 {
		return ""
	}
	return bestStoreClaim("highest buyer", item, offersOf(read, item, false), named, false)
}

// stockClaim holds a "most stock of X at S" claim to atStoreQuantity.
func stockClaim(sentence string, read tradeRead, items, stores []string) string {
	at := mostStock.FindStringIndex(sentence)[0]
	item := nearestItem(sentence, at, items)
	named := storesNamed(sentence, stores)
	if item == "" || len(named) == 0 {
		return ""
	}
	most, holds, holdsMost := 0, false, false
	own := offersOf(read, item, true)
	for _, offer := range own {
		most = max(most, offer.qty)
	}
	for _, offer := range own {
		if named[offer.store] {
			holds = true
			holdsMost = holdsMost || offer.qty == most
		}
	}
	if holds && !holdsMost {
		return fmt.Sprintf("model named a store with the most stock of %s but another store holds more",
			boundInvented(item))
	}
	return ""
}

// itemCountClaim holds a "carries the most items" claim to byStore, the only
// field that counts distinct items per store. No byStore read leaves it unbacked.
func itemCountClaim(sentence, raw string, read tradeRead, stores []string) (string, string) {
	named := storesNamed(sentence, stores)
	if !read.hasCount {
		if len(named) == 0 && !possessive.MatchString(raw) {
			return "", ""
		}
		return "model said a store carries the most items with no find_trade byStore count behind it",
			replyCheckSuperlativeUnsourced
	}
	wanted := buyingWords.MatchString(sentence)
	count := func(row storeCount) int {
		if wanted {
			return row.wanted
		}
		return row.forSale
	}
	most := 0
	for _, row := range read.byStore {
		most = max(most, count(row))
	}
	holds, holdsMost := false, false
	for _, row := range read.byStore {
		if named[row.store] {
			holds = true
			holdsMost = holdsMost || count(row) == most
		}
	}
	if holds && !holdsMost {
		return "model said a store carries the most items but byStore shows another store with more",
			replyCheckSuperlative
	}
	return "", ""
}
