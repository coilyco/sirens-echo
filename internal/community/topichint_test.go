package community

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/bwmarrin/discordgo"
	"go.opentelemetry.io/otel/attribute"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/coilyco/sirens-echo/internal/community/systemone"
)

// Fixture ids only. The real mapping is deploy config.
const (
	topicTestCategory = "100000000000000001"
	topicTestChannel  = "100000000000000002"
	topicTestThread   = "100000000000000003"
	topicTestOther    = "100000000000000004"
	topicTestGuild    = "100000000000000009"
)

func TestParseTopicHintsReadsIdGamePairs(t *testing.T) {
	hints, err := parseTopicHints([]string{topicTestCategory + "=Eco", " " + topicTestChannel + " = SEED "})
	if err != nil {
		t.Fatalf("parseTopicHints: %v", err)
	}
	if hints[topicTestCategory] != "Eco" || hints[topicTestChannel] != "SEED" || len(hints) != 2 {
		t.Fatalf("hints = %v", hints)
	}
	if empty, err := parseTopicHints(nil); err != nil || len(empty) != 0 {
		t.Fatalf("unset = %v, %v, want no hints and no error", empty, err)
	}
}

func TestParseTopicHintsRefusesAMalformedEntryRatherThanSkippingIt(t *testing.T) {
	for _, bad := range []string{
		topicTestCategory,            // no game
		topicTestCategory + "=",      // empty game
		"general=Eco",                // a name, not a snowflake
		"=Eco",                       // no id
		topicTestCategory + "=Eco,x", // one good entry does not excuse a bad one
	} {
		items := splitList(bad)
		if _, err := parseTopicHints(items); err == nil {
			t.Errorf("parseTopicHints(%q) = nil error, want one", bad)
		}
	}
	if _, err := parseTopicHints([]string{topicTestCategory + "=Eco", topicTestCategory + "=SEED"}); err == nil {
		t.Error("one id mapped to two games = nil error, want one")
	}
}

func TestResolveTopicHintPrefersTheChannelOverItsCategory(t *testing.T) {
	hints := map[string]string{topicTestCategory: "Eco", topicTestChannel: "SEED"}
	places := []topicPlace{
		{ID: topicTestChannel, Kind: topicKindChannel},
		{ID: topicTestCategory, Kind: topicKindCategory},
	}
	if got := resolveTopicHint(hints, places); got != (TopicHint{Game: "SEED", Source: topicKindChannel}) {
		t.Errorf("channel mapped = %+v", got)
	}
	delete(hints, topicTestChannel)
	if got := resolveTopicHint(hints, places); got != (TopicHint{Game: "Eco", Source: topicKindCategory}) {
		t.Errorf("category only = %+v, want the category's game with source category", got)
	}
	if got := resolveTopicHint(hints, []topicPlace{{ID: topicTestOther, Kind: topicKindChannel}}); got != (TopicHint{}) {
		t.Errorf("unmapped room = %+v, want the zero hint", got)
	}
}

func topicTestSession(t *testing.T) *discordgo.Session {
	t.Helper()
	state := discordgo.NewState()
	guild := &discordgo.Guild{ID: topicTestGuild}
	if err := state.GuildAdd(guild); err != nil {
		t.Fatalf("GuildAdd: %v", err)
	}
	for _, channel := range []*discordgo.Channel{
		{ID: topicTestCategory, GuildID: topicTestGuild, Type: discordgo.ChannelTypeGuildCategory},
		{ID: topicTestChannel, GuildID: topicTestGuild, Type: discordgo.ChannelTypeGuildText, ParentID: topicTestCategory},
		{ID: topicTestThread, GuildID: topicTestGuild, Type: discordgo.ChannelTypeGuildPublicThread, ParentID: topicTestChannel},
	} {
		if err := state.ChannelAdd(channel); err != nil {
			t.Fatalf("ChannelAdd: %v", err)
		}
	}
	return &discordgo.Session{State: state}
}

