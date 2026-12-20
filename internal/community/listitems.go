package community

import (
	"strings"
	"unicode"
)

// missKey marks an argument set that is a finished not-found line, not a call.
const missKey = "\x00miss"

// listConnectors join list items. Commas and ampersands are separators, see listWords.
var listConnectors = map[string]bool{"and": true, "or": true, "vs": true, "versus": true, "plus": true, "with": true}

// notItemWords are question and function words, so never part of an unknown item name.
var notItemWords = map[string]bool{
	"a": true, "an": true, "the": true, "of": true, "on": true, "for": true, "to": true, "in": true, "at": true,
	"is": true, "are": true, "it": true, "its": true, "my": true, "me": true, "i": true, "you": true, "we": true,
	"what": true, "whats": true, "how": true, "much": true, "many": true, "can": true, "could": true,
	"should": true, "does": true, "do": true, "get": true, "give": true, "tell": true, "show": true,
	"please": true, "thanks": true, "thank": true, "price": true, "prices": true, "pricing": true,
	"check": true, "checking": true, "cost": true, "costs": true, "worth": true, "sell": true, "buy": true,
	"pay": true, "go": true, "goes": true, "each": true, "per": true, "stage": true, "stages": true,
	"median": true, "recipe": true, "recipes": true, "now": true, "today": true, "right": true,
}

// listWords is vocabWords plus a mark on each word that follows a , & + / or ;.
func listWords(text string) ([]string, []bool) {
	var words []string
	var seps []bool
	var current []rune
	pending := false
	flush := func() {
		if len(current) > 0 {
			words = append(words, string(current))
			seps = append(seps, pending)
			current, pending = nil, false
		}
	}
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			current = append(current, r)
			continue
		}
		flush()
		if strings.ContainsRune(",&+/;", r) {
			pending = true
		}
	}
	flush()
	return words, seps
}

// withoutFormSeps drops form's first occurrence, its separator mark moving on.
func withoutFormSeps(words []string, seps []bool, form []string) ([]string, []bool) {
	start := indexWords(words, form)
	if start < 0 {
		return words, seps
	}
	end := start + len(form)
	outWords := append(append([]string{}, words[:start]...), words[end:]...)
	outSeps := append(append([]bool{}, seps[:start]...), seps[end:]...)
	if start < len(outSeps) && seps[start] {
		outSeps[start] = true
	}
	return outWords, outSeps
}

// hitsFormList: only connectors sit between the hits, so "iron bar for gold" is no list.
func hitsFormList(words []string, hits []vocabHit) bool {
	for i := 1; i < len(hits); i++ {
		prev := hits[i-1]
		for _, word := range words[prev.at+len(prev.form) : hits[i].at] {
			if !listConnectors[word] {
				return false
			}
		}
	}
	return true
}

// unknownRun is a run of words read as an item name the vocabulary lacks.
type unknownRun struct {
	At   int
	Text string
}

// unknownBeside finds a name the vocabulary lacks next to a connector or separator
// after the last hit or before the first. One to three words, none a question word.
func unknownBeside(words []string, seps []bool, hits []vocabHit) []unknownRun {
	var runs []unknownRun
	last := hits[len(hits)-1]
	end := last.at + len(last.form)
	joined := end < len(words) && seps[end]
	next := end
	for next < len(words) && listConnectors[words[next]] {
		joined = true
		next++
	}
	if joined {
		stop := next
		for stop < len(words) && !notItemWords[words[stop]] && !listConnectors[words[stop]] && (stop == next || !seps[stop]) {
			stop++
		}
		if run := words[next:stop]; nameLike(run) {
			runs = append(runs, unknownRun{At: next, Text: strings.Join(run, " ")})
		}
	}

	first := hits[0]
	joined = seps[first.at]
	prev := first.at
	for prev > 0 && listConnectors[words[prev-1]] {
		joined = true
		prev--
	}
	if joined {
		start := prev
		for start > 0 && !notItemWords[words[start-1]] && !listConnectors[words[start-1]] && !seps[start] {
			start--
		}
		if run := words[start:prev]; nameLike(run) {
			runs = append(runs, unknownRun{At: start, Text: strings.Join(run, " ")})
		}
	}
	return runs
}

func nameLike(run []string) bool {
	if len(run) == 0 || len(run) > 3 {
		return false
	}
	for _, word := range run {
		if strings.IndexFunc(word, unicode.IsLetter) >= 0 {
			return true
		}
	}
	return false
}

// literalMisses maps each argument to its literal not-found template text.
func literalMisses(templates []replyTemplate) map[string]string {
	misses := map[string]string{}
	for _, template := range templates {
		if len(template.WhenUnmatched) == 1 && len([]rune(template.Text)) <= maxTemplateReplyRunes {
			misses[template.WhenUnmatched[0]] = template.Text
		}
	}
	return misses
}
