package community

import (
	"regexp"
	"strings"
)

// Removing the block a check refused, rather than the message around it.

// noticeRedacted marks where a block was removed. It renders in the harness
// notice shape, which model prose cannot forge.
var noticeRedacted = harnessNotice("content removed by a response check")

// redactableRules are the refusals one block can carry by itself. An allowlist
// rather than a default.
var redactableRules = map[string]struct{}{
	replyCheckInventedChannel:      {},
	replyCheckInventedVersion:      {},
	replyCheckClaimedAction:        {},
	replyCheckTrackerAction:        {},
	replyCheckContinuingWork:       {},
	replyCheckAbsentMechanic:       {},
	replyCheckPresentMechanic:      {},
	replyCheckRateClaim:            {},
	replyCheckUnfetchedSource:      {},
	replyCheckCategoryAbsence:      {},
	replyCheckSuperlative:          {},
	replyCheckSuperlativeUnsourced: {},
	replyCheckToolCallMarkup:       {},
	replyCheckSelfAttributed:       {},
}

// backReference opens a block that leans on the one before it, such as "so the
// above is from general knowledge". Once that block is removed it points at nothing.
var backReference = regexp.MustCompile(
	`(?i)^[\s.…\-–—*_>"'(]*(?:(?:and|but|so|as|thus|therefore|hence)\s+)?` +
		`(?:the\s+(?:above|previous|preceding|former|latter)|above|as\s+(?:above|mentioned|noted|stated|described)|` +
		`this|that|these|those|it|they|such|which)\b`,
)

// statedRate is a percent or a rate beside a figure, what a removed claim leaned on.
var statedRate = regexp.MustCompile(`(?i)\d\s*%|\bpercent(?:age)?\b|\brate\b[^.\n]{0,40}\d`)

// claimedTerms lists the mechanic words a block's presence or absence claims name.
func claimedTerms(text string) []string {
	var terms []string
	for _, at := range presentMechanicClaim.FindAllStringSubmatchIndex(text, -1) {
		if at[2] >= 0 {
			terms = append(terms, absentMechanicTerms(text[at[2]:at[3]])...)
		} else {
			terms = append(terms, absentSubjectTerms(text[:at[0]])...)
		}
	}
	for _, match := range absentMechanicClaim.FindAllStringSubmatch(text, -1) {
		terms = append(terms, absentMechanicTerms(match[1])...)
	}
	for _, claim := range []*regexp.Regexp{absentMechanicNegated, absentMechanicHedged} {
		for _, at := range claim.FindAllStringIndex(text, -1) {
			terms = append(terms, absentSubjectTerms(text[:at[0]])...)
		}
	}
	return terms
}

// danglingRate refers to a rate or setting with no figure of its own, such as
// "so the default rate applies", which presupposes the removed claim stated one.
var danglingRate = regexp.MustCompile(
	`(?i)\b(?:the|this|that|its)\s+(?:(?:default|standard|usual|current|base|vanilla)\s+)?` +
		`(?:rate|tax|fee|tariff|percentage|setting|override)\b`)

// removeDanglingRates drops a kept, figure-free block that refers to the rate of
// a claim already removed. COI-6237, trace 44e2fe9b.
func removeDanglingRates(blocks []replyBlock, keep []bool) int {
	removed := 0
	for index, block := range blocks {
		if !keep[index] || !anyRemovedBefore(keep, index) ||
			!danglingRate.MatchString(block.text) || strings.ContainsAny(block.text, "0123456789") {
			continue
		}
		keep[index] = false
		removed++
	}
	return removed
}

func anyRemovedBefore(keep []bool, index int) bool {
	for earlier := 0; earlier < index; earlier++ {
		if !keep[earlier] {
			return true
		}
	}
	return false
}

// removeSiblingRates drops a kept block stating a rate about a removed claim's terms.
func removeSiblingRates(blocks []replyBlock, keep []bool) int {
	var gone []string
	for index, block := range blocks {
		if !keep[index] {
			gone = append(gone, claimedTerms(block.text)...)
		}
	}
	removed := 0
	for index, block := range blocks {
		if !keep[index] || !statedRate.MatchString(block.text) {
			continue
		}
		lower := strings.ToLower(block.text)
		for _, term := range gone {
			if strings.Contains(lower, term) {
				keep[index] = false
				removed++
				break
			}
		}
	}
	return removed
}

