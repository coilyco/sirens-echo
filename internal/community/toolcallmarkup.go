package community

import (
	"regexp"
	"strings"
)

// toolCallMarkupPatterns match delimiter syntax rather than the words, since
// prose about tool calls is correct. See docs/sirens-echo-tool-markup.md.
var toolCallMarkupPatterns = []*regexp.Regexp{
	// DeepSeek special-token markup, the one form observed live. U+FF5C is a
	// full width bar rather than the ASCII one, so both are matched separately.
	regexp.MustCompile(`<\x{FF5C}{1,2}[^<>\n]{0,32}\x{FF5C}{1,2}`),
	// Angle-bracket call tags shared by the Hermes, Qwen and Anthropic families.
	regexp.MustCompile(`(?i)</?(?:tool_call|tool_calls|function_calls|invoke)\s*[^<>\n]{0,160}>`),
	// Control tokens that open a call segment rather than name one.
	regexp.MustCompile(`<\|(?:python_tag|channel|tool_call)\|>`),
	// Two wrappers observed live that the published names miss.
	regexp.MustCompile(`(?i)</?(?:mm_tool_calls?|tool_round)\b[^<>\n]{0,80}>`),
}

// namedTagPattern is a tag whose name is the tool's own, which is the shape a
// closed set of published names cannot cover. See docs/sirens-echo-tool-markup.md.
var namedTagPattern = regexp.MustCompile(`(?i)<([a-z][a-z0-9_]{2,40})\s+name="[^"\n]{1,60}"\s*>`)

// htmlNamedElements take name= in ordinary HTML, so a quote of one describes a
// page, not a call. See docs/sirens-echo-tool-markup.md (COI-5380).
var htmlNamedElements = map[string]bool{
	"meta": true, "input": true, "button": true, "select": true, "textarea": true,
	"form": true, "iframe": true, "output": true, "param": true, "map": true,
	"slot": true, "object": true, "details": true, "fieldset": true, "a": true,
}

func namedTagMarkup(reply string) bool {
	for _, match := range namedTagPattern.FindAllStringSubmatch(reply, -1) {
		if !htmlNamedElements[strings.ToLower(match[1])] {
			return true
		}
	}
	return false
}

// containsToolCallMarkup is the same question without the matched text, for the
// reply path, whose errors are logged and must carry no model output.
func containsToolCallMarkup(reply string) bool {
	if namedTagMarkup(reply) {
		return true
	}
	for _, pattern := range toolCallMarkupPatterns {
		if pattern.MatchString(reply) {
			return true
		}
	}
	return false
}
