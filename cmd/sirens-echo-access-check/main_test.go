package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The gate deploy cannot build itself.

func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "access-policy.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}

const boundedGuild = `schema: coilyco-harness.access.v1
guilds:
  - id: "111111111111111111"
    channels: ["222222222222222222"]
    users: ["333333333333333333"]
`

func TestABoundedPolicyPasses(t *testing.T) {
	t.Parallel()
	if _, err := check(write(t, boundedGuild)); err != nil {
		t.Fatalf("a valid policy was rejected: %v", err)
	}
}

// The check the issue names as the one that matters: an open guild without a
// per-user bound is an unbounded guild.
func TestAnOpenGuildWithoutAPerUserBoundFails(t *testing.T) {
	t.Parallel()
	_, err := check(write(t, `schema: coilyco-harness.access.v1
guilds:
  - id: "111111111111111111"
    channels: ["222222222222222222"]
    users: all
`))
	if err == nil {
		t.Fatal("an open guild with no per-user rate limit was accepted")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "rate") {
		t.Errorf("the reason does not name the missing bound: %v", err)
	}
}

func TestAMissingFileIsAnError(t *testing.T) {
	t.Parallel()
	if _, err := check(filepath.Join(t.TempDir(), "absent.yaml")); err == nil {
		t.Fatal("a missing policy file was accepted")
	}
}

// Strict decoding is the property that catches a typo'd key, which is the
// failure mode a plain YAML parse in another repository cannot see.
func TestAnUnknownFieldIsAnError(t *testing.T) {
	t.Parallel()
	_, err := check(write(t, `schema: coilyco-harness.access.v1
guilds:
  - id: "111111111111111111"
    channels: ["222222222222222222"]
    users: ["333333333333333333"]
    ratelimit: {}
`))
	if err == nil {
		t.Fatal("a misspelled key was accepted, so a typo disables a bound silently")
	}
}

func TestAnUnsupportedSchemaIsAnError(t *testing.T) {
	t.Parallel()
	_, err := check(write(t, `schema: something.else.v9
guilds:
  - id: "111111111111111111"
    channels: ["222222222222222222"]
    users: ["333333333333333333"]
`))
	if err == nil {
		t.Fatal("an unsupported schema was accepted")
	}
}

// The exit codes are the whole interface deploy's CI keys on. A gate that
// prints a failure and exits 0 is worse than no gate.

func TestAValidPolicyExitsZeroAndSaysSo(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	code := run([]string{write(t, boundedGuild)}, &out, &errOut)
	if code != 0 {
		t.Errorf("a valid policy exited %d, want 0: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), ": ok") {
		t.Errorf("stdout does not confirm the file: %q", out.String())
	}
}

func TestABadPolicyExitsOneWithTheReasonOnStderr(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	code := run([]string{write(t, "schema: wrong.v1\n")}, &out, &errOut)
	if code != 1 {
		t.Errorf("a bad policy exited %d, want 1", code)
	}
	if errOut.Len() == 0 {
		t.Error("a rejection printed no reason, so CI shows a bare failure")
	}
	if out.Len() != 0 {
		t.Errorf("a rejection wrote to stdout: %q", out.String())
	}
}

func TestNoArgumentsExitsTwo(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	if code := run(nil, &out, &errOut); code != 2 {
		t.Errorf("no arguments exited %d, want 2", code)
	}
}

// One bad file among good ones must fail the run, or a CI step that passes a
// directory reports success while shipping a broken policy.
func TestOneBadFileFailsTheWholeRun(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	code := run([]string{
		write(t, boundedGuild),
		write(t, "schema: wrong.v1\n"),
	}, &out, &errOut)
	if code != 1 {
		t.Errorf("a run with one bad file exited %d, want 1", code)
	}
	// The good one is still reported, so a reader can see which failed.
	if !strings.Contains(out.String(), ": ok") {
		t.Error("the passing file was not reported")
	}
}

// Deploy's policies live inside a ConfigMap, so the extracted key arrives on
// stdin rather than as a path.

// withStdin replaces os.Stdin for one call, which is the only way to exercise
// the branch deploy uses.
func withStdin(t *testing.T, body string) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	original := os.Stdin
	os.Stdin = reader
	t.Cleanup(func() { os.Stdin = original })
	go func() {
		defer writer.Close()
		_, _ = writer.WriteString(body)
	}()
}

func TestABoundedPolicyOnStdinPasses(t *testing.T) {
	withStdin(t, boundedGuild)
	policy, err := check("-")
	if err != nil {
		t.Fatalf("a valid policy on stdin was rejected: %v", err)
	}
	if policy == nil {
		t.Fatal("no policy was returned, so nothing can be summarised")
	}
}

// The stdin path has to refuse what the file path refuses, or the seam deploy
// uses is a hole rather than a gate.
func TestAnOpenGuildOnStdinFails(t *testing.T) {
	withStdin(t, `schema: coilyco-harness.access.v1
guilds:
  - id: "111111111111111111"
    channels: ["222222222222222222"]
    users: all
`)
	if _, err := check("-"); err == nil {
		t.Fatal("an unbounded open guild passed through the stdin path")
	}
}

// The spooled copy must not outlive the call that made it.
func TestTheSpooledPolicyIsRemoved(t *testing.T) {
	withStdin(t, boundedGuild)
	before, _ := filepath.Glob(filepath.Join(os.TempDir(), "access-policy-*.yaml"))
	if _, err := check("-"); err != nil {
		t.Fatalf("check: %v", err)
	}
	after, _ := filepath.Glob(filepath.Join(os.TempDir(), "access-policy-*.yaml"))
	if len(after) > len(before) {
		t.Errorf("the spooled policy was left behind: %v", after)
	}
}