func TestTopicPlacesWalksAThreadUpToItsCategory(t *testing.T) {
	session := topicTestSession(t)
	turn := &discordMessageTurn{session: session, message: &discordgo.Message{GuildID: topicTestGuild, ChannelID: topicTestThread}}

	got := turn.TopicPlaces()
	want := []topicPlace{
		{ID: topicTestThread, Kind: topicKindChannel},
		{ID: topicTestChannel, Kind: topicKindChannel},
		{ID: topicTestCategory, Kind: topicKindCategory},
	}
	if len(got) != len(want) {
		t.Fatalf("places = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("place %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestTopicPlacesKeepsTheMessagesOwnChannelWhenTheCacheHasNotSeenIt(t *testing.T) {
	turn := &discordMessageTurn{
		session: &discordgo.Session{State: discordgo.NewState()},
		message: &discordgo.Message{GuildID: topicTestGuild, ChannelID: topicTestOther},
	}
	got := turn.TopicPlaces()
	if len(got) != 1 || got[0].ID != topicTestOther {
		t.Fatalf("places = %+v, want the message's channel alone", got)
	}
	dm := &discordMessageTurn{message: &discordgo.Message{ChannelID: topicTestOther}}
	if places := dm.TopicPlaces(); places != nil {
		t.Errorf("direct message places = %+v, want none", places)
	}
}

func TestTopicHintForReadsTheCategoryOfAThreadsRoom(t *testing.T) {
	agent := testJevAgent(t)
	agent.cfg.TopicHints = map[string]string{topicTestCategory: "Eco"}
	turn := &discordMessageTurn{
		session: topicTestSession(t),
		message: &discordgo.Message{GuildID: topicTestGuild, ChannelID: topicTestThread},
	}
	if got := agent.topicHintFor(turn); got != (TopicHint{Game: "Eco", Source: topicKindCategory}) {
		t.Errorf("hint = %+v", got)
	}
	agent.cfg.TopicHints = nil
	if got := agent.topicHintFor(turn); got != (TopicHint{}) {
		t.Errorf("no config hint = %+v, want zero", got)
	}
	// A transport with no room has no hint, whatever the config says.
	agent.cfg.TopicHints = map[string]string{topicTestCategory: "Eco"}
	if got := agent.topicHintFor(&httpTurn{}); got != (TopicHint{}) {
		t.Errorf("http turn hint = %+v, want zero", got)
	}
}

func TestApplyTopicHintTouchesOnlyTheGameDecidingQuestions(t *testing.T) {
	agent := testJevAgent(t)
	agent.cfg.Definition.LocalSkillRoots = []string{"../../.agents/skills/sirens-game-eco", "../../.agents/skills/sirens-game-enshrouded"}
	questions, _ := agent.buildRouteQuestions(TranscriptEntry{Content: "hi"}, nil, false, false)
	before := map[string]string{}
	for _, q := range questions {
		before[q.Key] = q.Prompt
	}

	applyTopicHint(TopicHint{Game: "SEED", Source: topicKindCategory}, questions)

	var touched []string
	for _, q := range questions {
		if q.Prompt != before[q.Key] {
			touched = append(touched, q.Key)
			if !strings.Contains(q.Prompt, "SEED") || !strings.Contains(q.Prompt, "never a rule") {
				t.Errorf("%s prompt = %q, want the game named and the hint marked as not a rule", q.Key, q.Prompt)
			}
		}
	}
	if len(touched) == 0 {
		t.Fatal("no question carried the hint")
	}
	for _, key := range touched {
		if key != "focus" && !strings.HasPrefix(key, "server:") {
			t.Errorf("question %s carried the hint, want focus and server questions only", key)
		}
	}

	again := []systemone.Question{{Key: "focus", Prompt: "p"}}
	applyTopicHint(TopicHint{}, again)
	if again[0].Prompt != "p" {
		t.Errorf("zero hint changed a prompt: %q", again[0].Prompt)
	}
}

func TestTopicLineLeansWithoutLimiting(t *testing.T) {
	if topicLine(TopicHint{}) != "" {
		t.Error("zero hint produced a context line")
	}
	line := topicLine(TopicHint{Game: "SEED", Source: topicKindChannel})
	for _, want := range []string{"SEED", "any other game"} {
		if !strings.Contains(line, want) {
			t.Errorf("line %q lacks %q", line, want)
		}
	}
}

// The probe the record's done-condition names: a turn in an eco room and one in
// a seed room each show their game on the route.jev span, and the questions
// Jev is asked are the same set either way, so the hint cannot gate a tool.
func TestRouteJevShowsTheTopicHintOnItsSpanAndNeverRemovesAQuestion(t *testing.T) {
	var (
		mu      sync.Mutex
		prompts = map[string][]string{}
		current string
	)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req systemone.Request
		decodeJSON(t, r, &req)
		resp := systemone.Response{}
		mu.Lock()
		for _, q := range req.Questions {
			prompts[current] = append(prompts[current], q.Key)
			resp.Answers = append(resp.Answers, systemone.Answer{Key: q.Key, Probability: 0.1})
		}
		mu.Unlock()
		encodeJSON(t, w, resp)
	}))
	defer proxy.Close()

	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider()
	provider.RegisterSpanProcessor(recorder)
	telemetry, err := newTelemetry(slog.New(slog.NewJSONHandler(io.Discard, nil)), provider, metricnoop.NewMeterProvider())
	if err != nil {
		t.Fatalf("newTelemetry: %v", err)
	}

	agent := testJevAgent(t)
	agent.telemetry = telemetry
	agent.cfg.JevModel = "jev-latest"
	agent.cfg.AgentProxyURL = proxy.URL

	run := func(name string, hint TopicHint) {
		current = name
		agent.routeJev(withTopicHint(context.Background(), hint), TranscriptEntry{Content: "what sells"}, "req-"+name, false, false)
	}
	run("eco", TopicHint{Game: "Eco", Source: topicKindCategory})
	run("seed", TopicHint{Game: "SEED", Source: topicKindChannel})
	run("none", TopicHint{})

	spans := recorder.Ended()
	if len(spans) != 3 {
		t.Fatalf("route.jev spans = %d, want 3", len(spans))
	}
	attrs := func(i int) map[string]string {
		out := map[string]string{}
		for _, kv := range spans[i].Attributes() {
			if kv.Value.Type() == attribute.STRING {
				out[string(kv.Key)] = kv.Value.AsString()
			}
		}
		return out
	}
	for i, want := range []struct{ game, source string }{{"Eco", "category"}, {"SEED", "channel"}, {"", ""}} {
		got := attrs(i)
		if got["jev.topic.game"] != want.game || got["jev.topic.source"] != want.source {
			t.Errorf("span %d topic = %q/%q, want %q/%q", i, got["jev.topic.game"], got["jev.topic.source"], want.game, want.source)
		}
	}
	if len(prompts["eco"]) == 0 || len(prompts["eco"]) != len(prompts["seed"]) || len(prompts["eco"]) != len(prompts["none"]) {
		t.Errorf("question counts eco=%d seed=%d none=%d, want one set whatever the hint",
			len(prompts["eco"]), len(prompts["seed"]), len(prompts["none"]))
	}
}

