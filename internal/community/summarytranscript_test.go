package community

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func longTurn(results int, size int) *LimitState {
	reasoning := "thinking about the next lookup"
	state := &LimitState{
		Err: ErrBudgetExhausted,
		messages: []chatMessage{
			{Role: "system", Content: "the system prompt"},
			{Role: "user", Content: "the member's question"},
		},
	}
	for index := 0; index < results; index++ {
		state.messages = append(state.messages,
			chatMessage{
				Role: "assistant", ReasoningContent: &reasoning,
				ToolCalls: []chatToolCall{{ID: "c", Type: "function",
					Function: chatCalledFunction{Name: "eco__find_trade", Arguments: `{"store":"s"}`}}},
			},
			chatMessage{Role: "tool", ToolCallID: "c", Content: strings.Repeat("r", size)},
		)
		state.Executed = append(state.Executed, ExecutedTool{
			Name: "eco__find_trade", Server: "eco", Original: "find_trade",
			Arguments: `{"store":"s"}`, Result: strings.Repeat("r", size), Outcome: ToolOutcomeOK, ReadOnly: true,
		})
	}
	state.messages = append(state.messages, chatMessage{Role: "system", Content: toolStuckNotice})
	return state
}

// 4c614428 continued a tool-call pattern it was shown, and 14fdc50c's 236 KB
// input outran the deadline (COI-6248).
func TestTheSummaryReadsFlatResultsNotToolCallHistory(t *testing.T) {
	t.Parallel()
	server := newSummaryServer(t, rawAnswer(`{"choices":[{"finish_reason":"stop","message":{"content":"Two clues, one open."}}]}`))
	defer server.Close()
	state := longTurn(12, 13000)

	if _, err := withdrawnClient(server.URL).SummarizeLimit(t.Context(), state, "request"); err != nil {
		t.Fatalf("SummarizeLimit: %v", err)
	}

	sent := server.last()
	for _, message := range sent.Messages {
		if message.Role == "tool" || len(message.ToolCalls) > 0 || message.ReasoningContent != nil {
			t.Errorf("the summary request carries history it must not: %+v", message)
		}
		if text, _ := message.Content.(string); strings.Contains(text, toolStuckNotice) {
			t.Error("a notice from the tool rounds reached the summary request")
		}
	}
	if first, _ := sent.Messages[1].Content.(string); first != "the member's question" {
		t.Errorf("the member's message did not survive: %q", first)
	}
	encoded, _ := json.Marshal(sent)
	if bound := 12*limitSummaryResultBytes + 8000; len(encoded) > bound {
		t.Errorf("request = %d bytes after 12 results of 13000, want at most %d", len(encoded), bound)
	}
	results, _ := sent.Messages[2].Content.(string)
	if got := strings.Count(results, "first 4000 of 13000 bytes"); got != 12 {
		t.Errorf("%d of 12 results carry the cut marker:\n%.300s", got, results)
	}
}

func TestAResultCutAtTheBoundStaysOnARuneBoundary(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{
		{Name: "eco__a", Server: "eco", Original: "a", Result: "ab" + strings.Repeat("€", 2000), Outcome: ToolOutcomeOK},
		{Name: "eco__b", Server: "eco", Original: "b", Result: "short result", Outcome: ToolOutcomeEmpty},
		{Name: "eco__c", Server: "eco", Original: "c", Result: "no such page", Outcome: ToolOutcomeFailed},
	}

	block := summaryResults(executed)

	if !utf8.ValidString(block) {
		t.Fatal("a cut split a rune")
	}
	for _, want := range []string{
		"Lookup 1 ran eco.a and succeeded", "first 3998 of 6002 bytes",
		"Lookup 2 ran eco.b and found nothing", "short result",
		"Lookup 3 ran eco.c and failed", "no such page",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("block lacks %q:\n%.400s", want, block)
		}
	}
	if strings.Count(block, " bytes:\n") != 1 {
		t.Error("a result under the bound was marked cut")
	}
}

func TestATurnWithNoResultsAddsNoResultsBlock(t *testing.T) {
	t.Parallel()
	state := &LimitState{Err: ErrBudgetExhausted, messages: []chatMessage{
		{Role: "system", Content: "s"}, {Role: "user", Content: "u"},
	}}
	if got := summaryTranscript(state); len(got) != 2 {
		t.Errorf("transcript = %d messages, want the 2 opening ones", len(got))
	}
}
