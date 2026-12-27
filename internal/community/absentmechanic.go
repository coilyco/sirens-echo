package community

import (
	"regexp"
	"strings"
)

// absentMechanicClaim is the game-scoped absence the prompt already forbids
// ("Eco has no built-in X"). A bare "there is no X" stays live-state.
var absentMechanicClaim = regexp.MustCompile(
	`(?i)\b(?:(?:eco|the (?:base )?game|vanilla eco)\s+` +
		`(?:has\s+no|(?:does\s+not|doesn['’]t)\s+(?:have|offer|include|support|feature)|lacks)|` +
		`there\s+(?:is|are)\s+no\s+(?:built-in|native|in-game|base-game))\b` +
		`([^.!?;,\n]{0,80})`,
)

// absentMechanicFiller is the qualifier and category words that name no mechanic.
var absentMechanicFiller = map[string]struct{}{
	"built": {}, "native": {}, "game": {}, "mechanic": {}, "mechanics": {}, "system": {},
	"systems": {}, "feature": {}, "features": {}, "option": {}, "options": {}, "support": {},
	"that": {}, "with": {}, "this": {}, "from": {}, "which": {}, "there": {}, "have": {},
	"they": {}, "their": {}, "into": {}, "only": {}, "ever": {}, "real": {}, "true": {},
	"dedicated": {}, "direct": {}, "ingame": {}, "anything": {}, "function": {}, "functionality": {},
}

// absentMechanicClauseEnd cuts the claimed phrase where the sentence moves on.
var absentMechanicClauseEnd = regexp.MustCompile(`\b(?:so|but|because|since|and|while|which|that)\b`)

// absentMechanicTerms lists the stemmed content words of the claimed mechanic.
func absentMechanicTerms(tail string) []string {
	var terms []string
	phrase := absentMechanicClauseEnd.Split(strings.ToLower(tail), 2)[0]
	for _, word := range regexp.MustCompile(`[a-z]+`).FindAllString(phrase, -1) {
		if _, filler := absentMechanicFiller[word]; filler || len(word) < 4 {
			continue
		}
		terms = append(terms, strings.TrimSuffix(word, "s"))
	}
	return terms
}

// absenceSupportedByTool reports whether a successful tool result names any
// term of the claimed mechanic. Naming nothing is no basis for saying absent.
func absenceSupportedByTool(terms []string, executed []ExecutedTool) bool {
	for _, tool := range executed {
		if tool.Outcome != ToolOutcomeOK {
			continue
		}
		result := strings.ToLower(tool.Result)
		for _, term := range terms {
			if strings.Contains(result, term) {
				return true
			}
		}
	}
	return false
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
	return nil
}
