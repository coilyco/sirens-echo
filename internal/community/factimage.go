package community

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// One reader for eco-app's link-preview cards (/og/fact.png), so a posted
// widget and a price reply fetch the same picture the same way.

// fetchPreviewImage reads one image, bounded by widgetImageBytes.
func fetchPreviewImage(ctx context.Context, client *http.Client, source string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	kind := response.Header.Get("Content-Type")
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(kind, "image/") {
		return nil, fmt.Errorf("read image: status %d, content type %q", response.StatusCode, kind)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, int64(widgetImageBytes)+1))
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	if len(body) > widgetImageBytes {
		return nil, fmt.Errorf("image is over %d bytes", widgetImageBytes)
	}
	return body, nil
}

// factCardURL aims the card service at the item a member's words name, through
// the page that resolves an item or tag by name.
func factCardURL(base, item string) string {
	query := url.Values{"page": {"/find"}, "q": {item}}
	return strings.TrimRight(base, "/") + "/og/fact.png?" + query.Encode()
}

// replyCard is one picture attached to a Discord reply.
type replyCard struct {
	Name string
	Data []byte
}

// cardCarrier is an optional turn capability: a transport that can attach a
// picture to its reply. Only a Discord message turn declares it, so an HTTP or
// MCP turn stays text.
type cardCarrier interface {
	ReplyWithCards(ctx context.Context, content string, cards []replyCard) error
}

type replyCardsKey struct{}

func withReplyCards(ctx context.Context, cards []replyCard) context.Context {
	return context.WithValue(ctx, replyCardsKey{}, cards)
}

func replyCardsFrom(ctx context.Context) []replyCard {
	cards, _ := ctx.Value(replyCardsKey{}).([]replyCard)
	return cards
}

// priceCards fetches a card for each reply, aligned by index with nil where
// there is none. Past replyCardLimit items it fetches nothing and the whole
// reply is text. A card that cannot be fetched leaves that reply text alone.
func (a *Agent) priceCards(ctx context.Context, turn turnIO, replies []directReply) []*replyCard {
	cards := make([]*replyCard, max(len(replies), 1))
	if _, ok := turn.(cardCarrier); !ok || a.cfg.FactImageBase == "" || len(replies) == 0 {
		return cards
	}
	items := 0
	for _, reply := range replies {
		if reply.Item != "" {
			items++
		}
	}
	if items == 0 || items > replyCardLimit {
		return cards
	}
	client := &http.Client{Timeout: widgetTimeout}
	for index, reply := range replies {
		if reply.Item == "" {
			continue
		}
		data, err := fetchPreviewImage(ctx, client, factCardURL(a.cfg.FactImageBase, reply.Item))
		if err != nil {
			a.telemetry.Info(ctx, "reply.card.skipped", slog.String("error", err.Error()))
			continue
		}
		cards[index] = &replyCard{Name: cardFileName(reply.Item), Data: data}
	}
	return cards
}

var cardNameUnsafe = regexp.MustCompile(`[^a-z0-9]+`)

func cardFileName(item string) string {
	slug := strings.Trim(cardNameUnsafe.ReplaceAllString(strings.ToLower(item), "-"), "-")
	if slug == "" {
		slug = "item"
	}
	return "price-" + slug + ".png"
}
