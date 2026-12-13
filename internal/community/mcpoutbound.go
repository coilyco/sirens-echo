package community

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/trace"
)

// outboundContext keeps the turn's end and trace, and drops its values: go-sdk
// v1.7.0 sends an inbound caller's protocol version from there (COI-3407).
func outboundContext(
	turnCtx context.Context, bound time.Duration,
) (context.Context, context.CancelFunc) {
	deadline := time.Now().Add(bound)
	if turnDeadline, ok := turnCtx.Deadline(); ok && turnDeadline.Before(deadline) {
		deadline = turnDeadline
	}
	traced := trace.ContextWithSpanContext(
		context.Background(), trace.SpanContextFromContext(turnCtx),
	)
	ctx, cancel := context.WithDeadline(traced, deadline)
	// The deadline above reports an expiry as one, so only a cancel is relayed.
	stop := context.AfterFunc(turnCtx, func() {
		if errors.Is(turnCtx.Err(), context.Canceled) {
			cancel()
		}
	})
	return ctx, func() {
		stop()
		cancel()
	}
}
