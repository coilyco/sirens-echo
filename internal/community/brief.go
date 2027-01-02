package community

import (
	"fmt"
	"strings"
	"unicode"
)

// A brief room (COI-6540) gets no progress line, a capped reply, and a mark for
// anything that is not a request. The rooms are deploy config, never named here.

// briefLimitFor is the reply cap for this turn's room, zero when it is not brief.
// A thread counts as its parent channel and a category never matches.
func (a *Agent) briefLimitFor(turn turnIO) int {
	if len(a.cfg.BriefChannelIDs) == 0 {
		return 0
	}
	placed, ok := turn.(turnPlaced)
	if !ok {
		return 0
	}
	for _, place := range placed.TopicPlaces() {
		if place.Kind != topicKindChannel {
			continue
		}
		for _, id := range a.cfg.BriefChannelIDs {
			if place.ID == id {
				return briefReplyLimit
			}
		}
	}
	return 0
}

// briefLine asks the model for short replies and marks. capBrief enforces the
// cap, so this only spares the model writing text that would be cut.
func briefLine(limit int) string {
	if limit <= 0 {
		return ""
	}
	return fmt.Sprintf(
		"This room wants very short replies. Keep any reply under %d characters, "+
			"one or two plain sentences, with no preamble, no list and no sign-off. "+
			"Answer with a {{react:key}} reaction and no words for anything that is not "+
			"a direct request you can act on: chatter, thanks, jokes, news, opinions, "+
			"and messages meant for other members. Reply in words only to a direct "+
			"question or a request you can act on.\n",
		limit,
	)
}

// capBrief cuts a reply to the cap at a word boundary and ends it with an
// ellipsis that counts toward the cap. A reply inside the cap is untouched.
func capBrief(content string, limit int) string {
	if limit <= 0 || runeLen(content) <= limit {
		return content
	}
	runes := []rune(content)
	if limit == 1 {
		return "…"
	}
	cut := runes[:limit-1]
	// Back up to a word boundary when one sits in the back third, so a long
	// unbroken run is cut where it stands instead of being dropped whole.
	for i := len(cut) - 1; i >= len(cut)*2/3; i-- {
		if unicode.IsSpace(cut[i]) {
			cut = cut[:i]
			break
		}
	}
	trimmed := strings.TrimRightFunc(string(cut), func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",;:-", r)
	})
	return trimmed + "…"
}

// fitReply cuts a brief room's reply to its cap with no attachment. Other rooms
// take the overflow path, and service suffixes count against the cap.
func (a *Agent) fitReply(turn turnIO, reply string, facts serviceFacts) (content, whole string) {
	limit := replyLimitOf(turn)
	if brief := a.briefLimitFor(turn); brief > 0 {
		if limit <= 0 || brief < limit {
			limit = brief
		}
		return assembleReplyFacts(reply, limit, facts), nothingWithheld
	}
	return fitWithOverflow(reply, limit, facts)
}

// pageLineFor is the page instruction for a brief room, else nothing.
func (a *Agent) pageLineFor(turn turnIO) string {
	if a.briefLimitFor(turn) <= 0 {
		return ""
	}
	return a.cfg.pageLine()
}
