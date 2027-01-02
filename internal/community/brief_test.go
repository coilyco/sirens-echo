package community

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// A brief room (COI-6540) shows a reaction and no progress line, and holds its
// reply to a cap that code enforces. Fixture ids only.

// briefRoomTurn is a Discord-shaped turn standing in a chosen room.
type briefRoomTurn struct {
	fixtureTurn
	places []topicPlace
}

func (t *briefRoomTurn) TopicPlaces() []topicPlace { return t.places }

func briefAgent(t *testing.T, ids ...string) *Agent {
	t.Helper()
	provider := sdktrace.NewTracerProvider()
	telemetry, err := newTelemetry(
		slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)), provider, metricnoop.NewMeterProvider())
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}
	agent := &Agent{cfg: Config{BriefChannelIDs: ids}, telemetry: telemetry}
	agent.ensureRuntimeDefaults()
	return agent
}

func TestABriefRoomIsMatchedByChannelAndByThreadParentOnly(t *testing.T) {
	t.Parallel()
	agent := briefAgent(t, topicTestChannel)
	inRoom := &briefRoomTurn{places: []topicPlace{
		{ID: topicTestThread, Kind: topicKindChannel},
		{ID: topicTestChannel, Kind: topicKindChannel},
		{ID: topicTestCategory, Kind: topicKindCategory},
	}}
	if got := agent.briefLimitFor(inRoom); got != briefReplyLimit {
		t.Errorf("a thread in the room: cap = %d, want %d", got, briefReplyLimit)
	}
	elsewhere := &briefRoomTurn{places: []topicPlace{
		{ID: topicTestOther, Kind: topicKindChannel},
		{ID: topicTestCategory, Kind: topicKindCategory},
	}}
	if got := agent.briefLimitFor(elsewhere); got != 0 {
		t.Errorf("another channel: cap = %d, want 0", got)
	}
	// Naming a category must not make every channel under it brief.
	byCategory := briefAgent(t, topicTestCategory)
	if got := byCategory.briefLimitFor(inRoom); got != 0 {
		t.Errorf("a category id: cap = %d, want 0", got)
	}
	if got := briefAgent(t).briefLimitFor(inRoom); got != 0 {
		t.Errorf("no configured rooms: cap = %d, want 0", got)
	}
}

func TestABriefRoomGetsNoProgressLineAndOtherRoomsKeepOne(t *testing.T) {
	t.Parallel()
	agent := briefAgent(t, topicTestChannel)
	session := topicTestSession(t)
	turnIn := func(channel string) *discordMessageTurn {
		return &discordMessageTurn{
			session: session,
			message: &discordgo.Message{ID: "1", GuildID: topicTestGuild, ChannelID: channel},
		}
	}
	if progress := agent.progressFor(turnIn(topicTestChannel)); progress != nil {
		t.Error("a brief room got a progress line")
	}
	if progress := agent.progressFor(turnIn(topicTestThread)); progress != nil {
		t.Error("a thread in a brief room got a progress line")
	}
	if progress := agent.progressFor(turnIn(topicTestOther)); progress == nil {
		t.Error("another room lost its progress line")
	}
}

func TestTheBriefCapHoldsWhateverTheModelWrote(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("this sentence runs on and on. ", 40)
	for _, limit := range []int{1, 2, 40, briefReplyLimit} {
		got := capBrief(long, limit)
		if runeLen(got) > limit {
			t.Errorf("limit %d: reply is %d runes", limit, runeLen(got))
		}
		if !strings.HasSuffix(got, "…") {
			t.Errorf("limit %d: a cut reply does not say it was cut: %q", limit, got)
		}
	}
	short := "Noted."
	if got := capBrief(short, briefReplyLimit); got != short {
		t.Errorf("a reply inside the cap changed: %q", got)
	}
	if got := capBrief(long, 0); got != long {
		t.Error("a zero cap must leave the reply alone")
	}
	cut := capBrief("alpha beta gamma delta epsilon", 20)
	if strings.Contains(cut, "epsil") || !strings.HasPrefix(cut, "alpha beta gamma") {
		t.Errorf("a cut ends on a word boundary, got %q", cut)
	}
}

