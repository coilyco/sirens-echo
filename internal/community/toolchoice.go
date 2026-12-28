package community

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Repair and spent rounds keep the tools block so the prompt prefix stays cached.
const toolChoiceNone = "none"

// toolChoiceFor is "none" when a tools block is sent, since tool_choice names tools.
func toolChoiceFor(tools []chatTool) any {
	if len(tools) == 0 {
		return nil
	}
	return toolChoiceNone
}

// spanDiscardedToolCalls puts the turn's discarded calls on its span. The route ignores
// tool_choice none, so the rate of this is the thing to watch.
func spanDiscardedToolCalls(ctx context.Context, kind string, total int) {
	trace.SpanFromContext(ctx).SetAttributes(
		attribute.Int("model.tool_calls.discarded", total),
		attribute.String("model.tool_calls.discarded_round", kind),
	)
}
