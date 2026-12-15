package community

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// Routes the input widgets' commands, buttons, modals, and autocomplete through
// the gates a slash command passes: docs/sirens-echo-content-widgets.md.

// widgetDefinition is the slash surface of one widget.
type widgetDefinition struct {
	Name        string
	Description string
	Subcommands []widgetSubcommand
}

// widgetSubcommand is one verb under a widget's command.
type widgetSubcommand struct {
	Name        string
	Description string
	Parameters  []CommandParameter
	// Autocomplete lists the parameters Discord asks this service to complete.
	Autocomplete []string
}

// widgetRequest is one gated interaction, already decoded.
type widgetRequest struct {
	Kind        discordgo.InteractionType
	Widget      string
	Step        string
	Ref         string
	Arguments   map[string]string
	Focused     string
	Values      []string
	Submit      *modalSubmit
	Principal   string
	Roles       []string
	Origin      summonContext
	Interaction *discordgo.Interaction
}

// widgetReply is every shape a widget may answer with. Exactly one of Modal,
// Choices, or the message fields is meaningful for a given request kind.
type widgetReply struct {
	Content    string
	Embeds     []*discordgo.MessageEmbed
	Components []discordgo.MessageComponent
	// Files are attached to the message, which embeds reference as attachment://name.
	Files     []*discordgo.File
	Modal     *discordgo.InteractionResponseData
	Choices   []*discordgo.ApplicationCommandOptionChoice
	Ephemeral bool
	// Update edits the message a button sits on instead of posting a new one.
	Update bool
	// Deferred acknowledges at once and fills the reply in afterward, for work
	// that may outlast Discord's three seconds.
	Deferred func(ctx context.Context) widgetReply
}

// widgetHandler is one widget's behavior.
type widgetHandler interface {
	Definition() widgetDefinition
	Handle(ctx context.Context, request widgetRequest) widgetReply
}

// widgetRouter maps a widget name to its handler. Names are the first part of
// a custom_id, so a click reaches the widget that drew it.
type widgetRouter map[string]widgetHandler

func newWidgetRouter(handlers ...widgetHandler) (widgetRouter, error) {
	router := make(widgetRouter, len(handlers))
	for _, handler := range handlers {
		definition := handler.Definition()
		if !commandNamePattern.MatchString(definition.Name) {
			return nil, fmt.Errorf("widget name %q must be lowercase with dashes", definition.Name)
		}
		if _, duplicate := router[definition.Name]; duplicate {
			return nil, fmt.Errorf("widget %s is registered twice", definition.Name)
		}
		router[definition.Name] = handler
	}
	return router, nil
}

// interactionResponder is the part of *discordgo.Session a reply needs, so a
// test can stand in for Discord.
type interactionResponder interface {
	InteractionRespond(*discordgo.Interaction, *discordgo.InteractionResponse, ...discordgo.RequestOption) error
	InteractionResponseEdit(*discordgo.Interaction, *discordgo.WebhookEdit, ...discordgo.RequestOption) (*discordgo.Message, error)
}

// onWidgetInteraction handles a command of a widget, a button, a select, a
// modal submit, or an autocomplete. submit is set only for a modal submit.
func (a *Agent) onWidgetInteraction(
	session *discordgo.Session,
	event *discordgo.InteractionCreate,
	submit *modalSubmit,
) {
	if session == nil || event == nil || event.Interaction == nil {
		return
	}
	a.routeWidgetInteraction(context.Background(), session, event, submit)
}

