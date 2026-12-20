package community

import (
	"net/http"
	"strings"

	"github.com/bwmarrin/discordgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

const httpForwardPath = "/v1/forward"

type httpForwardRequest struct {
	From      string `json:"from"`
	MessageID string `json:"message_id"`
	To        string `json:"to"`
	ThreadID  string `json:"thread_id"`
}

// handleHTTPForward re-posts an existing message as a Discord forward. Both ends
// come from the /v1/message allowlist. See docs/sirens-echo-message-post.md.
func (a *Agent) handleHTTPForward(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodPost {
		writer.Header().Set("Allow", http.MethodPost)
		a.writeMessageHTTPError(writer, request, http.StatusMethodNotAllowed,
			exceptionHTTPTurnMethodNotAllowed, "method not allowed")
		return
	}
	var payload httpForwardRequest
	if !a.decodeHTTPBody(writer, request, a.writeMessageHTTPError, &payload) {
		return
	}
	messageID := strings.TrimSpace(payload.MessageID)
	threadID := strings.TrimSpace(payload.ThreadID)
	if strings.TrimSpace(payload.From) == "" || strings.TrimSpace(payload.To) == "" || messageID == "" {
		a.writeMessageHTTPError(writer, request, http.StatusBadRequest,
			exceptionHTTPTurnContentRequired, "from, to and message_id are required")
		return
	}
	if !discordSnowflake.MatchString(messageID) || (threadID != "" && !discordSnowflake.MatchString(threadID)) {
		a.writeMessageHTTPError(writer, request, http.StatusBadRequest,
			exceptionHTTPTurnContentRequired, "message_id and thread_id must be Discord ids")
		return
	}
	fromID, fromSlug, ok := a.allowedMessageChannel(writer, request, payload.From)
	if !ok {
		return
	}
	toID, toSlug, ok := a.allowedMessageChannel(writer, request, payload.To)
	if !ok {
		return
	}
	if a.writeBlocked(request.Context(), toID, "http.forward") {
		a.writeMessageHTTPError(writer, request, http.StatusForbidden,
			exceptionMessageChannelNotAllowed, "channel is a feed and is never written to")
		return
	}
	if a.session == nil {
		a.writeMessageHTTPError(writer, request, http.StatusServiceUnavailable,
			exceptionMessageSendFailed, "discord is not enabled")
		return
	}
	// Ahead of the thread read, so a loop cannot spend REST calls either.
	if !a.admitPost(writer, request, toID) {
		return
	}
	target := toID
	if threadID != "" {
		// A thread id is not durable config, so it is admitted only as a child
		// of the allowlisted channel, never on its own.
		thread, err := a.session.Channel(threadID, discordgo.WithContext(request.Context()))
		if err != nil {
			a.logMessageSendFailure(request, toSlug, err)
			a.writeMessageHTTPError(writer, request, http.StatusBadGateway,
				exceptionMessageSendFailed, "thread could not be read")
			return
		}
		if !thread.IsThread() || thread.ParentID != toID {
			a.writeMessageHTTPError(writer, request, http.StatusForbidden,
				exceptionMessageChannelNotAllowed, "thread is not under channel \""+toSlug+"\"")
			return
		}
		target = threadID
	}
	sent, err := a.session.ChannelMessageSendComplex(target, &discordgo.MessageSend{
		Reference: &discordgo.MessageReference{
			Type:      discordgo.MessageReferenceTypeForward,
			MessageID: messageID,
			ChannelID: fromID,
		},
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	}, discordgo.WithContext(request.Context()))
	if err != nil {
		a.logMessageSendFailure(request, toSlug, err)
		a.writeMessageHTTPError(writer, request, http.StatusBadGateway,
			exceptionMessageSendFailed, "message could not be forwarded")
		return
	}
	span := trace.SpanFromContext(request.Context())
	span.SetAttributes(
		attribute.String("messaging.system", "discord"),
		attribute.String("messaging.source.name", fromSlug),
		attribute.String("messaging.destination.name", toSlug),
	)
	response := httpMessageResponse{}
	if sent != nil {
		response.MessageID = sent.ID
		span.SetAttributes(attribute.String("messaging.message.id", sent.ID))
	}
	writeJSON(writer, http.StatusOK, response)
}

// allowedMessageChannel resolves a caller's slug through the /v1/message
// allowlist and writes the same 403 that route does. False means refused.
func (a *Agent) allowedMessageChannel(
	writer http.ResponseWriter, request *http.Request, raw string,
) (id, slug string, ok bool) {
	key, slug, shaped := normalizeChannelSlug(raw)
	id = a.cfg.MessageChannels[key]
	if shaped && id != "" {
		return id, slug, true
	}
	message := "channel is not allowed"
	if shaped {
		message = "channel \"" + slug + "\" is not allowed"
	}
	a.writeMessageHTTPError(writer, request, http.StatusForbidden, exceptionMessageChannelNotAllowed, message)
	return "", "", false
}
