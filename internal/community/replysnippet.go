package community

// replySnippet is the head of a draft, cut on a rune boundary at replySnippetRunes,
// for the response events that explain a refusal (COI-6185).
func replySnippet(text string) string {
	runes := []rune(text)
	if len(runes) <= replySnippetRunes {
		return text
	}
	return string(runes[:replySnippetRunes])
}
