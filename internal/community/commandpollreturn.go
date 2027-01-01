package community

import (
	"fmt"
	"strings"
)

// pollReturnText is a refused /poll's own words, read from the raw options
// because a poll refused for its arguments never reaches the bound form.
func pollReturnText(arguments map[string]string) string {
	question, asked := arguments["question"]
	if !asked {
		return ""
	}
	var text strings.Builder
	text.WriteString("\n\nYour poll, so it is not lost:\nQuestion: " + question)
	for index, name := range pollAnswerParameterNames {
		if answer, supplied := arguments[name]; supplied {
			fmt.Fprintf(&text, "\n%d. %s", index+1, answer)
		}
	}
	if hours, supplied := arguments["duration-hours"]; supplied {
		text.WriteString("\nDuration in hours: " + hours)
	}
	if arguments["multiselect"] == "true" {
		text.WriteString("\nMultiselect: true")
	}
	return text.String()
}

// returnsPollText reports whether a refusal of this command carries the
// author's text, which is then answered to the author alone.
func returnsPollText(command CommandDefinition, reply commandReply) bool {
	return command.Name == "poll" && reply.Poll == nil && reply.Notice != ""
}
