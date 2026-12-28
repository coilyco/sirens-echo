package community

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	addressTail    = regexp.MustCompile(`(?i)^\s*(?:at|on|in|under)\s+(?:that|this|the|those)?\s*(?:url|address|link|page|path|site)\b`)
	addressNoun    = regexp.MustCompile(`(?i)\b(?:url|address|link|page|path|site|article)[\s'"\x60]*$`)
	addressContext = regexp.MustCompile(`(?i)\b(?:url|address|link|page|path|site|404|not found)\b`)
)

// hedgedAboutAddress reports a "may not exist" said about a page or URL, which is the
// fetch notice's own wording. A subject ending in "page" or "URL" counts (COI-6297).
func hedgedAboutAddress(reply string, at []int, terms []string) bool {
	if addressTail.MatchString(reply[at[1]:]) {
		return true
	}
	if addressNoun.MatchString(reply[:at[0]]) {
		return true
	}
	if len(terms) > 0 {
		return false
	}
	before := reply[:at[0]]
	if cut := strings.LastIndexAny(before, "\n"); cut >= 0 {
		before = before[cut:]
	}
	return addressContext.MatchString(before)
}

// absentMechanicClaim is the game-scoped absence the prompt already forbids
// ("Eco has no built-in X"), hedged or not. A host ending in .eco names no game.
var absentMechanicClaim = regexp.MustCompile(
	`(?i)(?:^|[^.\w-])(?:(?:eco|the (?:base )?game|vanilla eco)\s+` +
		`(?:has\s+no|(?:does\s+not|doesn['’]t)\s+(?:(?:appear|seem)\s+to\s+)?` +
		`(?:have|offer|include|support|feature)|(?:appears|seems)\s+(?:not\s+to\s+` +
		`(?:have|offer|include|support|feature)|to\s+(?:lack|have\s+no))|lacks)|` +
		`there(?:\s+(?:is|are)|['’](?:s|re))\s+no\s+(?:built-in|native|in-game|base-game))\b` +
		`([^.!?;,\n]{0,80})`,
)

// absentMechanicNone is the absence opening a sentence, "No built-in wages in Eco".
// The qualifier and the game keep it off "No issue has been filed".
var absentMechanicNone = regexp.MustCompile(
	`(?i)(?:^|[.!?\n]\s*)no\s+(?:built-in|native|in-game|base-game|standard|vanilla)\s+` +
		`([^.!?;,\n]{1,60}?)\s+(?:in|within)\s+(?:eco|the\s+game)\b`,
)

// absentMechanicNegated is the same absence turned around: "X is not a standard
// Eco mechanic". The mechanic X comes before the claim, not after it.
var absentMechanicNegated = regexp.MustCompile(
	`(?i)\b(?:is\s+not|isn['’]t|are\s+not|aren['’]t)\s+(?:a|an)\s+` +
		`(?:(?:standard|built-in|native|vanilla|core|base)\s+)?(?:eco|game)\s+` +
		`(?:mechanic|feature|system)s?\b`,
)

// absentMechanicHedged is an absence hedged away from the "Eco has no X" shape:
// "is not a prominent feature", "may not exist". The subject comes before it.
var absentMechanicHedged = regexp.MustCompile(
	`(?i)\b(?:(?:is|are)\s+not\s+(?:a|an)\s+(?:prominent|major|core|significant|real|main|official|built-in|native|standard|vanilla|in-game)\s+` +
		`(?:\w+\s+)?(?:mechanic|feature|system)s?|(?:may|might|could)\s+not\s+exist|` +
		`(?:do|does)\s+not\s+(?:appear|seem)\s+to\s+(?:be\s+(?:a|an)\s+(?:\w+\s+){0,2}` +
		`(?:feature|mechanic|system)s?\s+(?:of|in)\s+(?:eco|the\s+game)|exist\s+in\s+(?:eco|the\s+game))|` +
		`(?:don['’]t|doesn['’]t)\s+(?:appear|seem)\s+to\s+(?:be\s+(?:a|an)\s+(?:\w+\s+){0,2}` +
		`(?:feature|mechanic|system)s?\s+(?:of|in)\s+(?:eco|the\s+game)|exist\s+in\s+(?:eco|the\s+game)))\b`,
)

// absentMechanicContrast is the absence said as a contrast: "player-created, not wages".
var absentMechanicContrast = regexp.MustCompile(`(?i),\s+not\s+([a-z][a-z'’ -]{0,60})`)

