package community

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// The eco-app pages a reply points at, chosen from the tools the turn ran, so
// the link is a receipt for a lookup rather than a recollection. See
// docs/sirens-echo-tool-markup.md.

// pageRule maps one tool's arguments to a page path on the eco-app site, or ""
// when the call names nothing a page can show.
type pageRule func(args map[string]any) string

// ecoPageRules is keyed by the tool's own name, whichever server carries it.
var ecoPageRules = map[string]pageRule{
	"price_by_stage":     byWords("item", "/trade"),
	"explain_item":       byWords("name", ""),
	"find_trade":         byWords("item", "/trade"),
	"get_trades":         byWords("item", "/trade"),
	"get_market":         byWords("item", "/trade"),
	"get_stores":         byWords("item", "/trade"),
	"get_recipes":        byWords("product", "/recipes"),
	"price_recipe":       itemPage("product"),
	"get_crafting_atlas": fixedPage("/crafting"),
	"get_civics":         fixedPage("/civics"),
	"get_species":        fixedPage("/species"),
	"get_mods":           fixedPage("/mods"),
	"get_server_status":  fixedPage("/"),
}

func fixedPage(path string) pageRule {
	return func(map[string]any) string { return path }
}

// byWords aims at the page that resolves a name to an item or tag. Without the
// argument it falls back to an overview page, which may be "" for none.
func byWords(key, overview string) pageRule {
	return func(args map[string]any) string {
		if words, _ := args[key].(string); strings.TrimSpace(words) != "" {
			return "/find?" + url.Values{"q": {strings.TrimSpace(words)}}.Encode()
		}
		return overview
	}
}

// itemPage keys an item page by the item id with its Item suffix dropped, which
// is how the page spells it.
func itemPage(key string) pageRule {
	return func(args map[string]any) string {
		id, _ := args[key].(string)
		id = strings.TrimSuffix(strings.TrimSpace(id), "Item")
		if id == "" {
			return ""
		}
		return "/item?" + url.Values{"id": {id}}.Encode()
	}
}

// toolBaseName is the tool's own name with its server stripped.
func toolBaseName(call ExecutedTool) string {
	if call.Original != "" {
		return call.Original
	}
	if _, name, found := strings.Cut(call.Name, "__"); found {
		return name
	}
	return call.Name
}

// pageLinks returns the eco-app pages the turn's successful lookups point at, in
// call order, once each, at most maxPageLinks. An empty base turns it off.
func pageLinks(base string, executed []ExecutedTool) []string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil
	}
	var links []string
	seen := make(map[string]struct{})
	for _, call := range executed {
		if call.Outcome == ToolOutcomeFailed || call.Outcome == ToolOutcomeEmpty {
			continue
		}
		rule, ok := ecoPageRules[toolBaseName(call)]
		if !ok {
			continue
		}
		args := make(map[string]any)
		if strings.TrimSpace(call.Arguments) != "" {
			if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
				continue
			}
		}
		path := rule(args)
		if path == "" {
			continue
		}
		link := base + path
		if _, dup := seen[link]; dup {
			continue
		}
		seen[link] = struct{}{}
		links = append(links, link)
		if len(links) == pageLinkLimit {
			break
		}
	}
	return links
}

// validatePageBase rejects a base that would produce a broken link, so a typo
// stops boot rather than shipping in every reply.
func validatePageBase(base string) error {
	if base == "" {
		return nil
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("SIRENS_ECHO_ECO_APP_BASE must be an http or https address, not %q", base)
	}
	return nil
}
