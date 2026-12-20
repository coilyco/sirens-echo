package community

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The lane guard refuses a gate run from main when AGENTS.md frontmatter
// declares pull-request-and-merge. Behaviour, not source text.

// laneFixture is a throwaway repository, because the guard reads a branch name
// and a declared workflow and nothing else about the tree.
func laneFixture(t *testing.T, workflow, branch string) string {
	t.Helper()
	root := t.TempDir()
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "task.sh"))
	if err != nil {
		t.Fatalf("resolve the script: %v", err)
	}
	body := "---\nward:\n  workflow: " + workflow + "\n---\n"
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte(body), 0o600); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o750); err != nil {
		t.Fatalf("mkdir scripts: %v", err)
	}
	source, err := os.ReadFile(script)
	if err != nil {
		t.Fatalf("read the script: %v", err)
	}
	copied := filepath.Join(root, "scripts", "task.sh")
	if err := os.WriteFile(copied, source, 0o700); err != nil {
		t.Fatalf("copy the script: %v", err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", branch},
		{"-c", "user.email=qa@example.invalid", "-c", "user.name=qa",
			"commit", "-q", "--allow-empty", "-m", "fixture"},
	} {
		command := exec.Command("git", args...)
		command.Dir = root
		if out, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	// The wrapper installs the commit hook when none is present, which costs
	// seconds per fixture and is not what this test is about.
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatalf("write a placeholder hook: %v", err)
	}
	return root
}

// shadowGo holds one failing go for the front of PATH: a host with go in /usr/bin
// ran it, and go writes telemetry under HOME, the fixture (COI-5373).
func shadowGo(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	stub := []byte("#!/bin/sh\necho 'go: not available to the lane gate fixture' >&2\nexit 127\n")
	if err := os.WriteFile(filepath.Join(bin, "go"), stub, 0o700); err != nil {
		t.Fatalf("write the go stub: %v", err)
	}
	return bin
}

// runLaneGate returns the guard's own refusal, or empty when it stayed quiet.
// The gate continues into build after the guard, which a fixture cannot pass.
func runLaneGate(t *testing.T, root string) string {
	t.Helper()
	// Executed directly rather than through a shell, so nothing here is parsed
	// as a shell word. The script carries its own interpreter.
	command := exec.Command(filepath.Join(root, "scripts", "task.sh"), "gate")
	command.Dir = root
	// The pared PATH keeps git and bash, and the stub keeps a run the guard
	// allows from reaching a real build, which fails at the next step instead.
	command.Env = []string{"PATH=" + shadowGo(t) + ":/usr/bin:/bin", "HOME=" + root}
	output, _ := command.CombinedOutput()
	for _, line := range strings.Split(string(output), "\n") {
		if strings.HasPrefix(line, "gate: this repository is on the") {
			return line
		}
	}
	return ""
}

// Every lane that lands through review, because the guard once named only
// pull-request-and-merge and renaming this repo's lane switched it off.
func TestTheLaneGateRefusesAGateRunFromMain(t *testing.T) {
	t.Parallel()
	for _, lane := range []string{
		"pull-request-and-merge", "pull-request", "remote-branch-only",
	} {
		refusal := runLaneGate(t, laneFixture(t, lane, "main"))
		if refusal == "" {
			t.Errorf("the gate ran from main on the %s lane, so an agent can push "+
				"straight to main with every check green. See issue 329", lane)
			continue
		}
		if !strings.Contains(refusal, lane) {
			t.Errorf("the refusal does not name the declared lane: %q", refusal)
		}
	}
}

// The two halves the guard must separate. A branch on the same lane, and main
// on a repository that never declared the lane, both have to run.
func TestTheLaneGateStaysQuietWhenItShould(t *testing.T) {
	t.Parallel()
	for name, fixture := range map[string]string{
		"a branch on the pull-request lane": laneFixture(t, "pull-request-and-merge", "qa/topic"),
		"main on a lane that lands there":   laneFixture(t, "merge-remote-main", "main"),
		"main where no lane is declared":    laneFixture(t, "", "main"),
	} {
		if refusal := runLaneGate(t, fixture); refusal != "" {
			t.Errorf("%s was refused, so the guard blocks work it should allow: %q",
				name, refusal)
		}
	}
}

// The cleanup flake (COI-5373): a go on the host PATH ran in the fixture and wrote
// its telemetry into the directory the test was about to remove.
func TestTheLaneGateFixtureIsLeftFreeOfToolchainWrites(t *testing.T) {
	t.Parallel()
	root := laneFixture(t, "pull-request-and-merge", "qa/topic")
	runLaneGate(t, root)
	for _, name := range []string{".config", ".cache", "go"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			t.Errorf("the gate left %s in the fixture, so a toolchain ran there", name)
		}
	}
}
