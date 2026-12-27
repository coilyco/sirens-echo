package community

import "strings"

// Two reply checks that need the turn's tool calls, kept apart from decision.go
// so the checks that read only the reply stay recognizable. COI-3373.

// receiptRunes is what the receipt adds once assembled: the footer and the
// blank line before it.
func receiptRunes(executed []ExecutedTool) int {
	footer := toolDisclosure(executed)
	if footer == "" {
		return 0
	}
	return runeLen(footer) + 2
}

// exclamationOutsideToolData reports a '!' the model wrote, not one inside a
// name a tool returned: a store named "food? where?!" is game data.
func exclamationOutsideToolData(reply string, executed []ExecutedTool) bool {
	words := strings.Fields(reply)
	for index, word := range words {
		if !strings.ContainsRune(word, '!') {
			continue
		}
		if !quotedFromTool(words, index, executed) {
			return true
		}
	}
	return false
}

// toolDataDecoration is what a reply wraps around a quoted name: quotes, markdown
// emphasis, sentence punctuation and brackets. A '!' is never in it.
const toolDataDecoration = "\"'`*_.,;:()[]{}<>"

// quotedFromTool matches the '!' word plus a neighbour against the results, so
// "Great find!" does not pass on a lone "find!". The decoration comes off first.
func quotedFromTool(words []string, index int, executed []ExecutedTool) bool {
	word := words[index]
	candidates := []string{`"` + strings.Trim(word, toolDataDecoration) + `"`}
	pair := func(a, b string) {
		joined := a + " " + b
		candidates = append(candidates,
			strings.Trim(joined, "\"'`"), strings.Trim(joined, toolDataDecoration))
	}
	if index > 0 {
		pair(words[index-1], word)
	}
	if index+1 < len(words) {
		pair(word, words[index+1])
	}
	for _, call := range executed {
		for _, candidate := range candidates {
			if strings.Contains(call.Result, candidate) {
				return true
			}
		}
	}
	return false
}
