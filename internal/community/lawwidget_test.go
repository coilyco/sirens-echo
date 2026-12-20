package community

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// The laws widget end to end through the real router, on the fixture catalog.

type fakeExpander struct {
	terms []string
	err   error
	seen  []string
}

func (f *fakeExpander) Expand(_ context.Context, query string) ([]string, error) {
	f.seen = append(f.seen, query)
	return f.terms, f.err
}

func lawHarness(t *testing.T, expander lawQueryExpander) (*Agent, *MemoryContentStore) {
	t.Helper()
	return lawHarnessFetching(t, expander, nil)
}

func lawHarnessFetching(t *testing.T, expander lawQueryExpander, fetch imageFetcher) (*Agent, *MemoryContentStore) {
	t.Helper()
	store := NewMemoryContentStore(nil)
	catalog, err := ParseLawCatalog([]byte(lawCatalogFixture))
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	dir := writeCatalogDir(t, map[string]string{"tree-felling-prevent.json": `{"version":[1,0]}`})
	if _, err := SeedLawCatalog(context.Background(), store, catalog, dir, true); err != nil {
		t.Fatalf("seed: %v", err)
	}
	widget, err := newLawWidget(store, expander, func(r widgetRequest) bool { return r.Principal == "staff-1" })
	if err != nil {
		t.Fatalf("widget: %v", err)
	}
	if fetch != nil {
		widget.fetch = fetch
	}
	router, _ := newWidgetRouter(widget)
	agent := &Agent{
		telemetry: telemetryOrNoop(nil), widgets: router,
		access: &AccessPolicy{DirectMessages: DirectMessageAccess{Allow: []string{"u-1", "staff-1"}}},
	}
	agent.ensureRuntimeDefaults()
	return agent, store
}

func find(t *testing.T, agent *Agent, describe string) *discordgo.InteractionResponseData {
	t.Helper()
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1", discordgo.InteractionApplicationCommand,
		discordgo.ApplicationCommandInteractionData{Name: "law", Options: []*discordgo.ApplicationCommandInteractionDataOption{{
			Name: "find", Type: discordgo.ApplicationCommandOptionSubCommand,
			Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "describe", Type: discordgo.ApplicationCommandOptionString, Value: describe}},
		}}}), nil)
	if len(responder.responses) != 1 {
		t.Fatalf("responses = %d", len(responder.responses))
	}
	if len(responder.edits) == 1 {
		// A deferred reply: the acknowledgement carries nothing, the edit does.
		edit := responder.edits[0]
		return &discordgo.InteractionResponseData{Content: *edit.Content, Embeds: *edit.Embeds}
	}
	return responder.responses[0].Data
}

func TestFindReturnsTheClosestLawAsACard(t *testing.T) {
	t.Parallel()
	agent, _ := lawHarness(t, nil)
	data := find(t, agent, "pay players for building roads")
	if len(data.Embeds) == 0 || data.Embeds[0].Title != "Pay citizens for building road" {
		t.Fatalf("embeds = %+v", data.Embeds)
	}
	card := data.Embeds[0]
	if !strings.Contains(card.Description, "On event Tamp Road") || !strings.Contains(card.Description, "```") {
		t.Errorf("law text is not in a fence: %q", card.Description)
	}
	byName := map[string]string{}
	for _, field := range card.Fields {
		byName[field.Name] = field.Value
	}
	if !strings.Contains(byName["PreventGuard"], "Ignored by PreventGuard") ||
		!strings.Contains(byName["PreventGuard"], "not yet seen in game") {
		t.Errorf("verdict = %q", byName["PreventGuard"])
	}
	if byName["From"] != "Example Mayor [EX] in #law-examples, 2023-05-04" {
		t.Errorf("credit = %q", byName["From"])
	}
	if data.Flags&discordgo.MessageFlagsEphemeral == 0 || len(data.Components) != 1 {
		t.Errorf("reply = %+v", data)
	}
}

