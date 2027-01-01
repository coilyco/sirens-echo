package community

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Two write tools, docs/sirens-echo-message-post.md. A ticket is an admin's. A
// suggestion is any member's and lands in a Discord forum, never the tracker.
const (
	filingServer       = "filing"
	fileTicketTool     = "file_ticket"
	fileSuggestionTool = "file_suggestion"
	filingTitleRunes   = 100
	filingBodyRunes    = 1500
)

type adminKey struct{}

// withAdmin marks a turn whose requester holds server administration.
func withAdmin(ctx context.Context, admin bool) context.Context {
	return context.WithValue(ctx, adminKey{}, admin)
}

func adminFrom(ctx context.Context) bool {
	admin, _ := ctx.Value(adminKey{}).(bool)
	return admin
}

// TicketFiler creates one tracker record and returns its reference.
type TicketFiler interface {
	File(ctx context.Context, title, body string) (ref string, err error)
}

// SuggestionPoster opens one post in the suggestions forum and returns its link.
type SuggestionPoster interface {
	Post(ctx context.Context, title, body string) (link string, err error)
}

// FilingProvider offers whichever of the two tools is wired. Both nil is no tool.
type FilingProvider struct {
	Tickets     TicketFiler
	Suggestions SuggestionPoster
	Telemetry   *Telemetry
	// Now is the clock the suggestion bound reads. Nil uses the wall clock.
	Now func() time.Time

	mu     sync.Mutex
	recent map[string][]time.Time
}

func (p *FilingProvider) Open(ctx context.Context) (ToolSession, error) {
	if readOnlyToolsOnly(ctx) {
		return &filingSession{provider: &FilingProvider{}}, nil
	}
	return &filingSession{provider: p, admin: adminFrom(ctx)}, nil
}

type filingSession struct {
	provider *FilingProvider
	admin    bool
}

func (s *filingSession) Close() error                   { return nil }
func (s *filingSession) Grounding() []GroundingDocument { return nil }
func (s *filingSession) Guidance() []ServerGuidance     { return nil }
func (s *filingSession) Unavailable() []string          { return nil }

// Tools withholds file_ticket from a member who may not use it, so the model
// never offers what Call would refuse.
func (s *filingSession) Tools() []ToolDefinition {
	var tools []ToolDefinition
	if s.provider.Tickets != nil && s.admin {
		tools = append(tools, ToolDefinition{
			Name: fileTicketTool, Original: fileTicketTool, Server: filingServer,
			Description: "File one tracker record when the requester asks for it, for example " +
				"\"send this problem to the ticket system\". Write a plain title and a body that " +
				"carries the problem in the requester's words. The reply is the record's " +
				"reference, so give it back to the requester exactly as returned.",
			InputSchema: scratchObjectSchema(map[string]any{
				"title": scratchStringProperty("One line naming the problem."),
				"body":  scratchStringProperty("What happened, what was expected, and where."),
			}, []string{"title", "body"}),
		})
	}
	if s.provider.Suggestions != nil {
		tools = append(tools, ToolDefinition{
			Name: fileSuggestionTool, Original: fileSuggestionTool, Server: filingServer,
			Description: "Post the requester's suggestion or feedback as a new post in the " +
				"community's suggestions forum, when they ask for it to be passed on. It is " +
				"never a tracker record. Give back the link exactly as returned.",
			InputSchema: scratchObjectSchema(map[string]any{
				"title": scratchStringProperty("One line naming the suggestion."),
				"body":  scratchStringProperty("The suggestion in the requester's own words."),
			}, []string{"title", "body"}),
		})
	}
	return tools
}

func (s *filingSession) Call(
	ctx context.Context,
	name string,
	arguments map[string]any,
) (ToolResult, error) {
	title := clipRunes(stringArgument(arguments, "title"), filingTitleRunes)
	body := clipRunes(stringArgument(arguments, "body"), filingBodyRunes)
	if title == "" || body == "" {
		return scratchRefusal("a title and a body are both required")
	}
	requester := RequesterFrom(ctx)
	switch name {
	case fileTicketTool:
		return s.fileTicket(ctx, requester, title, body)
	case fileSuggestionTool:
		return s.fileSuggestion(ctx, requester, title, body)
	}
	return ToolResult{}, fmt.Errorf("model requested unavailable filing tool %q", name)
}

func (s *filingSession) fileTicket(
	ctx context.Context,
	requester, title, body string,
) (ToolResult, error) {
	p := s.provider
	if p.Tickets == nil || !s.admin || !adminFrom(ctx) {
		telemetryOrNoop(p.Telemetry).Info(ctx, "sirens_echo.ticket.refused", slog.String("requester", requester))
		return scratchRefusal("only a server administrator can file a ticket from Discord")
	}
	ref, err := p.Tickets.File(ctx, title, body+"\n\nFiled from Discord by requester "+requester+".")
	if err != nil {
		telemetryOrNoop(p.Telemetry).Info(ctx, "sirens_echo.ticket.failed", slog.String("requester", requester))
		return scratchRefusal("the tracker did not accept the record, so nothing was filed")
	}
	// The audit line: who asked, what came of it. The text stays in the record.
	telemetryOrNoop(p.Telemetry).Info(ctx, "sirens_echo.ticket.filed",
		slog.String("requester", requester), slog.String("ref", ref))
	return ToolResult{Text: "Filed " + ref}, nil
}

func (s *filingSession) fileSuggestion(
	ctx context.Context,
	requester, title, body string,
) (ToolResult, error) {
	p := s.provider
	if p.Suggestions == nil {
		return ToolResult{}, fmt.Errorf("model requested unavailable filing tool %q", fileSuggestionTool)
	}
	if !p.admitSuggestion(requester) {
		return scratchRefusal("this member has already posted %d suggestions this hour", suggestionsPerHour)
	}
	link, err := p.Suggestions.Post(ctx, title, body+"\n\nSuggested by <@"+requester+">")
	if err != nil {
		telemetryOrNoop(p.Telemetry).Info(ctx, "sirens_echo.suggestion.failed", slog.String("requester", requester))
		return scratchRefusal("the forum did not accept the post, so nothing was posted")
	}
	telemetryOrNoop(p.Telemetry).Info(ctx, "sirens_echo.suggestion.posted",
		slog.String("requester", requester), slog.String("link", link))
	return ToolResult{Text: "Posted " + link}, nil
}

// admitSuggestion counts one post against the member's hour. An anonymous
// requester is refused, so the bound always has a key.
func (p *FilingProvider) admitSuggestion(requester string) bool {
	if requester == "" {
		return false
	}
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	cutoff := now().Add(-time.Hour)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.recent == nil {
		p.recent = make(map[string][]time.Time)
	}
	kept := p.recent[requester][:0]
	for _, at := range p.recent[requester] {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	if len(kept) >= suggestionsPerHour {
		p.recent[requester] = kept
		return false
	}
	p.recent[requester] = append(kept, now())
	return true
}

func stringArgument(arguments map[string]any, key string) string {
	value, _ := arguments[key].(string)
	return strings.TrimSpace(value)
}

func clipRunes(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit])
}
