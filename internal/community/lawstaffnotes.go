package community

import (
	"context"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// Staff correct the model-written search notes here, from a button on the card
// because the edit modal is full. See docs/sirens-echo-law-widget.md.

const (
	lawNotesStep     = "notes"
	lawNotesSaveStep = "notesave"
	// lawNotesByStaff marks notes a person set, which no model run replaces.
	lawNotesByStaff = "ai_notes_staff"
)

// staffNotes answers the notes button and its modal.
func (f lawFind) staffNotes(ctx context.Context, request widgetRequest) (widgetReply, bool) {
	open := request.Kind == discordgo.InteractionMessageComponent && request.Step == lawNotesStep
	save := request.Kind == discordgo.InteractionModalSubmit && request.Step == lawNotesSaveStep
	if !open && !save {
		return widgetReply{}, false
	}
	if f.staff == nil || !f.staff(request) {
		return ephemeralNotice("only staff can change search notes"), true
	}
	entry, err := f.store.Get(ctx, request.Ref)
	if err != nil || entry.Type != lawType {
		return ephemeralNotice("that law is gone"), true
	}
	if open {
		return f.openNotes(entry), true
	}
	return f.saveNotes(ctx, request, entry), true
}

func (f lawFind) openNotes(entry ContentEntry) widgetReply {
	customID, err := encodeCustomID(lawType, lawNotesSaveStep, entry.ID)
	if err != nil {
		return ephemeralNotice("that form is not available")
	}
	modal, err := newModal(customID, "Search notes",
		modalField{Label: "What it does", Input: modalText{CustomID: "ai_summary", Paragraph: true,
			Value: entry.Fields["ai_summary"], Optional: true, MaxLength: 300}},
		modalField{Label: "Search phrases", Description: "One per line, ten at most.", Input: modalText{CustomID: "ai_phrases",
			Paragraph: true, Value: entry.Fields["ai_phrases"], Optional: true, MaxLength: 610}},
	)
	if err != nil {
		return ephemeralNotice("that form is not available")
	}
	return widgetReply{Modal: modal}
}

func (f lawFind) saveNotes(ctx context.Context, request widgetRequest, entry ContentEntry) widgetReply {
	summary := truncateRunes(strings.TrimSpace(request.Submit.Value("ai_summary")), 300)
	phrases := capPhrases(strings.Split(request.Submit.Value("ai_phrases"), "\n"))
	_, err := f.store.Update(ctx, entry.ID, request.Principal, func(e *ContentEntry) error {
		if e.Fields == nil {
			e.Fields = map[string]string{}
		}
		e.Fields["ai_summary"] = summary
		e.Fields["ai_phrases"] = strings.Join(phrases, "\n")
		e.Fields[lawNotesByStaff] = "true"
		return nil
	})
	if err != nil {
		return ephemeralNotice("that could not be saved")
	}
	return ephemeralNotice("Search notes saved. The model will not rewrite them.")
}
