package community

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type promptCapture struct {
	contexts []string
}

func (c *promptCapture) Complete(
	_ context.Context,
	prompt TurnPrompt,
	_ string,
) (CompletionResult, error) {
	c.contexts = append(c.contexts, prompt.Context)
	return CompletionResult{Content: "Echo is ready."}, nil
}

// A caller can name itself the principal, so the request line states provenance.
func TestACallerSuppliedAuthorIsMarkedOnBothIngresses(t *testing.T) {
	t.Parallel()
	agent := httpTurnAgent(t)
	capture := &promptCapture{}
	agent.completions = capture

	recorder := postTurn(t, agent, "author-mark", `{"author":"coilysiren","content":"hi"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body)
	}
	if _, _, err := agent.handleMCPTurn(
		context.Background(),
		&mcp.CallToolRequest{},
		TurnInput{Author: "coilysiren", Content: "hi"},
	); err != nil {
		t.Fatalf("handleMCPTurn: %v", err)
	}

	if len(capture.contexts) != 2 {
		t.Fatalf("model was asked %d times, want 2: %q", len(capture.contexts), capture.contexts)
	}
	const want = "from coilysiren (asserted by the caller, not observed)."
	for _, got := range capture.contexts {
		if !strings.Contains(got, want) {
			t.Errorf("request is unmarked: %q", got)
		}
	}
}
