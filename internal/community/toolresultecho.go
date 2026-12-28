package community

import (
	"fmt"
	"regexp"
)

// toolResultLine is the old results-block line, a server.tool label then its
// outcome, which 3 summaries copied to members (3ea73a28, COI-6248).
var toolResultLine = regexp.MustCompile(
	`(?m)^[ \t]*(?:\d+\.[ \t]+)?[\w-]+(?:\.|__)[\w-]+ \((?:ok|empty|failed)\)`)

// ValidateNoToolResultEcho refuses a reply that carries a tool's result line.
func ValidateNoToolResultEcho(reply string) error {
	if match := toolResultLine.FindString(reply); match != "" {
		return fmt.Errorf("model reply copies a tool result line %q", boundInvented(match))
	}
	return nil
}
