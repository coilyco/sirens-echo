package community

import "regexp"

var (
	snippetMention = regexp.MustCompile(`<@[!&]?\d+>|<#\d+>|@[A-Za-z0-9_][A-Za-z0-9_.]*`)
	// A quote opens with a straight or curly mark and closes on the same line.
	snippetQuoted = regexp.MustCompile(`"[^"\n]{3,}"|“[^”\n]{3,}”`)
	// The tool trailer is a blockquote too, and it names a tool rather than a member.
	snippetBlockquote = regexp.MustCompile(`(?m)^>\s?[^\s🔨][^\n]*$`)
)

// scrubSnippet drops what a member wrote or who they are: mentions, quoted text and
// blockquotes. Store and item names stay, since they are the evidence.
func scrubSnippet(text string) string {
	text = snippetMention.ReplaceAllStringFunc(text, func(match string) string {
		switch {
		case match[0] == '@':
			return "@user"
		case match[1] == '#':
			return "<#channel>"
		case match[2] == '&':
			return "<@role>"
		}
		return "<@user>"
	})
	text = snippetBlockquote.ReplaceAllString(text, "> [quoted]")
	return snippetQuoted.ReplaceAllString(text, `"[quoted]"`)
}

// replySnippet is the scrubbed head of a draft, cut on a rune boundary at
// replySnippetRunes, for the response events that explain a refusal (COI-6185).
func replySnippet(text string) string {
	runes := []rune(scrubSnippet(text))
	if len(runes) <= replySnippetRunes {
		return string(runes)
	}
	return string(runes[:replySnippetRunes])
}
