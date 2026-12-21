package community

import (
	"context"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// The pinned search board: a standing message with a Search button. The answer
// is /law find's, seen only by the searcher. See docs/sirens-echo-law-widget.md.

const (
	// lawBoardAction is the widgets file's action name for this message.
	lawBoardAction     = "law-search"
	lawBoardStep       = "board"
	lawBoardSearchStep = "boardfind"
	lawBoardField      = "describe"
)

// widgetActions are the controls a widget's message may carry.
var widgetActions = map[string]func() []discordgo.MessageComponent{
	lawBoardAction: lawBoardComponents,
}

// lawBoardComponents is the one button under the standing message.
func lawBoardComponents() []discordgo.MessageComponent {
	customID, _ := encodeCustomID(lawType, lawBoardStep, "")
	return []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.Button{Label: "Search laws", Style: discordgo.PrimaryButton, CustomID: customID},
	}}}
}

// lawDescribeLimit is /law find's own bound on the words, so the box and the
// command cannot disagree.
func lawDescribeLimit() int {
	return lawFind{}.Subcommands()[0].Parameters[0].MaxLength
}

// board answers the Search button and the box it opens.
func (f lawFind) board(ctx context.Context, request widgetRequest) (widgetReply, bool) {
	switch {
	case request.Kind == discordgo.InteractionMessageComponent && request.Step == lawBoardStep:
		return f.openBoardSearch(), true
	case request.Kind == discordgo.InteractionModalSubmit && request.Step == lawBoardSearchStep && request.Submit != nil:
		query := truncateRunes(strings.TrimSpace(request.Submit.Value(lawBoardField)), lawDescribeLimit())
		if query == "" {
			return ephemeralNotice("type what the law should do, then search"), true
		}
		return f.answer(ctx, query), true
	}
	return widgetReply{}, false
}

func (f lawFind) openBoardSearch() widgetReply {
	customID, err := encodeCustomID(lawType, lawBoardSearchStep, "")
	if err != nil {
		return ephemeralNotice("that form is not available")
	}
	modal, err := newModal(customID, "Search laws",
		modalField{
			Label:       "What should the law do?",
			Description: "Plain words, like: stop people cutting trees near town.",
			Input:       modalText{CustomID: lawBoardField, MaxLength: lawDescribeLimit()},
		})
	if err != nil {
		return ephemeralNotice("that form is not available")
	}
	return widgetReply{Modal: modal}
}
