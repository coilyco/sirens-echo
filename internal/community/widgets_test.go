package community

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

// fakeWidgetDiscord is one guild with one channel, newest message first.
type fakeWidgetDiscord struct {
	channels   []*discordgo.Channel
	messages   []*discordgo.Message
	historyErr error
	sends      int
	edits      int
	pins       int
	pinErr     error
	deleted    []string
	// failAfter fails every history read past that many served pages, 0 never.
	failAfter, pagesServed int
	// slowAfter makes each history read past that many served pages wait out its
	// context, as a rate-limited one does. 0 never.
	slowAfter int
}

// requestContext is the context a REST option carries, as discordgo would see it.
func requestContext(options []discordgo.RequestOption) context.Context {
	request, _ := http.NewRequest(http.MethodGet, "http://discord.invalid", nil)
	config := &discordgo.RequestConfig{Request: request}
	for _, option := range options {
		option(config)
	}
	return config.Request.Context()
}

func unknown(code int) error {
	return &discordgo.RESTError{
		Message:      &discordgo.APIErrorMessage{Code: code},
		Response:     &http.Response{Status: "404 Not Found"},
		ResponseBody: []byte("gone"),
	}
}

func (f *fakeWidgetDiscord) User(string, ...discordgo.RequestOption) (*discordgo.User, error) {
	return &discordgo.User{ID: "self"}, nil
}

func (f *fakeWidgetDiscord) GuildChannels(string, ...discordgo.RequestOption) ([]*discordgo.Channel, error) {
	return f.channels, nil
}

func (f *fakeWidgetDiscord) ChannelMessage(_, id string, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	for _, message := range f.messages {
		if message.ID == id {
			return message, nil
		}
	}
	return nil, unknown(discordgo.ErrCodeUnknownMessage)
}

func (f *fakeWidgetDiscord) ChannelMessages(_ string, limit int, before, _, _ string, options ...discordgo.RequestOption) ([]*discordgo.Message, error) {
	if f.slowAfter > 0 && f.pagesServed >= f.slowAfter {
		ctx := requestContext(options)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if f.historyErr != nil {
		return nil, f.historyErr
	}
	if f.failAfter > 0 && f.pagesServed >= f.failAfter {
		return nil, context.DeadlineExceeded
	}
	f.pagesServed++
	start := 0
	for index, message := range f.messages {
		if message.ID == before {
			start = index + 1
		}
	}
	return f.messages[start:min(start+limit, len(f.messages))], nil
}

func (f *fakeWidgetDiscord) ChannelMessageSendComplex(_ string, data *discordgo.MessageSend, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.sends++
	message := &discordgo.Message{ID: "sent-" + strconv.Itoa(f.sends), Author: &discordgo.User{ID: "self"}, Embeds: data.Embeds, Components: data.Components}
	f.messages = append([]*discordgo.Message{message}, f.messages...)
	return message, nil
}

func (f *fakeWidgetDiscord) ChannelMessageEditComplex(edit *discordgo.MessageEdit, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	if err := requestContext(options).Err(); err != nil {
		return nil, err
	}
	f.edits++
	message, err := f.ChannelMessage(edit.Channel, edit.ID)
	if err == nil {
		message.Embeds = *edit.Embeds
		if edit.Components != nil {
			message.Components = *edit.Components
		}
	}
	return message, err
}

func (f *fakeWidgetDiscord) ChannelMessagePin(_, id string, _ ...discordgo.RequestOption) error {
	if f.pinErr != nil {
		return f.pinErr
	}
	for _, message := range f.messages {
		if message.ID == id {
			message.Pinned = true
			f.pins++
			return nil
		}
	}
	return unknown(discordgo.ErrCodeUnknownMessage)
}

func (f *fakeWidgetDiscord) ChannelMessageDelete(_, id string, _ ...discordgo.RequestOption) error {
	for index, message := range f.messages {
		if message.ID == id {
			f.messages = append(f.messages[:index:index], f.messages[index+1:]...)
			f.deleted = append(f.deleted, id)
			return nil
		}
	}
	return unknown(discordgo.ErrCodeUnknownMessage)
}

func textChannel(id, name string) *discordgo.Channel {
	return &discordgo.Channel{ID: id, Name: name, Type: discordgo.ChannelTypeGuildText}
}

// mapKeeper serves picture as the image, so a test can change the map.
func mapKeeper(t *testing.T, discord *fakeWidgetDiscord, picture *string) *widgetKeeper {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/gif")
		_, _ = w.Write([]byte(*picture))
	}))
	t.Cleanup(server.Close)
	return &widgetKeeper{
		widget:  Widget{Name: "eco-map", Channel: "eco-map", Title: "Map", Image: server.URL + "/map.gif"},
		discord: discord, http: server.Client(), guilds: []string{"guild"},
	}
}