func TestACardNamesTheVersionRiskOnlyWhenThereIsOne(t *testing.T) {
	t.Parallel()
	now := time.Now()
	cases := []struct {
		name  string
		entry ContentEntry
		want  bool
	}{
		{"the catalog says current", ContentEntry{Fields: map[string]string{"current_version": "true"}, CreatedAt: now.Add(-5 * 365 * 24 * time.Hour)}, false},
		{"the catalog says removed", ContentEntry{Fields: map[string]string{"current_version": "false"}, CreatedAt: now}, true},
		{"unknown and recent", ContentEntry{Fields: map[string]string{"current_version": "unknown"}, CreatedAt: now}, false},
		{"unknown and old", ContentEntry{Fields: map[string]string{"current_version": "unknown"}, CreatedAt: now.Add(-lawStaleAfter - time.Hour)}, true},
		{"a player law with no catalog answer, old", ContentEntry{Fields: map[string]string{}, CreatedAt: now.Add(-lawStaleAfter - time.Hour)}, true},
		{"repealed beats age", ContentEntry{Status: "repealed", Fields: map[string]string{}, CreatedAt: now}, true},
	}
	for _, c := range cases {
		if got := lawMayBeStale(c.entry, now); got != c.want {
			t.Errorf("%s: stale = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestARepealedLawShowsItsReason(t *testing.T) {
	t.Parallel()
	agent, _ := lawHarness(t, nil)
	data := find(t, agent, "stop felling trees near town")
	var card *discordgo.MessageEmbed
	for _, embed := range data.Embeds {
		if embed.Title == "Stop felling trees near town" {
			card = embed
		}
	}
	if card == nil {
		t.Fatalf("the law was not found: %+v", data.Embeds)
	}
	text := ""
	for _, field := range card.Fields {
		text += field.Name + "=" + field.Value + "\n"
	}
	if !strings.Contains(text, "Repealed by PreventGuard: Prevent on a harvest") || !strings.Contains(text, "May not match the current version") {
		t.Errorf("card = %s", text)
	}
}

func TestNothingMatchingSaysSoAndPointsAtAdd(t *testing.T) {
	t.Parallel()
	agent, _ := lawHarness(t, nil)
	data := find(t, agent, "zzzz qqqq")
	if len(data.Embeds) != 0 || !strings.Contains(data.Content, "/law add") {
		t.Errorf("reply = %+v", data)
	}
}

func TestExpansionWidensTheSearchAndItsFailureIsNamed(t *testing.T) {
	t.Parallel()
	expander := &fakeExpander{terms: []string{"road", "tamp"}}
	agent, _ := lawHarness(t, expander)
	data := find(t, agent, "get paid for my work")
	if len(expander.seen) != 1 || expander.seen[0] != "get paid for my work" {
		t.Errorf("expander saw %v", expander.seen)
	}
	if len(data.Embeds) == 0 || data.Embeds[0].Title != "Pay citizens for building road" {
		t.Errorf("the expansion did not reach the search: %+v", data.Embeds)
	}

	failing := &fakeExpander{err: errors.New("route down")}
	agent, _ = lawHarness(t, failing)
	data = find(t, agent, "pay citizens for building road")
	if len(data.Embeds) == 0 || !strings.Contains(data.Content, "exact words only") {
		t.Errorf("a failed expansion was hidden: %q", data.Content)
	}
}

func TestPlayerAddedLawIsFoundByItsNotes(t *testing.T) {
	t.Parallel()
	agent, store := lawHarness(t, nil)
	id, _ := encodeCustomID("law", "save", "new")
	submit := &modalSubmit{CustomID: id, Fields: map[string][]string{
		"title": {"Keep outsiders off our beach"}, "kind": {"prevent"}, "body": {"On event Place Block then Prevent"},
		"notes": {"stop tourists building near the shore"},
	}}
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1", discordgo.InteractionModalSubmit, nil), submit)
	entries, _ := store.List(context.Background(), ContentFilter{Type: "law", Author: "u-1"})
	if len(entries) != 1 || entries[0].Status != "unverified" || !strings.Contains(entries[0].Fields["phrases"], "tourists") {
		t.Fatalf("entries = %+v", entries)
	}
	data := find(t, agent, "tourists on the shore")
	if len(data.Embeds) == 0 || data.Embeds[0].Title != "Keep outsiders off our beach" {
		t.Errorf("the notes did not make it findable: %+v", data.Embeds)
	}
	if got := lawVerdict(entries[0]); got != "Not tested" {
		t.Errorf("a new law's verdict = %q", got)
	}
}

func TestALawTextCannotBreakOutOfItsFence(t *testing.T) {
	t.Parallel()
	card := describeLaw(ContentEntry{Title: "x", Body: "a ``` @everyone b", Fields: map[string]string{}})
	if strings.Count(card.Description, "```") != 2 {
		t.Errorf("fence = %q", card.Description)
	}
}

func TestTheLawWidgetFitsDiscordsLimits(t *testing.T) {
	t.Parallel()
	widget, err := newLawWidget(NewMemoryContentStore(nil), nil, nil)
	if err != nil {
		t.Fatalf("widget: %v", err)
	}
	if err := validateWidgetDefinition(widget.Definition()); err != nil {
		t.Errorf("definition: %v", err)
	}
	if n := len(lawKinds()); n < modalLimits.RadioMin || n > modalLimits.RadioMax {
		t.Errorf("%d kinds do not fit a radio group", n)
	}
}

func TestAScreenshotUploadedWithALawShowsOnItsCard(t *testing.T) {
	t.Parallel()
	pic := testPNG(t, 3, 3)
	fetch := func(context.Context, string) ([]byte, error) { return pic, nil }
	agent, store := lawHarnessFetching(t, nil, fetch)
	id, _ := encodeCustomID("law", "save", "new")
	submit := &modalSubmit{CustomID: id,
		Fields: map[string][]string{"title": {"Beach law"}, "kind": {"prevent"}, "body": {"On event Place Block then Prevent"}, "notes": {"shore"}},
		Files:  map[string][]modalFile{"screenshot": {{URL: "https://cdn.discordapp.com/a.png"}}}}
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1", discordgo.InteractionModalSubmit, nil), submit)
	entries, _ := store.List(context.Background(), ContentFilter{Type: "law", Author: "u-1"})
	if len(entries) != 1 || len(entries[0].Images) != 1 {
		t.Fatalf("entries = %+v, reply = %+v", entries, responder.responses)
	}
	reply := responder.responses[0].Data
	if len(reply.Files) != 1 || reply.Embeds[0].Image == nil || reply.Embeds[0].Image.URL != "attachment://"+reply.Files[0].Name {
		t.Errorf("the saved card carries no picture: %+v", reply)
	}
	data := find(t, agent, "shore beach")
	if len(data.Files) != 1 || data.Embeds[0].Image == nil {
		t.Errorf("the found card carries no picture: %+v", data.Files)
	}
}

func TestARefusedScreenshotSavesNothing(t *testing.T) {
	t.Parallel()
	fetch := func(context.Context, string) ([]byte, error) { return []byte("<html>"), nil }
	agent, store := lawHarnessFetching(t, nil, fetch)
	id, _ := encodeCustomID("law", "save", "new")
	submit := &modalSubmit{CustomID: id,
		Fields: map[string][]string{"title": {"Beach law"}, "kind": {"prevent"}, "body": {"x"}},
		Files:  map[string][]modalFile{"screenshot": {{URL: "https://cdn.discordapp.com/a.png"}}}}
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1", discordgo.InteractionModalSubmit, nil), submit)
	entries, _ := store.List(context.Background(), ContentFilter{Type: "law", Author: "u-1"})
	if len(entries) != 0 || !strings.Contains(responder.responses[0].Data.Content, "nothing was saved") {
		t.Errorf("entries = %d, reply = %q", len(entries), responder.responses[0].Data.Content)
	}
}

func TestTheStoredPictureTotalIsCapped(t *testing.T) {
	saved := contentBlobTotalBytes
	defer func() { contentBlobTotalBytes = saved }()
	store := NewMemoryContentStore(nil)
	one := testPNG(t, 5, 5)
	contentBlobTotalBytes = len(one) + 10
	fetchOne := func(context.Context, string) ([]byte, error) { return one, nil }
	files := []modalFile{{URL: "https://cdn.discordapp.com/a.png"}}
	if _, err := ingestImages(context.Background(), store, fetchOne, files); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := ingestImages(context.Background(), store, fetchOne, files); err != nil {
		t.Errorf("the same picture twice costs nothing: %v", err)
	}
	other := testPNG(t, 6, 6)
	fetchOther := func(context.Context, string) ([]byte, error) { return other, nil }
	if _, err := ingestImages(context.Background(), store, fetchOther, files); err == nil || !strings.Contains(err.Error(), "full") {
		t.Errorf("a second picture passed the total cap: %v", err)
	}
}

func TestThePurgeLoopRemovesWhatRetentionAllows(t *testing.T) {
	saved := contentDeleteRetention
	defer func() { contentDeleteRetention = saved }()
	agent, store := lawHarness(t, nil)
	agent.content = store
	ctx := context.Background()
	made, _ := store.Create(ctx, lawEntry("u-1", "gone"))
	if err := store.Delete(ctx, made.ID, "u-1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	deleted := func() int {
		gone, _ := store.List(ctx, ContentFilter{Type: "law", Deleted: true, Author: "u-1"})
		return len(gone)
	}
	contentDeleteRetention = 30 * 24 * time.Hour
	agent.purgeContent(ctx)
	if deleted() != 1 {
		t.Fatal("a fresh deletion was purged inside its retention")
	}
	contentDeleteRetention = -time.Hour
	agent.purgeContent(ctx)
	if deleted() != 0 {
		t.Error("the deleted entry survived its retention")
	}
}

func press(t *testing.T, agent *Agent, customID string, values ...string) *discordgo.InteractionResponseData {
	t.Helper()
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1", discordgo.InteractionMessageComponent,
		discordgo.MessageComponentInteractionData{CustomID: customID, Values: values}), nil)
	if len(responder.responses) != 1 {
		t.Fatalf("responses = %d", len(responder.responses))
	}
	return responder.responses[0].Data
}

func TestFeedbackKeepsTheQueryAndTheLawAndNoMember(t *testing.T) {
	t.Parallel()
	agent, store := lawHarness(t, nil)
	data := find(t, agent, "Pay players for BUILDING roads")
	menu := data.Components[0].(discordgo.ActionsRow).Components[0].(discordgo.SelectMenu)
	opened := press(t, agent, menu.CustomID, menu.Options[0].Value)
	var buttons []discordgo.Button
	for _, row := range opened.Components {
		for _, component := range row.(discordgo.ActionsRow).Components {
			if button, ok := component.(discordgo.Button); ok && (button.Label == "Helped" || button.Label == "Not it") {
				buttons = append(buttons, button)
			}
		}
	}
	if len(buttons) != 2 {
		t.Fatalf("feedback buttons = %d", len(buttons))
	}
	if reply := press(t, agent, buttons[0].CustomID); !strings.Contains(reply.Content, "oted") {
		t.Errorf("reply = %q", reply.Content)
	}
	press(t, agent, buttons[1].CustomID)
	rows, _ := store.Feedback(context.Background(), "law", 10)
	if len(rows) != 2 || rows[0].Helped || !rows[1].Helped {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[1].Query != "pay players for building roads" || rows[1].EntryID != menu.Options[0].Value {
		t.Errorf("row = %+v", rows[1])
	}
	if got := press(t, agent, "w:law:yes:not-an-entry.abc"); !strings.Contains(got.Content, "no longer available") {
		t.Errorf("a forged ref was accepted: %q", got.Content)
	}
}
