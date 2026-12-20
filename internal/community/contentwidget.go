package community

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// The submit, edit, delete, and list flow every player-authored type shares,
// written once against ContentStore (docs/sirens-echo-content-widgets.md).

type contentFieldKind int

const (
	fieldShort contentFieldKind = iota
	fieldParagraph
	fieldRadio
	// fieldImages is the screenshot upload. It fills entry.Images, not Fields.
	fieldImages
)

// contentField is one modal component. ID "title", "body", and "area" fill
// those entry columns, and any other ID lands in Fields.
type contentField struct {
	ID          string
	Label       string
	Description string
	Kind        contentFieldKind
	Options     []modalChoice
	Optional    bool
	MaxLength   int
}

// contentType is everything that differs between types.
type contentType struct {
	Name          string
	Singular      string
	Fields        []contentField
	InitialStatus string
	// Statuses closes the values staff may set.
	Statuses []string
	// Validate refuses a submit before anything is stored.
	Validate func(values map[string]string) error
	// Normalize derives stored fields from a submit, such as search phrases.
	Normalize func(*ContentEntry)
	// AfterSave runs once an entry is stored, from a create or an edit. It may be
	// slow and its failure changes nothing the member was told.
	AfterSave func(entry ContentEntry)
	// StaffButtons sit on a card only staff see. Extra answers their steps.
	StaffButtons []contentButton
	// Feedback adds Helped and Not it to a card opened from a search result.
	Feedback bool
	// Describe renders the card. Nil uses the plain one.
	Describe func(ContentEntry) *discordgo.MessageEmbed
	// Extra lets a type add subcommands and steps, such as a search.
	Extra contentExtension
}

// contentButton is one card control, its step named in the custom id.
type contentButton struct{ Label, Step string }

// contentExtension is a type's own verbs, consulted before the shared ones.
type contentExtension interface {
	Subcommands() []widgetSubcommand
	Handle(ctx context.Context, request widgetRequest) (widgetReply, bool)
}

// contentWidget is the widgetHandler for one type.
type contentWidget struct {
	typ   contentType
	store ContentStore
	// staff is injected, because who counts as staff is a deployment question.
	staff func(widgetRequest) bool
	now   func() time.Time
	fetch imageFetcher
}

var contentEntryID = regexp.MustCompile(`^e-[0-9a-f]{12}$`)

func newContentWidget(typ contentType, store ContentStore, staff func(widgetRequest) bool) (*contentWidget, error) {
	if !commandNamePattern.MatchString(typ.Name) || len(typ.Fields) < 1 || len(typ.Fields) > modalLimits.Components {
		return nil, fmt.Errorf("content type %q needs a lowercase name and 1 to %d fields", typ.Name, modalLimits.Components)
	}
	if typ.InitialStatus == "" {
		return nil, fmt.Errorf("content type %s has no initial status", typ.Name)
	}
	if staff == nil {
		staff = func(widgetRequest) bool { return false }
	}
	widget := &contentWidget{typ: typ, store: store, staff: staff, now: time.Now,
		fetch: cdnImageFetcher(&http.Client{})}
	// The modal is built once to prove the declaration fits Discord's limits.
	if _, err := widget.modal("new", "", nil); err != nil {
		return nil, err
	}
	return widget, nil
}

func (w *contentWidget) Definition() widgetDefinition {
	entry := CommandParameter{Name: "entry", Description: "An entry id from its card.", Type: ParameterString, Required: true, MaxLength: 16, Pattern: `^e-[0-9a-f]{12}$`}
	subs := []widgetSubcommand{
		{Name: "add", Description: "Add a " + w.typ.Singular + "."},
		{Name: "mine", Description: "List your " + w.typ.Singular + " entries."},
		{Name: "restore", Description: "Staff: bring back a deleted entry.", Parameters: []CommandParameter{entry}},
	}
	if len(w.typ.Statuses) > 0 {
		subs = append(subs, widgetSubcommand{Name: "status", Description: "Staff: set an entry's status.", Parameters: []CommandParameter{
			entry,
			{Name: "to", Description: "The new status.", Type: ParameterString, Required: true, Choices: w.typ.Statuses},
		}})
	}
	if w.typ.Extra != nil {
		subs = append(subs, w.typ.Extra.Subcommands()...)
	}
	return widgetDefinition{Name: w.typ.Name, Description: "Share and find " + w.typ.Singular + " entries.", Subcommands: subs}
}