func refreshed(t *testing.T, keeper *widgetKeeper, want widgetOutcome) {
	t.Helper()
	got, err := keeper.refresh(context.Background())
	if err != nil || got != want {
		t.Fatalf("refresh = %q, %v, want %q", got, err, want)
	}
}

func TestWidgetPostsOnceThenEditsOnlyWhenTheImageChanges(t *testing.T) {
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "eco-map")}}
	picture := "day one"
	keeper := mapKeeper(t, discord, &picture)
	refreshed(t, keeper, widgetPosted)
	first := discord.messages[0].Embeds[0].Image.URL
	refreshed(t, keeper, widgetUnmoved)
	picture = "day two"
	refreshed(t, keeper, widgetEdited)
	if discord.sends != 1 || discord.edits != 1 {
		t.Fatalf("sends %d edits %d", discord.sends, discord.edits)
	}
	if discord.messages[0].Embeds[0].Image.URL == first {
		t.Fatal("a changed image kept its URL, so Discord would serve the old picture")
	}
}

func TestWidgetFindsItsMessageAfterARestart(t *testing.T) {
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "eco-map")}}
	picture := "same"
	first := mapKeeper(t, discord, &picture)
	refreshed(t, first, widgetPosted)
	// Chatter pushes the widget past the first history page.
	for i := range threadPrefillPage {
		discord.messages = append([]*discordgo.Message{{ID: "chat-" + strconv.Itoa(i)}}, discord.messages...)
	}
	restarted := *first
	restarted.selfID, restarted.channelID, restarted.messageID = "", "", ""
	refreshed(t, &restarted, widgetUnmoved)
	if discord.sends != 1 {
		t.Fatalf("a restart posted again: %d sends", discord.sends)
	}
}

// widgetMessage is a message this bot posted for the named widget.
func widgetMessage(id, name string) *discordgo.Message {
	return &discordgo.Message{
		ID: id, Author: &discordgo.User{ID: "self"},
		Embeds: []*discordgo.MessageEmbed{{Footer: &discordgo.MessageEmbedFooter{Text: widgetMarker(name)}}},
	}
}

func chatter(discord *fakeWidgetDiscord, count int) {
	for i := range count {
		discord.messages = append([]*discordgo.Message{{ID: "chat-" + strconv.Itoa(i)}}, discord.messages...)
	}
}

func freshStart(keeper *widgetKeeper) *widgetKeeper {
	started := *keeper
	started.selfID, started.channelID, started.messageID = "", "", ""
	started.scanned, started.stale, started.swept = false, nil, 0
	return &started
}

func TestWidgetFirstScanReadsPastABusyChannelInsteadOfPostingACopy(t *testing.T) {
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "eco-map")}}
	picture := "same"
	first := mapKeeper(t, discord, &picture)
	refreshed(t, first, widgetPosted)
	chatter(discord, threadPrefillPage*widgetHistoryPages+50)
	refreshed(t, freshStart(first), widgetUnmoved)
	if discord.sends != 1 || len(discord.deleted) != 0 {
		t.Fatalf("sends %d, deleted %v", discord.sends, discord.deleted)
	}
}

func TestWidgetFirstScanDeletesOlderCopiesAndKeepsTheNewest(t *testing.T) {
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "eco-map")}}
	picture := "same"
	first := mapKeeper(t, discord, &picture)
	refreshed(t, first, widgetPosted)
	newest := discord.messages[0].ID
	discord.messages = append(discord.messages, widgetMessage("older", "eco-map"))
	keeper := freshStart(first)
	refreshed(t, keeper, widgetUnmoved)
	if len(discord.deleted) != 1 || discord.deleted[0] != "older" || keeper.messageID != newest || keeper.swept != 1 {
		t.Fatalf("deleted %v, holds %q, swept %d", discord.deleted, keeper.messageID, keeper.swept)
	}
}

