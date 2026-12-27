package community

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func answerBody(t *testing.T, content string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{"choices": []any{map[string]any{
		"finish_reason": "stop", "message": map[string]any{"content": content},
	}}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return body
}

func longList(items int) string {
	lines := make([]string, items)
	for index := range lines {
		lines[index] = fmt.Sprintf("- Item %02d sells corn at 0.10 Credit each at the Fern Mill store", index)
	}
	return strings.Join(lines, "\n")
}

// COI-3373: a repair that lands over the cap is trimmed at an item boundary
// instead of refused.
func TestAnOverCapReplyStillOverAfterRepairShipsTrimmedAtAnItemBoundary(t *testing.T) {
	t.Parallel()
	original := longList(40)
	server, seen := requestsSeen(t, answerBody(t, original), answerBody(t, original))

	got, err := completeOnce(server)
	if err != nil {
		t.Fatalf("an over-cap reply was refused instead of trimmed: %v", err)
	}
	if runeLen(got.Content) > 1800 {
		t.Errorf("trimmed reply is %d runes, over the cap", runeLen(got.Content))
	}
	if !strings.HasSuffix(got.Content, noticeTrimmed) {
		t.Error("the trimmed reply carries no notice that it is partial")
	}
	body := strings.TrimSuffix(got.Content, "\n\n"+noticeTrimmed)
	kept := strings.Split(body, "\n")
	whole := strings.Split(original, "\n")
	if len(kept) == 0 || len(kept) >= len(whole) {
		t.Fatalf("kept %d of %d items", len(kept), len(whole))
	}
	for index, line := range kept {
		if line != whole[index] {
			t.Fatalf("item %d was cut mid-item: %q", index, line)
		}
	}
	if len(seen()) != 2 {
		t.Errorf("model calls = %d, want the first and one repair", len(seen()))
	}
}

func TestAnOverCapReplyFixedByRepairShipsTheRepairUntouched(t *testing.T) {
	t.Parallel()
	repaired := longList(5)
	server, _ := requestsSeen(t, answerBody(t, longList(40)), answerBody(t, repaired))

	got, err := completeOnce(server)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got.Content != repaired {
		t.Errorf("content = %q, want the repaired reply untouched", got.Content)
	}
}

// COI-6095, 541aa17f: a lone block over the cap trims at a word rather than refusing.
func TestALoneBlockOverTheCapIsCutAtAWordWithTheNotice(t *testing.T) {
	t.Parallel()
	one := "- " + strings.Repeat("corn ", 500)
	server, _ := requestsSeen(t, answerBody(t, one), answerBody(t, one))

	got, err := completeOnce(server)
	if err != nil {
		t.Fatalf("a lone oversize block was refused: %v", err)
	}
	if runeLen(got.Content) > 1800 || !strings.HasSuffix(got.Content, noticeTrimmed) {
		t.Errorf("reply = %d runes, want under the cap with the notice", runeLen(got.Content))
	}
	body := strings.TrimSuffix(got.Content, "\n\n"+noticeTrimmed)
	if !strings.HasSuffix(body, "corn") {
		t.Errorf("the cut landed inside a word: ...%q", body[len(body)-8:])
	}
}

func TestALoneBlockCutPrefersTheLastSentenceEnd(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("Corn sells at the mill. ", 120)
	got, ok := trimOverLong(text, replyTooLongError{got: runeLen(text), limit: 400})
	if !ok || !strings.HasPrefix(got, "Corn sells at the mill.") || !strings.Contains(got, "mill.\n\n") {
		t.Errorf("trim = %q, %v, want a cut at a sentence end", got, ok)
	}
}

func TestANonLengthGateFailureIsStillRefusedAfterRepair(t *testing.T) {
	t.Parallel()
	server, _ := requestsSeen(t, answerBody(t, ""), answerBody(t, ""))

	if _, err := completeOnce(server); !errors.Is(err, ErrResponseRepairExhausted) {
		t.Fatalf("err = %v, want ErrResponseRepairExhausted for an empty reply", err)
	}
}

// COI-6095, d0af9630: a style miss ships on a short reply, so it must not veto a trim.
func TestAStyleMissDoesNotVetoATrim(t *testing.T) {
	t.Parallel()
	loud := "Great find!\n" + longList(40)
	server, _ := requestsSeen(t, answerBody(t, loud), answerBody(t, loud))

	got, err := completeOnce(server)
	if err != nil {
		t.Fatalf("a style miss refused the trim: %v", err)
	}
	if !strings.HasSuffix(got.Content, noticeTrimmed) {
		t.Error("the trimmed reply carries no notice")
	}
}

// The notice rides in the content the post-completion checks read, so it must
// pass every reply rule on its own.
func TestTheTrimNoticePassesTheReplyChecks(t *testing.T) {
	t.Parallel()
	for name, err := range map[string]error{
		"style":     ValidateNeutralStyle(noticeTrimmed),
		"markup":    ValidateNoToolCallMarkup(noticeTrimmed),
		"grounding": ValidateGrounding(noticeTrimmed, ""),
		"identity":  ValidateIdentityClaim(noticeTrimmed, Principal{}),
	} {
		if err != nil {
			t.Errorf("%s refused the trim notice: %v", name, err)
		}
	}
}

// COI-3373, 64dbb6de: a length finish with content shipped cut mid-list, unmarked.
func TestAReplyTheOutputLimitEndedIsCutAtTheLastWholeBlockWithANotice(t *testing.T) {
	t.Parallel()
	partial := "- Fish Egg - 0.04 Credit\n- Fish Stick - 0.16 Credit\n- Raw F"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
			"finish_reason": "length", "message": map[string]any{"content": partial},
		}}})
		_, _ = writer.Write(body)
	}))
	defer server.Close()
	client := ProxyClient{
		BaseURL: server.URL, Model: "selected-model", AuditRole: "community",
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
	}
	result, err := client.Complete(context.Background(), TurnPrompt{System: "s", Message: "u"}, "request")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if strings.Contains(result.Content, "Raw F") {
		t.Errorf("the half-written item shipped: %q", result.Content)
	}
	if !strings.HasSuffix(result.Content, noticeCut) || !strings.Contains(result.Content, "Fish Stick") {
		t.Errorf("reply = %q, want the whole items and the cut notice", result.Content)
	}
}

func TestTheCutNoticePassesTheReplyChecks(t *testing.T) {
	t.Parallel()
	if err := ValidateNeutralStyle(noticeCut); err != nil {
		t.Errorf("style refused the cut notice: %v", err)
	}
	if err := ValidateGrounding(noticeCut, ""); err != nil {
		t.Errorf("grounding refused the cut notice: %v", err)
	}
}
