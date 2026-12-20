package community

import (
	"regexp"
	"strings"
)

// Discord renders a timestamp tag only outside code, and the model keeps
// wrapping it. COI-640.
var (
	loneTimestamp   = regexp.MustCompile(`^<t:-?[0-9]+(?::[tTdDfFsSR])?>$`)
	tickedTimestamp = regexp.MustCompile("(`+)(<t:-?[0-9]+(?::[tTdDfFsSR])?>)(`+)")
	fenceLanguage   = regexp.MustCompile(`^[a-z]*$`)
)

// bareTimestamps unwraps a code span or fence holding nothing but a timestamp.
// Code with anything else in it is showing the syntax and stays.
func bareTimestamps(reply string) string {
	segments := strings.Split(reply, "```")
	var out strings.Builder
	for i, segment := range segments {
		if i%2 == 0 {
			out.WriteString(tickedTimestamp.ReplaceAllStringFunc(segment, untick))
			continue
		}
		closed := i < len(segments)-1
		body := segment
		if first, rest, found := strings.Cut(body, "\n"); found && fenceLanguage.MatchString(first) {
			body = rest
		}
		if body = strings.TrimSpace(body); closed && loneTimestamp.MatchString(body) {
			out.WriteString(body)
			continue
		}
		out.WriteString("```" + segment)
		if closed {
			out.WriteString("```")
		}
	}
	return out.String()
}

// untick leaves a multi-backtick span alone, which is someone quoting backticks.
func untick(span string) string {
	parts := tickedTimestamp.FindStringSubmatch(span)
	if parts[1] != "`" || parts[3] != "`" {
		return span
	}
	return parts[2]
}
