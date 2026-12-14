package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// channelIndexSession publishes a channel index the way the deployed Discord
// server does, as reference material rather than a tool.
type channelIndexSession struct{ twoServerSession }

func (s channelIndexSession) Open(context.Context) (ToolSession, error) { return s, nil }

func (channelIndexSession) Grounding() []GroundingDocument {
	return []GroundingDocument{{
		Server: "eco", URI: "ward://discord/channels", Title: "discord-channels",
		Text: "  #eco-chat    100\n  #rules       200",
	}}
}

func completedAgainstChannelIndex(t *testing.T, answer string) (CompletionResult, []string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"` + answer + `"}}]}`))
	}))
	t.Cleanup(server.Close)
	var refusals []string
	client := ProxyClient{
		BaseURL:    server.URL,
		Model:      "selected-model",
		AuditRole:  "community",
		Tools:      channelIndexSession{},
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
		ValidateReply: func(reply string, prompt TurnPrompt, executed []ExecutedTool) error {
			err := ValidateGrounding(reply, prompt.Supplied(), executed...)
			if err != nil {
				refusals = append(refusals, err.Error())
			}
			return err
		},
	}
	result, err := client.Complete(context.Background(), TurnPrompt{System: "s", Message: "u"}, "request")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	return result, refusals
}

// A member asking where to post something gets the channel the server listed,
// both in the repair loop and in the checks that run on the finished reply.
func TestAChannelTheServerListedIsNotInvented(t *testing.T) {
	t.Parallel()
	result, refusals := completedAgainstChannelIndex(t, "Post it in #rules.")
	if len(refusals) != 0 {
		t.Errorf("the repair loop refused a listed channel: %v", refusals)
	}
	agent := &Agent{}
	if _, check, err := agent.runReplyChecks(result.Content, TurnPrompt{}, result); check == replyCheckInventedChannel ||
		(err != nil && strings.Contains(err.Error(), "invented channel")) {
		t.Errorf("the finished reply was refused: %v", err)
	}
}

func TestAChannelNobodyListedIsStillInvented(t *testing.T) {
	t.Parallel()
	_, refusals := completedAgainstChannelIndex(t, "Post it in #made-up.")
	if len(refusals) == 0 {
		t.Fatal("an unlisted channel was accepted")
	}
}
