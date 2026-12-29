package community

import (
	"errors"
	"fmt"
)

// ErrReplyLooped marks a reply that still repeated a line after its repair (COI-6330).
var ErrReplyLooped = errors.New("reply repeated a line after repair")

// ErrReplyBlocked marks a reply a gating check refused after lookups ran
// (COI-6096, trace 89a4bd07), so the member gets what ran, not only "rephrase".
var ErrReplyBlocked = errors.New("reply blocked by a check after lookups ran")

// blockedAfterLookups carries the executed calls with the refusal, and failTurn
// answers with the receipt. A parse failure or no lookups keeps the bare notice.
func blockedAfterLookups(refusal error, check string, executed []ExecutedTool) error {
	if check == replyCheckParse || len(executed) == 0 {
		return refusal
	}
	return &LimitState{Err: fmt.Errorf("%w: %w", ErrReplyBlocked, refusal), Executed: executed}
}
