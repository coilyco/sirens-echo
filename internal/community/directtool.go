package community

import (
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"
)

// A direct tool reply answers from a server's own reply template with no model
// call (sirens-echo#8229). eco-app owns the template contract.
const (
	replyTemplatesMetaKey = "coilyco/templates"
	// maxTemplateReplyRunes is the contract's cap. Longer is ineligible, not cut.
	maxTemplateReplyRunes = 280
)

// directOutcome is the closed vocabulary tool.direct carries onto its span.
type directOutcome string

const (
	directOff        directOutcome = "off"
	directNoPick     directOutcome = "no_pick"
	directNoTemplate directOutcome = "no_template"
	directNeedsArgs  directOutcome = "needs_args"
	directCallFailed directOutcome = "call_failed"
	directIneligible directOutcome = "ineligible"
	directAnswered   directOutcome = "answered"
	directUnmatched  directOutcome = "unmatched"
)

var templatePlaceholder = regexp.MustCompile(`\{\{([A-Za-z0-9_.]+)\}\}`)

// replyTemplate is one entry of a tool's _meta list, first eligible wins. A
// WhenUnmatched entry is literal text for a word no vocabulary matches.
type replyTemplate struct {
	WhenArgs      []string
	WhenUnmatched []string
	Text          string
}

// toolReplyTemplates reads a tool's templates. A malformed entry is skipped,
// since a server's metadata is untrusted input.
func toolReplyTemplates(tool *mcp.Tool) []replyTemplate {
	if tool == nil {
		return nil
	}
	raw, _ := tool.Meta[replyTemplatesMetaKey].([]any)
	templates := make([]replyTemplate, 0, len(raw))
	for _, entry := range raw {
		fields, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		text, _ := fields["text"].(string)
		if strings.TrimSpace(text) == "" {
			continue
		}
		template := replyTemplate{
			Text:          text,
			WhenArgs:      metaStrings(fields["when_args"]),
			WhenUnmatched: metaStrings(fields["when_unmatched"]),
		}
		// An unmatched entry is literal: nothing was called, so nothing can fill it.
		if len(template.WhenUnmatched) > 0 && templatePlaceholder.MatchString(text) {
			continue
		}
		templates = append(templates, template)
	}
	return templates
}

func metaStrings(raw any) []string {
	values, _ := raw.([]any)
	var out []string
	for _, value := range values {
		if s, ok := value.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// renderReplyTemplate returns the first eligible template rendered over payload.
func renderReplyTemplate(templates []replyTemplate, payload any, args map[string]any) (string, bool) {
	for _, template := range templates {
		if len(template.WhenUnmatched) > 0 || !argsPresent(template.WhenArgs, args) {
			continue
		}
		missing := false
		rendered := templatePlaceholder.ReplaceAllStringFunc(template.Text, func(match string) string {
			path := strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}")
			value, ok := formatTemplateValue(resolveTemplatePath(path, payload, args))
			if !ok {
				missing = true
			}
			return value
		})
		if !missing && len([]rune(rendered)) <= maxTemplateReplyRunes {
			return rendered, true
		}
	}
	return "", false
}

func argsPresent(names []string, args map[string]any) bool {
	for _, name := range names {
		value, ok := args[name]
		if !ok || value == nil {
			return false
		}
		if s, isString := value.(string); isString && strings.TrimSpace(s) == "" {
			return false
		}
	}
	return true
}

func resolveTemplatePath(path string, payload any, args map[string]any) any {
	segments := strings.Split(path, ".")
	var node any = payload
	if segments[0] == "args" {
		node, segments = args, segments[1:]
	}
	for _, segment := range segments {
		switch typed := node.(type) {
		case map[string]any:
			node = typed[segment]
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(typed) {
				return nil
			}
			node = typed[index]
		default:
			return nil
		}
	}
	return node
}

// formatTemplateValue matches the reference renderer: strings and numbers only,
// numbers at most two decimals with trailing zeros trimmed.
func formatTemplateValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, strings.TrimSpace(typed) != ""
	case float64:
		text := strings.TrimRight(strings.TrimRight(strconv.FormatFloat(typed, 'f', 2, 64), "0"), ".")
		if text == "-0" {
			text = "0"
		}
		return text, true
	case json.Number:
		// go-sdk decodes structuredContent numbers this way since v1.8.
		if whole, err := typed.Int64(); err == nil {
			return strconv.FormatInt(whole, 10), true
		}
		number, err := typed.Float64()
		if err != nil {
			return "", false
		}
		return formatTemplateValue(number)
	case int:
		return strconv.Itoa(typed), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	default:
		return "", false
	}
}

