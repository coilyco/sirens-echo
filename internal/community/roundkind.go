package community

import "context"

// Why a model round ran. The set is closed because it is a span attribute value.
// See docs/sirens-echo-observability.md.
const (
	roundKindInitial        = "initial"
	roundKindToolFollowup   = "tool_followup"
	roundKindReasoningRetry = "reasoning_retry"
	roundKindRepair         = "repair"
	roundKindWithdrawnAsk   = "withdrawn_ask"
	roundKindLimitSummary   = "limit_summary"
	// roundKindOther is a caller that names no cause, such as the law expansion.
	roundKindOther = "other"
)

type roundKindKey struct{}

func withRoundKind(ctx context.Context, kind string) context.Context {
	return context.WithValue(ctx, roundKindKey{}, kind)
}

func roundKindFrom(ctx context.Context) string {
	if kind, ok := ctx.Value(roundKindKey{}).(string); ok {
		return kind
	}
	return roundKindOther
}
