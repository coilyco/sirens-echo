package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/coilyco/sirens-echo/internal/community/systemone"
)

// COI-2112: the direct path makes one reply per item, and the MCP turn tool
// carries one reply per turn. A two-item price check failed on the second item
// and came back as an error holding only the first block.
func TestMCPTurnAnswersATwoItemPriceCheckInOneNonErrorReply(t *testing.T) {
	var got []map[string]any
	model := &noModelCompletions{}
	jev := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req systemone.Request
		decodeJSON(t, r, &req)
		resp := systemone.Response{}
		for _, q := range req.Questions {
			answer := systemone.Answer{Key: q.Key, Probability: 0.1}
			if strings.HasPrefix(q.Key, toolPickKeyPrefix) {
				answer = systemone.Answer{Key: q.Key, Option: "price_by_stage", Probability: 0.99}
			}
			resp.Answers = append(resp.Answers, answer)
		}
		encodeJSON(t, w, resp)
	}))
	defer jev.Close()

	agent := testJevAgent(t)
	agent.taxonomy = ContentTaxonomy{}
	agent.cfg.JevModel = "jev-latest"
	agent.cfg.JevURL = jev.URL
	agent.cfg.JevDirectTools = true
	agent.completions = model
	agent.tools = stagedServer(t, &got)
	agent.ensureRuntimeDefaults()

	result, out, err := agent.handleMCPTurn(
		context.Background(),
		&mcp.CallToolRequest{},
		TurnInput{Author: "probe", Content: "price check on Iron Bar & Gold Bar?"},
	)

	if err != nil {
		t.Fatalf("handleMCPTurn: %v", err)
	}
	if result.IsError {
		t.Fatalf("IsError = true, content = %v, want a normal reply holding both blocks", result.Content)
	}
	const want = "Iron Bar.\nGold Bar."
	if out.Reply != want {
		t.Errorf("reply = %q, want both items joined %q", out.Reply, want)
	}
	if text := result.Content[0].(*mcp.TextContent).Text; text != want {
		t.Errorf("result text = %q, want %q", text, want)
	}
	if wantCalls := []map[string]any{{"item": "Iron Bar"}, {"item": "Gold Bar"}}; !reflect.DeepEqual(got, wantCalls) {
		t.Errorf("price_by_stage calls = %v, want one per item %v", got, wantCalls)
	}
	if model.calls.Load() != 0 {
		t.Errorf("model calls = %d, want 0 on the direct path", model.calls.Load())
	}
}

func TestFinishWithDirectJoinsForATurnThatTakesOneReply(t *testing.T) {
	agent := testJevAgent(t)
	turn := &httpTurn{transport: transportMCP}

	err := agent.finishWithDirect(context.Background(), turn, []string{"Iron Bar.", "Gold Bar."})

	if err != nil {
		t.Fatalf("finishWithDirect: %v", err)
	}
	if turn.reply != "Iron Bar.\nGold Bar." {
		t.Errorf("reply = %q, want both texts joined by a newline", turn.reply)
	}
}
