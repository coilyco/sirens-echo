package community

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// The pinned search board, from the widgets file to the card a search returns.

func boardKeeper(discord *fakeWidgetDiscord) *widgetKeeper {
	return &widgetKeeper{
		widget: Widget{Name: "law-board", Channel: "eco-mayors", Title: "Laws", Body: "Search every law.",
			Action: lawBoardAction, Pin: true},
		discord: discord, http: http.DefaultClient, guilds: []string{"guild"},
	}
}

func boardChannel() *fakeWidgetDiscord {
	return &fakeWidgetDiscord{channels: []*discordgo.Channel{textChannel("c1", "eco-mayors")}}
}

func TestTheBoardPostsOneMessageWithItsButtonAndPinsItOnce(t *testing.T) {
	discord := boardChannel()
	keeper := boardKeeper(discord)
	refreshed(t, keeper, widgetPosted)
	refreshed(t, keeper, widgetUnmoved)
	posted := discord.messages[0]
	if got := componentKeys(posted.Components); len(got) != 1 || got[0] != "w:law:board:|Search laws" {
		t.Fatalf("buttons = %v", got)
	}
	if discord.sends != 1 || discord.pins != 1 || !posted.Pinned {
		t.Fatalf("sends %d pins %d pinned %v", discord.sends, discord.pins, posted.Pinned)
	}
}

func TestARestartLeavesExactlyOneBoardAndNoSecondPin(t *testing.T) {
	discord := boardChannel()
	refreshed(t, boardKeeper(discord), widgetPosted)
	chatter(discord, threadPrefillPage)
	restarted := boardKeeper(discord)
	refreshed(t, restarted, widgetUnmoved)
	if discord.sends != 1 || discord.pins != 1 || discord.edits != 0 {
		t.Fatalf("sends %d pins %d edits %d", discord.sends, discord.pins, discord.edits)
	}
}

func TestABoardUnpinnedByAPersonIsPinnedAgainOnlyAfterARestart(t *testing.T) {
	discord := boardChannel()
	keeper := boardKeeper(discord)
	refreshed(t, keeper, widgetPosted)
	discord.messages[0].Pinned = false
	refreshed(t, keeper, widgetUnmoved)
	if discord.pins != 1 {
		t.Fatalf("a running keeper fought an unpin: %d pins", discord.pins)
	}
	refreshed(t, boardKeeper(discord), widgetUnmoved)
	if discord.pins != 2 {
		t.Fatalf("a restart did not pin it again: %d pins", discord.pins)
	}
}

func TestARefusedPinNeverFailsTheBoardAndIsTriedAgain(t *testing.T) {
	discord := boardChannel()
	discord.pinErr = unknown(discordgo.ErrCodeMissingPermissions)
	keeper := boardKeeper(discord)
	refreshed(t, keeper, widgetPosted)
	refreshed(t, keeper, widgetUnmoved)
	if discord.pins != 0 || keeper.pinned {
		t.Fatalf("pins %d pinned %v", discord.pins, keeper.pinned)
	}
	discord.pinErr = nil
	refreshed(t, keeper, widgetUnmoved)
	if discord.pins != 1 || !keeper.pinned {
		t.Fatalf("pins %d pinned %v", discord.pins, keeper.pinned)
	}
}

func TestAMessageWithoutTheButtonIsEditedToCarryIt(t *testing.T) {
	discord := boardChannel()
	older := boardKeeper(discord)
	older.widget.Action = ""
	refreshed(t, older, widgetPosted)
	if len(discord.messages[0].Components) != 0 {
		t.Fatal("a plain widget carried a button")
	}
	refreshed(t, boardKeeper(discord), widgetEdited)
	if got := componentKeys(discord.messages[0].Components); len(got) != 1 {
		t.Fatalf("buttons after the edit = %v", got)
	}
}

func TestTheWidgetsFileTakesTheBoardAndRefusesAnUnknownAction(t *testing.T) {
	load := func(fragment string) error {
		path := filepath.Join(t.TempDir(), "widgets.yaml")
		text := "schema: " + widgetsSchema + "\nwidgets:\n  - {name: law-board, channel: eco-mayors, title: Laws, body: Search, " + fragment + "}\n"
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadWidgets(path)
		return err
	}
	if err := load("action: law-search, pin: true"); err != nil {
		t.Fatalf("the board was refused: %v", err)
	}
	if err := load("action: law-delete"); err == nil || !strings.Contains(err.Error(), "law-search") {
		t.Fatalf("an unknown action loaded: %v", err)
	}
}

