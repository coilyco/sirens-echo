package community

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// A button, a modal, and an autocomplete reached no handler at all, because
// intake dropped everything that was not a slash command.

// modalSubmitJSON is a modal with a text input, radio group, and file upload,
// each in a Label, shaped by the discord-api-docs reference read 2026-12-15.
const modalSubmitJSON = `{
  "id": "1300", "type": 5, "token": "tok", "application_id": "app-1",
  "guild_id": "g-1", "channel_id": "c-1",
  "member": {"user": {"id": "u-1", "username": "member"}, "roles": ["r-1"]},
  "data": {
    "custom_id": "w:law:add:draft7",
    "components": [
      {"type": 18, "id": 1, "component": {"type": 4, "id": 2, "custom_id": "title", "value": "No cutting near town"}},
      {"type": 18, "id": 3, "component": {"type": 21, "id": 4, "custom_id": "kind", "value": "prevent"}},
      {"type": 18, "id": 5, "component": {"type": 19, "id": 6, "custom_id": "shots", "values": ["900"]}}
    ],
    "resolved": {"attachments": {"900": {"id": "900", "filename": "law.png",
      "content_type": "image/png", "size": 2048, "url": "https://cdn.discordapp.com/ephemeral-attachments/1/900/law.png"}}}
  }
}`

func TestCustomIDRoundTripsAndRefusesWhatItDidNotWrite(t *testing.T) {
	t.Parallel()
	id, err := encodeCustomID("law", "delete", "e-12")
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	widget, step, ref, ok := decodeCustomID(id)
	if !ok || widget != "law" || step != "delete" || ref != "e-12" {
		t.Fatalf("decode(%q) = %q %q %q %v", id, widget, step, ref, ok)
	}
	for _, foreign := range []string{"", "law:delete:1", "x:law:delete:1", "w:Law:delete:1", "w:law::1", "w:law:delete:a b"} {
		if _, _, _, ok := decodeCustomID(foreign); ok {
			t.Errorf("decoded %q, which this service never writes", foreign)
		}
	}
	if _, err := encodeCustomID("law", "go", strings.Repeat("x", modalLimits.CustomID)); err == nil {
		t.Error("a custom_id over Discord's limit was encoded")
	}
	if _, err := encodeCustomID("law", "go", "a:b"); err == nil {
		t.Error("a ref holding the separator was encoded")
	}
}

func TestModalSubmitIsFlattenedByCustomID(t *testing.T) {
	t.Parallel()
	_, submit, err := decodeInteraction([]byte(modalSubmitJSON))
	if err != nil || submit == nil {
		t.Fatalf("decode: %v, submit %v", err, submit)
	}
	if submit.CustomID != "w:law:add:draft7" {
		t.Errorf("custom_id = %q", submit.CustomID)
	}
	if submit.Value("title") != "No cutting near town" || submit.Value("kind") != "prevent" {
		t.Errorf("fields = %v", submit.Fields)
	}
	files := submit.Files["shots"]
	if len(files) != 1 || files[0].Filename != "law.png" || !strings.HasPrefix(files[0].URL, "https://cdn.discordapp.com/") {
		t.Errorf("files = %+v", files)
	}
}

// The header survives discordgo's refusal, so the user and channel the gates
// read are still there.
func TestModalSubmitKeepsTheHeaderTheGatesRead(t *testing.T) {
	t.Parallel()
	created, _, err := decodeInteraction([]byte(modalSubmitJSON))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.Type != discordgo.InteractionModalSubmit || created.GuildID != "g-1" ||
		interactionUser(created).ID != "u-1" || interactionRoles(created)[0] != "r-1" {
		t.Errorf("header lost: %+v", created.Interaction)
	}
}