func (a *Agent) routeWidgetInteraction(
	ctx context.Context,
	responder interactionResponder,
	event *discordgo.InteractionCreate,
	submit *modalSubmit,
) {
	request, ok := decodeWidgetRequest(event.Interaction, submit)
	if !ok {
		return
	}
	handler, known := a.widgets[request.Widget]
	if !known {
		// A button drawn by an older build, or by another service on this
		// application, so it is answered rather than left spinning.
		if event.Type != discordgo.InteractionApplicationCommandAutocomplete {
			a.respondWidget(ctx, responder, event.Interaction, request.Kind,
				widgetReply{Content: harnessNotice("that control is no longer available"), Ephemeral: true})
		}
		return
	}
	user := interactionUser(event)
	if user == nil {
		return
	}
	request.Principal = user.ID
	request.Roles = interactionRoles(event)
	request.Origin = interactionContext(event)

	decision := a.access.Evaluate(request.Origin, user.ID, request.Roles, nil)
	if !decision.allowed() {
		a.telemetry.RecordAccess(ctx, string(decision.Reason))
		a.respondWidget(ctx, responder, event.Interaction, request.Kind,
			widgetReply{Content: harnessNotice("not permitted here"), Ephemeral: true})
		return
	}
	admission := a.limiter.Admit(admissionRequest{
		UserKey:    user.ID,
		ContextKey: request.Origin.Key(),
		Override:   decision.Guild.Overrides(),
	})
	if admission.Outcome.denied() {
		a.telemetry.RecordAdmission(ctx, string(admission.Outcome), transportDiscord)
		a.respondWidget(ctx, responder, event.Interaction, request.Kind,
			widgetReply{Content: cooldownNotice(admission.RetryAfter), Ephemeral: true})
		return
	}
	defer a.limiter.Release()

	// Discord checks arguments client side, which a hand-built request skips,
	// so the schema binds here as it does for a slash command.
	if request.Kind == discordgo.InteractionApplicationCommand {
		bound, err := bindWidgetArguments(handler.Definition(), request)
		if err != nil {
			a.respondWidget(ctx, responder, event.Interaction, request.Kind,
				widgetReply{Content: harnessNotice("invalid command arguments"), Ephemeral: true})
			return
		}
		request.Arguments = bound
	}
	reply := handler.Handle(ctx, request)
	a.respondWidget(ctx, responder, event.Interaction, request.Kind, reply)
}

// bindWidgetArguments runs a subcommand's declared schema over what arrived.
func bindWidgetArguments(definition widgetDefinition, request widgetRequest) (map[string]string, error) {
	for _, sub := range definition.Subcommands {
		if sub.Name == request.Step {
			return CommandDefinition{Name: sub.Name, Description: sub.Description, Parameters: sub.Parameters}.
				BindArguments(request.Arguments)
		}
	}
	return nil, fmt.Errorf("widget %s has no subcommand %q", definition.Name, request.Step)
}

// decodeWidgetRequest reads the widget, step, and arguments out of whichever
// interaction kind arrived. It reports false for one that is not a widget's.
func decodeWidgetRequest(interaction *discordgo.Interaction, submit *modalSubmit) (widgetRequest, bool) {
	request := widgetRequest{Kind: interaction.Type, Interaction: interaction, Arguments: map[string]string{}}
	switch interaction.Type {
	case discordgo.InteractionApplicationCommand, discordgo.InteractionApplicationCommandAutocomplete:
		data, ok := interaction.Data.(discordgo.ApplicationCommandInteractionData)
		if !ok {
			return request, false
		}
		request.Widget = data.Name
		for _, option := range data.Options {
			if option == nil || option.Type != discordgo.ApplicationCommandOptionSubCommand {
				continue
			}
			request.Step = option.Name
			for _, inner := range option.Options {
				if inner == nil {
					continue
				}
				request.Arguments[inner.Name] = fmt.Sprintf("%v", inner.Value)
				if inner.Focused {
					request.Focused = inner.Name
				}
			}
		}
		return request, request.Widget != ""
	case discordgo.InteractionMessageComponent:
		data, ok := interaction.Data.(discordgo.MessageComponentInteractionData)
		if !ok {
			return request, false
		}
		request.Values = data.Values
		return withCustomID(request, data.CustomID)
	case discordgo.InteractionModalSubmit:
		if submit == nil {
			return request, false
		}
		request.Submit = submit
		return withCustomID(request, submit.CustomID)
	}
	return request, false
}

func withCustomID(request widgetRequest, customID string) (widgetRequest, bool) {
	widget, step, ref, ok := decodeCustomID(customID)
	if !ok {
		return request, false
	}
	request.Widget, request.Step, request.Ref = widget, step, ref
	return request, true
}

// respondWidget writes a reply in the form the request kind allows: a modal
// only for a click or a command, choices only for an autocomplete.
func (a *Agent) respondWidget(
	ctx context.Context,
	responder interactionResponder,
	interaction *discordgo.Interaction,
	kind discordgo.InteractionType,
	reply widgetReply,
) {
	response := widgetResponse(kind, reply)
	if err := responder.InteractionRespond(interaction, response); err != nil {
		a.telemetry.RecordFailure(ctx, "widget_reply")
		return
	}
	if reply.Deferred == nil {
		return
	}
	late := reply.Deferred(ctx)
	content := interactionContent(late.Content)
	if _, err := responder.InteractionResponseEdit(interaction, &discordgo.WebhookEdit{
		Content:    &content,
		Embeds:     &late.Embeds,
		Components: &late.Components,
		Files:      late.Files,
	}); err != nil {
		a.telemetry.Info(ctx, "widget.deferred_edit_failed", slog.String("error", err.Error()))
		a.telemetry.RecordFailure(ctx, "widget_reply")
	}
}

