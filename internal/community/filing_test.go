package community

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

type fakeTickets struct {
	filed []string
	err   error
}

func (f *fakeTickets) File(_ context.Context, title, _ string) (string, error) {
	f.filed = append(f.filed, title)
	return "COI-9001", f.err
}

type fakePoster struct{ posted []string }

func (f *fakePoster) Post(_ context.Context, title, body string) (string, error) {
	f.posted = append(f.posted, title+"|"+body)
	return "https://discord.com/channels/1/2", nil
}

func filingToolNames(session ToolSession) string {
	var names []string
	for _, tool := range session.Tools() {
		names = append(names, tool.Name)
	}
	return strings.Join(names, ",")
}

func filingCtx(admin bool) context.Context {
	return withAdmin(WithRequester(context.Background(), "7100000000000000001"), admin)
}

func TestTicketToolIsOfferedAndCallableOnlyToAnAdministrator(t *testing.T) {
	t.Parallel()
	tickets := &fakeTickets{}
	provider := &FilingProvider{Tickets: tickets, Suggestions: &fakePoster{}}
	arguments := map[string]any{"title": "Door stuck", "body": "It sticks."}

	member, _ := provider.Open(filingCtx(false))
	if got := filingToolNames(member); got != fileSuggestionTool {
		t.Fatalf("a member should see only the suggestion tool, got %q", got)
	}
	result, err := member.Call(filingCtx(false), fileTicketTool, arguments)
	if err != nil || !result.IsError || len(tickets.filed) != 0 {
		t.Fatalf("a member's ticket call must be refused and file nothing: %+v %v", result, err)
	}

	admin, _ := provider.Open(filingCtx(true))
	if got := filingToolNames(admin); got != fileTicketTool+","+fileSuggestionTool {
		t.Fatalf("an administrator should see both, got %q", got)
	}
	result, err = admin.Call(filingCtx(true), fileTicketTool, arguments)
	if err != nil || result.IsError || result.Text != "Filed COI-9001" || len(tickets.filed) != 1 {
		t.Fatalf("an administrator's ticket should file and return the ref: %+v %v", result, err)
	}
}

// A session opened for an administrator still checks the turn it is called in.
func TestTicketCallRechecksTheCallingTurn(t *testing.T) {
	t.Parallel()
	tickets := &fakeTickets{}
	session, _ := (&FilingProvider{Tickets: tickets}).Open(filingCtx(true))
	result, _ := session.Call(filingCtx(false), fileTicketTool, map[string]any{"title": "a", "body": "b"})
	if !result.IsError || len(tickets.filed) != 0 {
		t.Fatal("a turn with no administrator must not file")
	}
}

func TestAFailedTrackerWriteReportsNothingFiled(t *testing.T) {
	t.Parallel()
	session, _ := (&FilingProvider{Tickets: &fakeTickets{err: errors.New("down")}}).Open(filingCtx(true))
	result, _ := session.Call(filingCtx(true), fileTicketTool, map[string]any{"title": "a", "body": "b"})
	if !result.IsError || strings.Contains(result.Text, "COI-") {
		t.Fatalf("a failed write must not return a reference: %+v", result)
	}
}

func TestAReadOnlyTurnGetsNoWriteTool(t *testing.T) {
	t.Parallel()
	provider := &FilingProvider{Tickets: &fakeTickets{}, Suggestions: &fakePoster{}}
	session, _ := provider.Open(withReadOnlyTools(filingCtx(true)))
	if got := filingToolNames(session); got != "" {
		t.Fatalf("a probe turn must not post or file, got %q", got)
	}
}

func TestSuggestionsAreBoundedPerMemberPerHour(t *testing.T) {
	t.Parallel()
	poster := &fakePoster{}
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	provider := &FilingProvider{Suggestions: poster, Now: func() time.Time { return now }}
	session, _ := provider.Open(filingCtx(false))
	arguments := map[string]any{"title": "More ferns", "body": "Please."}
	for range suggestionsPerHour {
		if result, _ := session.Call(filingCtx(false), fileSuggestionTool, arguments); result.IsError {
			t.Fatalf("within the bound should post: %+v", result)
		}
	}
	if result, _ := session.Call(filingCtx(false), fileSuggestionTool, arguments); !result.IsError {
		t.Fatal("past the bound should be refused")
	}
	now = now.Add(61 * time.Minute)
	if result, _ := session.Call(filingCtx(false), fileSuggestionTool, arguments); result.IsError {
		t.Fatal("an hour later the member may post again")
	}
	if !strings.Contains(poster.posted[0], "<@7100000000000000001>") {
		t.Fatalf("the post should credit the member: %q", poster.posted[0])
	}
}

