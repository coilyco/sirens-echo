package community

import (
	"regexp"
	"strings"
)

// rateWord marks a sentence that states a rate. Prices stay out, because a
// trade reply quotes tool figures and sums them.
var rateWord = regexp.MustCompile(`(?i)\b(?:rates?|tax(?:es)?|fees?|tariffs?|percent(?:age)?)\b|%`)

var rateFigure = regexp.MustCompile(`\d+(?:[.,]\d+)*`)

var rateSentenceEnd = regexp.MustCompile(`(?:[.!?]+\s+|\n)`)

// rateClaimRefusal refuses a sentence pairing a rate word with a figure that no
// evidence line carries beside a rate word or a word of the claim (COI-6197).
func rateClaimRefusal(reply, suppliedContext string, executed []ExecutedTool) error {
	if _, unbacked := rateFigureBackers(reply, suppliedContext, executed); unbacked {
		return checkRefusal{
			rule:   replyCheckRateClaim,
			reason: "model stated a rate figure that no evidence line carries beside a rate word or the claim's terms",
		}
	}
	return nil
}

// rateFigureBackers names what backed each rate figure, a tool or "supplied", and
// whether any figure had no backer. The log reads it, so a stray match is traceable.
func rateFigureBackers(reply, suppliedContext string, executed []ExecutedTool) ([]string, bool) {
	var lines []evidenceLine
	for _, line := range evidenceLines(suppliedContext) {
		lines = append(lines, evidenceLine{text: line, source: "supplied"})
	}
	for _, tool := range executed {
		if tool.Outcome == ToolOutcomeOK && (tool.Original != fetchToolName || fetchPageUsable(tool.Result)) {
			for _, line := range evidenceLines(tool.Result) {
				lines = append(lines, evidenceLine{text: line, source: tool.Name})
			}
		}
	}
	var backers []string
	for _, sentence := range rateSentenceEnd.Split(reply, -1) {
		if !rateWord.MatchString(sentence) {
			continue
		}
		for _, at := range rateFigure.FindAllStringIndex(sentence, -1) {
			source, ok := figureBacker(sentence[at[0]:at[1]], claimTermsAround(sentence, at[0], at[1]), lines)
			if !ok {
				return backers, true
			}
			backers = append(backers, source)
		}
	}
	return backers, false
}

type evidenceLine struct{ text, source string }

// evidenceUnitEnd cuts a source at a sentence, a line, or a JSON object edge.
var evidenceUnitEnd = regexp.MustCompile(`(?:[.!?]+\s+|\n|[{}\[\]])`)

// evidenceLines is the sentences, lines and flat JSON objects of a source,
// lowercased and with thousands separators removed.
func evidenceLines(source string) []string {
	var lines []string
	for _, unit := range evidenceUnitEnd.Split(withoutThousands(source), -1) {
		if strings.TrimSpace(unit) != "" {
			lines = append(lines, strings.ToLower(unit))
		}
	}
	return lines
}

// rateGenericWord names no mechanic, so a line holding it beside a figure
// says nothing about the claimed rate.
var rateGenericWord = map[string]struct{}{
	"price": {}, "prices": {}, "sale": {}, "sales": {}, "taken": {}, "value": {}, "amount": {},
	"total": {}, "cost": {}, "costs": {}, "item": {}, "items": {}, "player": {}, "players": {},
	"percent": {}, "percentage": {}, "each": {}, "every": {}, "default": {}, "standard": {},
	"likely": {}, "running": {}, "server": {}, "servers": {}, "rule": {}, "rules": {},
	"reference": {}, "list": {}, "lists": {}, "listed": {},
}

// claimTermsAround is the content words within termWindow words of the figure, so
// scaffolding elsewhere in the sentence cannot back it (COI-6237, trace c7d5771e).
func claimTermsAround(sentence string, from, to int) []string {
	// Five words each side of the figure name what it measures.
	termWindow := 5
	words := regexp.MustCompile(`[A-Za-z]+`)
	before := words.FindAllString(sentence[:from], -1)
	if len(before) > termWindow {
		before = before[len(before)-termWindow:]
	}
	after := words.FindAllString(sentence[to:], -1)
	if len(after) > termWindow {
		after = after[:termWindow]
	}
	return claimTerms(strings.Join(append(before, after...), " "))
}

// claimTerms are the content words of the text, rate words included, so a line
// naming the claimed thing beside the figure can back it.
func claimTerms(sentence string) []string {
	var terms []string
	for _, word := range regexp.MustCompile(`[a-z]+`).FindAllString(strings.ToLower(sentence), -1) {
		_, filler := absentMechanicFiller[word]
		_, generic := rateGenericWord[word]
		if filler || generic || len(word) < 4 {
			continue
		}
		terms = append(terms, strings.TrimSuffix(word, "s"))
	}
	return terms
}

var thousands = regexp.MustCompile(`(\d),(\d{3})`)

// withoutThousands turns 1,000 into 1000, so either form carries the other.
func withoutThousands(text string) string {
	for thousands.MatchString(text) {
		text = thousands.ReplaceAllString(text, "$1$2")
	}
	return text
}

// figureBacker matches the figure as a whole number, so 10 is not found in
// 100, on a line that also holds a rate word or a term of the claim.
func figureBacker(figure string, terms []string, lines []evidenceLine) (string, bool) {
	whole := regexp.MustCompile(`(?:^|[^0-9.,])` + regexp.QuoteMeta(withoutThousands(figure)) + `(?:[^0-9]|[.,][^0-9]|[.,]?$)`)
	for _, line := range lines {
		if whole.MatchString(line.text) && lineNamesTheClaim(line.text, terms) {
			return line.source, true
		}
	}
	return "", false
}

func lineNamesTheClaim(line string, terms []string) bool {
	if rateWord.MatchString(line) {
		return true
	}
	for _, term := range terms {
		if strings.Contains(line, term) {
			return true
		}
	}
	return false
}