func TestWidgetFirstScanDeletesAMessageOfARetiredWidget(t *testing.T) {
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "eco-map")}}
	picture := "same"
	first := mapKeeper(t, discord, &picture)
	refreshed(t, first, widgetPosted)
	discord.messages = append(discord.messages, widgetMessage("retired", "eco-net-negative"), widgetMessage("sibling", "eco-trade"))
	keeper := freshStart(first)
	keeper.known = map[string]bool{"eco-map": true, "eco-trade": true}
	refreshed(t, keeper, widgetUnmoved)
	if len(discord.deleted) != 1 || discord.deleted[0] != "retired" {
		t.Fatalf("deleted %v, want only the retired widget's message", discord.deleted)
	}
}

func TestWidgetFirstScanDeletesNothingWhenNoWidgetIsConfigured(t *testing.T) {
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "eco-map")}}
	picture := "same"
	first := mapKeeper(t, discord, &picture)
	refreshed(t, first, widgetPosted)
	discord.messages = append(discord.messages, widgetMessage("other", "eco-trade"))
	refreshed(t, freshStart(first), widgetUnmoved)
	if len(discord.deleted) != 0 {
		t.Fatalf("an empty widget list deleted %v", discord.deleted)
	}
}

func TestWidgetSweepLeavesAnotherAuthorsMarkerAlone(t *testing.T) {
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "eco-map")}}
	picture := "same"
	first := mapKeeper(t, discord, &picture)
	refreshed(t, first, widgetPosted)
	foreign := widgetMessage("foreign", "eco-net-negative")
	foreign.Author = &discordgo.User{ID: "someone-else"}
	discord.messages = append(discord.messages, foreign)
	keeper := freshStart(first)
	keeper.known = map[string]bool{"eco-map": true}
	refreshed(t, keeper, widgetUnmoved)
	if len(discord.deleted) != 0 {
		t.Fatalf("deleted %v", discord.deleted)
	}
}

func TestWidgetRepostsADeletedMessage(t *testing.T) {
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "eco-map")}}
	picture := "same"
	keeper := mapKeeper(t, discord, &picture)
	refreshed(t, keeper, widgetPosted)
	discord.messages = nil
	refreshed(t, keeper, widgetPosted)
}

func TestWidgetDoesNotPostWhenItCannotLook(t *testing.T) {
	discord := &fakeWidgetDiscord{
		channels: []*discordgo.Channel{textChannel("c1", "eco-map")}, historyErr: unknown(discordgo.ErrCodeMissingAccess),
	}
	picture := "same"
	if outcome, err := mapKeeper(t, discord, &picture).refresh(context.Background()); err == nil || outcome != widgetFailed {
		t.Fatalf("refresh = %q, %v", outcome, err)
	}
	if discord.sends != 0 {
		t.Fatal("posted without knowing whether a widget already exists")
	}
}

func TestWidgetWaitsForItsChannelToExist(t *testing.T) {
	discord := &fakeWidgetDiscord{}
	picture := "same"
	keeper := mapKeeper(t, discord, &picture)
	refreshed(t, keeper, widgetNoChannel)
	discord.channels = []*discordgo.Channel{textChannel("c1", "eco-map")}
	refreshed(t, keeper, widgetPosted)
}