func TestAnAnonymousRequesterCannotPostASuggestion(t *testing.T) {
	t.Parallel()
	session, _ := (&FilingProvider{Suggestions: &fakePoster{}}).Open(context.Background())
	result, _ := session.Call(context.Background(), fileSuggestionTool, map[string]any{"title": "a", "body": "b"})
	if !result.IsError {
		t.Fatal("no requester means no bound to charge, so refuse")
	}
}

func adminAgent(t *testing.T, policyBody string) *Agent {
	t.Helper()
	policy, err := LoadAccessPolicy(writePolicy(t, policyBody))
	if err != nil {
		t.Fatalf("policy: %v", err)
	}
	return &Agent{access: policy}
}

const adminPolicy = `schema: coilyco-harness.access.v1
guilds:
  - id: "` + testHomeGuild + `"
    channels: all
    users: all
    admin_users:
      - "` + testMember + `"
    rate_limit:
      per_user: "1/1s"
      per_context: "1/1s"
`

func adminMessage(author string, roles ...string) *discordgo.Message {
	return &discordgo.Message{
		ChannelID: testOpenChannel, GuildID: testHomeGuild,
		Author: &discordgo.User{ID: author},
		Member: &discordgo.Member{Roles: roles},
	}
}

func TestAdministratorIsDiscordAdministratorOrListedUser(t *testing.T) {
	t.Parallel()
	agent := adminAgent(t, adminPolicy)
	session := editSession("bot-1")
	if err := session.State.GuildAdd(&discordgo.Guild{
		ID: testHomeGuild,
		Roles: []*discordgo.Role{
			{ID: testHomeGuild},
			{ID: testModRole, Permissions: discordgo.PermissionAdministrator},
			{ID: "5120000000000000002", Permissions: discordgo.PermissionSendMessages},
		},
	}); err != nil {
		t.Fatalf("guild add: %v", err)
	}
	if err := session.State.ChannelAdd(&discordgo.Channel{
		ID: testOpenChannel, GuildID: testHomeGuild, Type: discordgo.ChannelTypeGuildText,
	}); err != nil {
		t.Fatalf("channel add: %v", err)
	}
	cases := []struct {
		name    string
		message *discordgo.Message
		want    bool
	}{
		{"listed user", adminMessage(testMember), true},
		{"administrator role", adminMessage(testStranger, testModRole), true},
		{"ordinary role", adminMessage(testStranger, "5120000000000000002"), false},
		{"no role", adminMessage(testStranger), false},
		{"no member", &discordgo.Message{
			ChannelID: testOpenChannel, GuildID: testHomeGuild, Author: &discordgo.User{ID: testStranger},
		}, false},
		{"direct message", &discordgo.Message{Author: &discordgo.User{ID: testStranger}}, false},
	}
	for _, tc := range cases {
		turn := &discordMessageTurn{session: session, message: tc.message}
		if got := agent.requesterIsAdmin(turn); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The channel allowlist is `all` and a feed channel stays write-blocked, so
// Discord's channel permissions are the limit elsewhere.
func TestOpenChannelsStillHonourFeedChannels(t *testing.T) {
	t.Parallel()
	agent := adminAgent(t, strings.Replace(adminPolicy, "    admin_users:",
		"    feed_channels:\n      - \""+testNamedChannel+"\"\n    admin_users:", 1))
	if got := agent.access.Evaluate(guildOrigin(testHomeGuild, testOpenChannel), testStranger, nil, nil); !got.allowed() {
		t.Fatalf("an unlisted channel should answer: %s", got.Reason)
	}
	if got := agent.access.Evaluate(guildOrigin(testHomeGuild, testNamedChannel), testStranger, nil, nil); got.allowed() {
		t.Fatal("a feed channel must stay silent")
	}
}