func ephemeralNotice(text string) widgetReply {
	return widgetReply{Content: harnessNotice(text), Ephemeral: true}
}

func (w *contentWidget) Handle(ctx context.Context, request widgetRequest) widgetReply {
	if w.typ.Extra != nil {
		if reply, handled := w.typ.Extra.Handle(ctx, request); handled {
			return reply
		}
	}
	switch {
	case request.Kind == discordgo.InteractionApplicationCommand && request.Step == "add":
		return w.openAdd(ctx, request)
	case request.Kind == discordgo.InteractionApplicationCommand && request.Step == "mine":
		return w.mine(ctx, request)
	case request.Kind == discordgo.InteractionApplicationCommand && request.Step == "restore":
		return w.restore(ctx, request)
	case request.Kind == discordgo.InteractionApplicationCommand && request.Step == "status":
		return w.setStatus(ctx, request)
	case request.Kind == discordgo.InteractionModalSubmit && request.Step == "save":
		return w.save(ctx, request)
	case request.Kind == discordgo.InteractionMessageComponent:
		switch request.Step {
		case "open":
			if len(request.Values) == 1 {
				return w.show(ctx, request, request.Values[0], true)
			}
		case "yes", "no":
			return w.feedback(ctx, request)
		case "edit":
			return w.openEdit(ctx, request)
		case "del":
			return w.confirmDelete(ctx, request)
		case "delok":
			return w.deleteEntry(ctx, request)
		}
	}
	return ephemeralNotice("that control is no longer available")
}

// canChange is the one authorship rule: the author, or staff.
func (w *contentWidget) canChange(request widgetRequest, entry ContentEntry) bool {
	return entry.Author == request.Principal || w.staff(request)
}

func (w *contentWidget) modal(ref, title string, entry *ContentEntry) (*discordgo.InteractionResponseData, error) {
	customID, err := encodeCustomID(w.typ.Name, "save", ref)
	if err != nil {
		return nil, err
	}
	fields := make([]modalField, 0, len(w.typ.Fields))
	for _, field := range w.typ.Fields {
		value := ""
		if entry != nil {
			value = entryValue(*entry, field.ID)
		}
		var input modalInput
		switch field.Kind {
		case fieldImages:
			input = modalFileUpload{CustomID: field.ID, MaxFiles: contentImagesPerEntry, Optional: true,
				FileTypes: []string{"png", "jpg", "jpeg"}}
		case fieldRadio:
			input = modalRadio{CustomID: field.ID, Options: field.Options, Optional: field.Optional}
		default:
			input = modalText{CustomID: field.ID, Paragraph: field.Kind == fieldParagraph, Value: value,
				Optional: field.Optional, MaxLength: field.MaxLength}
		}
		fields = append(fields, modalField{Label: field.Label, Description: field.Description, Input: input})
	}
	if title == "" {
		title = "Add a " + w.typ.Singular
	}
	return newModal(customID, title, fields...)
}

func entryValue(entry ContentEntry, id string) string {
	switch id {
	case "title":
		return entry.Title
	case "body":
		return entry.Body
	case "area":
		return entry.Area
	}
	return entry.Fields[id]
}

// withinDailyCap refuses a member who has already filled the day.
func (w *contentWidget) withinDailyCap(ctx context.Context, author string) (bool, error) {
	count, err := w.store.CountSince(ctx, w.typ.Name, author, w.now().Add(-24*time.Hour))
	return count < contentDailyCap, err
}

