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

func TestASnippetScrubsMentionsAndQuotedMemberTextButKeepsStoreAndItemNames(t *testing.T) {
	t.Parallel()
	draft := "Hey <@123456789012345678> and <@!42>, <@&99> in <#7>. @niki said " +
		"\"I only buy scrap meat\" and “wheat is mine”.\n" +
		"> you asked about wheat\n" +
		"- **Wheat** — 0.1 Nettyrium at thejaxx's Botulism Central\n" +
		"> 🔨 ✅ `eco-game.find_trade`"
	got := replySnippet(draft)
	for _, leak := range []string{"123456789", "<@!42>", "<@&99>", "niki", "scrap meat", "wheat is mine", "you asked"} {
		if strings.Contains(got, leak) {
			t.Errorf("the snippet kept %q:\n%s", leak, got)
		}
	}
	for _, evidence := range []string{"Wheat", "0.1 Nettyrium", "thejaxx's Botulism Central", "> 🔨 ✅ `eco-game.find_trade`", "<@user>", `"[quoted]"`} {
		if !strings.Contains(got, evidence) {
			t.Errorf("the snippet lost %q:\n%s", evidence, got)
		}
	}
}