func boardClick(t *testing.T, agent *Agent, user string) *discordgo.InteractionResponse {
	t.Helper()
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder, dmInteraction(user, discordgo.InteractionMessageComponent,
		discordgo.MessageComponentInteractionData{CustomID: "w:law:board:"}), nil)
	if len(responder.responses) != 1 {
		t.Fatalf("responses = %d", len(responder.responses))
	}
	return responder.responses[0]
}

func boardSearch(t *testing.T, agent *Agent, user, words string) *discordgo.InteractionResponseData {
	t.Helper()
	responder := &recordingResponder{}
	submit := &modalSubmit{CustomID: "w:law:boardfind:", Fields: map[string][]string{lawBoardField: {words}}}
	agent.routeWidgetInteraction(context.Background(), responder,
		dmInteraction(user, discordgo.InteractionModalSubmit, nil), submit)
	if len(responder.responses) != 1 {
		t.Fatalf("responses = %d", len(responder.responses))
	}
	return responder.responses[0].Data
}

func TestTheSearchButtonOpensABoxForAnyMember(t *testing.T) {
	t.Parallel()
	agent, _ := lawHarness(t, nil)
	for _, user := range []string{"u-1", "staff-1"} {
		response := boardClick(t, agent, user)
		if response.Type != discordgo.InteractionResponseModal || response.Data.CustomID != "w:law:boardfind:" ||
			len(response.Data.Components) != 1 {
			t.Fatalf("%s got %+v", user, response)
		}
	}
}

func TestABoardSearchAnswersWithTheSameCardsAsLawFindAndOnlyTheSearcherSeesThem(t *testing.T) {
	t.Parallel()
	agent, _ := lawHarness(t, nil)
	words := "pay players for building roads"
	boxed := boardSearch(t, agent, "u-1", words)
	command := find(t, agent, words)
	if len(boxed.Embeds) == 0 || boxed.Embeds[0].Title != command.Embeds[0].Title ||
		boxed.Embeds[0].Description != command.Embeds[0].Description {
		t.Fatalf("board %+v, command %+v", boxed.Embeds, command.Embeds)
	}
	if boxed.Flags&discordgo.MessageFlagsEphemeral == 0 {
		t.Fatal("a board search answered the whole channel")
	}
}

func TestAnEmptyBoardSearchAsksForWordsAndAnotherMembersSearchIsUntouched(t *testing.T) {
	t.Parallel()
	agent, _ := lawHarness(t, nil)
	empty := boardSearch(t, agent, "u-1", "   ")
	if len(empty.Embeds) != 0 || !strings.Contains(empty.Content, "what the law should do") ||
		empty.Flags&discordgo.MessageFlagsEphemeral == 0 {
		t.Fatalf("empty search = %+v", empty)
	}
	if got := boardSearch(t, agent, "staff-1", "pay players for building roads"); len(got.Embeds) == 0 {
		t.Fatal("one member's empty search broke the next member's")
	}
}

func TestARenderedCardFileBecomesTheLawsPictureAndALawWithoutOneGainsNone(t *testing.T) {
	t.Parallel()
	store := NewMemoryContentStore(nil)
	catalog, err := ParseLawCatalog([]byte(lawCatalogFixture))
	if err != nil {
		t.Fatal(err)
	}
	dir := writeCatalogDir(t, map[string]string{"tree-felling-prevent.json": `{"version":[1,0]}`})
	for path, size := range map[string][2]int{"cards/road-block-pay.png": {5, 5}} {
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, testPNG(t, size[0], size[1]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := SeedLawCatalog(context.Background(), store, catalog, dir, true); err != nil {
		t.Fatalf("seed: %v", err)
	}
	road, err := store.FindExternal(context.Background(), lawType, "road-block-pay")
	if err != nil || len(road.Images) == 0 {
		t.Fatalf("road: %+v, %v", road, err)
	}
	card, err := store.GetBlob(context.Background(), road.Images[0].Sha256)
	if err != nil || card.Mime != "image/png" {
		t.Fatalf("first picture: %+v, %v", card, err)
	}
	tree, _ := store.FindExternal(context.Background(), lawType, "tree-felling-prevent")
	if len(tree.Images) != 0 {
		t.Fatalf("a law with no card file gained a picture: %+v", tree.Images)
	}
}
