package community

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Labels for the Complete returns failureCause leaves in stage_failed. They
// add no class, so no notice or alert moves.
var (
	ErrRepairToolCall = errors.New("tool call during response repair")
	ErrNoToolRoster   = errors.New("tool requested with no MCP roster")
	ErrNoChoices      = errors.New("model backend response contained no choices")
	ErrModelTransport = errors.New("model backend request failed in transport")
)

// The four ways the one summary call after a limit returns nothing usable, kept
// apart so the event says which (COI-6240).
var (
	ErrLimitSummaryLength    = errors.New("limit summary hit its completion cap before any text")
	ErrLimitSummaryToolCalls = errors.New("limit summary asked for tools and wrote no text")
	ErrLimitSummaryEmpty     = errors.New("limit summary came back empty")
	ErrLimitSummaryRefused   = errors.New("limit summary refused by the response check")
)

// summaryReasons is the closed set a summary may name. Error text is never
// copied, because it can carry member text, URLs and tokens.
var summaryReasons = []struct {
	sentinel error
	label    string
}{
	{errShuttingDown, "shutting_down"},
	{ErrModelSilent, "model_silent"},
	{context.DeadlineExceeded, "deadline_exceeded"},
	{context.Canceled, "canceled"},
	{ErrToolRoundsExhausted, "tool_rounds_exhausted"},
	{ErrRepairLostQuestion, "repair_lost_question"},
	{ErrReplyLooped, "reply_looped"},
	{ErrReplyBlocked, "reply_blocked"},
	{ErrResponseRepairExhausted, "response_repair_exhausted"},
	{ErrBudgetExhausted, "budget_exhausted"},
	{ErrResponseTooLarge, "response_too_large"},
	{ErrResponseUnreadable, "response_unreadable"},
	{ErrRepairToolCall, "repair_tool_call"},
	{ErrNoToolRoster, "no_tool_roster"},
	{ErrNoChoices, "no_choices"},
	{ErrModelTransport, "model_transport"},
	{ErrReplySilent, "reply_silent"},
	{ErrLimitSummaryLength, "limit_summary_length"},
	{ErrLimitSummaryToolCalls, "limit_summary_tool_calls"},
	{ErrLimitSummaryEmpty, "limit_summary_empty"},
	{ErrLimitSummaryRefused, "limit_summary_refused"},
}

// errorSummary names what failed without quoting it: a closed reason, any HTTP
// status, and the Go type chain. Types are code, so they carry no runtime data.
func errorSummary(err error) string {
	if err == nil {
		return ""
	}
	const maxSummaryBytes = 200
	parts := []string{"reason=" + summaryReason(err)}
	var status modelHTTPError
	if errors.As(err, &status) {
		parts = append(parts, fmt.Sprintf("http_status=%d", status.Status))
	}
	parts = append(parts, "chain="+strings.Join(errorTypeChain(err), ">"))
	summary := strings.Join(parts, " ")
	if len(summary) > maxSummaryBytes {
		summary = summary[:maxSummaryBytes]
	}
	return summary
}

func summaryReason(err error) string {
	if isToolFailure(err) {
		return "tool_failed"
	}
	for _, reason := range summaryReasons {
		if errors.Is(err, reason.sentinel) {
			return reason.label
		}
	}
	// After the sentinels, so a send that ran out of budget still says so.
	var undelivered *undeliveredReply
	if errors.As(err, &undelivered) {
		return "reply_undelivered"
	}
	if rejectedByModel(err) {
		return "model_rejected"
	}
	return "unlabelled"
}

// errorTypeChain lists each distinct wrapped type once. A join is flattened, so
// a failed notice joined to the cause reads like the cause alone.
func errorTypeChain(err error) []string {
	const (
		maxChainTypes   = 6
		maxTypeNameSize = 48
	)
	var chain []string
	seen := map[string]bool{}
	var walk func(error)
	walk = func(current error) {
		if current == nil || len(chain) >= maxChainTypes {
			return
		}
		name := fmt.Sprintf("%T", current)
		if name != "*errors.joinError" && !seen[name] {
			seen[name] = true
			chain = append(chain, safeTypeName(name, maxTypeNameSize))
		}
		switch wrapped := current.(type) {
		case interface{ Unwrap() error }:
			walk(wrapped.Unwrap())
		case interface{ Unwrap() []error }:
			for _, child := range wrapped.Unwrap() {
				walk(child)
			}
		}
	}
	walk(err)
	return chain
}

// safeTypeName keeps identifier characters and a bound, so safety does not
// depend on every type in the program.
func safeTypeName(name string, limit int) string {
	var kept strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '*', r == '_':
			kept.WriteRune(r)
		}
		if kept.Len() >= limit {
			break
		}
	}
	return kept.String()
}
