package community

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// ErrRepairLostQuestion marks a repaired reply that turned the draft's question
// into a bare instruction with nothing answered (COI-6329).
var ErrRepairLostQuestion = errors.New("repair turned a question into an instruction")

// ErrReplyLooped marks a reply that still repeated a line after its repair (COI-6330).
var ErrReplyLooped = errors.New("reply repeated a line after repair")

// repairLostQuestion is the guard on a repaired reply. The repair prompt strips
// first person, which can leave "Respond to a message" where a question stood.
func repairLostQuestion(draft, repaired string, executed []ExecutedTool) bool {
	if !strings.Contains(draft, "?") || strings.Contains(repaired, "?") {
		return false
	}
	return !carriesAnswer(draft, repaired, executed)
}

// carriesAnswer is a digit, or a word of five letters or more that the lookups
// returned and the draft did not already use.
func carriesAnswer(draft, repaired string, executed []ExecutedTool) bool {
	if strings.ContainsFunc(repaired, unicode.IsDigit) {
		return true
	}
	var results strings.Builder
	for _, call := range executed {
		results.WriteString(strings.ToLower(call.Result) + "\n")
	}
	asked := strings.ToLower(draft)
	for _, word := range strings.FieldsFunc(strings.ToLower(repaired), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(word)) >= 5 && !strings.Contains(asked, word) && strings.Contains(results.String(), word) {
			return true
		}
	}
	return false
}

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