func TestWidgetRowsFromAToolResult(t *testing.T) {
	widget := Widget{
		Name: "laws", Title: "Government",
		Source: &WidgetSource{Server: "eco-game", Tool: "get_government"},
		Body:   "Laws in force: {{active_laws_count}}",
		Rows:   &WidgetRows{Path: "titles", Limit: 1, Line: "{{name}}: {{occupants}}"},
	}
	payload := map[string]any{
		"active_laws_count": 2,
		"titles": []any{
			map[string]any{"name": "<color=red>Mayor</color>", "occupants": []any{"[free](http://x)", "a_b"}},
			map[string]any{"name": "Second", "occupants": []any{}},
		},
	}
	embed, err := renderWidget(widget, payload, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "Laws in force: 2\nMayor: \\[free\\](http://x), a\\_b"
	if embed.Description != want {
		t.Fatalf("description %q, want %q", embed.Description, want)
	}
	if _, err := renderWidget(widget, map[string]any{"titles": []any{}}, ""); err == nil {
		t.Fatal("a missing value rendered instead of keeping the last message")
	}
}

func TestWidgetDescriptionCutsAtALine(t *testing.T) {
	got := joinWithinRunes([]string{"abc", "def", "ghi"}, 8)
	if got != "abc\ndef" || utf8.RuneCountInString(got) > 8 {
		t.Fatalf("got %q", got)
	}
}

func TestLoadWidgets(t *testing.T) {
	reference, err := LoadWidgets("../../docs/widgets.reference.yaml")
	if err != nil || len(reference) == 0 {
		t.Fatalf("reference widgets file: %d, %v", len(reference), err)
	}
	header := "schema: " + widgetsSchema + "\nwidgets:\n  - {name: a, channel: c, title: t, "
	for name, fragment := range map[string]string{
		"too often":             "image: 'http://h/i', every: 1s",
		"nothing to show":       "every: 1h",
		"rows without source":   "rows: {path: p, line: l}",
		"placeholder no source": "body: '{{a}}'",
		"source without shape":  "image: 'http://h/i', source: {server: s, tool: t}",
		"file URL":              "image: 'file:///etc/passwd'",
		"unknown field":         "image: 'http://h/i', colour: red",
		"url and a tool":        "body: b, source: {url: 'http://h/s', server: s, tool: t}",
		"url with arguments":    "body: b, source: {url: 'http://h/s', arguments: {a: 1}}",
		"url not http":          "body: b, source: {url: 'file:///etc/passwd'}",
		"source names nothing":  "body: b, source: {}",
	} {
		path := filepath.Join(t.TempDir(), "widgets.yaml")
		if err := os.WriteFile(path, []byte(header+fragment+"}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadWidgets(path); err == nil || strings.Contains(err.Error(), "did not find") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

const storesJSON = `{"stores":[
  {"name":"Fern's Goods","trades":12,"topItems":[{"pretty":"Corn"},{"pretty":"<color=red>Flour</color>"}]},
  {"name":"Empty Shelf","trades":0,"topItems":[]}
]}`

func storesWidget(source string) Widget {
	return Widget{
		Name: "shops", Channel: "eco-trades", Title: "Shops",
		Source: &WidgetSource{URL: source},
		Rows:   &WidgetRows{Path: "stores", Limit: 10, Line: "{{name}} ({{trades}}): {{topItems.pretty}}"},
	}
}

func TestWidgetURLSourceFillsRowsAndKeepsTheLastMessageOnAFailure(t *testing.T) {
	body, status := storesJSON, http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "eco-trades")}}
	keeper := &widgetKeeper{
		widget: storesWidget(server.URL + "/stores.json"), discord: discord, http: server.Client(), guilds: []string{"guild"},
	}
	refreshed(t, keeper, widgetPosted)
	want := "Fern's Goods (12): Corn, Flour\nEmpty Shelf (0): none"
	if got := discord.messages[0].Embeds[0].Description; got != want {
		t.Fatalf("description %q, want %q", got, want)
	}
	refreshed(t, keeper, widgetUnmoved)

	status = http.StatusBadGateway
	if outcome, err := keeper.refresh(context.Background()); err == nil || outcome != widgetFailed {
		t.Fatalf("a failing source refreshed as %q, %v", outcome, err)
	}
	body, status = `{"stores":[{"name":"Only","trades":1,"topItems":[{"pretty":"Corn"}]}]}`, http.StatusOK
	refreshed(t, keeper, widgetEdited)
	if discord.sends != 1 || discord.edits != 1 {
		t.Fatalf("sends %d edits %d", discord.sends, discord.edits)
	}
}

func TestAFixedBodyWithNoSourceRendersAsWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "widgets.yaml")
	text := "schema: " + widgetsSchema + "\nwidgets:\n  - {name: join, channel: c, title: Join, body: 'Server: `EcoSirens`'}\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	widgets, err := LoadWidgets(path)
	if err != nil || len(widgets) != 1 {
		t.Fatalf("%d widgets, %v", len(widgets), err)
	}
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "c")}}
	keeper := &widgetKeeper{widget: widgets[0], discord: discord, http: http.DefaultClient, guilds: []string{"guild"}}
	refreshed(t, keeper, widgetPosted)
	if got := discord.messages[0].Embeds[0].Description; got != "Server: `EcoSirens`" {
		t.Fatalf("description %q", got)
	}
	refreshed(t, keeper, widgetUnmoved)
}

