package community

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// The laws type: docs/sirens-echo-law-widget.md.

// lawKinds is the radio on the add form. Discord allows ten, so the catalog's
// thirteen kinds fold into eight.
func lawKinds() []modalChoice {
	return []modalChoice{
		{Value: "prevent", Label: "Prevent"},
		{Value: "tax", Label: "Tax"},
		{Value: "fine", Label: "Fine"},
		{Value: "pay", Label: "Pay or reward"},
		{Value: "ignore-auth", Label: "Ignore Auth"},
		{Value: "election", Label: "Election or constitution"},
		{Value: "district", Label: "District or demographic"},
		{Value: "other", Label: "Other"},
	}
}

// lawQueryExpander widens a player's words into synonyms and the editor's
// terms. A nil expander, or an error, searches the raw words alone.
type lawQueryExpander interface {
	Expand(ctx context.Context, query string) ([]string, error)
}

// lawContentType declares the type. extension may be nil in tests.
func lawContentType(extension contentExtension) contentType {
	return contentType{
		Name: lawType, Singular: "law", InitialStatus: "unverified",
		Statuses: []string{"unverified", "kept", "repealed", "ignored"},
		Fields: []contentField{
			{ID: "title", Label: "What does it do?", Description: "One line, in your words.", MaxLength: 120},
			{ID: "kind", Label: "Kind", Kind: fieldRadio, Options: lawKinds()},
			{ID: "body", Label: "Law text", Description: "Paste it as the law editor shows it.", Kind: fieldParagraph, MaxLength: 3000},
			{ID: "screenshot", Label: "Screenshot of the law", Description: "Optional. Upload it here.", Kind: fieldImages, Optional: true},
			{ID: "notes", Label: "Anything that helps find it", Description: "Words a player might search for.", Kind: fieldParagraph, Optional: true, MaxLength: 500},
		},
		Normalize: func(entry *ContentEntry) {
			entry.Fields["phrases"] = strings.TrimSpace(entry.Fields["kind"] + "\n" + entry.Fields["notes"])
		},
		Describe: describeLaw,
		Feedback: true,
		Extra:    extension,

		StaffButtons: []contentButton{{Label: "Search notes", Step: lawNotesStep}},
	}
}

// lawVerdict is the PreventGuard line of a card.
func lawVerdict(entry ContentEntry) string {
	verified := ""
	if entry.Fields["verified"] == "false" {
		verified = " (read from the guard's source, not yet seen in game)"
	}
	basis := strings.TrimSpace(entry.Fields["verdict_basis"])
	switch entry.Status {
	case "kept":
		return "Tested and kept" + verified
	case "repealed":
		if basis != "" {
			return "Repealed by PreventGuard: " + basis
		}
		return "Repealed by PreventGuard"
	case "ignored":
		return "Ignored by PreventGuard, which only acts on Prevent" + verified
	}
	return "Not tested"
}

// lawMayBeStale decides the version flag from what the entry knows: the
// catalog's own answer when it has one, else its age.
func lawMayBeStale(entry ContentEntry, now time.Time) bool {
	switch entry.Fields["current_version"] {
	case "false":
		return true
	case "true":
		return false
	}
	return entry.Status == "repealed" || now.Sub(entry.CreatedAt) > lawStaleAfter
}

func fence(text string) string {
	return "```\n" + strings.ReplaceAll(text, "```", "'''") + "\n```"
}

func describeLaw(entry ContentEntry) *discordgo.MessageEmbed {
	embed := &discordgo.MessageEmbed{
		Title:  truncateRunes(entry.Title, 250),
		Footer: &discordgo.MessageEmbedFooter{Text: entry.ID},
		Fields: []*discordgo.MessageEmbedField{{Name: "PreventGuard", Value: truncateRunes(lawVerdict(entry), 1000)}},
	}
	description := make([]string, 0, 3)
	if effect := strings.TrimSpace(entry.Fields["effect"]); effect != "" {
		description = append(description, "**What it does**\n"+truncateRunes(effect, 400))
	}
	if entry.Body != "" {
		description = append(description, fence(truncateRunes(entry.Body, 900)))
	}
	embed.Description = strings.Join(description, "\n")
	credit := strings.TrimSpace(entry.Fields["credits"])
	if credit == "" {
		credit = strings.TrimSpace(entry.Fields["origins"])
	}
	if credit != "" {
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{Name: "From", Value: truncateRunes(credit, 1000)})
	}
	if lawMayBeStale(entry, time.Now()) {
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{Name: "Heads up", Value: "May not match the current version."})
	}
	return embed
}