func (w *contentWidget) openAdd(ctx context.Context, request widgetRequest) widgetReply {
	ok, err := w.withinDailyCap(ctx, request.Principal)
	if err != nil {
		return ephemeralNotice("that could not be checked right now")
	}
	if !ok {
		return ephemeralNotice(fmt.Sprintf("you have added %d %s entries today, which is the daily limit", contentDailyCap, w.typ.Singular))
	}
	modal, err := w.modal("new", "", nil)
	if err != nil {
		return ephemeralNotice("that form is not available")
	}
	return widgetReply{Modal: modal}
}

func (w *contentWidget) openEdit(ctx context.Context, request widgetRequest) widgetReply {
	entry, err := w.store.Get(ctx, request.Ref)
	if err != nil || !w.canChange(request, entry) {
		return ephemeralNotice("you cannot edit that entry")
	}
	modal, err := w.modal(entry.ID, "Edit "+w.typ.Singular, &entry)
	if err != nil {
		return ephemeralNotice("that form is not available")
	}
	return widgetReply{Modal: modal}
}

// apply copies submitted values into an entry.
func apply(entry *ContentEntry, typ contentType, submit *modalSubmit) {
	if entry.Fields == nil {
		entry.Fields = map[string]string{}
	}
	for _, field := range typ.Fields {
		if field.Kind == fieldImages {
			continue
		}
		value := strings.TrimSpace(submit.Value(field.ID))
		switch field.ID {
		case "title":
			entry.Title = value
		case "body":
			entry.Body = value
		case "area":
			entry.Area = value
		default:
			entry.Fields[field.ID] = value
		}
	}
}

func (w *contentWidget) save(ctx context.Context, request widgetRequest) widgetReply {
	values := make(map[string]string, len(w.typ.Fields))
	for _, field := range w.typ.Fields {
		if field.Kind == fieldImages {
			continue
		}
		values[field.ID] = strings.TrimSpace(request.Submit.Value(field.ID))
		if values[field.ID] == "" && !field.Optional {
			return ephemeralNotice(field.Label + " is required, so nothing was saved")
		}
	}
	if w.typ.Validate != nil {
		if err := w.typ.Validate(values); err != nil {
			return ephemeralNotice(err.Error() + ", so nothing was saved")
		}
	}
	images, refusal := w.images(ctx, request.Submit)
	if refusal != "" {
		return ephemeralNotice(refusal + ", so nothing was saved")
	}
	if request.Ref == "new" {
		ok, err := w.withinDailyCap(ctx, request.Principal)
		if err != nil || !ok {
			return ephemeralNotice("the daily limit is reached, so nothing was saved")
		}
		entry := ContentEntry{Type: w.typ.Name, Author: request.Principal, Status: w.typ.InitialStatus}
		apply(&entry, w.typ, request.Submit)
		entry.Images = images
		w.normalize(&entry)
		created, err := w.store.Create(ctx, entry)
		if err != nil {
			return ephemeralNotice("that could not be saved")
		}
		w.afterSave(created)
		return w.card(ctx, created, request, "Saved.")
	}
	existing, err := w.store.Get(ctx, request.Ref)
	if err != nil || !w.canChange(request, existing) {
		return ephemeralNotice("you cannot edit that entry")
	}
	updated, err := w.store.Update(ctx, existing.ID, request.Principal, func(entry *ContentEntry) error {
		apply(entry, w.typ, request.Submit)
		if images != nil {
			entry.Images = images
		}
		w.normalize(entry)
		return nil
	})
	if err != nil {
		return ephemeralNotice("that could not be saved")
	}
	w.afterSave(updated)
	return w.card(ctx, updated, request, "Updated.")
}

// images ingests the upload field, if the type has one. A nil result with no
// refusal means no files came, so an edit keeps the pictures it had.
func (w *contentWidget) images(ctx context.Context, submit *modalSubmit) ([]ContentImage, string) {
	for _, field := range w.typ.Fields {
		if field.Kind != fieldImages || len(submit.Files[field.ID]) == 0 {
			continue
		}
		images, err := ingestImages(ctx, w.store, w.fetch, submit.Files[field.ID])
		if err != nil {
			return nil, err.Error()
		}
		return images, ""
	}
	return nil, ""
}

