package community

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// fakeChat answers every call with one reply, and records what it was asked.
type fakeChat struct {
	reply string
	err   error
	asked []string
}

func (f *fakeChat) Chat(_ context.Context, _, user string) (string, error) {
	f.asked = append(f.asked, user)
	return f.reply, f.err
}

func TestTheExpanderReadsAListOutOfAFencedReply(t *testing.T) {
	t.Parallel()
	chat := &fakeChat{reply: "Here you go:\n```json\n[\"Prevent\", \" road \", \"\", \"claim\"]\n```"}
	terms, err := proxyLawExpander{chat: chat}.Expand(context.Background(), "stop claims on roads")
	if err != nil || len(terms) != 3 || terms[0] != "Prevent" || terms[1] != "road" {
		t.Fatalf("terms = %v, err = %v", terms, err)
	}
	if chat.asked[0] != "stop claims on roads" {
		t.Errorf("the model was asked %q", chat.asked)
	}
}

func TestTheExpanderRefusesWhatIsNotAList(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{"I cannot help with that.", `{"a": 1}`, "[not json]"} {
		if terms, err := (proxyLawExpander{chat: &fakeChat{reply: reply}}).Expand(context.Background(), "x"); err == nil {
			t.Errorf("reply %q gave terms %v and no error", reply, terms)
		}
	}
	if _, err := (proxyLawExpander{chat: &fakeChat{err: errors.New("route down")}}).Expand(context.Background(), "x"); err == nil {
		t.Error("a failed call was not an error")
	}
}

func TestAnExpandedFindIsAcknowledgedThenAnswered(t *testing.T) {
	t.Parallel()
	agent, _ := lawHarness(t, &fakeExpander{terms: []string{"road"}})
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1", discordgo.InteractionApplicationCommand,
		discordgo.ApplicationCommandInteractionData{Name: "law", Options: []*discordgo.ApplicationCommandInteractionDataOption{{
			Name: "find", Type: discordgo.ApplicationCommandOptionSubCommand,
			Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "describe", Type: discordgo.ApplicationCommandOptionString, Value: "get paid"}},
		}}}), nil)
	if len(responder.responses) != 1 || responder.responses[0].Type != discordgo.InteractionResponseDeferredChannelMessageWithSource {
		t.Fatalf("not deferred: %+v", responder.responses)
	}
	if responder.responses[0].Data.Flags&discordgo.MessageFlagsEphemeral == 0 {
		t.Error("the acknowledgement was public, so the answer would be")
	}
	if len(responder.edits) != 1 {
		t.Fatalf("edits = %d", len(responder.edits))
	}
}

const notesReply = `{"summary": "Pays players who build roads.", "phrases": ["get paid for roads", "reward builders", "", "x"]}`

func TestLawNotesAreWrittenOnceAndMakeALawFindable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := NewMemoryContentStore(nil)
	entry, err := store.Create(ctx, ContentEntry{Type: lawType, Author: "u-1", Status: "unverified",
		Title: "Tamp Road", Body: "On event Tamp Road then Pay", Fields: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if hits, _ := store.Search(ctx, ContentSearch{Type: lawType, Terms: []string{"reward builders"}, Limit: 5}); len(hits) != 0 {
		t.Fatalf("found before notes: %v", hits)
	}
	chat := &fakeChat{reply: notesReply}
	dry, err := AddLawNotes(ctx, store, chat, false)
	if err != nil || dry.Written != 1 || len(chat.asked) != 0 {
		t.Fatalf("a dry run counted %+v, asked the model %d times, err %v", dry, len(chat.asked), err)
	}
	report, err := AddLawNotes(ctx, store, chat, true)
	if err != nil || report.Written != 1 || len(report.Failed) != 0 {
		t.Fatalf("report = %+v, err = %v", report, err)
	}
	stored, _ := store.Get(ctx, entry.ID)
	if stored.Fields["ai_summary"] != "Pays players who build roads." || strings.Count(stored.Fields["ai_phrases"], "\n") != 2 {
		t.Errorf("fields = %v", stored.Fields)
	}
	if hits, _ := store.Search(ctx, ContentSearch{Type: lawType, Terms: []string{"reward builders"}, Limit: 5}); len(hits) != 1 {
		t.Errorf("the notes did not make it findable: %v", hits)
	}
	again, _ := AddLawNotes(ctx, store, chat, true)
	if again.Written != 0 || again.Current != 1 || len(chat.asked) != 1 {
		t.Errorf("a second run wrote again: %+v after %d calls", again, len(chat.asked))
	}
	_, _ = store.Update(ctx, entry.ID, "u-1", func(e *ContentEntry) error { e.Body += " and Tax"; return nil })
	if third, _ := AddLawNotes(ctx, store, chat, true); third.Written != 1 {
		t.Errorf("an edited law kept stale notes: %+v", third)
	}
}

func TestAFailedNotesCallLeavesTheLawAndTheRestOfTheRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := NewMemoryContentStore(nil)
	for _, title := range []string{"One", "Two"} {
		if _, err := store.Create(ctx, ContentEntry{Type: lawType, Author: "u-1", Status: "unverified", Title: title, Body: title}); err != nil {
			t.Fatal(err)
		}
	}
	report, err := AddLawNotes(ctx, store, &fakeChat{reply: "no json here"}, true)
	if err != nil || report.Written != 0 || len(report.Failed) != 2 {
		t.Fatalf("report = %+v, err = %v", report, err)
	}
}

func TestASavedLawGetsNotesWithoutHoldingUpTheReply(t *testing.T) {
	t.Parallel()
	store := NewMemoryContentStore(nil)
	chat := &fakeChat{reply: notesReply}
	var later []func()
	widget, err := newLawWidgetNoted(store, nil, chat, func(work func()) { later = append(later, work) },
		func(widgetRequest) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	router, _ := newWidgetRouter(widget)
	agent := &Agent{
		telemetry: telemetryOrNoop(nil), widgets: router,
		access: &AccessPolicy{DirectMessages: DirectMessageAccess{Allow: []string{"u-1"}}},
	}
	agent.ensureRuntimeDefaults()
	id, _ := encodeCustomID("law", "save", "new")
	submit := &modalSubmit{CustomID: id, Fields: map[string][]string{
		"title": {"Pay for roads"}, "kind": {"pay"}, "body": {"On event Tamp Road then Pay"},
	}}
	agent.routeWidgetInteraction(context.Background(), &recordingResponder{}, dmInteraction("u-1", discordgo.InteractionModalSubmit, nil), submit)
	if len(chat.asked) != 0 || len(later) != 1 {
		t.Fatalf("the model was called %d times before the reply returned, %d jobs queued", len(chat.asked), len(later))
	}
	later[0]()
	entries, _ := store.List(context.Background(), ContentFilter{Type: lawType, Author: "u-1"})
	if len(entries) != 1 || entries[0].Fields["ai_summary"] == "" {
		t.Errorf("entries = %+v", entries)
	}
}
