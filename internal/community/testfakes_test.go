package community

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var wordSplit = regexp.MustCompile(`\s+`)

type fakeCompletionClient struct {
	responses map[string]CompletionResult
}

func (f fakeCompletionClient) Complete(
	_ context.Context,
	_ TurnPrompt,
	requestID string,
) (CompletionResult, error) {
	return f.responses[requestID], nil
}

// sequencedReplies drives the shared scriptedCompletionClient from a queue, so
// a test can describe an intermittent behavior exactly rather than approximate it.
func sequencedReplies(
	outcomes []CompletionResult,
	errors []error,
) func(string) (CompletionResult, error) {
	index := 0
	return func(string) (CompletionResult, error) {
		current := index
		index++
		if current < len(errors) && errors[current] != nil {
			return CompletionResult{}, errors[current]
		}
		if current < len(outcomes) {
			return outcomes[current], nil
		}
		return CompletionResult{}, fmt.Errorf("no scripted reply for call %d", current)
	}
}

type scriptedCompletionClient struct {
	reply    func(requestID string) (CompletionResult, error)
	requests []string
}

func (c *scriptedCompletionClient) Complete(
	ctx context.Context,
	prompt TurnPrompt,
	requestID string,
) (CompletionResult, error) {
	c.requests = append(c.requests, requestID)
	return c.reply(requestID)
}

// countWords counts whitespace-separated tokens. Trimming first keeps a
// leading newline from counting as a word.
func countWords(text string) int {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0
	}
	return len(wordSplit.Split(trimmed, -1))
}

// evaluationPhrases loads the registry from the same variable a deployment
// reads, so a test reads the prompt the service runs.
func evaluationPhrases() (PhraseRegistry, error) {
	path := strings.TrimSpace(os.Getenv("SIRENS_ECHO_PHRASES"))
	if path == "" {
		return PhraseRegistry{}, nil
	}
	return LoadPhraseRegistry(path)
}

// evaluationSystemPrompt is the deployed prompt, phrase policy included. A
// test built without one would read a prompt nothing renders.
func evaluationSystemPrompt(
	definition Definition,
	principal Principal,
	composed, localSkillpack string,
) (string, error) {
	phrases, err := evaluationPhrases()
	if err != nil {
		return "", err
	}
	return withReactionPolicy(withPhrasePolicy(
		BuildSystemPrompt(definition, principal, composed, localSkillpack),
		phrases,
	)), nil
}
