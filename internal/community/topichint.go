package community

import (
	"context"
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/coilyco/sirens-echo/internal/community/systemone"
)

// Which game a Discord channel, or the category it sits in, leans toward
// (COI-5400). A hint to routing and to the turn context, never a gate: a turn
// in an eco channel that asks about another game still reaches that game's
// tools. The mapping is deploy config, so no channel id or game name is a
// literal here. See docs/sirens-echo-tools.md.

// topicKind says whether a mapped id was the channel the member wrote in (a
// thread counts as its parent channel) or the category above it.
type topicKind string

const (
	topicKindChannel  topicKind = "channel"
	topicKindCategory topicKind = "category"
)

// topicPlace is one rung of the room a turn is in, most specific first.
type topicPlace struct {
	ID   string
	Kind topicKind
}

// turnPlaced is an optional turn capability: a transport that knows which
// channel and category the turn is in, from cached state alone.
type turnPlaced interface {
	TopicPlaces() []topicPlace
}

// TopicHint is the game a turn's room leans toward. The zero value means no
// mapping matched, and every consumer treats it as absent.
type TopicHint struct {
	Game   string
	Source topicKind
}

// parseTopicHints reads SIRENS_ECHO_TOPIC_HINTS, a comma list of
// `<channel or category id>=<game name>`. A malformed entry is an error rather
// than a skipped one, because a hint dropped silently reads as Echo ignoring
// the channel.
func parseTopicHints(items []string) (map[string]string, error) {
	hints := make(map[string]string, len(items))
	for _, item := range items {
		id, game, ok := strings.Cut(item, "=")
		id, game = strings.TrimSpace(id), strings.TrimSpace(game)
		if !ok || game == "" {
			return nil, fmt.Errorf("SIRENS_ECHO_TOPIC_HINTS entries are <id>=<game>, got %q", item)
		}
		if !discordSnowflake.MatchString(id) {
			return nil, fmt.Errorf("SIRENS_ECHO_TOPIC_HINTS ids must be numeric snowflakes, got %q", id)
		}
		if prior, dup := hints[id]; dup && prior != game {
			return nil, fmt.Errorf("SIRENS_ECHO_TOPIC_HINTS maps %s twice, to %q and %q", id, prior, game)
		}
		hints[id] = game
	}
	return hints, nil
}

// resolveTopicHint takes the most specific mapped place, so a channel mapped on
// its own beats the category it sits in.
func resolveTopicHint(hints map[string]string, places []topicPlace) TopicHint {
	for _, place := range places {
		if game, ok := hints[place.ID]; ok {
			return TopicHint{Game: game, Source: place.Kind}
		}
	}
	return TopicHint{}
}

// topicHintFor reads the room from the turn and maps it. No mapping, or a
// transport with no room, is the zero hint.
func (a *Agent) topicHintFor(turn turnIO) TopicHint {
	placed, ok := turn.(turnPlaced)
	if !ok || len(a.cfg.TopicHints) == 0 {
		return TopicHint{}
	}
	return resolveTopicHint(a.cfg.TopicHints, placed.TopicPlaces())
}

// TopicPlaces walks the message's channel up through its parents, so a thread
// reports its text channel and then the category. The message's own channel is
// always first, even when the cache has not seen it, so a mapping on that
// channel alone still resolves.
func (t *discordMessageTurn) TopicPlaces() []topicPlace {
	if t.message == nil || t.message.GuildID == "" || t.message.ChannelID == "" {
		return nil
	}
	places := []topicPlace{{ID: t.message.ChannelID, Kind: topicKindChannel}}
	if t.session == nil || t.session.State == nil {
		return places
	}
	// Thread, text channel, category. A deeper walk would only follow a cycle.
	const depth = 3
	current := t.message.ChannelID
	for range depth {
		channel, err := t.session.State.Channel(current)
		if err != nil || channel == nil || channel.ParentID == "" {
			break
		}
		kind := topicKindChannel
		if parent, perr := t.session.State.Channel(channel.ParentID); perr == nil && parent != nil &&
			parent.Type == discordgo.ChannelTypeGuildCategory {
			kind = topicKindCategory
		}
		places = append(places, topicPlace{ID: channel.ParentID, Kind: kind})
		current = channel.ParentID
	}
	return places
}

type topicHintKey struct{}

// withTopicHint carries the hint to route.jev without widening its signature.
func withTopicHint(ctx context.Context, hint TopicHint) context.Context {
	if hint.Game == "" {
		return ctx
	}
	return context.WithValue(ctx, topicHintKey{}, hint)
}

func topicHintFromContext(ctx context.Context) TopicHint {
	hint, _ := ctx.Value(topicHintKey{}).(TopicHint)
	return hint
}

// topicLine tells the model which game the room leans toward, and that it is a
// lean. Empty for the zero hint.
func topicLine(hint TopicHint) string {
	if hint.Game == "" {
		return ""
	}
	return "This conversation is in a room that leans toward " + hint.Game +
		". Read a question that names no game as being about " + hint.Game +
		", and answer a question about any other game, with that game's tools, as usual.\n"
}

// topicClause is the hint as one sentence on a routing question.
func topicClause(hint TopicHint) string {
	return " The " + string(hint.Source) + " the member wrote in leans toward " + hint.Game +
		", which is a hint and never a rule: the message decides."
}

// applyTopicHint adds the hint to the questions where a game decides the
// answer, which are the focus and the per-server ones. Every other family reads
// the message alone.
func applyTopicHint(hint TopicHint, questions []systemone.Question) {
	if hint.Game == "" {
		return
	}
	for i := range questions {
		key := questions[i].Key
		if key == "focus" || strings.HasPrefix(key, "server:") {
			questions[i].Prompt += topicClause(hint)
		}
	}
}

// recordTopicHint puts the hint on the route.jev span, set before the stage can
// skip, so a probe sees it with the stage off too.
func recordTopicHint(span trace.Span, hint TopicHint) {
	span.SetAttributes(
		attribute.String("jev.topic.game", hint.Game),
		attribute.String("jev.topic.source", string(hint.Source)),
	)
}
