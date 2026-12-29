package community

import (
	"fmt"
	"regexp"
)

// toolStateWording is the harness's own account of why lookups stopped. A member
// asked a question and has no use for how a turn is metered (COI-6298).
var toolStateWording = regexp.MustCompile(
	`(?i)\bwithdrawn for the rest of this turn\b|\btools? (?:are|were|is|was) (?:now |been )?withdrawn\b|` +
		`\btool budget\b|\btool rounds?\b|\brounds? per turn\b|\bturn['’]s (?:tool )?(?:budget|allowance)\b|` +
		`\b(?:used|used up|exhausted) (?:all )?(?:of )?(?:my|the|this turn['’]s) (?:lookups?|tool calls?)\b|` +
		`\b(?:cannot|can['’]?t|unable to) (?:make|run|do) any more (?:tool calls?|lookups?)\b|\blookups? for this turn\b|` +
		`\b(?:lookups?|tool calls?) (?:are|were|is|was|have been|has been) (?:all |now |already )?(?:exhausted|used(?: up)?|spent|gone)\b|\bout of (?:lookups|tool calls)\b|` +
		`\blookup limits?\b|\b(?:new|fresh|another) lookup sessions?\b`)

// ValidateNoToolStateWording refuses a reply that repeats the harness's wording
// about tools, rounds or budgets, whether it came from a notice or from the model.
func ValidateNoToolStateWording(reply string) error {
	if match := toolStateWording.FindString(reply); match != "" {
		return fmt.Errorf("model reply carries the harness's tool-state wording %q", boundInvented(match))
	}
	return nil
}
