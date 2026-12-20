package community

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// commandHelp tells the model what the registered router serves, so it never describes
// a command this deployment lacks, or one the code no longer has. COI-5557
func commandHelp(router widgetRouter) string {
	if len(router) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("## Registered commands\n\nMembers type these slash commands. You cannot run them. " +
		"Asked what one is for or how to use it, answer from this list.\n")
	for _, name := range slices.Sorted(maps.Keys(router)) {
		definition := router[name].Definition()
		fmt.Fprintf(&out, "\n/%s: %s\n", definition.Name, definition.Description)
		for _, sub := range definition.Subcommands {
			fmt.Fprintf(&out, "- /%s %s", definition.Name, sub.Name)
			for _, parameter := range sub.Parameters {
				fmt.Fprintf(&out, " %s:<%s>", parameter.Name, parameter.Description)
			}
			fmt.Fprintf(&out, " - %s", sub.Description)
			if content, ok := router[name].(*contentWidget); ok && sub.Name == "add" {
				out.WriteString(addFormHelp(content.typ.Fields))
			}
			out.WriteString("\n")
		}
	}
	return strings.TrimRight(out.String(), "\n")
}

// addFormHelp names the form's fields in the words the member sees on it.
func addFormHelp(fields []contentField) string {
	lines := make([]string, 0, len(fields))
	for _, field := range fields {
		var notes []string
		if description := strings.TrimSuffix(field.Description, "."); description != "" {
			notes = append(notes, description)
		}
		if len(field.Options) > 0 {
			choices := make([]string, 0, len(field.Options))
			for _, option := range field.Options {
				choices = append(choices, option.Label)
			}
			notes = append(notes, "pick one of "+strings.Join(choices, ", "))
		}
		if field.Optional {
			notes = append(notes, "optional")
		}
		line := fmt.Sprintf("%q", field.Label)
		if len(notes) > 0 {
			line += " (" + strings.Join(notes, ", ") + ")"
		}
		lines = append(lines, line)
	}
	return " It opens a form: " + strings.Join(lines, "; ") + "."
}

// describeCommands adds the list once the router exists, after the store opens.
func (a *Agent) describeCommands() {
	if help := commandHelp(a.widgets); help != "" {
		a.systemPrompt += "\n\n" + help
	}
}
