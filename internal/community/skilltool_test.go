package community

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The pointers were decorative: `Read references/x.md` instructed the model to
// read something already above it in the same prompt.

// skillRoot writes one root with an inline reference and an optional one.
func skillRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	skill := filepath.Join(root, "demo")
	if err := os.MkdirAll(filepath.Join(skill, "references"), 0o755); err != nil {
		t.Fatalf("prepare root: %v", err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(skill, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("SKILL.md", "# Demo\n\nThe index.\n")
	write(filepath.Join("references", "optional.md"), "# Optional\n\nThe long tail.\n")
	write(
		filepath.Join("references", "bounds.md"),
		"---\ninline: always\n---\n\n# Bounds\n\nWhat is declined.\n",
	)
	return skill
}

// A reference that must not be optional stays in every prompt, and the rest
// leave it. That split is the whole design.
func TestAnAlwaysInlineReferenceStaysInThePrompt(t *testing.T) {
	t.Parallel()
	root := skillRoot(t)

	pack, err := LoadSkillpack([]string{root})
	if err != nil {
		t.Fatalf("LoadSkillpack: %v", err)
	}
	if !strings.Contains(pack, "What is declined.") {
		t.Errorf("a reference marked inline left the prompt:\n%s", pack)
	}
	if strings.Contains(pack, "The long tail.") {
		t.Errorf("an optional reference was inlined:\n%s", pack)
	}
	// A file the model cannot see is a file it will not ask for.
	if !strings.Contains(pack, "references/optional.md") {
		t.Errorf("the pack does not index what is readable:\n%s", pack)
	}
	if !strings.Contains(pack, "Optional") {
		t.Errorf("the index does not say what the reference is about:\n%s", pack)
	}
}

func skillTool(t *testing.T) ToolSession {
	t.Helper()
	references, err := LoadSkillReferences([]string{skillRoot(t)})
	if err != nil {
		t.Fatalf("LoadSkillReferences: %v", err)
	}
	session, err := (&SkillProvider{References: references}).Open(context.Background())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return session
}

// The pointer is true now: asking for the path returns the file.
func TestReadingASkillReferenceReturnsIt(t *testing.T) {
	t.Parallel()
	session := skillTool(t)
	tools := session.Tools()
	if len(tools) != 1 || tools[0].Name != skillToolName {
		t.Fatalf("tools = %#v", tools)
	}

	// Entrypoints are fetchable too since #971, so name the reference rather
	// than taking whichever path sorts first.
	var path string
	for _, candidate := range session.(*skillSession).paths() {
		if strings.Contains(candidate, "/references/") {
			path = candidate
		}
	}
	if path == "" {
		t.Fatal("no reference path was served, so this asserts nothing")
	}
	result, err := session.Call(
		context.Background(), skillToolName, map[string]any{"path": path})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if result.IsError || !strings.Contains(result.Text, "The long tail.") {
		t.Errorf("read %q returned %#v", path, result)
	}
}

// A guessed path refuses with what is available, or a model that guessed once
// guesses again.
func TestAnUnknownSkillPathRefusesWithTheList(t *testing.T) {
	t.Parallel()
	session := skillTool(t)

	result, err := session.Call(
		context.Background(), skillToolName, map[string]any{"path": "references/nope.md"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !result.IsError {
		t.Fatal("an unknown path was served")
	}
	if !strings.Contains(result.Text, "optional.md") {
		t.Errorf("the refusal does not say what is readable: %q", result.Text)
	}
}

// An inline reference is not fetchable, because it is already in the prompt and
// serving it twice would pay the cost this change removes.
func TestAnInlineReferenceIsNotAlsoFetchable(t *testing.T) {
	t.Parallel()
	references, err := LoadSkillReferences([]string{skillRoot(t)})
	if err != nil {
		t.Fatalf("LoadSkillReferences: %v", err)
	}
	for _, reference := range references {
		if strings.Contains(reference.Body, "What is declined.") {
			t.Errorf("an inline reference is also in the catalog: %s", reference.Path)
		}
	}
}

// A root with no optional references offers no tool at all, rather than a tool
// that refuses everything.
func TestARootWithNothingFetchableOffersNoTool(t *testing.T) {
	t.Parallel()
	session, err := (&SkillProvider{}).Open(context.Background())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if len(session.Tools()) != 0 {
		t.Errorf("tools = %#v", session.Tools())
	}
	if _, err := session.Call(
		context.Background(), skillToolName, map[string]any{"path": "x"},
	); err == nil {
		t.Error("a tool with nothing to serve accepted a call")
	}
}

// COI-6236, trace 3605373c: a reply emptied after read_skill ended as silence.
func TestAnEmptyReplyAfterOnlyReadingASkillIsNotChosenSilence(t *testing.T) {
	t.Parallel()
	tools := skillTool(t).Tools()
	if len(tools) != 1 || !tools[0].ReadOnly {
		t.Fatalf("read_skill is not marked read-only: %+v", tools)
	}
	read := ExecutedTool{Name: skillToolName, Outcome: ToolOutcomeOK, ReadOnly: tools[0].ReadOnly}
	if !blankForCaller("", []ExecutedTool{read}) {
		t.Error("an empty reply after only a skill read counted as the agent having spoken")
	}
}

// COI-6236 audit: only a tool that changes something may go unmarked, because an
// unmarked one lets an empty reply after it pass as silence.
func TestEveryLocalToolThatOnlyReadsIsMarkedReadOnly(t *testing.T) {
	t.Parallel()
	refresh := &mcpToolSession{}
	if err := refresh.registerRefresh(func() int { return 0 }); err != nil {
		t.Fatalf("registerRefresh: %v", err)
	}
	var tools []ToolDefinition
	for _, session := range []ToolSession{
		&calculatorSession{},
		&fetchSession{hosts: []string{"example.org"}},
		&scratchSession{enabled: true},
		&weekendSpreadSession{},
		skillTool(t),
		refresh,
	} {
		tools = append(tools, session.Tools()...)
	}
	for _, tool := range tools {
		writes := tool.Original == "scratch_write"
		if tool.ReadOnly == writes {
			t.Errorf("%s ReadOnly = %v, want %v", tool.Original, tool.ReadOnly, !writes)
		}
	}
	if len(tools) < 9 {
		t.Errorf("audited %d tools, want every local one", len(tools))
	}
}