func TestLinesFilterPutsAListOneItemPerLineAndPlainStaysCommaJoined(t *testing.T) {
	payload := map[string]any{"people": []any{map[string]any{"line": "[Admin]ann - 01:25"}, map[string]any{"line": "bo - 00:05"}}, "none": []any{}}
	got, err := fillWidgetTemplate("{{people.line|lines}}\n{{people.line}}\n{{none.line|lines}}", payload, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "\\[Admin\\]ann - 01:25\nbo - 00:05\n\\[Admin\\]ann - 01:25, bo - 00:05\nnone"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if _, err := fillWidgetTemplate("{{people.line|lines}}", map[string]any{"people": []any{map[string]any{"line": nil}}}, nil); err == nil {
		t.Fatal("a null line did not keep the last message")
	}
}

func TestWidgetURLSourceRejectsWhatItCannotRead(t *testing.T) {
	big := widgetSourceBytes
	t.Cleanup(func() { widgetSourceBytes = big })
	widgetSourceBytes = 16
	for name, body := range map[string]string{
		"not json":  "<html>",
		"null":      "null",
		"too large": `{"stores":[],"padding":"xxxxxxxxxxxxxxxxxxxxxxxx"}`,
		"trailing":  `{"stores":[`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		_, _, err := fetchWidget(context.Background(), storesWidget(server.URL), nil, server.Client())
		server.Close()
		if err == nil {
			t.Errorf("%s: read as a payload", name)
		}
	}
}

// fakeTools answers every call with one structured result.
type fakeTools struct {
	result ToolResult
	err    error
	called string
}

type fakeToolSession struct {
	ToolSession
	tools *fakeTools
}

func (f *fakeTools) Open(context.Context) (ToolSession, error) {
	return fakeToolSession{tools: f}, nil
}

func (s fakeToolSession) Call(_ context.Context, name string, _ map[string]any) (ToolResult, error) {
	s.tools.called = name
	return s.tools.result, s.tools.err
}

func (fakeToolSession) Close() error { return nil }

func TestFetchWidgetReturnsPayloadAndImageVersionWithoutAKeeper(t *testing.T) {
	picture := "a picture"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte(picture))
			return
		}
		_, _ = w.Write([]byte(`{"open":3}`))
	}))
	t.Cleanup(server.Close)

	fromURL := Widget{Name: "u", Image: server.URL + "/image.png", Source: &WidgetSource{URL: server.URL + "/s.json"}}
	payload, version, err := fetchWidget(context.Background(), fromURL, nil, server.Client())
	if err != nil || version == "" || payload.(map[string]any)["open"] == nil {
		t.Fatalf("url source: %v, %q, %v", payload, version, err)
	}

	tools := &fakeTools{result: ToolResult{Structured: map[string]any{"open": 5}}}
	fromTool := Widget{Name: "t", Image: fromURL.Image, Source: &WidgetSource{Server: "eco-game", Tool: "get_government"}}
	payload, again, err := fetchWidget(context.Background(), fromTool, tools, server.Client())
	if err != nil || again != version || payload.(map[string]any)["open"] != 5 {
		t.Fatalf("tool source: %v, %q, %v", payload, again, err)
	}
	if tools.called == "" {
		t.Fatal("the tool was never called")
	}

	tools.err = errors.New("down")
	if _, _, err := fetchWidget(context.Background(), fromTool, tools, server.Client()); err == nil {
		t.Fatal("a failed call returned a payload")
	}
	if _, _, err := fetchWidget(context.Background(), fromTool, nil, server.Client()); err == nil {
		t.Fatal("a tool source filled with no roster")
	}
}

