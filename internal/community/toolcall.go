package community

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Why a requested call could not run. Closed set, so the reason is a safe
// telemetry label and never carries argument text.
const (
	toolCallUnnamed     = "unnamed"
	toolCallUnavailable = "unavailable"
	toolCallBadArgs     = "bad_arguments"
)

// resolveToolCall returns the definition and parsed arguments for a call, or
// the reason it cannot run.
func resolveToolCall(
	call chatToolCall,
	definitions map[string]ToolDefinition,
) (ToolDefinition, map[string]any, string) {
	if call.Function.Name == "" {
		return ToolDefinition{}, nil, toolCallUnnamed
	}
	definition, exists := definitions[call.Function.Name]
	if !exists {
		return ToolDefinition{}, nil, toolCallUnavailable
	}
	arguments := make(map[string]any)
	if strings.TrimSpace(call.Function.Arguments) != "" {
		if err := json.Unmarshal([]byte(call.Function.Arguments), &arguments); err != nil {
			return ToolDefinition{}, nil, toolCallBadArgs
		}
	}
	return definition, arguments, ""
}

// invalidToolCallResult is the tool message the model reads in place of a
// result, naming what to do next rather than only what went wrong.
func invalidToolCallResult(reason, name string) string {
	switch reason {
	case toolCallUnnamed:
		return "Error: the tool call named no tool. Call one of the offered tools by its exact name, or answer without a tool."
	case toolCallBadArgs:
		return fmt.Sprintf(
			"Error: the arguments for %s were not a valid JSON object. Call it again with a JSON object matching its schema, or answer without it.",
			name,
		)
	}
	return fmt.Sprintf(
		"Error: no tool named %q is offered this turn. Call one of the offered tools by its exact name, or answer without a tool.",
		name,
	)
}

// repeatedCallResult answers an exact back-to-back repeat without running it,
// so a model looping on one result is told so.
func repeatedCallResult() string {
	return "This exact call was just made and was not run again. Its result is the " +
		"previous tool message. Use a different call or answer with what you have."
}

// spilledCallResult names the file, since the previous tool message is only the
// cut and sending the model back to it kept the loop going (COI-6242).
func spilledCallResult(path string) string {
	return "This exact call already ran and its result was cut at the bound, so it was not run " +
		"again and would return the same cut. The full result is saved to " + path + ". " +
		"Read it with scratch_read, search it with scratch_search, or call with narrower arguments."
}

// toolCallCapResult answers a call past the per-tool cap without running it.
func toolCallCapResult(tool string) string {
	return "This turn already used " + tool + " as often as it may, and tools are withdrawn now. " +
		"Answer from the results above and say what was not checked."
}

// toolArgNames lists a call's argument names, never their values, which can hold a
// member's words. COI-3373 needed to know which arguments a model sent.
func toolArgNames(arguments map[string]any) string {
	names := make([]string, 0, len(arguments))
	for name := range arguments {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// toolLimitArg is the numeric `limit` a model sent, or nil when it sent none.
func toolLimitArg(arguments map[string]any) any {
	switch limit := arguments["limit"].(type) {
	case float64:
		return limit
	case int:
		return limit
	}
	return nil
}

// dropUnboundedLimit removes a numeric limit of 0, which server tools read as
// every row, so the tool answers with its own top rows. COI-3373.
func dropUnboundedLimit(arguments map[string]any) bool {
	limit, ok := toolLimitArg(arguments).(float64)
	if !ok || limit != 0 {
		return false
	}
	delete(arguments, "limit")
	return true
}

// argumentNames lists a call's argument names, sorted. Names only, since a value
// can carry member text and the repeat is told apart by which fields it set.
func argumentNames(arguments map[string]any) string {
	names := make([]string, 0, len(arguments))
	for name := range arguments {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}
