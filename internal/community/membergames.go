package community

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Which of the deployment's games a member's server roles mark them as playing.
// Context for the reply, never a grant. See docs/sirens-echo-seed.md.

// turnMember is an optional turn capability: a transport that knows the asker's
// server roles by name.
type turnMember interface {
	MemberRoleNames() []string
}

// memberGames returns each configured game some role name carries as a whole
// word, in configured order. Role text itself never leaves this function.
func memberGames(games, roles []string) []string {
	held := make([]string, 0, len(games))
	for _, game := range games {
		word := regexp.MustCompile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(game) + `($|[^\pL\pN])`)
		if slices.ContainsFunc(roles, word.MatchString) {
			held = append(held, game)
		}
	}
	return held
}

// memberGameLine is empty when the roles point nowhere or everywhere, since
// neither says which game to lead with.
func memberGameLine(games, held []string) string {
	if len(held) == 0 || len(held) == len(games) {
		return ""
	}
	others := make([]string, 0, len(games))
	for _, game := range games {
		if !slices.Contains(held, game) {
			others = append(others, game)
		}
	}
	together := "all"
	if len(games) == 2 {
		together = "both"
	}
	return "The server roles of the person asking mark them as a player of " + listed(held) +
		" and not of " + listed(others) + ". Answer the request whichever game it is about. " +
		"If it names no game, lead with " + listed(held) + ". Include one plain sentence " +
		"saying that " + listed(games) + " are " + together + " covered here.\n"
}

func listed(items []string) string {
	if len(items) < 3 {
		return strings.Join(items, " and ")
	}
	return strings.Join(items[:len(items)-1], ", ") + ", and " + items[len(items)-1]
}

// directUnlessMemberGame skips the template shortcut when there is a member-game
// line, since only a model can act on it.
func (a *Agent) directUnlessMemberGame(ctx context.Context, line string, route RouteDecision, message string) ([]directReply, bool) {
	if line != "" {
		return nil, false
	}
	return a.directToolReplyCards(ctx, route, message)
}

func heldGames(turn turnIO, games []string) []string {
	member, ok := turn.(turnMember)
	if !ok || len(games) == 0 {
		return nil
	}
	return memberGames(games, member.MemberRoleNames())
}

// MemberRoleNames reads the roles Discord sent with the message and names them
// from cached guild state. A direct message carries no member and no roles.
func (t *discordMessageTurn) MemberRoleNames() []string {
	if t.session == nil || t.session.State == nil || t.message == nil {
		return nil
	}
	names := []string{}
	for _, id := range memberRoles(t.message) {
		if role, err := t.session.State.Role(t.message.GuildID, id); err == nil {
			names = append(names, role.Name)
		}
	}
	return names
}

// MemberRoleNames returns what the caller asserted, which only shapes wording.
func (t *httpTurn) MemberRoleNames() []string { return t.roles }

// refreshMemberRoles rereads a guild's roles when a member holds one the cache
// cannot name, which only a closed gateway can miss.
func (a *Agent) refreshMemberRoles(message *discordgo.Message) {
	if len(a.cfg.GameRoles) == 0 || a.cfg.DiscordGateway || a.session == nil || a.session.State == nil {
		return
	}
	state := a.session.State
	unnamed := slices.ContainsFunc(memberRoles(message), func(id string) bool {
		_, err := state.Role(message.GuildID, id)
		return err != nil
	})
	if !unnamed || !a.hydrated.due("roles:"+message.GuildID, time.Now()) {
		return
	}
	roles, err := a.session.GuildRoles(message.GuildID)
	if err != nil {
		return
	}
	for _, role := range roles {
		_ = state.RoleAdd(message.GuildID, role)
	}
}