func (w *contentWidget) afterSave(entry ContentEntry) {
	if w.typ.AfterSave != nil {
		w.typ.AfterSave(entry)
	}
}

func (w *contentWidget) normalize(entry *ContentEntry) {
	if w.typ.Normalize != nil {
		w.typ.Normalize(entry)
	}
}

func (w *contentWidget) buttons(entry ContentEntry, staff bool) []discordgo.MessageComponent {
	edit, _ := encodeCustomID(w.typ.Name, "edit", entry.ID)
	del, _ := encodeCustomID(w.typ.Name, "del", entry.ID)
	row := []discordgo.MessageComponent{
		discordgo.Button{Label: "Edit", Style: discordgo.SecondaryButton, CustomID: edit},
		discordgo.Button{Label: "Delete", Style: discordgo.DangerButton, CustomID: del},
	}
	if staff {
		for _, extra := range w.typ.StaffButtons {
			customID, _ := encodeCustomID(w.typ.Name, extra.Step, entry.ID)
			row = append(row, discordgo.Button{Label: extra.Label, Style: discordgo.SecondaryButton, CustomID: customID})
		}
	}
	return []discordgo.MessageComponent{discordgo.ActionsRow{Components: row}}
}

func (w *contentWidget) card(ctx context.Context, entry ContentEntry, request widgetRequest, note string) widgetReply {
	embed := w.describe(entry)
	reply := widgetReply{Content: note, Embeds: []*discordgo.MessageEmbed{embed}, Ephemeral: true}
	reply.Files = attachPictures(ctx, w.store, []ContentEntry{entry}, reply.Embeds)
	if w.canChange(request, entry) {
		reply.Components = w.buttons(entry, w.staff(request))
	}
	return reply
}

func (w *contentWidget) describe(entry ContentEntry) *discordgo.MessageEmbed {
	if w.typ.Describe != nil {
		return w.typ.Describe(entry)
	}
	embed := &discordgo.MessageEmbed{
		Title:       truncateRunes(entry.Title, 250),
		Description: truncateRunes(entry.Body, 1000),
		Footer:      &discordgo.MessageEmbedFooter{Text: entry.ID + " - " + entry.Status},
	}
	for _, field := range w.typ.Fields {
		if value := entry.Fields[field.ID]; value != "" {
			embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
				Name: truncateRunes(field.Label, 250), Value: truncateRunes(value, 1000), Inline: true})
		}
	}
	return embed
}

func (w *contentWidget) show(ctx context.Context, request widgetRequest, id string, update bool) widgetReply {
	entry, err := w.store.Get(ctx, id)
	if err != nil {
		return ephemeralNotice("that entry is gone")
	}
	reply := w.card(ctx, entry, request, "")
	reply.Update = update
	if w.typ.Feedback && request.Ref != "" && request.Step == "open" {
		reply.Components = append(reply.Components, w.feedbackRow(entry.ID, request.Ref))
	}
	return reply
}

// feedbackRow names the entry and the search that found it in each button.
func (w *contentWidget) feedbackRow(entryID, queryID string) discordgo.MessageComponent {
	ref := entryID + "." + queryID
	yes, _ := encodeCustomID(w.typ.Name, "yes", ref)
	no, _ := encodeCustomID(w.typ.Name, "no", ref)
	return discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.Button{Label: "Helped", Style: discordgo.SuccessButton, CustomID: yes},
		discordgo.Button{Label: "Not it", Style: discordgo.SecondaryButton, CustomID: no},
	}}
}

// feedback stores the press with the entry and the query, never the member.
func (w *contentWidget) feedback(ctx context.Context, request widgetRequest) widgetReply {
	entryID, queryID, found := strings.Cut(request.Ref, ".")
	if !found || !contentEntryID.MatchString(entryID) {
		return ephemeralNotice("that control is no longer available")
	}
	err := w.store.AddFeedback(ctx, ContentFeedback{Type: w.typ.Name, EntryID: entryID, QueryID: queryID, Helped: request.Step == "yes"})
	if err != nil {
		return ephemeralNotice("that could not be noted right now")
	}
	return ephemeralNotice("Noted, thank you. It helps staff tune the search.")
}