func TestAModelReplyInABriefRoomIsCutWithoutAnAttachment(t *testing.T) {
	t.Parallel()
	agent := briefAgent(t, topicTestChannel)
	turn := &briefRoomTurn{places: []topicPlace{{ID: topicTestChannel, Kind: topicKindChannel}}}
	content, whole := agent.fitReply(turn, strings.Repeat("word ", 400), serviceFacts{})
	if runeLen(content) > briefReplyLimit {
		t.Errorf("reply is %d runes, cap is %d", runeLen(content), briefReplyLimit)
	}
	if whole != nothingWithheld {
		t.Errorf("a brief room attached %d bytes", len(whole))
	}
	if strings.Contains(content, overflowFileName) {
		t.Errorf("a brief room advertised an attachment: %q", content)
	}
}

// Every path that writes a reply ends in sendReply, so the cap is checked there
// against a reply that skipped the model path, the way a tool template does.
func TestASendInABriefRoomNeverExceedsTheCap(t *testing.T) {
	t.Parallel()
	agent := briefAgent(t, topicTestChannel)
	turn := &briefRoomTurn{places: []topicPlace{{ID: topicTestChannel, Kind: topicKindChannel}}}
	err := agent.sendReply(
		context.Background(), turn, strings.Repeat("template text. ", 100), nothingWithheld)
	if err != nil {
		t.Fatalf("sendReply: %v", err)
	}
	if got := runeLen(turn.reply); got == 0 || got > briefReplyLimit {
		t.Errorf("sent %d runes, want 1 to %d", got, briefReplyLimit)
	}

	other := &briefRoomTurn{places: []topicPlace{{ID: topicTestOther, Kind: topicKindChannel}}}
	full := strings.Repeat("template text. ", 100)
	if err := agent.sendReply(context.Background(), other, full, nothingWithheld); err != nil {
		t.Fatalf("sendReply: %v", err)
	}
	if other.reply != full {
		t.Error("a room that is not brief had its reply cut")
	}
}

func TestTheBriefLineOnlyAppearsInABriefRoom(t *testing.T) {
	t.Parallel()
	if got := briefLine(0); got != "" {
		t.Errorf("a room that is not brief got %q", got)
	}
	line := briefLine(briefReplyLimit)
	for _, want := range []string{"{{react:key}}", "direct request", "200"} {
		if !strings.Contains(line, want) {
			t.Errorf("brief line lacks %q: %q", want, line)
		}
	}
}

func TestConfigReadsBriefChannelsAsSnowflakes(t *testing.T) {
	t.Setenv("SIRENS_ECHO_DEFINITION", filepath.Join("..", "..", "agents", "echo", "definition.yaml"))
	useFixtureBundles(t, "ops")
	t.Setenv("DISCORD_TOKEN", "discord-token")
	t.Setenv("DISCORD_CHANNEL_ID", "1024000000000000001")
	t.Setenv("CHAT_MODEL", "sirens-echo/default")
	t.Setenv("CHAT_URL", "http://model-backend:8080")

	t.Setenv("SIRENS_ECHO_BRIEF_CHANNEL_IDS", topicTestChannel+", "+topicTestOther)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.BriefChannelIDs) != 2 || cfg.BriefChannelIDs[0] != topicTestChannel {
		t.Errorf("brief channels = %v", cfg.BriefChannelIDs)
	}

	t.Setenv("SIRENS_ECHO_BRIEF_CHANNEL_IDS", "eco-chat")
	if _, err := LoadConfig(); err == nil {
		t.Error("a channel name was accepted as an id")
	}

	t.Setenv("SIRENS_ECHO_BRIEF_CHANNEL_IDS", "")
	cfg, err = LoadConfig()
	if err != nil || len(cfg.BriefChannelIDs) != 0 {
		t.Errorf("unset: channels = %v, err = %v, want none", cfg.BriefChannelIDs, err)
	}
}

