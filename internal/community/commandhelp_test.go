package community

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

type systemCapture struct{ system string }

func (c *systemCapture) Complete(
	_ context.Context,
	prompt TurnPrompt,
	_ string,
) (CompletionResult, error) {
	c.system = prompt.System
	return CompletionResult{Content: "Use /law add to save a law and /law find to look one up."}, nil
}

// The turn's model is told what the registered /law serves, form fields included.
func TestATurnKnowsTheRegisteredLawCommands(t *testing.T) {
	t.Parallel()
	agent := httpTurnAgent(t)
	capture := &systemCapture{}
	agent.completions = capture
	laws, err := newLawWidgetNoted(NewMemoryContentStore(nil), nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("law widget: %v", err)
	}
	if agent.widgets, err = newWidgetRouter(laws); err != nil {
		t.Fatalf("router: %v", err)
	}
	agent.describeCommands()

	recorder := postTurn(t, agent, "law-help", `{"content":"what is /law for?"}`)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "/law find") {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body)
	}
	for _, sub := range laws.Definition().Subcommands {
		if !strings.Contains(capture.system, "- /law "+sub.Name) {
			t.Errorf("registered /law %s is not described", sub.Name)
		}
	}
	for _, field := range lawContentType(nil).Fields {
		if !strings.Contains(capture.system, field.Label) {
			t.Errorf("form field %q is not described", field.Label)
		}
	}
	if !strings.Contains(capture.system, "/law find describe:<") {
		t.Errorf("find's parameter is missing: %q", capture.system)
	}
}

// A deployment with no widgets must not claim a command it never registered.
func TestNoRegisteredWidgetsDescribeNothing(t *testing.T) {
	t.Parallel()
	agent := httpTurnAgent(t)
	before := agent.systemPrompt
	agent.describeCommands()
	if agent.systemPrompt != before {
		t.Errorf("prompt changed with no widgets: %q", agent.systemPrompt)
	}
}

func TestAFormFieldsNotesStaySeparated(t *testing.T) {
	t.Parallel()
	got := addFormHelp([]contentField{
		{Label: "Both", Description: "One line.", Options: []modalChoice{{Label: "A"}}, Optional: true},
		{Label: "Bare"},
		{Label: "Only", Optional: true},
	})
	const want = ` It opens a form: "Both" (One line, pick one of A, optional); "Bare"; "Only" (optional).`
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