// directReply is one rendered template and the item it answers for, which a
// Discord reply may draw as a card. Item is empty when a card would mislead.
type directReply struct {
	Text string
	Item string
}

// directToolReply is directToolReplyCards without the items.
func (a *Agent) directToolReply(ctx context.Context, route RouteDecision, message string) ([]string, bool) {
	replies, ok := a.directToolReplyCards(ctx, route, message)
	texts := make([]string, len(replies))
	for index, reply := range replies {
		texts[index] = reply.Text
	}
	return texts, ok
}

// directToolReplyCards calls route.jev's picked tool and renders its template, once
// per item named. Any miss returns false and the turn takes the model path.
func (a *Agent) directToolReplyCards(ctx context.Context, route RouteDecision, message string) ([]directReply, bool) {
	ctx, span := a.telemetry.StartSpan(ctx, "tool.direct")
	defer span.End()
	outcome := directOff
	var server, toolName string
	defer func() {
		span.SetAttributes(attribute.String("tool.direct.outcome", string(outcome)))
		a.logDirectOutcome(ctx, outcome, route, server, toolName)
	}()

	if !a.cfg.JevDirectTools || a.tools == nil {
		return nil, false
	}
	var ok bool
	server, toolName, ok = route.DirectTool()
	if !ok {
		outcome = directNoPick
		return nil, false
	}
	span.SetAttributes(attribute.String("tool.direct.server", server), attribute.String("tool.direct.tool", toolName))
	tool := cachedTool(a.tools.CachedTools(), server, toolName)
	templates := toolReplyTemplates(tool)
	if len(templates) == 0 {
		outcome = directNoTemplate
		return nil, false
	}
	session, err := a.tools.Open(ctx)
	if err != nil {
		outcome = directCallFailed
		return nil, false
	}
	defer func() { _ = session.Close() }()
	// The first template whose arguments all resolve decides the call's arguments.
	specs := toolArgSpecs(tool)
	misses := literalMisses(templates)
	var argSets []map[string]any
	for _, template := range templates {
		if len(template.WhenUnmatched) > 0 {
			continue
		}
		if resolved, ok := a.resolveToolArgs(ctx, server, specs, template.WhenArgs, message, misses); ok {
			argSets = resolved
			break
		}
	}
	if argSets == nil {
		for _, template := range templates {
			if len(template.WhenUnmatched) > 0 && a.argsUnmatched(ctx, server, specs, template.WhenUnmatched, message) &&
				len([]rune(template.Text)) <= maxTemplateReplyRunes {
				outcome = directUnmatched
				a.telemetry.Info(ctx, "tool.direct.unmatched", slog.String("server", server), slog.String("tool", toolName))
				return []directReply{{Text: template.Text}}, true
			}
		}
		outcome = directNeedsArgs
		return nil, false
	}
	span.SetAttributes(attribute.Int("tool.direct.args", len(argSets[0])), attribute.Int("tool.direct.items", len(argSets)))
	name, err := proxyToolName(server, toolName)
	if err != nil {
		outcome = directCallFailed
		return nil, false
	}
	// One call and one reply per item. A miss on any of them declines the whole
	// turn, since a member answered for one item of two has the partial #8431 names.
	replies := make([]directReply, 0, len(argSets))
	for _, args := range argSets {
		if line, ok := args[missKey].(string); ok {
			replies = append(replies, directReply{Text: line})
			continue
		}
		result, err := session.Call(ctx, name, args)
		if err != nil || result.IsError {
			outcome = directCallFailed
			return nil, false
		}
		text, ok := renderReplyTemplate(templates, result.Structured, args)
		if !ok {
			outcome = directIneligible
			return nil, false
		}
		replies = append(replies, directReply{Text: text, Item: cardItem(args)})
	}
	outcome = directAnswered
	texts := make([]string, len(replies))
	for index, reply := range replies {
		texts[index] = reply.Text
	}
	// The reply is the tool's own text, so no name in it is the model's to mention.
	noteToolSourced(ctx, texts...)
	a.telemetry.Info(ctx, "tool.direct.answered", slog.String("server", server), slog.String("tool", toolName), slog.Int("items", len(replies)))
	return replies, true
}