// mine pages at one select menu, which holds 25 options.
func (w *contentWidget) mine(ctx context.Context, request widgetRequest) widgetReply {
	entries, err := w.store.List(ctx, ContentFilter{Type: w.typ.Name, Author: request.Principal, Limit: modalLimits.SelectOptions})
	if err != nil {
		return ephemeralNotice("your entries could not be listed right now")
	}
	if len(entries) == 0 {
		return ephemeralNotice("you have no " + w.typ.Singular + " entries yet. Use /" + w.typ.Name + " add")
	}
	options := make([]discordgo.SelectMenuOption, 0, len(entries))
	for _, entry := range entries {
		options = append(options, discordgo.SelectMenuOption{
			Label: truncateRunes(entry.Title, 100), Value: entry.ID, Description: entry.ID + " - " + entry.Status})
	}
	customID, _ := encodeCustomID(w.typ.Name, "open", "")
	return widgetReply{
		Content: fmt.Sprintf("Your %s entries. Pick one to open it.", w.typ.Singular),
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.SelectMenu{CustomID: customID, Placeholder: "Open an entry", Options: options},
		}}},
		Ephemeral: true,
	}
}

func (w *contentWidget) confirmDelete(ctx context.Context, request widgetRequest) widgetReply {
	entry, err := w.store.Get(ctx, request.Ref)
	if err != nil || !w.canChange(request, entry) {
		return ephemeralNotice("you cannot delete that entry")
	}
	yes, _ := encodeCustomID(w.typ.Name, "delok", entry.ID)
	return widgetReply{
		Content: fmt.Sprintf("Delete %q? Staff can bring it back for %d days.", truncateRunes(entry.Title, 100), int(contentDeleteRetention/(24*time.Hour))),
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "Yes, delete", Style: discordgo.DangerButton, CustomID: yes},
		}}},
		Ephemeral: true,
		Update:    true,
	}
}

func (w *contentWidget) deleteEntry(ctx context.Context, request widgetRequest) widgetReply {
	entry, err := w.store.Get(ctx, request.Ref)
	if err != nil || !w.canChange(request, entry) {
		return ephemeralNotice("you cannot delete that entry")
	}
	if err := w.store.Delete(ctx, entry.ID, request.Principal); err != nil {
		return ephemeralNotice("that could not be deleted")
	}
	return widgetReply{Content: harnessNotice("Deleted."), Ephemeral: true, Update: true}
}

func (w *contentWidget) restore(ctx context.Context, request widgetRequest) widgetReply {
	if !w.staff(request) {
		return ephemeralNotice("only staff can restore an entry")
	}
	id := request.Arguments["entry"]
	if !contentEntryID.MatchString(id) {
		return ephemeralNotice("that is not an entry id")
	}
	if err := w.store.Restore(ctx, id, request.Principal); err != nil {
		if errors.Is(err, ErrContentNotFound) {
			return ephemeralNotice("no deleted entry has that id")
		}
		return ephemeralNotice("that could not be restored")
	}
	return ephemeralNotice("Restored " + id)
}

func (w *contentWidget) setStatus(ctx context.Context, request widgetRequest) widgetReply {
	if !w.staff(request) {
		return ephemeralNotice("only staff can set a status")
	}
	id, to := request.Arguments["entry"], request.Arguments["to"]
	if !contentEntryID.MatchString(id) {
		return ephemeralNotice("that is not an entry id")
	}
	allowed := false
	for _, status := range w.typ.Statuses {
		allowed = allowed || status == to
	}
	if !allowed {
		return ephemeralNotice("that is not a status this type uses")
	}
	if _, err := w.store.Update(ctx, id, request.Principal, func(entry *ContentEntry) error {
		entry.Status = to
		// A re-seed must not undo what staff decided.
		entry.Fields["staff_status"] = "true"
		return nil
	}); err != nil {
		return ephemeralNotice("no entry has that id")
	}
	return ephemeralNotice(id + " is now " + to)
}
