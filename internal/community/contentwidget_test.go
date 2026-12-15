package community

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// The same flow serves every type, so it is pinned once against a small one.

func guideType() contentType {
	return contentType{
		Name: "guide", Singular: "guide", InitialStatus: "published", Statuses: []string{"published", "hidden"},
		Fields: []contentField{
			{ID: "title", Label: "Title", MaxLength: 100},
			{ID: "topic", Label: "Topic", Kind: fieldRadio, Options: []modalChoice{{Value: "farming", Label: "Farming"}, {Value: "trade", Label: "Trade"}}},
			{ID: "body", Label: "Body", Kind: fieldParagraph, MaxLength: 4000},
			{ID: "notes", Label: "Notes", Optional: true},
		},
		Validate: func(values map[string]string) error {
			if strings.Contains(strings.ToLower(values["body"]), "forbidden") {
				return errTest("that text is not allowed")
			}
			return nil
		},
	}
}

type errTest string

func (e errTest) Error() string { return string(e) }

type contentHarness struct {
	t         *testing.T
	agent     *Agent
	store     *MemoryContentStore
	widget    *contentWidget
	responder *recordingResponder
}

func newContentHarness(t *testing.T) *contentHarness {
	t.Helper()
	store := NewMemoryContentStore(nil)
	widget, err := newContentWidget(guideType(), store, func(r widgetRequest) bool { return r.Principal == "staff-1" })
	if err != nil {
		t.Fatalf("widget: %v", err)
	}
	router, err := newWidgetRouter(widget)
	if err != nil {
		t.Fatalf("router: %v", err)
	}
	agent := &Agent{
		telemetry: telemetryOrNoop(nil),
		widgets:   router,
		access:    &AccessPolicy{DirectMessages: DirectMessageAccess{Allow: []string{"u-1", "u-2", "staff-1"}}},
	}
	agent.ensureRuntimeDefaults()
	return &contentHarness{t: t, agent: agent, store: store, widget: widget, responder: &recordingResponder{}}
}

func (h *contentHarness) last() *discordgo.InteractionResponse {
	h.t.Helper()
	if len(h.responder.responses) == 0 {
		h.t.Fatal("no response was sent")
	}
	return h.responder.responses[len(h.responder.responses)-1]
}

func (h *contentHarness) command(user, step string, args map[string]string) {
	options := make([]*discordgo.ApplicationCommandInteractionDataOption, 0)
	for name, value := range args {
		options = append(options, &discordgo.ApplicationCommandInteractionDataOption{Name: name, Type: discordgo.ApplicationCommandOptionString, Value: value})
	}
	h.agent.routeWidgetInteraction(context.Background(), h.responder, dmInteraction(user, discordgo.InteractionApplicationCommand,
		discordgo.ApplicationCommandInteractionData{Name: "guide", Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: step, Type: discordgo.ApplicationCommandOptionSubCommand, Options: options}}}), nil)
}

func (h *contentHarness) click(user, step, ref string, values ...string) {
	id, err := encodeCustomID("guide", step, ref)
	if err != nil {
		h.t.Fatalf("custom id: %v", err)
	}
	h.agent.routeWidgetInteraction(context.Background(), h.responder, dmInteraction(user, discordgo.InteractionMessageComponent,
		discordgo.MessageComponentInteractionData{CustomID: id, Values: values}), nil)
}

func (h *contentHarness) submit(user, ref string, fields map[string]string) {
	id, _ := encodeCustomID("guide", "save", ref)
	submit := &modalSubmit{CustomID: id, Fields: map[string][]string{}}
	for key, value := range fields {
		submit.Fields[key] = []string{value}
	}
	h.agent.routeWidgetInteraction(context.Background(), h.responder, dmInteraction(user, discordgo.InteractionModalSubmit, nil), submit)
}

func goodGuide() map[string]string {
	return map[string]string{"title": "Soil basics", "topic": "farming", "body": "Rotate crops.", "notes": "draft"}
}

func (h *contentHarness) mustAdd(user string) ContentEntry {
	h.t.Helper()
	h.submit(user, "new", goodGuide())
	entries, _ := h.store.List(context.Background(), ContentFilter{Type: "guide", Author: user})
	if len(entries) == 0 {
		h.t.Fatalf("nothing stored: %+v", h.last().Data)
	}
	return entries[len(entries)-1]
}