func TestWidgetRowNamesOneFieldOfEachObjectInAList(t *testing.T) {
	widget := Widget{
		Name: "shops", Title: "Shops", Source: &WidgetSource{URL: "http://h/s"},
		Rows: &WidgetRows{Path: "stores", Limit: 10, Line: "{{name}}: {{items.pretty}}"},
	}
	store := func(items ...any) map[string]any { return map[string]any{"name": "S", "items": items} }
	embed, err := renderWidget(widget, map[string]any{"stores": []any{
		store(map[string]any{"pretty": "Corn"}, map[string]any{"pretty": "a_b"}),
		store(),
	}}, "")
	if err != nil || embed.Description != "S: Corn, a\\_b\nS: none" {
		t.Fatalf("description %q, %v", embed.Description, err)
	}
	// One object without the field is a hole, so the last message stands.
	_, err = renderWidget(widget, map[string]any{"stores": []any{
		store(map[string]any{"pretty": "Corn"}, map[string]any{"other": "x"}),
	}}, "")
	if err == nil {
		t.Fatal("an object missing the field rendered")
	}
	if got := resolveWidgetPath("stores.1.name", map[string]any{"stores": []any{store(), map[string]any{"name": "B"}}}, nil); got != "B" {
		t.Fatalf("an index no longer selects: %v", got)
	}
}

const widgetFileHeader = "schema: " + widgetsSchema + "\nwidgets:\n"

func widgetEntry(name string) string {
	return "  - {name: " + name + ", channel: c, title: t, image: 'http://h/i'}\n"
}

func writeWidgetFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func widgetNames(widgets []Widget) []string {
	names := make([]string, 0, len(widgets))
	for _, widget := range widgets {
		names = append(names, widget.Name)
	}
	return names
}

func TestLoadWidgetsDirectoryMergesEveryYAMLFileByName(t *testing.T) {
	dir := t.TempDir()
	writeWidgetFile(t, filepath.Join(dir, "b.yaml"), widgetFileHeader+widgetEntry("beta")+widgetEntry("gamma"))
	writeWidgetFile(t, filepath.Join(dir, "a.yaml"), widgetFileHeader+widgetEntry("alpha"))
	writeWidgetFile(t, filepath.Join(dir, "notes.txt"), "not widgets")
	writeWidgetFile(t, filepath.Join(dir, ".hidden.yaml"), "not: widgets")
	if err := os.Mkdir(filepath.Join(dir, "sub.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	widgets, err := LoadWidgets(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(widgetNames(widgets), ","); got != "alpha,beta,gamma" {
		t.Fatalf("widgets %q, want alpha,beta,gamma", got)
	}
	if widgets[0].Interval() != widgetDefaultEvery {
		t.Fatalf("a directory widget skipped validate: interval %s", widgets[0].Interval())
	}
}

func TestLoadWidgetsDirectoryReadsAMountedConfigMap(t *testing.T) {
	dir := t.TempDir()
	// The kubelet's layout: keys are links into ..data, itself a link.
	writeWidgetFile(t, filepath.Join(dir, "..2026_12_15", "one.yaml"), widgetFileHeader+widgetEntry("one"))
	writeWidgetFile(t, filepath.Join(dir, "..2026_12_15", "two.yaml"), widgetFileHeader+widgetEntry("two"))
	if err := os.Symlink("..2026_12_15", filepath.Join(dir, "..data")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one.yaml", "two.yaml"} {
		if err := os.Symlink(filepath.Join("..data", name), filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	widgets, err := LoadWidgets(dir)
	if err != nil || strings.Join(widgetNames(widgets), ",") != "one,two" {
		t.Fatalf("mounted directory: %v, %v", widgetNames(widgets), err)
	}
}

func TestLoadWidgetsDirectoryStopsBootOnWhatItCannotTrust(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a name used in two files": {
			"a.yaml": widgetFileHeader + widgetEntry("same"), "b.yaml": widgetFileHeader + widgetEntry("same"),
		},
		"a name used twice in one file": {"a.yaml": widgetFileHeader + widgetEntry("same") + widgetEntry("same")},
		"a malformed file":              {"a.yaml": widgetFileHeader + widgetEntry("fine"), "b.yaml": "widgets: [unclosed"},
		"a file with the wrong schema":  {"a.yaml": "schema: other\nwidgets: []\n"},
		"an invalid widget":             {"a.yaml": widgetFileHeader + "  - {name: Bad Name, channel: c, title: t, image: 'http://h/i'}\n"},
		"no yaml file at all":           {"notes.txt": "nothing"},
	} {
		dir := t.TempDir()
		for file, content := range files {
			writeWidgetFile(t, filepath.Join(dir, file), content)
		}
		if _, err := LoadWidgets(dir); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "dangling.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWidgets(dir); err == nil {
		t.Error("a dangling key loaded")
	}
}

func TestLoadWidgetsDirectoryNamesTheFileThatFailed(t *testing.T) {
	dir := t.TempDir()
	writeWidgetFile(t, filepath.Join(dir, "a.yaml"), widgetFileHeader+widgetEntry("same"))
	writeWidgetFile(t, filepath.Join(dir, "b.yaml"), widgetFileHeader+widgetEntry("same"))
	if _, err := LoadWidgets(dir); err == nil || !strings.Contains(err.Error(), "a.yaml") || !strings.Contains(err.Error(), "b.yaml") {
		t.Fatalf("duplicate error does not name both files: %v", err)
	}
	writeWidgetFile(t, filepath.Join(dir, "b.yaml"), "widgets: [unclosed")
	if _, err := LoadWidgets(dir); err == nil || !strings.Contains(err.Error(), "b.yaml") {
		t.Fatalf("parse error does not name its file: %v", err)
	}
}

func deepChannel(pages int) *fakeWidgetDiscord {
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "eco-map")}}
	discord.messages = append(discord.messages, widgetMessage("mine", "eco-map"))
	for i := range threadPrefillPage * pages {
		discord.messages = append(discord.messages, &discordgo.Message{ID: "chat-" + strconv.Itoa(i)})
	}
	discord.messages = append(discord.messages, widgetMessage("old", "eco-map"))
	return discord
}

