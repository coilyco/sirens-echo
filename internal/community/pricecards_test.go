package community

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// cardsTurn stands in for a Discord message turn: it records the text and the
// pictures of each reply.
type cardsTurn struct {
	repliesTurn
	cards [][]string
}

func (t *cardsTurn) ReplyWithCards(_ context.Context, content string, cards []replyCard) error {
	names := make([]string, len(cards))
	for index, card := range cards {
		names[index] = card.Name
	}
	t.sent = append(t.sent, content)
	t.cards = append(t.cards, names)
	return nil
}

func cardServer(t *testing.T, status int) (*httptest.Server, *atomic.Int32, *[]string) {
	t.Helper()
	var hits atomic.Int32
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		asked = append(asked, r.URL.Query().Get("page")+"|"+r.URL.Query().Get("q"))
		if status != http.StatusOK {
			http.Error(w, "no", status)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG card"))
	}))
	t.Cleanup(server.Close)
	return server, &hits, &asked
}

func cardTurn() *cardsTurn {
	return &cardsTurn{repliesTurn: repliesTurn{httpTurn: httpTurn{transport: transportDiscord}}}
}

func priced(items ...string) []directReply {
	replies := make([]directReply, len(items))
	for index, item := range items {
		replies[index] = directReply{Text: item + " is 0.57.", Item: item}
	}
	return replies
}

func TestADiscordPriceReplyCarriesACardPerItemBesideItsText(t *testing.T) {
	server, _, asked := cardServer(t, http.StatusOK)
	agent := testJevAgent(t)
	agent.cfg.FactImageBase = server.URL
	turn := cardTurn()
	if err := agent.finishWithDirectCards(context.Background(), turn, priced("Iron Bar", "Gold Bar")); err != nil {
		t.Fatal(err)
	}
	if len(turn.sent) != 2 || turn.sent[0] != "Iron Bar is 0.57." {
		t.Fatalf("sent %q", turn.sent)
	}
	if got := turn.cards; len(got) != 2 || got[0][0] != "price-iron-bar.png" || got[1][0] != "price-gold-bar.png" {
		t.Fatalf("cards %v", got)
	}
	if got := strings.Join(*asked, ","); got != "/find|Iron Bar,/find|Gold Bar" {
		t.Fatalf("the card service was asked %q", got)
	}
}

func TestMoreItemsThanTheCardLimitFallBackToTextWithoutFetching(t *testing.T) {
	server, hits, _ := cardServer(t, http.StatusOK)
	agent := testJevAgent(t)
	agent.cfg.FactImageBase = server.URL
	turn := cardTurn()
	items := make([]string, replyCardLimit+1)
	for index := range items {
		items[index] = "Item " + string(rune('A'+index))
	}
	if err := agent.finishWithDirectCards(context.Background(), turn, priced(items...)); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 0 || len(turn.cards) != 0 || len(turn.sent) != len(items) {
		t.Fatalf("hits %d, cards %v, sent %d", hits.Load(), turn.cards, len(turn.sent))
	}
}

func TestAPriceReplyStaysTextForAStageForATransportWithoutCardsAndWithNoBase(t *testing.T) {
	server, hits, _ := cardServer(t, http.StatusOK)
	for name, run := range map[string]func(*Agent) turnIO{
		"stage priced": func(a *Agent) turnIO { a.cfg.FactImageBase = server.URL; return cardTurn() },
		"http turn": func(a *Agent) turnIO {
			a.cfg.FactImageBase = server.URL
			return &repliesTurn{httpTurn: httpTurn{transport: "http"}}
		},
		"no base": func(a *Agent) turnIO { return cardTurn() },
	} {
		agent := testJevAgent(t)
		turn := run(agent)
		replies := priced("Iron Bar")
		if name == "stage priced" {
			replies[0].Item = cardItem(map[string]any{"item": "Iron Bar", "stage": "Modern 4"})
		}
		if err := agent.finishWithDirectCards(context.Background(), turn, replies); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("the card service was read %d times for replies that stay text", hits.Load())
	}
}

func TestACardThatCannotBeFetchedLeavesTheTextReply(t *testing.T) {
	server, _, _ := cardServer(t, http.StatusBadGateway)
	agent := testJevAgent(t)
	agent.cfg.FactImageBase = server.URL
	turn := cardTurn()
	if err := agent.finishWithDirectCards(context.Background(), turn, priced("Iron Bar")); err != nil {
		t.Fatal(err)
	}
	if len(turn.sent) != 1 || len(turn.cards) != 0 {
		t.Fatalf("sent %q, cards %v", turn.sent, turn.cards)
	}
}

func TestCardItemAndURLCarryOnlyTheItemWords(t *testing.T) {
	if got := cardItem(map[string]any{"item": " Iron Bar "}); got != "Iron Bar" {
		t.Fatalf("item %q", got)
	}
	if got := factCardURL("https://cards.example/", "Iron & Gold"); got != "https://cards.example/og/fact.png?page=%2Ffind&q=Iron+%26+Gold" {
		t.Fatalf("url %q", got)
	}
}

// The Discord turn is the real one, so this reads what the REST client puts on
// the wire: one multipart post carrying the text and the picture.
func TestADiscordTurnPostsItsCardAsAnAttachmentBesideTheText(t *testing.T) {
	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatal(err)
	}
	var kind, body, path string
	session.Client = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(request.Body)
		kind, body, path = request.Header.Get("Content-Type"), string(raw), request.URL.Path
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"900000000000000001"}`)),
			Header: http.Header{"Content-Type": {"application/json"}}, Request: request}, nil
	})}
	turn := &discordMessageTurn{session: session, message: &discordgo.Message{ID: "1", ChannelID: "4000000000000000001", Author: &discordgo.User{ID: "2"}}}
	card := replyCard{Name: "price-iron-bar.png", Data: []byte("\x89PNG card")}
	if err := turn.ReplyWithCards(context.Background(), "Iron Bar is 0.57.", []replyCard{card}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(kind, "multipart/form-data") || !strings.HasSuffix(path, "/channels/4000000000000000001/messages") {
		t.Fatalf("post to %s as %q", path, kind)
	}
	for _, want := range []string{"Iron Bar is 0.57.", `filename="price-iron-bar.png"`, "image/png", "\x89PNG card"} {
		if !strings.Contains(body, want) {
			t.Errorf("the post body lacks %q", want)
		}
	}
}
