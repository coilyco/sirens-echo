package community

import (
	"context"
	"strings"
	"testing"
)

// A model hunting a spilled result stops searching after a bounded number of
// calls, so it still has rounds left to answer (COI-5347).

func TestScratchSearchStopsAfterTheTurnsCap(t *testing.T) {
	t.Parallel()
	session := spillSession(t, "member-1")
	if path := spillToolResult(context.Background(), session, "get_recipes", 0, "needle in a haystack"); path == "" {
		t.Fatal("nothing was saved")
	}
	for i := 1; i <= maxScratchSearches; i++ {
		result, err := session.Call(context.Background(), "scratch_search", map[string]any{"query": "needle"})
		if err != nil || result.IsError || !strings.Contains(result.Text, "needle") {
			t.Fatalf("search %d = %v %+v, want a real match", i, err, result)
		}
	}
	over, err := session.Call(context.Background(), "scratch_search", map[string]any{"query": "needle"})
	if err != nil {
		t.Fatalf("the cap returned a Go error, which would end the turn: %v", err)
	}
	if strings.Contains(over.Text, "haystack") || !strings.Contains(over.Text, "not searched again") {
		t.Errorf("search past the cap = %q, want the stop notice and no search", over.Text)
	}
	read, err := session.Call(context.Background(), "scratch_read", map[string]any{"path": "get_recipes-1.txt"})
	if err != nil || read.IsError || !strings.Contains(read.Text, "haystack") {
		t.Errorf("the cap blocked scratch_read too: %v %+v", err, read)
	}
}
