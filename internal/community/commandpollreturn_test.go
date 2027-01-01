package community

import (
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestPollReturnTextKeepsEveryWordInOrder(t *testing.T) {
	t.Parallel()
	text := pollReturnText(map[string]string{
		"question":       "Best fern?",
		"answer-2":       "Crozier",
		"answer-1":       "Bracken",
		"answer-4":       "Sword",
		"duration-hours": "12",
		"multiselect":    "true",
	})
	want := "Question: Best fern?\n1. Bracken\n2. Crozier\n4. Sword\nDuration in hours: 12\nMultiselect: true"
	if !strings.Contains(text, want) {
		t.Fatalf("poll text lost words or order:\n%s", text)
	}
}

func TestPollReturnTextIsEmptyWithoutAQuestion(t *testing.T) {
	t.Parallel()
	if text := pollReturnText(map[string]string{"answer-1": "x"}); text != "" {
		t.Fatalf("nothing to give back, got %q", text)
	}
}

func TestOnlyARefusedPollReturnsText(t *testing.T) {
	t.Parallel()
	poll, other := CommandDefinition{Name: "poll"}, CommandDefinition{Name: "mcps"}
	if !returnsPollText(poll, commandReply{Notice: "no"}) {
		t.Fatal("a refused poll must return its text")
	}
	if returnsPollText(poll, commandReply{Poll: &discordgo.Poll{}}) {
		t.Fatal("a posted poll is not a refusal")
	}
	if returnsPollText(other, commandReply{Notice: "no"}) {
		t.Fatal("another command has no poll text")
	}
}

const (
	testForum         = "6000000000000000001"
	testOtherForum    = "6000000000000000002"
	testPostUnder     = "6000000000000000003"
	testPostElsewhere = "6000000000000000004"
	testTicket        = "6000000000000000005"
)

const forumPolicy = `schema: coilyco-harness.access.v1
guilds:
  - id: "` + testHomeGuild + `"
    channels:
      - "` + testForum + `"
    users: all
    rate_limit:
      per_user: "1/1s"
      per_context: "1/1s"
`

// A slash command from a forum post carries the post's id, and the allowlist
// names the forum. A mention in a post already resolves this way.
func TestACommandInAThreadUnderAnAllowedParentIsAdmitted(t *testing.T) {
	t.Parallel()
	policy, err := LoadAccessPolicy(writePolicy(t, forumPolicy))
	if err != nil {
		t.Fatalf("policy: %v", err)
	}
	session := editSession("bot-1")
	if err := session.State.GuildAdd(&discordgo.Guild{ID: testHomeGuild}); err != nil {
		t.Fatalf("guild add: %v", err)
	}
	for _, channel := range []*discordgo.Channel{
		{ID: testForum, GuildID: testHomeGuild, Type: discordgo.ChannelTypeGuildForum},
		{ID: testPostUnder, GuildID: testHomeGuild, ParentID: testForum, Type: discordgo.ChannelTypeGuildPublicThread},
		{ID: testPostElsewhere, GuildID: testHomeGuild, ParentID: testOtherForum, Type: discordgo.ChannelTypeGuildPublicThread},
		{ID: testTicket, GuildID: testHomeGuild, Type: discordgo.ChannelTypeGuildText},
	} {
		if err := session.State.ChannelAdd(channel); err != nil {
			t.Fatalf("channel add: %v", err)
		}
	}
	agent := testAgentForOwnership(t)
	for channel, want := range map[string]accessReason{
		testPostUnder:     accessAllowed,
		testPostElsewhere: accessDeniedChannel,
		testTicket:        accessDeniedChannel,
	} {
		origin := guildOrigin(testHomeGuild, channel)
		decision := policy.Evaluate(origin, testMember, nil, nil)
		if decision.Reason != accessNeedsThreadRef {
			t.Fatalf("%s: the allowlist alone should ask for the parent, got %s", channel, decision.Reason)
		}
		if got := agent.resolveInteractionScope(session, origin, decision).Reason; got != want {
			t.Errorf("%s: got %s, want %s", channel, got, want)
		}
	}
}

type refusalRecorder struct{ paths []string }

func (r *refusalRecorder) RoundTrip(request *http.Request) (*http.Response, error) {
	r.paths = append(r.paths, request.Method+" "+request.URL.Path)
	return &http.Response{
		StatusCode: http.StatusNoContent,
		Body:       http.NoBody,
		Header:     http.Header{},
		Request:    request,
	}, nil
}

// A summon the allowlist turns away is marked in view, and a message that
// never summoned Echo costs no request at all.
func TestARefusedSummonIsMarkedAndAnUnsummonedMessageIsNot(t *testing.T) {
	t.Parallel()
	recorder := &refusalRecorder{}
	session, err := discordgo.New("Bot test")
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	session.Client = &http.Client{Transport: recorder}
	agent := testAgentForOwnership(t)
	agent.telemetry = telemetryOrNoop(nil)
	message := &discordgo.Message{ID: "7000000000000000001", ChannelID: testTicket, GuildID: testHomeGuild}

	agent.refuseSummon(session, message, summonNotAddressed)
	if len(recorder.paths) != 0 {
		t.Fatalf("an unsummoned message was marked: %v", recorder.paths)
	}
	agent.refuseSummon(session, message, summonMentioned)
	if len(recorder.paths) != 1 || !strings.HasPrefix(recorder.paths[0], "PUT ") ||
		!strings.Contains(recorder.paths[0], "/reactions/") {
		t.Fatalf("a refused mention should add one reaction, got %v", recorder.paths)
	}
}