// interactionContent trims to Discord's message ceiling less a margin, the
// same 1990 the command reply uses.
func interactionContent(text string) string { return truncateRunes(text, 1990) }

// widgetResponse builds the wire response. It is pure so the shape per kind is
// testable without Discord.
func widgetResponse(kind discordgo.InteractionType, reply widgetReply) *discordgo.InteractionResponse {
	if kind == discordgo.InteractionApplicationCommandAutocomplete {
		return &discordgo.InteractionResponse{
			Type: discordgo.InteractionApplicationCommandAutocompleteResult,
			Data: &discordgo.InteractionResponseData{Choices: reply.Choices},
		}
	}
	if reply.Modal != nil && kind != discordgo.InteractionModalSubmit {
		return &discordgo.InteractionResponse{Type: discordgo.InteractionResponseModal, Data: reply.Modal}
	}
	data := &discordgo.InteractionResponseData{
		Content:         interactionContent(reply.Content),
		Embeds:          reply.Embeds,
		Components:      reply.Components,
		Files:           reply.Files,
		AllowedMentions: &discordgo.MessageAllowedMentions{},
		Flags:           ephemeralFlag(reply.Ephemeral),
	}
	responseType := discordgo.InteractionResponseChannelMessageWithSource
	switch {
	case reply.Deferred != nil:
		responseType = discordgo.InteractionResponseDeferredChannelMessageWithSource
		data = &discordgo.InteractionResponseData{Flags: ephemeralFlag(reply.Ephemeral)}
	case reply.Update && kind == discordgo.InteractionMessageComponent:
		responseType = discordgo.InteractionResponseUpdateMessage
	}
	return &discordgo.InteractionResponse{Type: responseType, Data: data}
}

// widgetCommands renders each widget's command with its subcommands. The
// parameter schema is the one slash commands bind against.
func widgetCommands(router widgetRouter) []*discordgo.ApplicationCommand {
	names := make([]string, 0, len(router))
	for name := range router {
		names = append(names, name)
	}
	sort.Strings(names)
	rendered := make([]*discordgo.ApplicationCommand, 0, len(names))
	for _, name := range names {
		definition := router[name].Definition()
		options := make([]*discordgo.ApplicationCommandOption, 0, len(definition.Subcommands))
		for _, sub := range definition.Subcommands {
			inner := make([]*discordgo.ApplicationCommandOption, 0, len(sub.Parameters))
			for _, parameter := range sub.Parameters {
				option := renderParameter(parameter)
				for _, completed := range sub.Autocomplete {
					if completed == parameter.Name {
						option.Autocomplete = true
						option.Choices = nil
					}
				}
				inner = append(inner, option)
			}
			options = append(options, &discordgo.ApplicationCommandOption{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        sub.Name,
				Description: sub.Description,
				Options:     inner,
			})
		}
		rendered = append(rendered, &discordgo.ApplicationCommand{
			Name: definition.Name, Description: definition.Description, Options: options,
		})
	}
	return rendered
}

// validateWidgetDefinition checks a widget's declaration at startup, so a
// refused registration cannot surprise a deployment after it is running.
func validateWidgetDefinition(definition widgetDefinition) error {
	if !commandNamePattern.MatchString(definition.Name) || strings.TrimSpace(definition.Description) == "" {
		return fmt.Errorf("widget %q needs a lowercase name and a description", definition.Name)
	}
	if n := len(definition.Subcommands); n < 1 || n > discordLimits.Options {
		return fmt.Errorf("widget %s has %d subcommands, want 1 to %d", definition.Name, n, discordLimits.Options)
	}
	seen := map[string]bool{}
	for _, sub := range definition.Subcommands {
		if !commandNamePattern.MatchString(sub.Name) || strings.TrimSpace(sub.Description) == "" || seen[sub.Name] {
			return fmt.Errorf("widget %s has a subcommand %q that is unnamed, undescribed, or repeated", definition.Name, sub.Name)
		}
		seen[sub.Name] = true
		if len(sub.Parameters) > discordLimits.Options {
			return fmt.Errorf("widget %s %s has %d parameters, over %d", definition.Name, sub.Name, len(sub.Parameters), discordLimits.Options)
		}
		for _, parameter := range sub.Parameters {
			if !commandNamePattern.MatchString(parameter.Name) {
				return fmt.Errorf("widget %s %s has invalid parameter %q", definition.Name, sub.Name, parameter.Name)
			}
		}
	}
	return nil
}

// discordLimits are platform facts for the command surface, read at
// discord-api-docs main on 2026-12-15, so not deployment tuning.
var discordLimits = struct{ Options, Commands int }{Options: 25, Commands: 100}
