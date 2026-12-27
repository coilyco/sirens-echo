package community

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

// The one extra model turn a limit earns: no tools, a completion cap, and its
// own deadline. The numbers are knobs in config.go.

// LimitState is what a turn held when a limit ended it. It wraps the cause, so
// every errors.Is check on the cause still answers as it did.
type LimitState struct {
	Err      error
	prompt   TurnPrompt
	messages []chatMessage
	Executed []ExecutedTool
}

func (e *LimitState) Error() string { return e.Err.Error() }
func (e *LimitState) Unwrap() error { return e.Err }

// isLimitCause is the timeout and tool-limit rows of failureCause, in its
// order, so a cause that classifies as something else never earns a summary.
func isLimitCause(cause error) bool {
	switch {
	case errors.Is(cause, errShuttingDown), errors.Is(cause, ErrModelSilent):
		return false
	case errors.Is(cause, context.DeadlineExceeded):
		return true
	case isToolFailure(cause):
		return false
	}
	return errors.Is(cause, ErrToolRoundsExhausted) || errors.Is(cause, ErrBudgetExhausted)
}

func withLimitState(err error, prompt TurnPrompt, messages []chatMessage, executed []ExecutedTool) error {
	var held *LimitState
	if err == nil || errors.As(err, &held) || !isLimitCause(err) {
		return err
	}
	return &LimitState{
		Err:      err,
		prompt:   prompt,
		messages: settledMessages(messages),
		Executed: executed,
	}
}

// settledMessages cuts the transcript back before a tool call whose results
// never arrived, because a request carrying that is malformed.
func settledMessages(messages []chatMessage) []chatMessage {
	for index := range messages {
		calls := messages[index].ToolCalls
		if messages[index].Role != "assistant" || len(calls) == 0 {
			continue
		}
		answered := 0
		for next := index + 1; next < len(messages) && messages[next].Role == "tool"; next++ {
			answered++
		}
		if answered < len(calls) {
			return messages[:index]
		}
	}
	return messages
}

// LimitSummarizer is a completion client that can spend one bounded turn
// summarizing a turn a limit ended.
type LimitSummarizer interface {
	SummarizeLimit(ctx context.Context, state *LimitState, requestID string) (string, error)
}

func limitSummaryNotice(cause error) string {
	limit := "reached its tool step limit"
	if errors.Is(cause, context.DeadlineExceeded) {
		limit = "reached its time limit"
	}
	if errors.Is(cause, ErrBudgetExhausted) {
		limit = "ran out of room to answer"
	}
	return "This turn " + limit + " and cannot continue, and no tools are available now. " +
		"Write one short message to the member in your own voice. Say what you checked and found so far, " +
		"what is still open, and that asking again will pick up from here. " +
		"Use only the results above and invent nothing."
}

// SummarizeLimit is the single extra model call after a limit. A failure is
// returned for the caller to fall back on and is never retried.
func (c ProxyClient) SummarizeLimit(
	ctx context.Context,
	state *LimitState,
	requestID string,
) (string, error) {
	telemetry := telemetryOrNoop(c.Telemetry)
	messages := append([]chatMessage{}, state.messages...)
	messages = append(messages, chatMessage{Role: "system", Content: limitSummaryNotice(state.Err)})
	payload := chatRequest{
		Model:           c.Model,
		Messages:        messages,
		Stream:          true,
		Temperature:     0,
		MaxTokens:       limitSummaryTokens,
		ReasoningEffort: reasoningEffortLow,
		Metadata:        chatMetadata{RequestID: requestID, Role: c.AuditRole, Seat: c.Attribution},
	}
	choice, err := c.completeOnce(withRoundKind(ctx, roundKindLimitSummary), payload, requestID, 0)
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(choice.Message.Content.Text)
	if text == "" {
		return "", errors.New("limit summary came back empty")
	}
	if runes := []rune(text); len(runes) > limitSummaryRunes {
		text = strings.TrimSpace(string(runes[:limitSummaryRunes])) + "..."
	}
	if c.ValidateReply != nil {
		if err := c.ValidateReply(text, state.prompt, state.Executed); err != nil {
			return "", fmt.Errorf("limit summary refused by the response check: %w", err)
		}
	}
	telemetry.Info(ctx, "turn.limit.summary", slog.Int("summary_bytes", len(text)))
	return text, nil
}

// limitSummary is the reply for a turn a limit ended, and false keeps the
// fixed notice. It runs on a context detached from the spent turn.
func (a *Agent) limitSummary(ctx context.Context, turn turnIO, cause error) (string, bool) {
	var state *LimitState
	summarizer, ok := a.completions.(LimitSummarizer)
	if !ok || !errors.As(cause, &state) {
		return "", false
	}
	summaryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limitSummaryTimeout)
	defer cancel()
	text, err := summarizer.SummarizeLimit(summaryCtx, state, turn.RequestID())
	if err != nil {
		a.telemetry.Error(
			ctx,
			"turn.limit.summary.failed",
			slog.String("error_type", "limit_summary_failed"),
			slog.String("error_summary", errorSummary(err)),
		)
		return "", false
	}
	return text, true
}