// fakePages stands in for the page host and records what it was asked for.
type fakePages struct {
	link       string
	err        error
	view, word string
}

func (f *fakePages) publish(_ context.Context, _ Config, view, word string) (string, error) {
	f.view, f.word = view, word
	return f.link, f.err
}

func pagedAgent(t *testing.T, host pagePublisher) *Agent {
	t.Helper()
	agent := briefAgent(t, topicTestChannel)
	agent.cfg.PageURL, agent.cfg.PageToken = "https://pages.example/s", "token"
	agent.pageHost = host
	return agent
}

func TestALongAnswerBecomesAGistAndALinkOnItsOwnLine(t *testing.T) {
	t.Parallel()
	host := &fakePages{link: "https://eco.example/s/biowaste-recipes"}
	got := pagedAgent(t, host).publishPage(
		context.Background(), "Biowaste is made at a tailoring table. {{page:recipes:Biowaste}}")
	want := "Biowaste is made at a tailoring table.\nhttps://eco.example/s/biowaste-recipes"
	if got != want {
		t.Errorf("reply = %q, want %q", got, want)
	}
	if host.view != "recipes" || host.word != "Biowaste" {
		t.Errorf("asked for %q %q", host.view, host.word)
	}
}

func TestTheLinkCountsAgainstTheCapAndIsNeverCut(t *testing.T) {
	t.Parallel()
	link := "https://eco.example/s/biowaste-recipes"
	gist := strings.Repeat("word ", 80) + "{{page:price:Biowaste}}"
	got := pagedAgent(t, &fakePages{link: link}).publishPage(context.Background(), gist)
	if runeLen(got) > briefReplyLimit || !strings.HasSuffix(got, "\n"+link) {
		t.Errorf("reply = %q (%d runes)", got, runeLen(got))
	}
}

func TestAFailedPageFallsBackToTheGistAloneAndNeverFailsTheTurn(t *testing.T) {
	t.Parallel()
	failing := pagedAgent(t, &fakePages{err: errPageHostStatus})
	got := failing.publishPage(context.Background(), "Loom needs wood. {{page:recipes:Loom}}")
	if got != "Loom needs wood." {
		t.Errorf("reply = %q", got)
	}
	plain := "Nothing to link."
	if got := failing.publishPage(context.Background(), plain); got != plain {
		t.Errorf("a reply with no invocation changed: %q", got)
	}
}

func TestThePageInstructionNeedsAHostAndABriefRoom(t *testing.T) {
	t.Parallel()
	room := &briefRoomTurn{places: []topicPlace{{ID: topicTestChannel, Kind: topicKindChannel}}}
	elsewhere := &briefRoomTurn{places: []topicPlace{{ID: topicTestOther, Kind: topicKindChannel}}}
	paged := pagedAgent(t, &fakePages{})
	if !strings.Contains(paged.pageLineFor(room), "{{page:") {
		t.Error("a brief room with a host got no page instruction")
	}
	if paged.pageLineFor(elsewhere) != "" {
		t.Error("another room got the page instruction")
	}
	if briefAgent(t, topicTestChannel).pageLineFor(room) != "" {
		t.Error("no host still got the page instruction")
	}
}

func TestTheHostClientSendsTheTokenAndKeepsOnlyAUsableLink(t *testing.T) {
	t.Parallel()
	answer := `{"url":"https://eco.example/s/x-price"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	cfg := Config{PageURL: server.URL, PageToken: "token"}
	link, err := httpPagePublisher{}.publish(context.Background(), cfg, "price", "x")
	if err != nil || link != "https://eco.example/s/x-price" {
		t.Errorf("link = %q, err = %v", link, err)
	}
	cfg.PageToken = "wrong"
	if _, err := (httpPagePublisher{}).publish(context.Background(), cfg, "price", "x"); err == nil {
		t.Error("a refused page returned a link")
	}
	cfg.PageToken = "token"
	answer = `{"url":"javascript:alert(1)"}`
	if _, err := (httpPagePublisher{}).publish(context.Background(), cfg, "price", "x"); err == nil {
		t.Error("a non-http link was accepted")
	}
}
