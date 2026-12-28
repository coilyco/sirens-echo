package community

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
)

// sourceVerb is an attribution to a named source, either polarity: "X says",
// "X does not mention". "covers" is left out: it points at what a page is about.
var sourceVerb = regexp.MustCompile(
	`(?i)\b(?:also\s+)?(?:(?:do|does)\s+not\s+|don['’]t\s+|doesn['’]t\s+)?` +
		`(?:mention|mentions|list|lists|say|says|state|states|confirm|confirms|describe|` +
		`describes|note|notes)\b`)

var (
	sourceSplit = regexp.MustCompile(`(?i),|\band\b|\bor\b`)
	sourceWord  = regexp.MustCompile(`[A-Za-z]+`)
)

// sourceTypeNouns mark a subject as a place that was read, so "the market data
// shows" (a tool's own output) is not asked for a fetch.
var sourceTypeNouns = map[string]struct{}{
	"site": {}, "page": {}, "website": {}, "wiki": {}, "docs": {}, "documentation": {},
	"forum": {}, "blog": {}, "repo": {}, "repository": {}, "readme": {},
}

// sourceGenericWords name no particular source, so a subject made of them is skipped.
var sourceGenericWords = map[string]struct{}{
	"page": {}, "pages": {}, "site": {}, "sites": {}, "website": {}, "store": {}, "docs": {},
	"documentation": {}, "official": {}, "community": {}, "players": {}, "player": {},
	"server": {}, "rules": {}, "read": {}, "source": {}, "sources": {}, "forum": {}, "forums": {},
	"members": {}, "people": {}, "others": {}, "everyone": {}, "guides": {}, "guide": {},
	"results": {}, "result": {}, "tool": {}, "tools": {}, "that": {}, "this": {}, "those": {},
	"these": {}, "there": {}, "which": {}, "some": {}, "most": {}, "many": {}, "also": {},
	"blog": {}, "repo": {}, "repository": {}, "readme": {}, "game": {}, "from": {},
	"main": {}, "home": {}, "front": {}, "first": {}, "second": {}, "third": {}, "other": {},
	"same": {}, "such": {}, "online": {}, "full": {}, "whole": {},
}

// sourceClauseWords end a segment's chance of being a bare subject: a segment with a
// verb in it is a clause, as in "the wiki is blocking requests, and the tools cover".
var sourceClauseWords = map[string]struct{}{
	"is": {}, "are": {}, "was": {}, "were": {}, "has": {}, "have": {}, "had": {}, "not": {},
	"did": {}, "do": {}, "does": {}, "because": {}, "so": {}, "returned": {}, "blocking": {},
}

// sourceNotSubject precede a verb that is the speaker's own, "I cannot say".
var sourceNotSubject = map[string]struct{}{
	"i": {}, "we": {}, "you": {}, "cannot": {}, "can": {}, "could": {}, "will": {}, "would": {},
	"should": {}, "to": {}, "may": {}, "might": {}, "must": {},
}

var sourcePrepositions = map[string]struct{}{
	"from": {}, "according": {}, "per": {}, "on": {}, "in": {}, "at": {}, "by": {}, "as": {}, "via": {},
	"while": {}, "but": {}, "so": {}, "because": {}, "that": {}, "if": {}, "when": {},
}

// attributedSource is one subject a statement is attributed to: the distinctive words
// of its name and the whole lowercased phrase an alias is looked up in.
type attributedSource struct {
	terms []string
	whole string
}

// sourceSubject reads one subject. It names a place that was read only when it
// carries a source-type noun ("the Steam store page") or a configured alias name.
func sourceSubject(segment string, aliases map[string][]string) (attributedSource, bool) {
	whole := strings.ToLower(segment)
	named := false
	for name := range aliases {
		named = named || strings.Contains(whole, strings.ToLower(name))
	}
	var terms []string
	typed := false
	for _, word := range sourceWord.FindAllString(whole, -1) {
		if _, ok := sourceTypeNouns[word]; ok {
			typed = true
		}
		if _, generic := sourceGenericWords[word]; len(word) >= 4 && !generic {
			terms = append(terms, word)
		}
	}
	if !typed && !named || len(terms) == 0 && !named {
		return attributedSource{}, false
	}
	return attributedSource{terms: terms, whole: whole}, true
}

