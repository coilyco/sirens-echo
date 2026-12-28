package community

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// COI-5973: nine fetches to a refused wiki host ate the turn's rounds.
func TestFetchSessionWithdrawsOnARepeatedRefusedHost(t *testing.T) {
	t.Parallel()
	session := fetchSessionFor(t, "eco.coilyco.ai")
	first, _ := session.Call(t.Context(), fetchToolName, map[string]any{"url": "https://wiki.play.eco/a"})
	if !first.IsError || first.Withdraw || !strings.Contains(first.Text, "not a host") {
		t.Fatalf("first refusal = %+v, want the plain reason and no withdrawal", first)
	}
	again, _ := session.Call(t.Context(), fetchToolName, map[string]any{"url": "https://wiki.play.eco/b"})
	if !again.Withdraw {
		t.Fatalf("a second ask for the same refused host = %+v, want Withdraw", again)
	}
	other, _ := session.Call(t.Context(), fetchToolName, map[string]any{"url": "https://other.example/x"})
	if other.Withdraw {
		t.Error("a different refused host withdrew tools on its first refusal")
	}
	bad, _ := session.Call(t.Context(), fetchToolName, map[string]any{"url": "http://eco.coilyco.ai/x"})
	if bad.Withdraw {
		t.Error("a malformed or non-https url withdrew tools")
	}
}

func TestARefusedHostAskedTwiceWithdrawsToolsForTheTurn(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		round := calls.Add(1)
		withdrawn := false
		for _, message := range body.Messages {
			if text, ok := message.Content.(string); ok && strings.Contains(text, "refused twice") {
				withdrawn = true
			}
		}
		if withdrawn && body.ToolChoice != toolChoiceNone {
			t.Errorf("tool_choice after the withdrawal = %v, want none", body.ToolChoice)
		}
		writer.Header().Set("Content-Type", "application/json")
		if withdrawn {
			_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"Answered from what was gathered."}}]}`))
			return
		}
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"id":"c` +
			string(rune('0'+round)) + `","type":"function","function":{"name":"fetch_url",` +
			`"arguments":"{\"url\":\"https://wiki.play.eco/p` + string(rune('0'+round)) + `\"}"}}]}}]}`))
	}))
	defer server.Close()

	client := ProxyClient{
		BaseURL: server.URL, Model: "selected-model", AuditRole: "community",
		Attribution: "Sirens Echo", HTTPClient: &http.Client{Timeout: 5 * time.Second},
		Tools: &FetchProvider{Hosts: []string{"eco.coilyco.ai"}},
	}
	result, err := client.Complete(context.Background(), TurnPrompt{System: "s", Message: "u"}, "request")
	if err != nil {
		t.Fatalf("a refused host asked twice failed the turn: %v", err)
	}
	if !strings.Contains(result.Content, "Answered from what was gathered") {
		t.Errorf("reply = %q, want the answer given after the withdrawal", result.Content)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("model calls = %d, want 3: two refused asks and the answer", got)
	}
}
