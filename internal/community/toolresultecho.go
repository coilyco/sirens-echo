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

// toolCallLine is a tool name, dotted or underscored, then JSON arguments, which
// 3eca0bff shipped as a plan (COI-6308). A plan in words has no brace to match.
var toolCallLine = regexp.MustCompile(
	`\b[a-z][\w-]*(?:(?:\.|__)[\w-]+|_[a-z]\w*)[ \t]*(?:with[ \t]+|\()?\{\s*"`)