// contrastNotNoun are the words that open a ", not" tail naming a manner or a
// quantity rather than a mechanic ("not by the server", "not just wages").
var contrastNotNoun = map[string]struct{}{
	"by": {}, "through": {}, "via": {}, "from": {}, "on": {}, "in": {}, "at": {}, "to": {},
	"with": {}, "the": {}, "a": {}, "an": {}, "per": {}, "for": {}, "of": {}, "as": {},
	"only": {}, "just": {}, "that": {}, "this": {}, "these": {}, "those": {}, "because": {},
	"when": {}, "if": {}, "since": {}, "so": {}, "all": {}, "every": {}, "any": {}, "your": {},
	"their": {}, "its": {}, "my": {}, "our": {}, "it": {}, "he": {}, "she": {}, "they": {},
	"something": {}, "anything": {}, "nothing": {}, "everything": {}, "someone": {},
}

// absentContrastTerms lists the mechanic of each ", not <noun>" in a sentence naming Eco.
// An "a ... feature|mechanic|system" tail needs only the reply to name Eco (COI-6285).
func absentContrastTerms(reply string) [][]string {
	var sets [][]string
	namesEco := func(text string) bool {
		lower := strings.ToLower(text)
		return strings.Contains(lower, "eco") || strings.Contains(lower, "the game")
	}
	replyNamesEco := namesEco(reply)
	for _, sentence := range regexp.MustCompile(`[^.!?\n]+`).FindAllString(reply, -1) {
		for _, match := range absentMechanicContrast.FindAllStringSubmatch(sentence, -1) {
			words := strings.Fields(strings.ToLower(match[1]))
			if len(words) == 0 {
				continue
			}
			gated := namesEco(sentence)
			if _, manner := contrastNotNoun[words[0]]; manner {
				// "not a game-mandated wages feature" names a mechanic by its last word.
				switch words[len(words)-1] {
				case "feature", "mechanic", "system":
				default:
					continue
				}
				if words[0] != "a" && words[0] != "an" {
					continue
				}
				gated = replyNamesEco
			}
			if !gated {
				continue
			}
			var terms []string
			for _, term := range absentMechanicTerms(match[1]) {
				if !strings.HasSuffix(term, "ly") {
					terms = append(terms, term)
				}
			}
			if len(terms) > 0 {
				sets = append(sets, terms)
			}
		}
	}
	return sets
}

// absentSubjectEnd cuts the subject where it starts describing, and the
// preamble words name no mechanic.
var absentSubjectEnd = regexp.MustCompile(
	`\b(?:tied|based|linked|related|connected|for|of|by|that|which|with|where|when|in)\b`)

var absentSubjectFiller = map[string]struct{}{
	"referring": {}, "refer": {}, "refers": {}, "meaning": {}, "means": {}, "asking": {},
	"about": {}, "like": {}, "such": {}, "something": {}, "whether": {}, "nothing": {},
	"everything": {}, "anything": {},
}

// absentMechanicFiller is the qualifier and category words that name no mechanic.
var absentMechanicFiller = map[string]struct{}{
	"built": {}, "native": {}, "game": {}, "mechanic": {}, "mechanics": {}, "system": {},
	"systems": {}, "feature": {}, "features": {}, "option": {}, "options": {}, "support": {},
	"that": {}, "with": {}, "this": {}, "from": {}, "which": {}, "there": {}, "have": {},
	"they": {}, "their": {}, "into": {}, "only": {}, "ever": {}, "real": {}, "true": {},
	"dedicated": {}, "direct": {}, "ingame": {}, "anything": {}, "function": {}, "functionality": {},
	"wiki": {}, "page": {}, "pages": {}, "site": {}, "website": {}, "docs": {}, "documented": {},
	"documentation": {}, "source": {}, "sources": {}, "suggests": {}, "suggest": {},
}

// absentMechanicClauseEnd cuts the claimed phrase where the sentence moves on.
var absentMechanicClauseEnd = regexp.MustCompile(
	`\b(?:so|but|because|since|and|while|which|that|documented|mentioned|listed|described|` +
		`covered|noted|stated|according)\b`)

// absentMechanicTerms lists the stemmed words of the claimed noun phrase, cut where it
// starts describing, so "a wage system tied to its economy" claims wages (COI-6251).
func absentMechanicTerms(tail string) []string {
	phrase := absentMechanicClauseEnd.Split(strings.ToLower(tail), 2)[0]
	if terms := contentTerms(absentSubjectEnd.Split(phrase, 2)[0]); len(terms) > 0 {
		return terms
	}
	return contentTerms(phrase)
}

func contentTerms(phrase string) []string {
	var terms []string
	for _, word := range regexp.MustCompile(`[a-z]+`).FindAllString(phrase, -1) {
		if _, filler := absentMechanicFiller[word]; filler || len(word) < 4 {
			continue
		}
		terms = append(terms, strings.TrimSuffix(word, "s"))
	}
	return terms
}

var camelJoin = regexp.MustCompile(`([a-z])([A-Z])`)

