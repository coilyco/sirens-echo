package community

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

const (
	testFeedChannel = "4000000000000000777"
	testFeedThread  = "4000000000000000778"
)

const feedPolicy = `
schema: coilyco-harness.access.v1
guilds:
  - id: "` + testHomeGuild + `"
    channels: all
    users: all
    feed_channels: ["` + testFeedChannel + `"]
    rate_limit: {per_user: "1/60s"}
`

func TestFeedChannelSummonIsDeniedEvenWhenEveryChannelIsAllowed(t *testing.T) {
	t.Parallel()
	policy, err := LoadAccessPolicy(writePolicy(t, feedPolicy))
	if err != nil {
		t.Fatal(err)
	}
	if got := policy.Evaluate(guildOrigin(testHomeGuild, testFeedChannel), testMember, nil, nil); got.Reason != accessDeniedFeed {
		t.Fatalf("feed channel decision = %q, want %q", got.Reason, accessDeniedFeed)
	}
	if got := policy.Evaluate(guildOrigin(testHomeGuild, testOpenChannel), testMember, nil, nil); !got.allowed() {
		t.Fatalf("an ordinary channel decision = %q", got.Reason)
	}
	if policy.Guilds[0].PermitsChannel(testFeedChannel) {
		t.Fatal("a thread under a feed channel would be admitted")
	}
	if !policy.WriteBlocked(testFeedChannel) || policy.WriteBlocked(testOpenChannel) || policy.WriteBlocked("") {
		t.Fatal("WriteBlocked disagrees with feed_channels")
	}
}

func TestWriteBlockedIsFalseWithoutAPolicy(t *testing.T) {
	t.Parallel()
	var policy *AccessPolicy
	if policy.WriteBlocked(testFeedChannel) {
		t.Fatal("a nil policy blocked a channel")
	}
}

func TestFeedChannelListMustBeValidAndNotAlsoAnswered(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"not an id":     strings.Replace(feedPolicy, `"`+testFeedChannel+`"`, `"eco-crafts"`, 1),
		"also answered": strings.Replace(feedPolicy, "channels: all", `channels: ["`+testFeedChannel+`"]`, 1),
	} {
		if _, err := LoadAccessPolicy(writePolicy(t, body)); err == nil {
			t.Errorf("%s: policy loaded", name)
		}
	}
}

func TestHTTPMessageToAFeedChannelIsRefusedBeforeDiscordSeesIt(t *testing.T) {
	t.Parallel()
	agent, seen := messageAgent(t, http.StatusOK, `{"id":"900000000000000001"}`)
	policy, err := LoadAccessPolicy(writePolicy(t, feedPolicy))
	if err != nil {
		t.Fatal(err)
	}
	agent.access = policy
	agent.cfg.MessageChannels = map[string]string{"ECO_FEED": testFeedChannel}
	recorder := postMessage(agent, `{"channel":"eco-feed","content":"hello"}`)
	if recorder.Code != http.StatusForbidden || len(seen.paths) != 0 {
		t.Fatalf("status %d, Discord saw %v", recorder.Code, seen.paths)
	}
}

func TestWidgetAimedAtAFeedChannelWritesNothing(t *testing.T) {
	discord := &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel(testFeedChannel, "eco-map")}}
	picture := "same"
	keeper := mapKeeper(t, discord, &picture)
	keeper.feed = func(id string) bool { return id == testFeedChannel }
	refreshed(t, keeper, widgetFeedBlocked)
	if discord.sends+discord.edits != 0 || len(discord.deleted) != 0 {
		t.Fatalf("a feed channel saw %d sends, %d edits, %v deleted", discord.sends, discord.edits, discord.deleted)
	}
}

type retireFake struct {
	message *discordgo.Message
	getErr  error
	deleted []string
}

func (f *retireFake) User(string, ...discordgo.RequestOption) (*discordgo.User, error) {
	return &discordgo.User{ID: "self"}, nil
}

func (f *retireFake) ChannelMessage(string, string, ...discordgo.RequestOption) (*discordgo.Message, error) {
	return f.message, f.getErr
}

func (f *retireFake) ChannelMessageDelete(_, id string, _ ...discordgo.RequestOption) error {
	f.deleted = append(f.deleted, id)
	return nil
}

func TestRetireMessageDeletesOnlyTheBotsOwnMessageAndToleratesOneAlreadyGone(t *testing.T) {
	agent := turnAgent(Config{})
	entry := RetiredMessage{Channel: testFeedChannel, Message: "1582489940405653526"}
	for name, c := range map[string]struct {
		fake *retireFake
		want int
	}{
		"own":     {&retireFake{message: &discordgo.Message{Author: &discordgo.User{ID: "self"}}}, 1},
		"foreign": {&retireFake{message: &discordgo.Message{Author: &discordgo.User{ID: "someone"}}}, 0},
		"gone":    {&retireFake{getErr: unknown(discordgo.ErrCodeUnknownMessage)}, 0},
	} {
		agent.retireMessage(context.Background(), c.fake, entry)
		if len(c.fake.deleted) != c.want {
			t.Errorf("%s: deleted %v, want %d deletes", name, c.fake.deleted, c.want)
		}
	}
}

func TestLoadRetiredMessagesReadsEntriesAndRefusesAWordForAnID(t *testing.T) {
	dir := t.TempDir()
	writeWidgetFile(t, dir+"/a.yaml", widgetFileHeader+widgetEntry("alpha")+"retire_messages:\n  - {channel: '"+testFeedChannel+"', message: '1582489940405653526'}\n")
	retired, err := LoadRetiredMessages(dir)
	if err != nil || len(retired) != 1 || retired[0].Message != "1582489940405653526" {
		t.Fatalf("retired %v, err %v", retired, err)
	}
	writeWidgetFile(t, dir+"/b.yaml", widgetFileHeader+widgetEntry("beta")+"retire_messages:\n  - {channel: eco-crafts, message: '1'}\n")
	if _, err := LoadRetiredMessages(dir); err == nil || !strings.Contains(err.Error(), "b.yaml") {
		t.Fatalf("err = %v", err)
	}
	if widgets, err := LoadWidgets(dir); err == nil {
		t.Fatalf("a malformed retire entry did not stop the widget loader: %v", widgets)
	}
}