// listItem begins a block with no blank line before it, which is the shape the
// reply in sirens-echo#796 had: one bullet per server, twelve of them.
var listItem = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+`)

// replyBlock is one independently removable piece of a reply, carrying the
// separator that preceded it so the remainder rejoins in the original shape.
type replyBlock struct {
	gap  string
	text string
}

// splitReplyBlocks cuts a reply at blank lines and at list items, because a
// bulleted answer has no blank lines to cut at.
func splitReplyBlocks(reply string) []replyBlock {
	blocks := make([]replyBlock, 0, 8)
	current := make([]string, 0, 4)
	blanks := 0
	pendingGap := ""
	flush := func() {
		if len(current) == 0 {
			return
		}
		blocks = append(blocks, replyBlock{gap: pendingGap, text: strings.Join(current, "\n")})
		current = current[:0]
	}
	for _, line := range strings.Split(reply, "\n") {
		if strings.TrimSpace(line) == "" {
			flush()
			blanks++
			continue
		}
		if listItem.MatchString(line) {
			flush()
		}
		if len(current) == 0 {
			pendingGap = ""
			if len(blocks) > 0 {
				pendingGap = strings.Repeat("\n", blanks+1)
			}
			blanks = 0
		}
		current = append(current, line)
	}
	flush()
	return blocks
}

// keptText is the model's surviving prose with no notice in it, which is what
// the checks have to pass. Service-authored text is never put to them.
func keptText(blocks []replyBlock, keep []bool) string {
	var out strings.Builder
	first := true
	for index, block := range blocks {
		if !keep[index] {
			continue
		}
		if !first {
			out.WriteString(block.gap)
		}
		out.WriteString(block.text)
		first = false
	}
	return out.String()
}

// renderRedacted puts a notice where each removal was, so the gap is visible
// in place rather than the message silently reading as complete.
func renderRedacted(blocks []replyBlock, keep []bool) string {
	var out strings.Builder
	marked := false
	for index, block := range blocks {
		if keep[index] {
			out.WriteString(block.gap)
			out.WriteString(block.text)
			marked = false
			continue
		}
		// Adjacent removals share one mark. Two identical notices in a row
		// describe the same hole twice.
		if marked {
			continue
		}
		out.WriteString(block.gap)
		out.WriteString(noticeRedacted)
		marked = true
	}
	return out.String()
}

// redactRefusedBlocks removes the blocks carrying the refusal and returns the
// remainder, or reports that the reply has to be refused whole.
func (a *Agent) redactRefusedBlocks(
	reply string,
	rule string,
	prompt TurnPrompt,
	result CompletionResult,
) (string, int, bool) {
	if _, ok := redactableRules[rule]; !ok {
		return "", 0, false
	}
	blocks := splitReplyBlocks(reply)
	// One block is the whole message, so removing it saves nothing.
	if len(blocks) < 2 {
		return "", 0, false
	}
	keep := make([]bool, len(blocks))
	removed := 0
	for index, block := range blocks {
		_, blockRule, err := a.runReplyChecks(block.text, prompt, result)
		// Tied to the rule that refused the message, so a block disagreeing in
		// isolation about some other rule cannot be removed for it.
		if err != nil && blockRule == rule {
			removed++
			continue
		}
		keep[index] = true
	}
	// A kept block that leans on a removed one goes with it, chained.
	for index := 1; index < len(blocks); index++ {
		if keep[index] && !keep[index-1] && backReference.MatchString(blocks[index].text) {
			keep[index] = false
			removed++
		}
	}
	if rule == replyCheckPresentMechanic || rule == replyCheckAbsentMechanic {
		removed += removeSiblingRates(blocks, keep)
		removed += removeDanglingRates(blocks, keep)
	}
	if removed == 0 || removed > maxRedactedBlocks || removed == len(blocks) {
		return "", 0, false
	}
	kept := keptText(blocks, keep)
	if strings.TrimSpace(kept) == "" {
		return "", 0, false
	}
	// The authority. What survives has to pass every check on its own, not
	// merely lack the block that was removed.
	if _, _, err := a.runReplyChecks(kept, prompt, result); err != nil {
		return "", 0, false
	}
	return renderRedacted(blocks, keep), removed, true
}