func TestRouteJevRecordsTheHintEvenWhenTheStageIsOff(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider()
	provider.RegisterSpanProcessor(recorder)
	telemetry, err := newTelemetry(slog.New(slog.NewJSONHandler(io.Discard, nil)), provider, metricnoop.NewMeterProvider())
	if err != nil {
		t.Fatalf("newTelemetry: %v", err)
	}
	agent := testJevAgent(t)
	agent.telemetry = telemetry
	agent.cfg.JevModel = ""

	agent.routeJev(withTopicHint(context.Background(), TopicHint{Game: "Eco", Source: topicKindChannel}),
		TranscriptEntry{Content: "hi"}, "req-off", false, false)

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("spans = %d, want 1", len(spans))
	}
	found := false
	for _, kv := range spans[0].Attributes() {
		if string(kv.Key) == "jev.topic.game" && kv.Value.AsString() == "Eco" {
			found = true
		}
	}
	if !found {
		t.Error("jev.topic.game missing from a skipped stage's span")
	}
}

func TestLoadConfigReadsTheTopicHintsAndRefusesABadOne(t *testing.T) {
	t.Setenv("SIRENS_ECHO_DEFINITION", filepath.Join("..", "..", "agents", "echo", "definition.yaml"))
	useFixtureBundles(t, "ops")
	t.Setenv("DISCORD_TOKEN", "discord-token")
	t.Setenv("DISCORD_CHANNEL_ID", "1024000000000000001")
	t.Setenv("AGENT_PROXY_MODEL", "sirens-echo/default")

	t.Setenv("SIRENS_ECHO_TOPIC_HINTS", topicTestCategory+"=Eco,"+topicTestChannel+"=SEED")
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.TopicHints[topicTestCategory] != "Eco" || cfg.TopicHints[topicTestChannel] != "SEED" {
		t.Errorf("TopicHints = %v", cfg.TopicHints)
	}

	t.Setenv("SIRENS_ECHO_TOPIC_HINTS", "eco-chat=Eco")
	if _, err := LoadConfig(); err == nil {
		t.Error("LoadConfig accepted a channel name where an id belongs")
	}

	t.Setenv("SIRENS_ECHO_TOPIC_HINTS", "")
	if cfg, err = LoadConfig(); err != nil || len(cfg.TopicHints) != 0 {
		t.Errorf("unset: %v, %v, want no hints and no error", cfg.TopicHints, err)
	}
}