func TestAnOptionalFieldLeftEmptyIsAbsent(t *testing.T) {
	t.Parallel()
	raw := `{"custom_id":"w:law:add:1","components":[{"type":18,"component":{"type":4,"custom_id":"notes","value":null}}]}`
	submit, err := parseModalSubmit([]byte(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, present := submit.Fields["notes"]; present {
		t.Errorf("a null value became %v", submit.Fields["notes"])
	}
}

func TestAnUnresolvedUploadYieldsNoFile(t *testing.T) {
	t.Parallel()
	raw := `{"custom_id":"w:law:add:1","components":[{"type":18,"component":{"type":19,"custom_id":"shots","values":["404"]}}]}`
	submit, err := parseModalSubmit([]byte(raw))
	if err != nil || len(submit.Files["shots"]) != 0 {
		t.Errorf("files = %v, err %v, want none", submit.Files, err)
	}
}

func TestModalSubmitCrossesTheQueueWhole(t *testing.T) {
	t.Parallel()
	queue := NewMemoryDiscordEventQueue()
	offerer := &discordOfferer{queue: queue}
	offerer.onRawEvent(nil, &discordgo.Event{Type: "INTERACTION_CREATE", RawData: json.RawMessage(modalSubmitJSON)})
	// The typed handler sees the same event with no data and must not queue a copy.
	offerer.onInteraction(nil, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID: "1300", Type: discordgo.InteractionModalSubmit,
	}})
	var gotSubmit *modalSubmit
	var gotType discordgo.InteractionType
	handlers := discordEventHandlers{widget: func(e *discordgo.InteractionCreate, s *modalSubmit) {
		gotSubmit, gotType = s, e.Type
	}}
	claimed := drainDiscordEvents(context.Background(), queue, "worker", handlers, telemetryOrNoop(nil), time.Now)
	if claimed != 1 || gotSubmit == nil || gotType != discordgo.InteractionModalSubmit {
		t.Fatalf("claimed %d, submit %v, type %v", claimed, gotSubmit, gotType)
	}
	if gotSubmit.Value("title") == "" {
		t.Errorf("the submit lost its fields in the queue: %+v", gotSubmit)
	}
}

func TestOnlyAModalSubmitIsQueuedRaw(t *testing.T) {
	t.Parallel()
	for _, event := range []*discordgo.Event{
		nil,
		{Type: "MESSAGE_CREATE", RawData: json.RawMessage(modalSubmitJSON)},
		{Type: "INTERACTION_CREATE", RawData: json.RawMessage(`{"id":"1","type":3}`)},
		{Type: "INTERACTION_CREATE", RawData: json.RawMessage(`not json`)},
	} {
		if _, _, ok := rawModalSubmit(event); ok {
			t.Errorf("queued %+v raw", event)
		}
	}
}

func TestButtonAndAutocompleteCrossTheQueue(t *testing.T) {
	t.Parallel()
	queue := NewMemoryDiscordEventQueue()
	offerer := &discordOfferer{queue: queue}
	offerer.onInteraction(nil, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID: "1", Type: discordgo.InteractionMessageComponent, Token: "t",
		Data: discordgo.MessageComponentInteractionData{CustomID: "w:law:helped:e-1", ComponentType: discordgo.ButtonComponent},
	}})
	offerer.onInteraction(nil, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID: "2", Type: discordgo.InteractionApplicationCommandAutocomplete, Token: "t",
		Data: discordgo.ApplicationCommandInteractionData{Name: "law"},
	}})
	var seen []string
	handlers := discordEventHandlers{widget: func(e *discordgo.InteractionCreate, _ *modalSubmit) {
		seen = append(seen, e.ID+":"+e.Type.String())
	}}
	drainDiscordEvents(context.Background(), queue, "worker", handlers, telemetryOrNoop(nil), time.Now)
	if len(seen) != 2 {
		t.Fatalf("dispatched %v, want both", seen)
	}
}

func TestResponseShapeFollowsTheRequestKind(t *testing.T) {
	t.Parallel()
	modal, err := newModal("w:law:add:1", "Add a law",
		modalField{Label: "Title", Input: modalText{CustomID: "title"}})
	if err != nil {
		t.Fatalf("newModal: %v", err)
	}
	cases := []struct {
		name  string
		kind  discordgo.InteractionType
		reply widgetReply
		want  discordgo.InteractionResponseType
	}{
		{"command opens a modal", discordgo.InteractionApplicationCommand, widgetReply{Modal: modal}, discordgo.InteractionResponseModal},
		{"button opens a modal", discordgo.InteractionMessageComponent, widgetReply{Modal: modal}, discordgo.InteractionResponseModal},
		{"a modal cannot answer a modal", discordgo.InteractionModalSubmit, widgetReply{Modal: modal, Content: "saved"}, discordgo.InteractionResponseChannelMessageWithSource},
		{"autocomplete answers with choices", discordgo.InteractionApplicationCommandAutocomplete, widgetReply{}, discordgo.InteractionApplicationCommandAutocompleteResult},
		{"a button may edit its message", discordgo.InteractionMessageComponent, widgetReply{Update: true, Content: "x"}, discordgo.InteractionResponseUpdateMessage},
		{"a command cannot edit", discordgo.InteractionApplicationCommand, widgetReply{Update: true, Content: "x"}, discordgo.InteractionResponseChannelMessageWithSource},
		{"slow work defers", discordgo.InteractionApplicationCommand, widgetReply{Deferred: func(context.Context) widgetReply { return widgetReply{} }}, discordgo.InteractionResponseDeferredChannelMessageWithSource},
	}
	for _, c := range cases {
		if got := widgetResponse(c.kind, c.reply).Type; got != c.want {
			t.Errorf("%s: type %d, want %d", c.name, got, c.want)
		}
	}
}