// logDirectOutcome logs why a turn did or did not go direct, with Jev's pick and rival.
// The trace attribute alone left a decline unexplained (COI-3279). No message text.
func (a *Agent) logDirectOutcome(
	ctx context.Context, outcome directOutcome, route RouteDecision, server, tool string,
) {
	if outcome == directOff {
		return
	}
	a.telemetry.Info(ctx, "tool.direct.outcome",
		slog.String("outcome", string(outcome)),
		slog.String("server", server),
		slog.String("tool", tool),
		slog.String("jev_server", route.ToolServer),
		slog.String("jev_tool", route.Tool),
		slog.Float64("jev_prob", route.ToolProb),
		slog.Bool("jev_evidence", route.ToolEvidence),
		slog.String("jev_rival", route.ToolRival),
		slog.Float64("jev_rival_prob", route.ToolRivalProb),
	)
}

func cachedTool(listings []CachedServerTools, server, toolName string) *mcp.Tool {
	for _, listing := range listings {
		if listing.Server != server {
			continue
		}
		for _, tool := range listing.Tools {
			if tool != nil && tool.Name == toolName {
				return tool
			}
		}
	}
	return nil
}

// cardItem is the item a price card shows. A stage-priced answer gets none,
// since the card carries the item's general price and would contradict it.
func cardItem(args map[string]any) string {
	if stage, ok := args["stage"]; ok && stage != nil {
		return ""
	}
	item, _ := args["item"].(string)
	return strings.TrimSpace(item)
}

// finishWithDirect delivers template replies, one message each. A thread and an
// HTTP or MCP turn take one reply, so they get the texts joined.
func (a *Agent) finishWithDirect(ctx context.Context, turn turnIO, texts []string) error {
	replies := make([]directReply, len(texts))
	for index, text := range texts {
		replies[index] = directReply{Text: text}
	}
	return a.finishWithDirectCards(ctx, turn, replies)
}

// finishWithDirectCards is finishWithDirect where a Discord reply may carry a
// card per item.
func (a *Agent) finishWithDirectCards(ctx context.Context, turn turnIO, replies []directReply) error {
	texts := make([]string, len(replies))
	for index, reply := range replies {
		texts[index] = reply.Text
	}
	single, isSingle := turn.(singleReply)
	if (isSingle && single.SingleReply()) || a.summaryTarget(turn) != "" || a.briefLimitFor(turn) > 0 {
		texts, replies = []string{strings.Join(texts, "\n")}, nil
	}
	cards := a.priceCards(ctx, turn, replies)
	for index, text := range texts {
		sendCtx := ctx
		if card := cards[index]; card != nil {
			sendCtx = withReplyCards(ctx, []replyCard{*card})
		}
		if err := a.deliverOrReport(sendCtx, turn, text, nothingWithheld); err != nil {
			return err
		}
	}
	a.clearTurnMarks(ctx)
	a.beats.reply()
	return nil
}