// termText lowercases a result and splits CamelCase, so "PayWages" names wages.
func termText(text string) string {
	return strings.ToLower(camelJoin.ReplaceAllString(text, "$1 $2"))
}

// namesTerm finds a claim term as a word with its plural or past form, so "wage"
// matches "wages" and not "wager" or a stem inside a longer word.
func namesTerm(text, term string) bool {
	return regexp.MustCompile(`\b` + regexp.QuoteMeta(term) + `(?:e?s|e?d)?\b`).MatchString(text)
}

// absentSubjectTerms lists the claimed mechanic's words from the clause ahead of
// a negated claim, back to the sentence start or the last comma.
func absentSubjectTerms(before string) []string {
	if cut := strings.LastIndexAny(before, ".!?;\n—–"); cut >= 0 {
		_, width := utf8.DecodeRuneInString(before[cut:])
		before = before[cut+width:]
	}
	if cut := strings.LastIndex(before, ","); cut >= 0 {
		before = before[cut+1:]
	}
	var terms []string
	for _, term := range absentMechanicTerms(absentSubjectEnd.Split(strings.ToLower(before), 2)[0]) {
		if _, filler := absentSubjectFiller[term]; !filler {
			terms = append(terms, term)
		}
	}
	return terms
}

// absenceSupportedByTool reports whether a successful tool result names any
// term of the claimed mechanic. Naming nothing is no basis for saying absent.
func absenceSupportedByTool(terms []string, executed []ExecutedTool) bool {
	for _, tool := range executed {
		if tool.Outcome != ToolOutcomeOK || (tool.Original == fetchToolName && !fetchPageUsable(tool.Result)) {
			continue
		}
		result := termText(tool.Result)
		for _, term := range terms {
			if namesTerm(result, term) {
				return true
			}
		}
	}
	return false
}

// absenceBackingLines names, per absence claim, the tool and first line that held a
// claim term, scrubbed and cut, so a log shows what a page said when it backed one.
func absenceBackingLines(reply string, executed []ExecutedTool) []string {
	var termSets [][]string
	for _, match := range absentMechanicClaim.FindAllStringSubmatch(reply, -1) {
		termSets = append(termSets, absentMechanicTerms(match[1]))
	}
	for _, match := range absentMechanicNone.FindAllStringSubmatch(reply, -1) {
		termSets = append(termSets, absentMechanicTerms(match[1]))
	}
	for _, pattern := range []*regexp.Regexp{absentMechanicNegated, absentMechanicHedged} {
		for _, at := range pattern.FindAllStringIndex(reply, -1) {
			termSets = append(termSets, absentSubjectTerms(reply[:at[0]]))
		}
	}
	termSets = append(termSets, absentContrastTerms(reply)...)
	var backing []string
	for _, terms := range termSets {
		for _, tool := range executed {
			if tool.Outcome != ToolOutcomeOK || (tool.Original == fetchToolName && !fetchPageUsable(tool.Result)) {
				continue
			}
			if line, ok := firstLineNaming(tool.Result, terms); ok {
				backing = append(backing, tool.Name+": "+line)
				break
			}
		}
	}
	return backing
}

func firstLineNaming(result string, terms []string) (string, bool) {
	for _, line := range strings.Split(result, "\n") {
		lower := termText(line)
		for _, term := range terms {
			if namesTerm(lower, term) {
				runes := []rune(scrubSnippet(strings.TrimSpace(line)))
				if len(runes) > 240 {
					runes = runes[:240]
				}
				return string(runes), true
			}
		}
	}
	return "", false
}

// absentMechanicRefusal returns the refusal for an unsupported absence claim.
func absentMechanicRefusal(reply string, executed []ExecutedTool) error {
	for _, match := range absentMechanicClaim.FindAllStringSubmatch(reply, -1) {
		terms := absentMechanicTerms(match[1])
		if len(terms) == 0 || !absenceSupportedByTool(terms, executed) {
			return checkRefusal{
				rule:   replyCheckAbsentMechanic,
				reason: "model said the game lacks a mechanic no tool result names",
			}
		}
	}
	for _, match := range absentMechanicNone.FindAllStringSubmatch(reply, -1) {
		terms := absentMechanicTerms(match[1])
		if len(terms) == 0 || !absenceSupportedByTool(terms, executed) {
			return checkRefusal{
				rule:   replyCheckAbsentMechanic,
				reason: "model said the game lacks a mechanic no tool result names",
			}
		}
	}
	for _, at := range absentMechanicNegated.FindAllStringIndex(reply, -1) {
		terms := absentSubjectTerms(reply[:at[0]])
		if len(terms) == 0 || !absenceSupportedByTool(terms, executed) {
			return checkRefusal{
				rule:   replyCheckAbsentMechanic,
				reason: "model said the game lacks a mechanic no tool result names",
			}
		}
	}
	for _, at := range absentMechanicHedged.FindAllStringIndex(reply, -1) {
		terms := absentSubjectTerms(reply[:at[0]])
		if hedgedAboutAddress(reply, at, terms) {
			continue
		}
		if len(terms) == 0 || !absenceSupportedByTool(terms, executed) {
			return checkRefusal{
				rule:   replyCheckAbsentMechanic,
				reason: "model hedged that the game lacks a mechanic no tool result names",
			}
		}
	}
	for _, terms := range absentContrastTerms(reply) {
		if !absenceSupportedByTool(terms, executed) {
			return checkRefusal{
				rule:   replyCheckAbsentMechanic,
				reason: "model contrasted the game with a mechanic no tool result names",
			}
		}
	}
	return nil
}