func TestWidgetWithItsMessageRefreshesWhileATimedOutFirstScanResumes(t *testing.T) {
	discord := deepChannel(3)
	discord.failAfter = 2
	picture := "same"
	keeper := mapKeeper(t, discord, &picture)
	if _, err := keeper.refresh(context.Background()); err != nil {
		t.Fatalf("a widget that found its message stalled on the cleanup scan: %v", err)
	}
	if discord.sends != 0 || len(discord.deleted) != 0 || keeper.scanned {
		t.Fatalf("sends %d, deleted %v, scanned %v", discord.sends, discord.deleted, keeper.scanned)
	}
	discord.failAfter = 0
	if _, err := keeper.refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !keeper.scanned || len(discord.deleted) != 1 || discord.deleted[0] != "old" || discord.sends != 0 {
		t.Fatalf("scanned %v, deleted %v, sends %d", keeper.scanned, discord.deleted, discord.sends)
	}
}

func TestFirstScanThatTimesOutBeforeFindingItsMessageNeitherPostsNorRestarts(t *testing.T) {
	discord := deepChannel(3)
	// Mine goes last, past the pages the first attempt gets to read.
	discord.messages = append(discord.messages[1:len(discord.messages)-1], discord.messages[0])
	discord.failAfter = 2
	picture := "same"
	keeper := mapKeeper(t, discord, &picture)
	if _, err := keeper.refresh(context.Background()); err == nil || discord.sends != 0 {
		t.Fatalf("err %v, sends %d", err, discord.sends)
	}
	served := discord.pagesServed
	discord.failAfter = served + 2
	if _, err := keeper.refresh(context.Background()); err != nil {
		t.Fatalf("the retry did not resume: %v", err)
	}
	if discord.pagesServed-served > 2 || discord.sends != 0 {
		t.Fatalf("retry read %d pages, sends %d", discord.pagesServed-served, discord.sends)
	}
}

func TestFirstScanLeavesTimeForTheWriteWhenHistoryReadsAreSlow(t *testing.T) {
	discord := deepChannel(3)
	discord.slowAfter = 1
	defer func(old time.Duration) { widgetWriteReserve = old }(widgetWriteReserve)
	widgetWriteReserve = 150 * time.Millisecond
	picture := "first"
	keeper := mapKeeper(t, discord, &picture)
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	picture = "second"
	outcome, err := keeper.refresh(ctx)
	if err != nil || outcome != widgetEdited || discord.edits != 1 {
		t.Fatalf("outcome %v, err %v, edits %d: the cleanup scan spent the time the write needed", outcome, err, discord.edits)
	}
}
