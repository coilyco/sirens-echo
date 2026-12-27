package community

import (
	"errors"
	"strings"
)

// noticeTrimmed marks where the tail of an over-long reply was cut, so a member
// sees the list is partial. COI-3373.
var noticeTrimmed = harnessNotice("reply shortened to fit the length limit")

// trimOverLong keeps the whole blocks that fit under the cap, plus a notice.
// False when none fits, because an item is never cut mid-item.
func trimOverLong(content string, overrun replyTooLongError) (string, bool) {
	budget := overrun.limit - runeLen(noticeTrimmed) - runeLen("\n\n")
	if budget <= 0 {
		return "", false
	}
	var kept strings.Builder
	for index, block := range splitReplyBlocks(content) {
		next := kept.String()
		if index > 0 {
			next += block.gap
		}
		next += block.text
		if runeLen(next) > budget {
			break
		}
		kept.Reset()
		kept.WriteString(next)
	}
	if strings.TrimSpace(kept.String()) == "" {
		return "", false
	}
	return kept.String() + "\n\n" + noticeTrimmed, true
}

// trimmedWithinStyle is the check that stays live once repair is spent, run on
// the trimmed text because the over-long reply never reached it.
func (c ProxyClient) trimmedWithinStyle(trimmed string, executed []ExecutedTool) bool {
	body := strings.TrimSuffix(trimmed, "\n\n"+noticeTrimmed)
	return validateResponseStyleWithin(c.ResponseStyle, body, executed) == nil
}

// overrunOf reports a reply the parse check refused for length.
func overrunOf(err error) (replyTooLongError, bool) {
	var overrun replyTooLongError
	return overrun, errors.As(err, &overrun)
}

// noticeCut marks a reply the model's own output limit ended mid-sentence.
var noticeCut = harnessNotice("reply cut off at the model output limit")

// cutAtOutputLimit drops the final block, which the model stopped inside, and
// marks the cut. A single block is kept, since there is nothing whole to keep.
func cutAtOutputLimit(content string) string {
	blocks := splitReplyBlocks(content)
	if len(blocks) > 1 {
		blocks = blocks[:len(blocks)-1]
	}
	var kept strings.Builder
	for index, block := range blocks {
		if index > 0 {
			kept.WriteString(block.gap)
		}
		kept.WriteString(block.text)
	}
	return kept.String() + "\n\n" + noticeCut
}
