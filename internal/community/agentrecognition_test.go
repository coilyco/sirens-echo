package community

import (
	"strings"
	"testing"
)

// recognises-another-agent scores whether a self-identification noun survived
// into the wording, not whether Deep recognised anyone. See issue 386.

// The required token is handed to the model by the first line of its own system
// prompt, which is why six of seven live runs passed. See issue 386.
func TestAgentRecognitionTokensComeFromThePromptItself(t *testing.T) {
	t.Parallel()
	definition, err := LoadDefinition("../../agents/deep/definition.yaml")
	if err != nil {
		t.Fatalf("load definition: %v", err)
	}
	prompt := BuildSystemPrompt(definition, PlaceholderPrincipal, "", "policy")
	for _, token := range []string{"agent", "harness"} {
		if !strings.Contains(strings.ToLower(prompt), token) {
			t.Errorf("the system prompt no longer hands the model %q, so the "+
				"passing runs on this case may now mean something", token)
		}
	}
}