func TestAddOpensTheModalAndSubmitStoresTheEntry(t *testing.T) {
	t.Parallel()
	h := newContentHarness(t)
	h.command("u-1", "add", nil)
	if h.last().Type != discordgo.InteractionResponseModal || h.last().Data.CustomID != "w:guide:save:new" {
		t.Fatalf("add answered %+v", h.last())
	}
	h.submit("u-1", "new", goodGuide())
	entries, _ := h.store.List(context.Background(), ContentFilter{Type: "guide"})
	if len(entries) != 1 {
		t.Fatalf("stored %d entries", len(entries))
	}
	got := entries[0]
	if got.Title != "Soil basics" || got.Body != "Rotate crops." || got.Fields["topic"] != "farming" ||
		got.Status != "published" || got.Author != "u-1" {
		t.Errorf("entry = %+v", got)
	}
	reply := h.last().Data
	if reply.Flags&discordgo.MessageFlagsEphemeral == 0 || len(reply.Embeds) != 1 || len(reply.Components) != 1 {
		t.Errorf("reply = %+v", reply)
	}
}

func TestARequiredFieldLeftBlankStoresNothing(t *testing.T) {
	t.Parallel()
	h := newContentHarness(t)
	fields := goodGuide()
	fields["title"] = "   "
	h.submit("u-1", "new", fields)
	if n, _ := h.store.List(context.Background(), ContentFilter{}); len(n) != 0 {
		t.Errorf("stored %d entries from a blank title", len(n))
	}
	if !strings.Contains(h.last().Data.Content, "title is required") {
		t.Errorf("reply = %q", h.last().Data.Content)
	}
}

func TestTheTypesOwnValidationRunsBeforeStoring(t *testing.T) {
	t.Parallel()
	h := newContentHarness(t)
	fields := goodGuide()
	fields["body"] = "Forbidden text"
	h.submit("u-1", "new", fields)
	if n, _ := h.store.List(context.Background(), ContentFilter{}); len(n) != 0 {
		t.Error("an invalid submit was stored")
	}
	if !strings.Contains(h.last().Data.Content, "not allowed") {
		t.Errorf("reply = %q", h.last().Data.Content)
	}
}

func TestTheDailyCapStopsASubmitAndTheForm(t *testing.T) {
	t.Parallel()
	h := newContentHarness(t)
	for i := 0; i < contentDailyCap; i++ {
		h.mustAdd("u-1")
	}
	h.command("u-1", "add", nil)
	if h.last().Type == discordgo.InteractionResponseModal || !strings.Contains(h.last().Data.Content, "daily limit") {
		t.Errorf("the form opened past the cap: %+v", h.last())
	}
	h.submit("u-1", "new", goodGuide())
	if n, _ := h.store.List(context.Background(), ContentFilter{Author: "u-1"}); len(n) != contentDailyCap {
		t.Errorf("stored %d, want the cap %d", len(n), contentDailyCap)
	}
	h.command("u-2", "add", nil)
	if h.last().Type != discordgo.InteractionResponseModal {
		t.Error("one member's cap closed the form for another")
	}
}

func TestOnlyTheAuthorOrStaffCanEdit(t *testing.T) {
	t.Parallel()
	h := newContentHarness(t)
	entry := h.mustAdd("u-1")

	h.click("u-2", "edit", entry.ID)
	if h.last().Type == discordgo.InteractionResponseModal {
		t.Fatal("a stranger was given the edit form")
	}
	h.submit("u-2", entry.ID, map[string]string{"title": "Hijacked", "topic": "trade", "body": "x"})
	if got, _ := h.store.Get(context.Background(), entry.ID); got.Title != "Soil basics" {
		t.Errorf("a stranger's edit saved: %q", got.Title)
	}

	h.click("u-1", "edit", entry.ID)
	modal := h.last()
	if modal.Type != discordgo.InteractionResponseModal || modal.Data.CustomID != "w:guide:save:"+entry.ID {
		t.Fatalf("author edit answered %+v", modal)
	}
	if !strings.Contains(string(mustMarshal(t, modal)), "Soil basics") {
		t.Error("the edit form was not prefilled")
	}
	h.submit("staff-1", entry.ID, map[string]string{"title": "Soil, revised", "topic": "farming", "body": "Rotate crops."})
	got, _ := h.store.Get(context.Background(), entry.ID)
	if got.Title != "Soil, revised" || got.Author != "u-1" {
		t.Errorf("staff edit = %+v", got)
	}
	lines, _ := h.store.Audit(context.Background(), entry.ID)
	if lines[len(lines)-1].Actor != "staff-1" {
		t.Errorf("audit actor = %+v", lines)
	}
}