func TestEphemeralAndMentionsAreSetOnEveryMessageReply(t *testing.T) {
	t.Parallel()
	response := widgetResponse(discordgo.InteractionApplicationCommand,
		widgetReply{Content: "@everyone hi", Ephemeral: true})
	if response.Data.Flags&discordgo.MessageFlagsEphemeral == 0 {
		t.Error("an ephemeral reply was public")
	}
	if response.Data.AllowedMentions == nil || len(response.Data.AllowedMentions.Parse) != 0 {
		t.Errorf("mentions were allowed: %+v", response.Data.AllowedMentions)
	}
}

func TestModalLimitsAreRefusedBeforeSending(t *testing.T) {
	t.Parallel()
	text := modalText{CustomID: "a"}
	tooMany := make([]modalField, modalLimits.Components+1)
	for i := range tooMany {
		tooMany[i] = modalField{Label: "L", Input: modalText{CustomID: "f" + string(rune('a'+i))}}
	}
	bad := map[string][]modalField{
		"six components":     tooMany,
		"no components":      nil,
		"long label":         {{Label: strings.Repeat("x", modalLimits.Label+1), Input: text}},
		"empty label":        {{Input: text}},
		"no input":           {{Label: "L"}},
		"duplicate id":       {{Label: "A", Input: text}, {Label: "B", Input: text}},
		"one radio option":   {{Label: "L", Input: modalRadio{CustomID: "r", Options: []modalChoice{{Value: "a", Label: "A"}}}}},
		"no upload slots":    {{Label: "L", Input: modalFileUpload{CustomID: "u"}}},
		"26 select options":  {{Label: "L", Input: modalSelect{CustomID: "s", Options: make([]discordgo.SelectMenuOption, 26)}}},
		"4001 character box": {{Label: "L", Input: modalText{CustomID: "t", MaxLength: modalLimits.TextMax + 1}}},
	}
	for name, fields := range bad {
		if _, err := newModal("w:law:add:1", "Title", fields...); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := newModal("w:law:add:1", strings.Repeat("t", modalLimits.Title+1), modalField{Label: "L", Input: text}); err == nil {
		t.Error("a long title was accepted")
	}
}

// The wire form is what Discord checks, so it is asserted rather than the Go.
func TestModalMarshalsToDiscordsShape(t *testing.T) {
	t.Parallel()
	modal, err := newModal("w:law:add:1", "Add a law",
		modalField{Label: "Kind", Description: "Pick one", Input: modalRadio{CustomID: "kind", Options: []modalChoice{
			{Value: "prevent", Label: "Prevent"}, {Value: "tax", Label: "Tax"}}}},
		modalField{Label: "Screenshots", Input: modalFileUpload{CustomID: "shots", MaxFiles: 3, Optional: true}},
		modalField{Label: "Law text", Input: modalText{CustomID: "text", Paragraph: true, MaxLength: 4000}},
	)
	if err != nil {
		t.Fatalf("newModal: %v", err)
	}
	raw, err := json.Marshal(widgetResponse(discordgo.InteractionApplicationCommand, widgetReply{Modal: modal}))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var wire struct {
		Type int `json:"type"`
		Data struct {
			CustomID   string `json:"custom_id"`
			Title      string `json:"title"`
			Components []struct {
				Type        int    `json:"type"`
				Label       string `json:"label"`
				Description string `json:"description"`
				Component   struct {
					Type      int  `json:"type"`
					Required  bool `json:"required"`
					MinValues *int `json:"min_values"`
					MaxValues int  `json:"max_values"`
					Style     int  `json:"style"`
				} `json:"component"`
			} `json:"components"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
	if wire.Type != 9 || wire.Data.CustomID != "w:law:add:1" || len(wire.Data.Components) != 3 {
		t.Fatalf("wire = %s", raw)
	}
	radio, upload, text := wire.Data.Components[0], wire.Data.Components[1], wire.Data.Components[2]
	if radio.Type != 18 || radio.Component.Type != 21 || !radio.Component.Required || radio.Description != "Pick one" {
		t.Errorf("radio = %+v", radio)
	}
	if upload.Component.Type != 19 || upload.Component.Required || upload.Component.MaxValues != 3 ||
		upload.Component.MinValues == nil || *upload.Component.MinValues != 0 {
		t.Errorf("upload = %+v", upload)
	}
	if text.Component.Type != 4 || text.Component.Style != int(discordgo.TextInputParagraph) {
		t.Errorf("text = %+v", text)
	}
}

// recordingResponder captures what Discord would have received.
type recordingResponder struct {
	responses []*discordgo.InteractionResponse
	edits     []*discordgo.WebhookEdit
	err       error
}

func (r *recordingResponder) InteractionRespond(_ *discordgo.Interaction, response *discordgo.InteractionResponse, _ ...discordgo.RequestOption) error {
	r.responses = append(r.responses, response)
	return r.err
}

func (r *recordingResponder) InteractionResponseEdit(_ *discordgo.Interaction, edit *discordgo.WebhookEdit, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	r.edits = append(r.edits, edit)
	return nil, r.err
}

// fakeWidget records the request it was handed and answers with a canned reply.
type fakeWidget struct {
	requests []widgetRequest
	reply    widgetReply
}

func (f *fakeWidget) Definition() widgetDefinition {
	return widgetDefinition{Name: "law", Description: "Laws.", Subcommands: []widgetSubcommand{
		{Name: "find", Description: "Find a law.", Autocomplete: []string{"describe"},
			Parameters: []CommandParameter{{Name: "describe", Description: "In your words.", Type: ParameterString, Required: true, MaxLength: 200}}},
		{Name: "add", Description: "Add a law."},
	}}
}

func (f *fakeWidget) Handle(_ context.Context, request widgetRequest) widgetReply {
	f.requests = append(f.requests, request)
	return f.reply
}

func widgetAgent(t *testing.T, allowed string, handler widgetHandler) *Agent {
	t.Helper()
	router, err := newWidgetRouter(handler)
	if err != nil {
		t.Fatalf("router: %v", err)
	}
	agent := &Agent{
		telemetry: telemetryOrNoop(nil),
		widgets:   router,
		access:    &AccessPolicy{DirectMessages: DirectMessageAccess{Allow: []string{allowed}}},
	}
	agent.ensureRuntimeDefaults()
	return agent
}

func dmInteraction(user string, kind discordgo.InteractionType, data discordgo.InteractionData) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID: "9", Type: kind, Token: "t", ChannelID: "dm-1", User: &discordgo.User{ID: user}, Data: data,
	}}
}

func TestSubcommandArgumentsReachTheWidget(t *testing.T) {
	t.Parallel()
	widget := &fakeWidget{reply: widgetReply{Content: "ok"}}
	agent := widgetAgent(t, "u-1", widget)
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1",
		discordgo.InteractionApplicationCommand, discordgo.ApplicationCommandInteractionData{
			Name: "law", Options: []*discordgo.ApplicationCommandInteractionDataOption{{
				Name: "find", Type: discordgo.ApplicationCommandOptionSubCommand,
				Options: []*discordgo.ApplicationCommandInteractionDataOption{
					{Name: "describe", Type: discordgo.ApplicationCommandOptionString, Value: "stop tree cutting"},
				}}},
		}), nil)
	if len(widget.requests) != 1 {
		t.Fatalf("handler ran %d times", len(widget.requests))
	}
	got := widget.requests[0]
	if got.Widget != "law" || got.Step != "find" || got.Arguments["describe"] != "stop tree cutting" || got.Principal != "u-1" {
		t.Errorf("request = %+v", got)
	}
	if len(responder.responses) != 1 {
		t.Errorf("responses = %d", len(responder.responses))
	}
}

func TestButtonRoutesByCustomID(t *testing.T) {
	t.Parallel()
	widget := &fakeWidget{reply: widgetReply{Content: "thanks", Update: true}}
	agent := widgetAgent(t, "u-1", widget)
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1",
		discordgo.InteractionMessageComponent, discordgo.MessageComponentInteractionData{
			CustomID: "w:law:helped:e-7", ComponentType: discordgo.ButtonComponent,
		}), nil)
	if len(widget.requests) != 1 || widget.requests[0].Step != "helped" || widget.requests[0].Ref != "e-7" {
		t.Fatalf("requests = %+v", widget.requests)
	}
	if responder.responses[0].Type != discordgo.InteractionResponseUpdateMessage {
		t.Errorf("type = %d", responder.responses[0].Type)
	}
}

func TestAutocompleteCarriesTheFocusedField(t *testing.T) {
	t.Parallel()
	widget := &fakeWidget{reply: widgetReply{Choices: []*discordgo.ApplicationCommandOptionChoice{{Name: "a", Value: "a"}}}}
	agent := widgetAgent(t, "u-1", widget)
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1",
		discordgo.InteractionApplicationCommandAutocomplete, discordgo.ApplicationCommandInteractionData{
			Name: "law", Options: []*discordgo.ApplicationCommandInteractionDataOption{{
				Name: "find", Type: discordgo.ApplicationCommandOptionSubCommand,
				Options: []*discordgo.ApplicationCommandInteractionDataOption{
					{Name: "describe", Type: discordgo.ApplicationCommandOptionString, Value: "chop", Focused: true},
				}}},
		}), nil)
	if widget.requests[0].Focused != "describe" {
		t.Errorf("focused = %q", widget.requests[0].Focused)
	}
	if responder.responses[0].Type != discordgo.InteractionApplicationCommandAutocompleteResult ||
		len(responder.responses[0].Data.Choices) != 1 {
		t.Errorf("response = %+v", responder.responses[0])
	}
}

func TestModalSubmitReachesTheWidgetWithItsFields(t *testing.T) {
	t.Parallel()
	widget := &fakeWidget{reply: widgetReply{Content: "saved", Ephemeral: true}}
	agent := widgetAgent(t, "u-1", widget)
	created, submit, err := decodeInteraction([]byte(strings.Replace(modalSubmitJSON, `"guild_id": "g-1", `, "", 1)))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	created.Member = nil
	created.User = &discordgo.User{ID: "u-1"}
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, created, submit)
	if len(widget.requests) != 1 {
		t.Fatalf("handler ran %d times", len(widget.requests))
	}
	got := widget.requests[0]
	if got.Step != "add" || got.Ref != "draft7" || got.Submit.Value("title") != "No cutting near town" {
		t.Errorf("request = %+v", got)
	}
}

// A guild member or a limited user gets the same gates a slash command passes.
func TestWidgetInteractionsAreGatedLikeCommands(t *testing.T) {
	t.Parallel()
	widget := &fakeWidget{}
	agent := widgetAgent(t, "u-1", widget)
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("stranger",
		discordgo.InteractionMessageComponent, discordgo.MessageComponentInteractionData{CustomID: "w:law:helped:e-1"}), nil)
	if len(widget.requests) != 0 {
		t.Fatal("a member the access policy refuses reached the widget")
	}
	if len(responder.responses) != 1 || responder.responses[0].Data.Flags&discordgo.MessageFlagsEphemeral == 0 ||
		!strings.Contains(responder.responses[0].Data.Content, "not permitted") {
		t.Errorf("refusal = %+v", responder.responses)
	}
}

func TestAControlFromAnOlderBuildIsAnsweredNotLeftSpinning(t *testing.T) {
	t.Parallel()
	agent := widgetAgent(t, "u-1", &fakeWidget{})
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1",
		discordgo.InteractionMessageComponent, discordgo.MessageComponentInteractionData{CustomID: "w:retired:go:1"}), nil)
	if len(responder.responses) != 1 || !strings.Contains(responder.responses[0].Data.Content, "no longer available") {
		t.Errorf("responses = %+v", responder.responses)
	}
	// A custom_id this service did not write gets no answer at all.
	responder = &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1",
		discordgo.InteractionMessageComponent, discordgo.MessageComponentInteractionData{CustomID: "someone-elses"}), nil)
	if len(responder.responses) != 0 {
		t.Errorf("answered a foreign custom_id: %+v", responder.responses)
	}
}

func TestDeferredWorkAcknowledgesThenEdits(t *testing.T) {
	t.Parallel()
	widget := &fakeWidget{reply: widgetReply{Deferred: func(context.Context) widgetReply {
		return widgetReply{Content: "three cards", Embeds: []*discordgo.MessageEmbed{{Title: "A law"}}}
	}}}
	agent := widgetAgent(t, "u-1", widget)
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1",
		discordgo.InteractionApplicationCommand, discordgo.ApplicationCommandInteractionData{
			Name: "law", Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "add", Type: discordgo.ApplicationCommandOptionSubCommand}},
		}), nil)
	if len(responder.responses) != 1 || responder.responses[0].Type != discordgo.InteractionResponseDeferredChannelMessageWithSource {
		t.Fatalf("responses = %+v", responder.responses)
	}
	if len(responder.edits) != 1 || *responder.edits[0].Content != "three cards" || len(*responder.edits[0].Embeds) != 1 {
		t.Errorf("edits = %+v", responder.edits)
	}
}

func TestAFailedAcknowledgementSkipsTheLateEdit(t *testing.T) {
	t.Parallel()
	widget := &fakeWidget{reply: widgetReply{Deferred: func(context.Context) widgetReply { return widgetReply{Content: "x"} }}}
	agent := widgetAgent(t, "u-1", widget)
	responder := &recordingResponder{err: errors.New("unknown interaction")}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction("u-1",
		discordgo.InteractionApplicationCommand, discordgo.ApplicationCommandInteractionData{
			Name: "law", Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "add", Type: discordgo.ApplicationCommandOptionSubCommand}},
		}), nil)
	if len(responder.edits) != 0 {
		t.Error("edited a reply that was never acknowledged")
	}
}

func TestWidgetCommandsRenderSubcommandsAndAutocomplete(t *testing.T) {
	t.Parallel()
	router, _ := newWidgetRouter(&fakeWidget{})
	commands := widgetCommands(router)
	if len(commands) != 1 || commands[0].Name != "law" || len(commands[0].Options) != 2 {
		t.Fatalf("commands = %+v", commands)
	}
	find := commands[0].Options[0]
	if find.Type != discordgo.ApplicationCommandOptionSubCommand || find.Name != "find" || len(find.Options) != 1 {
		t.Fatalf("find = %+v", find)
	}
	if !find.Options[0].Autocomplete || !find.Options[0].Required {
		t.Errorf("describe = %+v", find.Options[0])
	}
	if err := validateWidgetDefinition((&fakeWidget{}).Definition()); err != nil {
		t.Errorf("a valid widget was refused: %v", err)
	}
}

func TestWidgetRegistrationRefusesWhatDiscordWould(t *testing.T) {
	t.Parallel()
	if err := validateWidgetDefinition(widgetDefinition{Name: "Law", Description: "x"}); err == nil {
		t.Error("an uppercase name was accepted")
	}
	if err := validateWidgetDefinition(widgetDefinition{Name: "law", Description: "x"}); err == nil {
		t.Error("a widget with no subcommand was accepted")
	}
	if _, err := newWidgetRouter(&fakeWidget{}, &fakeWidget{}); err == nil {
		t.Error("two widgets named law were accepted")
	}

	router, _ := newWidgetRouter(&fakeWidget{})
	agent := &Agent{widgets: router}
	commands, err := agent.allCommands()
	if err != nil {
		t.Fatalf("allCommands: %v", err)
	}
	declared, _ := discordCommands(nil)
	if len(commands) != len(declared)+1 {
		t.Errorf("got %d commands, want the declared %d plus one widget", len(commands), len(declared))
	}
	shadow := &Agent{widgets: widgetRouter{"echo": &namedWidget{name: "echo"}}}
	if _, err := shadow.allCommands(); err == nil {
		t.Error("a widget named like a declared command was published")
	}
}

// namedWidget is a minimal widget under a chosen name.
type namedWidget struct{ name string }

func (n *namedWidget) Definition() widgetDefinition {
	return widgetDefinition{Name: n.name, Description: "x", Subcommands: []widgetSubcommand{{Name: "go", Description: "x"}}}
}
func (n *namedWidget) Handle(context.Context, widgetRequest) widgetReply { return widgetReply{} }

func TestTheCommandCapStopsRegistrationBeforeDiscordDoes(t *testing.T) {
	t.Parallel()
	router := widgetRouter{}
	for i := 0; i <= discordLimits.Commands; i++ {
		name := "w" + strings.Repeat("a", i/26) + string(rune('a'+i%26))
		router[name] = &namedWidget{name: name}
	}
	if _, err := (&Agent{widgets: router}).allCommands(); err == nil {
		t.Error("a set over the cap was published")
	}
}

// A slash command of a widget never reaches the job path.
func TestAWidgetCommandIsNotALookupMiss(t *testing.T) {
	t.Parallel()
	widget := &fakeWidget{reply: widgetReply{Content: "ok"}}
	agent := widgetAgent(t, "u-1", widget)
	if _, ok := LookupCommand("law", nil); ok {
		t.Fatal("law is declared as a job command")
	}
	if _, ok := agent.widgets["law"]; !ok {
		t.Fatal("law is not routed")
	}
}
