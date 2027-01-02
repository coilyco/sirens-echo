package community

import (
	"bytes"
	"context"
	"log/slog"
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