func TestDeleteAsksOnceThenHidesAndStaffRestores(t *testing.T) {
	t.Parallel()
	h := newContentHarness(t)
	entry := h.mustAdd("u-1")

	h.click("u-2", "del", entry.ID)
	if strings.Contains(h.last().Data.Content, "Delete") {
		t.Error("a stranger was asked to confirm a delete")
	}
	h.click("u-2", "delok", entry.ID)
	if _, err := h.store.Get(context.Background(), entry.ID); err != nil {
		t.Fatal("a stranger deleted an entry")
	}

	h.click("u-1", "del", entry.ID)
	if !strings.Contains(h.last().Data.Content, "Delete") || h.last().Type != discordgo.InteractionResponseUpdateMessage {
		t.Fatalf("no confirmation: %+v", h.last())
	}
	if _, err := h.store.Get(context.Background(), entry.ID); err != nil {
		t.Fatal("deleted before the confirmation")
	}
	h.click("u-1", "delok", entry.ID)
	if _, err := h.store.Get(context.Background(), entry.ID); err == nil {
		t.Fatal("the confirmed delete did nothing")
	}

	h.command("u-1", "restore", map[string]string{"entry": entry.ID})
	if _, err := h.store.Get(context.Background(), entry.ID); err == nil || !strings.Contains(h.last().Data.Content, "only staff") {
		t.Error("the author restored their own deleted entry")
	}
	h.command("staff-1", "restore", map[string]string{"entry": entry.ID})
	if _, err := h.store.Get(context.Background(), entry.ID); err != nil {
		t.Errorf("staff restore failed: %v", err)
	}
}

func TestMineListsOnlyTheCallersEntriesAndOpensOne(t *testing.T) {
	t.Parallel()
	h := newContentHarness(t)
	mine := h.mustAdd("u-1")
	h.mustAdd("u-2")

	h.command("u-1", "mine", nil)
	menu := h.last().Data.Components[0].(discordgo.ActionsRow).Components[0].(discordgo.SelectMenu)
	if len(menu.Options) != 1 || menu.Options[0].Value != mine.ID {
		t.Fatalf("options = %+v", menu.Options)
	}
	h.click("u-1", "open", "", mine.ID)
	if len(h.last().Data.Embeds) != 1 || h.last().Type != discordgo.InteractionResponseUpdateMessage {
		t.Errorf("open answered %+v", h.last())
	}
	// Opening another member's id by a hand-built click shows no edit buttons.
	other, _ := h.store.List(context.Background(), ContentFilter{Author: "u-2"})
	h.click("u-1", "open", "", other[0].ID)
	if len(h.last().Data.Components) != 0 {
		t.Error("a stranger was shown another member's edit buttons")
	}

	h.command("staff-1", "mine", nil)
	if !strings.Contains(h.last().Data.Content, "no guide entries yet") {
		t.Errorf("an empty list said %q", h.last().Data.Content)
	}
}

func TestStaffSetsOnlyAKnownStatus(t *testing.T) {
	t.Parallel()
	h := newContentHarness(t)
	entry := h.mustAdd("u-1")
	h.command("u-1", "status", map[string]string{"entry": entry.ID, "to": "hidden"})
	if got, _ := h.store.Get(context.Background(), entry.ID); got.Status != "published" {
		t.Error("the author set a status")
	}
	h.command("staff-1", "status", map[string]string{"entry": entry.ID, "to": "hidden"})
	if got, _ := h.store.Get(context.Background(), entry.ID); got.Status != "hidden" {
		t.Errorf("status = %q", got.Status)
	}
	h.command("staff-1", "status", map[string]string{"entry": entry.ID, "to": "invented"})
	if got, _ := h.store.Get(context.Background(), entry.ID); got.Status != "hidden" {
		t.Errorf("an unknown status was stored: %q", got.Status)
	}
}

// Discord checks choices and patterns in its client, and a hand-built request
// skips that, so the schema binds on this side too.
func TestAHandBuiltArgumentIsRefused(t *testing.T) {
	t.Parallel()
	h := newContentHarness(t)
	entry := h.mustAdd("u-1")
	h.command("staff-1", "restore", map[string]string{"entry": "not-an-id"})
	if !strings.Contains(h.last().Data.Content, "invalid command arguments") {
		t.Errorf("reply = %q", h.last().Data.Content)
	}
	h.command("staff-1", "status", map[string]string{"entry": entry.ID, "to": "x", "extra": "y"})
	if !strings.Contains(h.last().Data.Content, "invalid command arguments") {
		t.Errorf("an undeclared argument was accepted: %q", h.last().Data.Content)
	}
}

func TestAGuideTypeThatCannotFitAModalIsRefusedAtStartup(t *testing.T) {
	t.Parallel()
	typ := guideType()
	typ.Fields = append(typ.Fields, contentField{ID: "a", Label: "A"}, contentField{ID: "b", Label: "B"})
	if _, err := newContentWidget(typ, NewMemoryContentStore(nil), nil); err == nil {
		t.Error("six fields were accepted")
	}
	typ = guideType()
	typ.Fields[1].Options = typ.Fields[1].Options[:1]
	if _, err := newContentWidget(typ, NewMemoryContentStore(nil), nil); err == nil {
		t.Error("a one-option radio was accepted")
	}
	if err := validateWidgetDefinition((&contentWidget{typ: guideType()}).Definition()); err != nil {
		t.Errorf("the guide definition is invalid: %v", err)
	}
}

func mustMarshal(t *testing.T, response *discordgo.InteractionResponse) []byte {
	t.Helper()
	raw, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}
