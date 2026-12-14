package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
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

func (f *fakeWidgetDiscord) ChannelMessages(_ string, limit int, before, _, _ string, _ ...discordgo.RequestOption) ([]*discordgo.Message, error) {
	if f.historyErr != nil {
		return nil, f.historyErr
	}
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
	message := &discordgo.Message{ID: "sent-" + strconv.Itoa(f.sends), Author: &discordgo.User{ID: "self"}, Embeds: data.Embeds}
	f.messages = append([]*discordgo.Message{message}, f.messages...)
	return message, nil
}

func (f *fakeWidgetDiscord) ChannelMessageEditComplex(edit *discordgo.MessageEdit, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.edits++
	message, err := f.ChannelMessage(edit.Channel, edit.ID)
	if err == nil {
		message.Embeds = *edit.Embeds
	}
	return message, err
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
		"too often":            "image: 'http://h/i', every: 1s",
		"nothing to show":      "every: 1h",
		"rows without source":  "rows: {path: p, line: l}",
		"source without shape": "image: 'http://h/i', source: {server: s, tool: t}",
		"file URL":             "image: 'file:///etc/passwd'",
		"unknown field":        "image: 'http://h/i', colour: red",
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
