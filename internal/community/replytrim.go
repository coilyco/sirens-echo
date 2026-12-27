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
		if blocks := splitReplyBlocks(content); len(blocks) > 0 {
			kept.WriteString(cutOversizeBlock(blocks[0].text, budget))
		}
	}
	if strings.TrimSpace(kept.String()) == "" {
		return "", false
	}
	return kept.String() + "\n\n" + noticeTrimmed, true
}

// cutOversizeBlock cuts a first block longer than the budget at its last sentence
// end, else its last space, so a lone paragraph still trims rather than refuses.
func cutOversizeBlock(content string, budget int) string {
	runes := []rune(strings.TrimSpace(content))
	if len(runes) <= budget {
		return string(runes)
	}
	head := string(runes[:budget])
	if at := strings.LastIndexAny(head, ".!?"); at > 0 {
		return strings.TrimSpace(head[:at+1])
	}
	if at := strings.LastIndex(head, " "); at > 0 {
		return strings.TrimSpace(head[:at])
	}
	return ""
}

// trimmedWithinStyle reports whether the trimmed text passes style. A miss still ships.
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
