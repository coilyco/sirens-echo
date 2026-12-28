package community

import (
	"strings"
	"testing"
)

func TestAReplySnippetKeepsASmallDraftWholeAndCutsALongOneOnARune(t *testing.T) {
	t.Parallel()
	if got := replySnippet("short"); got != "short" {
		t.Errorf("a short draft changed: %q", got)
	}
	long := strings.Repeat("é", replySnippetRunes+50)
	got := replySnippet(long)
	if len([]rune(got)) != replySnippetRunes || strings.ContainsRune(got, '\uFFFD') {
		t.Errorf("a long draft was cut to %d runes or mid-rune", len([]rune(got)))
	}
}