// presentMechanicClaim is the mirror of an absence: "the wage system is a core
// mechanic of the game", "Yes, Eco has wages", or "The Banner Tax in Eco is a 1% tax".
var presentMechanicClaim = regexp.MustCompile(
	`(?i)\b(?:(?:is|are)\s+(?:a|an)\s+(?:core|standard|built-in|native|vanilla|base)\s+` +
		`(?:(?:eco|game)\s+)?(?:mechanic|feature|system)s?\b)` +
		`|(?:^|[^.\w-])(?:eco|the\s+game)\s+(?:has|includes|features|supports|offers)\b([^.!?;,\n—–]{0,80})` +
		`|\bin\s+(?:eco|the\s+game)\s+(?:is|are)\s+(?:an?|the|\d)\b`,
)

// presentTailSkipped is a tail the presence rule leaves to other rules: an
// absence, or a state of the game rather than a mechanic.
func presentTailSkipped(tail string) bool {
	first, _, _ := strings.Cut(strings.TrimSpace(strings.ToLower(tail)), " ")
	return first == "no" || first == "been" || first == "had"
}

// unconfirmed is a sentence owning it could not check the claim it goes on to name,
// "No tool can confirm whether Eco has wages", which asserts nothing about the game.
var unconfirmed = regexp.MustCompile(
	`(?i)\b(?:whether|if|unclear|unsure|not\s+sure|(?:do\s+not|don['’]t)\s+know|` +
		`no\s+(?:evidence|sign|indication)\s+that|nothing\s+(?:says|indicates|suggests|shows)\s+that|` +
		`(?:cannot|can['’]t|can\s+not|could\s+not|couldn['’]t|unable\s+to|not\s+able\s+to|no\s+tool\s+can)` +
		`\s+(?:\w+\s+){0,2}(?:confirm|verify|check|determine|tell))\b`)

// unconfirmedAhead reports whether the sentence up to a claim is that hedge.
func unconfirmedAhead(before string) bool {
	if cut := strings.LastIndexAny(before, ".!?;\n"); cut >= 0 {
		before = before[cut+1:]
	}
	return unconfirmed.MatchString(before)
}

// presentMechanicRefusal refuses a confident presence claim no successful tool
// result names, the COI-2064 class that passed once absence was refused.
func presentMechanicRefusal(reply string, executed []ExecutedTool) error {
	for _, at := range presentMechanicClaim.FindAllStringSubmatchIndex(reply, -1) {
		var terms []string
		if at[2] >= 0 {
			if presentTailSkipped(reply[at[2]:at[3]]) || unconfirmedAhead(reply[:at[0]]) {
				continue
			}
			terms = absentMechanicTerms(reply[at[2]:at[3]])
		} else {
			terms = absentSubjectTerms(reply[:at[0]])
		}
		// "Nothing in Eco is a free lunch" names no mechanic, so the subject-first
		// shape has nothing to hold against a tool result.
		if len(terms) == 0 && at[2] < 0 && strings.HasPrefix(strings.ToLower(reply[at[0]:]), "in ") {
			continue
		}
		if len(terms) == 0 || !absenceSupportedByTool(terms, executed) {
			return checkRefusal{
				rule:   replyCheckPresentMechanic,
				reason: "model said the game has a core mechanic no tool result names",
			}
		}
	}
	return nil
}

// generalKnowledgeAdmission is a reply owning that its mechanic claim came from
// memory, so no tool result stands behind it however many ran (COI-2064).
var generalKnowledgeAdmission = regexp.MustCompile(
	`(?i)\b(?:based on|from|using|relying on|going (?:off|on))\s+(?:my\s+|the\s+)?` +
		`(?:general|prior|background|own)\s+(?:knowledge|understanding)\b`,
)

func admitsGeneralKnowledge(reply string) bool {
	return generalKnowledgeAdmission.MatchString(reply)
}
