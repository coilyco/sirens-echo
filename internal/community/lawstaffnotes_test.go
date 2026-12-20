package community

import (
	"context"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestOnlyStaffCorrectSearchNotesAndAModelRunKeepsThem(t *testing.T) {
	t.Parallel()
	agent, store := lawHarness(t, nil)
	ctx := context.Background()
	entries, err := store.List(ctx, ContentFilter{Type: lawType, Limit: 1})
	if err != nil || len(entries) != 1 {
		t.Fatalf("seeded laws: %v %v", entries, err)
	}
	id, _ := encodeCustomID(lawType, lawNotesSaveStep, entries[0].ID)
	save := func(user string) {
		submit := &modalSubmit{CustomID: id, Fields: map[string][]string{
			"ai_summary": {"Nobody may chop the old forest."},
			"ai_phrases": {" save the big trees \n\nstop loggers"},
		}}
		agent.routeWidgetInteraction(ctx, &recordingResponder{},
			dmInteraction(user, discordgo.InteractionModalSubmit, nil), submit)
	}

	save("u-1")
	got, _ := store.Get(ctx, entries[0].ID)
	if got.Fields["ai_summary"] != "" || got.Fields[lawNotesByStaff] != "" {
		t.Fatalf("a member set the notes: %+v", got.Fields)
	}

	save("staff-1")
	got, _ = store.Get(ctx, entries[0].ID)
	if got.Fields["ai_phrases"] != "save the big trees\nstop loggers" {
		t.Fatalf("phrases = %q", got.Fields["ai_phrases"])
	}
	// An edited law is stale by its text hash, and staff notes still hold.
	got.Body += " edited"
	if lawNotesStale(got) {
		t.Error("a model run would rewrite the staff notes")
	}
	setLawNotes(&got, lawNotes{Summary: "model text"})
	if !strings.HasPrefix(got.Fields["ai_summary"], "Nobody") {
		t.Errorf("a late model reply overwrote the notes: %q", got.Fields["ai_summary"])
	}
}
