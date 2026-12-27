package community

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// Buy against craft, computed in one unit so the model restates it (COI-5873).
// A recipe cost is per craft and a shop price per unit, which misread as a win.

// craftOption is one priced recipe for an item.
type craftOption struct {
	recipe      string
	yield       float64
	total       float64
	ingredients float64
	labor       float64
}

func (o craftOption) perUnit() float64 { return o.total / o.yield }

// buyVsCraftNotices returns one notice for each item the executed calls priced
// both ways that is not already in announced, and records the items it names.
func buyVsCraftNotices(executed []ExecutedTool, announced map[string]bool) []string {
	crafts := map[string]craftOption{}
	names := map[string]string{}
	buys := map[string]float64{}
	currencies := map[string]string{}
	// Recipes first, since they name the currency a shop price must be in.
	for _, call := range executed {
		if call.Original == "price_recipe" {
			for _, doc := range resultDocuments(call.Result) {
				collectCraftOptions(doc, crafts, names, currencies)
			}
		}
	}
	for _, call := range executed {
		if call.Original == "find_trade" {
			for _, doc := range resultDocuments(call.Result) {
				collectBuyPrices(doc, buys, names, currencies)
			}
		}
	}
	var notices []string
	for item, craft := range crafts {
		price, bought := buys[item]
		if !bought || announced[item] {
			continue
		}
		announced[item] = true
		notices = append(notices, compareBuyCraft(names[item], craft, price))
	}
	return notices
}

// compareBuyCraft words one comparison from the same counts and the same unit.
func compareBuyCraft(name string, craft craftOption, price float64) string {
	count := craft.yield
	buyTotal := price * count
	each := craft.perUnit()
	verdict := "Buying and crafting cost the same at these prices."
	if cents(price) != cents(each) {
		cheaper, dearer := "Crafting", price
		if cents(price) < cents(each) {
			cheaper, dearer = "Buying", each
		}
		verdict = fmt.Sprintf("%s is cheaper by %.2f each (%.0f%%) at these prices.",
			cheaper, math.Abs(price-each), 100*math.Abs(price-each)/dearer)
	}
	parts := ""
	if craft.ingredients > 0 || craft.labor > 0 {
		parts = fmt.Sprintf(" (ingredients %.2f, labor %.2f)", craft.ingredients, craft.labor)
	}
	return fmt.Sprintf(
		"%s, computed in code for the same count. Buying %s at the cheapest sell offer, %.2f each, "+
			"is %.2f for %s. Crafting %s with the %s recipe costs %.2f%s, which is %.2f each. %s "+
			"Quote these totals and compare totals for the same count, never a per-unit price with a per-craft cost.",
		name, wholeOrFraction(count), price, buyTotal, wholeOrFraction(count),
		wholeOrFraction(count), craft.recipe, craft.total, parts, each, verdict)
}

func cents(value float64) int64 { return int64(math.Round(value * 100)) }

func wholeOrFraction(count float64) string {
	if count == math.Trunc(count) {
		return fmt.Sprintf("%d", int64(count))
	}
	return fmt.Sprintf("%g", count)
}

// resultDocuments reads a tool result as one JSON document, or as one per line.
func resultDocuments(result string) []any {
	var whole any
	if json.Unmarshal([]byte(strings.TrimSpace(result)), &whole) == nil {
		return []any{whole}
	}
	var docs []any
	for _, line := range strings.Split(result, "\n") {
		var doc any
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &doc) == nil {
			docs = append(docs, doc)
		}
	}
	return docs
}

// collectCraftOptions keeps, for each product, the cheapest recipe per unit that
// priced every input.
func collectCraftOptions(doc any, crafts map[string]craftOption, names, currencies map[string]string) {
	root, _ := doc.(map[string]any)
	recipes, _ := root["recipes"].([]any)
	if context, ok := root["normContext"].(map[string]any); ok {
		if currency, _ := context["referenceCurrency"].(string); currency != "" {
			currencies["recipe"] = currency
		}
	}
	for _, entry := range recipes {
		recipe, _ := entry.(map[string]any)
		product, _ := recipe["product"].(map[string]any)
		cost, _ := recipe["cost"].(map[string]any)
		item, _ := product["item"].(string)
		total, hasTotal := cost["totalCost"].(float64)
		yield, _ := cost["yield"].(float64)
		if complete, _ := cost["complete"].(bool); !complete || !hasTotal || yield <= 0 || item == "" {
			continue
		}
		if isTag, _ := product["isTag"].(bool); isTag {
			continue
		}
		option := craftOption{yield: yield, total: total}
		option.recipe, _ = recipe["displayName"].(string)
		option.ingredients, _ = cost["ingredientCost"].(float64)
		option.labor, _ = cost["laborCost"].(float64)
		if best, seen := crafts[item]; !seen || option.perUnit() < best.perUnit() {
			crafts[item] = option
		}
		if name, _ := product["displayName"].(string); name != "" {
			names[item] = name
		}
	}
}

// collectBuyPrices keeps the cheapest sell price per item from a find_trade result.
func collectBuyPrices(doc any, buys map[string]float64, names, currencies map[string]string) {
	root, _ := doc.(map[string]any)
	rows, _ := root["cheapest"].([]any)
	for _, entry := range rows {
		row, _ := entry.(map[string]any)
		item, _ := row["item"].(string)
		price, ok := row["cheapest"].(float64)
		if !ok || item == "" || price < 0 {
			continue
		}
		if currency, _ := row["currency"].(string); currency != "" {
			if want := currencies["recipe"]; want != "" && want != currency {
				continue
			}
		}
		if best, seen := buys[item]; !seen || price < best {
			buys[item] = price
		}
		if _, seen := names[item]; !seen {
			names[item], _ = row["itemPretty"].(string)
		}
	}
}
