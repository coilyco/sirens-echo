package community

import "testing"

// 8e520348 and 519b8f7b: "I checked get_stores" after the store read ran was
// refused because only a tracker search or server status counted (COI-6278).
func TestACheckedClaimIsGroundedByAnyCompletedRead(t *testing.T) {
	t.Parallel()
	const reply = "I checked the store directory and it lists 20 stores."
	read := ExecutedTool{Name: "eco-game__get_stores", ReadOnly: true, Outcome: ToolOutcomeOK}
	for _, probe := range []struct {
		name     string
		executed []ExecutedTool
		refused  bool
	}{
		{"a completed read", []ExecutedTool{read}, false},
		{"an empty read still looked", []ExecutedTool{{Name: "eco-game__find_trade", ReadOnly: true, Outcome: ToolOutcomeEmpty}}, false},
		{"a failed read did not look", []ExecutedTool{{Name: "eco-game__get_stores", ReadOnly: true, Outcome: ToolOutcomeFailed}}, true},
		{"a call that may change state is not a look", []ExecutedTool{{Name: "forgejo__create_comment", Outcome: ToolOutcomeOK}}, true},
		{"no tool call", nil, true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateGrounding(reply, "", probe.executed...)
			if probe.refused && err == nil {
				t.Fatalf("%q was accepted with executed tools %v", reply, probe.executed)
			}
			if !probe.refused && err != nil {
				t.Fatalf("%q was refused with executed tools %v: %v", reply, probe.executed, err)
			}
		})
	}
}

// A read cannot file, close or comment, so the other verbs still need their tool.
func TestAReadDoesNotGroundAClaimToHaveChangedSomething(t *testing.T) {
	t.Parallel()
	read := ExecutedTool{Name: "eco-game__get_stores", ReadOnly: true, Outcome: ToolOutcomeOK}
	for _, reply := range []string{
		"I filed an issue for the store list.",
		"I closed the issue about the store list.",
		"I commented on the issue about the store list.",
	} {
		if err := ValidateGrounding(reply, "", read); err == nil {
			t.Errorf("%q was accepted after only a read", reply)
		}
	}
}