// sourceClause reports a segment too long or too verbal to be one of several subjects.
func sourceClause(segment string) bool {
	words := strings.Fields(strings.ToLower(segment))
	if len(words) > 5 {
		return true
	}
	for _, word := range words {
		if _, verbal := sourceClauseWords[word]; verbal {
			return true
		}
	}
	return false
}

// attributedSources lists the subjects each sentence attributes a statement to.
func attributedSources(reply string, aliases map[string][]string) []attributedSource {
	var sources []attributedSource
	for _, sentence := range regexp.MustCompile(`[^.!?\n]+`).FindAllString(reply, -1) {
		for _, at := range sourceVerb.FindAllStringIndex(sentence, -1) {
			tail := strings.Fields(sentence[:at[0]])
			if len(tail) > 0 {
				if _, own := sourceNotSubject[strings.ToLower(tail[len(tail)-1])]; own {
					continue
				}
			}
			if keep := 10; len(tail) > keep {
				tail = tail[len(tail)-keep:]
			}
			segments := sourceSplit.Split(strings.Join(tail, " "), -1)
			for index, segment := range segments {
				first, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(segment)), " ")
				if _, lead := sourcePrepositions[first]; lead {
					continue
				}
				if index < len(segments)-1 && sourceClause(segment) {
					continue
				}
				if source, ok := sourceSubject(segment, aliases); ok {
					sources = append(sources, source)
				}
			}
		}
	}
	return sources
}

// fetchedAddress is a fetched URL's host alone and with its path.
type fetchedAddress struct{ host, full string }

// fetchedAddresses lists host and path of every usable fetch_url call, so "the
// Economy page" is reached by a URL ending in Economy as well as by its host.
func fetchedAddresses(executed []ExecutedTool) []fetchedAddress {
	var hosts []fetchedAddress
	for _, tool := range executed {
		if tool.Original != fetchToolName || tool.Outcome != ToolOutcomeOK || !fetchPageUsable(tool.Result) {
			continue
		}
		var arguments struct {
			URL string `json:"url"`
		}
		if json.Unmarshal([]byte(tool.Arguments), &arguments) != nil {
			continue
		}
		if parsed, err := url.Parse(arguments.URL); err == nil && parsed.Hostname() != "" {
			host := strings.ToLower(parsed.Hostname())
			hosts = append(hosts, fetchedAddress{host: host, full: host + strings.ToLower(parsed.Path)})
		}
	}
	return hosts
}

// unfetchedSourceRefusal refuses a statement attributed to a named source no usable
// fetch reached (COI-6262). aliases add hosts for a name that differs from its host.
func unfetchedSourceRefusal(reply string, aliases map[string][]string, executed []ExecutedTool) error {
	sources := attributedSources(reply, aliases)
	if len(sources) == 0 {
		return nil
	}
	hosts := fetchedAddresses(executed)
	for _, source := range sources {
		if !sourceReached(source, aliases, hosts) {
			return checkRefusal{
				rule:   replyCheckUnfetchedSource,
				reason: "model attributed a statement to a source no fetch reached",
			}
		}
	}
	return nil
}

func sourceReached(source attributedSource, aliases map[string][]string, hosts []fetchedAddress) bool {
	for _, host := range hosts {
		for _, term := range source.terms {
			if strings.Contains(host.full, term) {
				return true
			}
		}
		for name, suffixes := range aliases {
			if !strings.Contains(source.whole, strings.ToLower(name)) {
				continue
			}
			for _, suffix := range suffixes {
				if host.host == suffix || strings.HasSuffix(host.host, "."+suffix) {
					return true
				}
			}
		}
	}
	return false
}
