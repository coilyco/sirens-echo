package community

import "regexp"

// rateWord marks a sentence that states a rate. Prices stay out, because a
// trade reply quotes tool figures and sums them.
var rateWord = regexp.MustCompile(`(?i)\b(?:rates?|tax(?:es)?|fees?|tariffs?|percent(?:age)?)\b|%`)

var rateFigure = regexp.MustCompile(`\d+(?:[.,]\d+)*`)

var rateSentenceEnd = regexp.MustCompile(`(?:[.!?]+\s+|\n)`)

// rateClaimRefusal refuses a sentence pairing a rate word with a figure that no
// tool result and no supplied text carries (COI-6197, trace 9d561de6).
func rateClaimRefusal(reply, suppliedContext string, executed []ExecutedTool) error {
	sources := []string{suppliedContext}
	for _, tool := range executed {
		if tool.Outcome == ToolOutcomeOK && (tool.Original != fetchToolName || fetchPageUsable(tool.Result)) {
			sources = append(sources, tool.Result)
		}
	}
	for _, sentence := range rateSentenceEnd.Split(reply, -1) {
		if !rateWord.MatchString(sentence) {
			continue
		}
		for _, figure := range rateFigure.FindAllString(sentence, -1) {
			if !figureCarried(figure, sources) {
				return checkRefusal{
					rule:   replyCheckRateClaim,
					reason: "model stated a rate figure no tool result or supplied text carries",
				}
			}
		}
	}
	return nil
}

var thousands = regexp.MustCompile(`(\d),(\d{3})`)

// withoutThousands turns 1,000 into 1000, so either form carries the other.
func withoutThousands(text string) string {
	for thousands.MatchString(text) {
		text = thousands.ReplaceAllString(text, "$1$2")
	}
	return text
}

// figureCarried matches the figure as a whole number, so 10 is not found in 100.
func figureCarried(figure string, sources []string) bool {
	whole := regexp.MustCompile(`(?:^|[^0-9.,])` + regexp.QuoteMeta(withoutThousands(figure)) + `(?:[^0-9]|[.,][^0-9]|[.,]?$)`)
	for _, source := range sources {
		if whole.MatchString(withoutThousands(source)) {
			return true
		}
	}
	return false
}