// lawFind is the /law find verb.
type lawFind struct {
	store    ContentStore
	expander lawQueryExpander
	staff    func(widgetRequest) bool
	// cardURL is the card picture template, empty for none.
	cardURL string
}

func (lawFind) Subcommands() []widgetSubcommand {
	return []widgetSubcommand{{
		Name: "find", Description: "Find a law from a description in your own words.",
		Parameters: []CommandParameter{{
			Name: "describe", Description: "What you want the law to do.", Type: ParameterString, Required: true, MaxLength: 200,
		}},
	}}
}

func (f lawFind) Handle(ctx context.Context, request widgetRequest) (widgetReply, bool) {
	if reply, handled := f.staffNotes(ctx, request); handled {
		return reply, true
	}
	if reply, handled := f.board(ctx, request); handled {
		return reply, true
	}
	if request.Kind != discordgo.InteractionApplicationCommand || request.Step != "find" {
		return widgetReply{}, false
	}
	return f.answer(ctx, strings.TrimSpace(request.Arguments["describe"])), true
}

// answer is the one path from a player's words to a reply, for the command and the board.
func (f lawFind) answer(ctx context.Context, query string) widgetReply {
	if f.expander == nil {
		return f.find(ctx, query)
	}
	// A chat call can outlast Discord's three seconds, so acknowledge first.
	return widgetReply{Ephemeral: true, Deferred: func(ctx context.Context) widgetReply {
		return f.find(ctx, query)
	}}
}

// find runs the search. A failed expansion searches the raw words and says so.
func (f lawFind) find(ctx context.Context, query string) widgetReply {
	terms, note := []string{query}, ""
	if f.expander != nil {
		extra, err := f.expander.Expand(ctx, query)
		if err != nil {
			note = " The synonym step was unavailable, so this matched your exact words only."
		}
		terms = append(terms, extra...)
	}
	hits, err := f.store.Search(ctx, ContentSearch{Type: lawType, Terms: terms, Limit: lawFindResults})
	if err != nil {
		return ephemeralNotice("the search is unavailable right now")
	}
	if len(hits) == 0 {
		return ephemeralNotice("no law matched that. Try other words, or add one with /law add." + note)
	}
	entries := make([]ContentEntry, 0, len(hits))
	embeds := make([]*discordgo.MessageEmbed, 0, len(hits))
	options := make([]discordgo.SelectMenuOption, 0, len(hits))
	for _, hit := range hits {
		entries = append(entries, hit.Entry)
		embeds = append(embeds, lawDescriber(f.cardURL)(hit.Entry))
		options = append(options, discordgo.SelectMenuOption{
			Label: truncateRunes(hit.Entry.Title, 100), Value: hit.Entry.ID, Description: truncateRunes(lawVerdict(hit.Entry), 100)})
	}
	queryRef, err := f.store.PutQuery(ctx, lawType, query)
	if err != nil {
		queryRef = ""
	}
	customID, _ := encodeCustomID(lawType, "open", queryRef)
	return widgetReply{
		Content: fmt.Sprintf("The closest %d. Pick one for its buttons.%s", len(hits), note),
		Embeds:  embeds,
		Files:   attachPictures(ctx, f.store, entries, embeds),
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.SelectMenu{CustomID: customID, Placeholder: "Open a law", Options: options},
		}}},
		Ephemeral: true,
	}
}

// newLawWidget assembles the type against a store.
func newLawWidget(store ContentStore, expander lawQueryExpander, staff func(widgetRequest) bool) (*contentWidget, error) {
	return newLawWidgetNoted(store, expander, nil, nil, staff)
}

// newLawWidgetNoted also writes notes for each saved law through run, a goroutine
// in the bot, so the reply never waits on the chat route. A nil chat writes none.
func newLawWidgetNoted(store ContentStore, expander lawQueryExpander, chat lawChat, run func(func()), staff func(widgetRequest) bool) (*contentWidget, error) {
	return newLawWidgetCarded(store, expander, chat, run, "", staff)
}

// newLawWidgetCarded also shows each catalog law's card picture from cardURL.
func newLawWidgetCarded(store ContentStore, expander lawQueryExpander, chat lawChat, run func(func()), cardURL string, staff func(widgetRequest) bool) (*contentWidget, error) {
	typ := lawContentType(lawFind{store: store, expander: expander, staff: staff, cardURL: cardURL})
	typ.Describe = lawDescriber(cardURL)
	if chat != nil && run != nil {
		typ.AfterSave = func(entry ContentEntry) {
			run(func() {
				ctx, cancel := context.WithTimeout(context.Background(), lawModelTimeout)
				defer cancel()
				_ = noteNewLaw(ctx, store, chat, entry)
			})
		}
	}
	return newContentWidget(typ, store, staff)
}
