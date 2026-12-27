package community

import (
	"sort"
	"strings"
)

// What price_by_stage and get_recipes carry (COI-6106). A stage price is a median
// per upgrade stage, and a recipe without a cost is ingredient counts only.

// stageBand is one item's unit price from a price_by_stage result.
type stageBand struct {
	typical  float64
	low      float64
	high     float64
	stage    string
	currency string
}

// rawRecipe is a get_recipes entry that carries no cost.
type rawRecipe struct {
	name        string
	yield       float64
	ingredients []rawIngredient
}

type rawIngredient struct {
	item     string
	quantity float64
}

// collectStageBands keeps one band per item: the named stage's median, else the middle
// of the traded stage medians, with estimated ones left out.
func collectStageBands(doc any, bands map[string]stageBand, names map[string]string) {
	root, _ := doc.(map[string]any)
	item, _ := root["itemId"].(string)
	stages, _ := root["stages"].([]any)
	if item == "" || len(stages) == 0 {
		return
	}
	live, _ := root["liveStage"].(string)
	band := stageBand{}
	band.currency, _ = root["currency"].(string)
	var medians []float64
	for _, entry := range stages {
		stage, _ := entry.(map[string]any)
		median, ok := stage["median"].(float64)
		if !ok || median < 0 {
			continue
		}
		name, _ := stage["stage"].(string)
		if live != "" && strings.EqualFold(name, live) {
			band.typical, band.low, band.high, band.stage = median, median, median, name
			medians = nil
			break
		}
		if estimated, _ := stage["estimated"].(bool); !estimated {
			medians = append(medians, median)
		}
	}
	if band.stage == "" {
		if len(medians) == 0 {
			return
		}
		sort.Float64s(medians)
		band.low, band.high = medians[0], medians[len(medians)-1]
		band.typical = medians[len(medians)/2]
		if len(medians)%2 == 0 {
			band.typical = (medians[len(medians)/2-1] + band.typical) / 2
		}
	}
	bands[item] = band
	if pretty, _ := root["item"].(string); pretty != "" {
		if _, seen := names[item]; !seen {
			names[item] = pretty
		}
	}
}

// collectRawRecipes keeps, per product, the recipes a result lists with no cost block.
// A tag on either side leaves a recipe out, since a tag has no single price.
func collectRawRecipes(doc any, raws map[string][]rawRecipe, names map[string]string) {
	root, _ := doc.(map[string]any)
	recipes, _ := root["recipes"].([]any)
	for _, entry := range recipes {
		recipe, _ := entry.(map[string]any)
		if _, priced := recipe["cost"]; priced {
			continue
		}
		product, _ := recipe["product"].(map[string]any)
		item, _ := product["item"].(string)
		yield, _ := product["quantity"].(float64)
		if isTag, _ := product["isTag"].(bool); isTag || item == "" || yield <= 0 {
			continue
		}
		raw := rawRecipe{yield: yield}
		raw.name, _ = recipe["displayName"].(string)
		inputs, _ := recipe["ingredients"].([]any)
		for _, input := range inputs {
			row, _ := input.(map[string]any)
			id, _ := row["item"].(string)
			quantity, _ := row["quantity"].(float64)
			if isTag, _ := row["isTag"].(bool); isTag || id == "" || quantity <= 0 {
				raw.ingredients = nil
				break
			}
			raw.ingredients = append(raw.ingredients, rawIngredient{item: id, quantity: quantity})
		}
		if len(raw.ingredients) == 0 {
			continue
		}
		raws[item] = append(raws[item], raw)
		if name, _ := product["displayName"].(string); name != "" {
			names[item] = name
		}
	}
}

// deriveCrafts prices a raw recipe from its ingredients' typical prices, labor left out
// since a recipe without a cost carries it in calories only.
func deriveCrafts(raws map[string][]rawRecipe, bands map[string]stageBand, crafts map[string]craftOption, currencies map[string]string) {
	for item, recipes := range raws {
		if _, priced := crafts[item]; priced {
			continue
		}
		for _, recipe := range recipes {
			total, currency, ok := priceIngredients(recipe, bands)
			if !ok {
				continue
			}
			if want := currencies["recipe"]; want != "" && want != currency {
				continue
			}
			option := craftOption{recipe: recipe.name, yield: recipe.yield, total: total, ingredients: total, derived: true}
			if best, seen := crafts[item]; !seen || option.perUnit() < best.perUnit() {
				crafts[item] = option
			}
			if currencies["recipe"] == "" {
				currencies["recipe"] = currency
			}
		}
	}
}

func priceIngredients(recipe rawRecipe, bands map[string]stageBand) (float64, string, bool) {
	total, currency := 0.0, ""
	for _, input := range recipe.ingredients {
		band, ok := bands[input.item]
		if !ok || (currency != "" && band.currency != currency) {
			return 0, "", false
		}
		currency = band.currency
		total += input.quantity * band.typical
	}
	return total, currency, true
}
