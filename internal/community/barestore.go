package community

import (
	"context"
	"log/slog"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A one-word store name is left out of the store vocabulary, so only its owner form
// ("coilysiren's Ase'eed") is there. A message of only that name is its shelf (COI-5375).
var (
	// A summoning mention opens a message as <@id>, which splits into its id.
	snowflake      = regexp.MustCompile(`^\d{17,20}$`)
	possessiveName = regexp.MustCompile(`^.+?['\x{2019}]s\s+(\S+)$`)
	followUpWords  = map[string]bool{
		"what": true, "how": true, "about": true, "and": true, "then": true, "also": true,
		"ok": true, "okay": true, "so": true, "of": true, "the": true, "is": true,
	}
)

// bareNames are the one-token names behind the owner forms of a vocabulary. A token
// can still split into words ("Ase'eed" is ase, eed), so names compare as word lists.
func bareNames(entries []VocabEntry) []string {
	seen := map[string]bool{}
	var names []string
	for _, entry := range entries {
		match := possessiveName.FindStringSubmatch(strings.TrimSpace(entry.Name))
		if match == nil {
			continue
		}
		key := strings.Join(vocabWords(match[1]), " ")
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		names = append(names, match[1])
	}
	return names
}

// wholeMessageName is the bare name a message consists of, once a follow-up's
// opening words are set aside.
func wholeMessageName(words []string, entries []VocabEntry) (string, bool) {
	rest := words
	for len(rest) > 1 && (followUpWords[rest[0]] || snowflake.MatchString(rest[0])) {
		rest = rest[1:]
	}
	key := strings.Join(rest, " ")
	for _, name := range bareNames(entries) {
		if strings.Join(vocabWords(name), " ") == key {
			return name, true
		}
	}
	return "", false
}

// bareNameArg names a tool argument a message fills with a bare name.
type bareNameArg struct {
	server, tool, arg, value string
}

// bareNameHit finds the evidence argument of a cached tool that the whole message
// names. A word another argument's vocabulary also holds is that argument's.
func (a *Agent) bareNameHit(ctx context.Context, message string) (bareNameArg, bool) {
	if a.tools == nil {
		return bareNameArg{}, false
	}
	words := vocabWords(message)
	for _, listing := range a.tools.CachedTools() {
		for _, tool := range listing.Tools {
			if hit, ok := a.bareNameInTool(ctx, listing.Server, tool, words); ok {
				return hit, true
			}
		}
	}
	return bareNameArg{}, false
}

func (a *Agent) bareNameInTool(ctx context.Context, server string, tool *mcp.Tool, words []string) (bareNameArg, bool) {
	specs := toolArgSpecs(tool)
	for arg, spec := range specs {
		if !spec.Evidence {
			continue
		}
		entries, err := a.tools.Vocabulary(ctx, server, spec.Vocabulary)
		if err != nil {
			a.telemetry.Info(ctx, "tool.evidence.vocab_failed",
				slog.String("server", server), slog.String("error", err.Error()))
			continue
		}
		name, ok := wholeMessageName(words, entries)
		if !ok || a.otherArgNames(ctx, server, specs, arg, words) {
			continue
		}
		return bareNameArg{server: server, tool: tool.Name, arg: arg, value: name}, true
	}
	return bareNameArg{}, false
}

func (a *Agent) otherArgNames(ctx context.Context, server string, specs map[string]toolArgSpec, skip string, words []string) bool {
	for arg, spec := range specs {
		if arg == skip {
			continue
		}
		entries, err := a.tools.Vocabulary(ctx, server, spec.Vocabulary)
		if err != nil {
			continue
		}
		if _, _, found := matchVocabWords(words, entries, spec.Ignore); found != vocabNone {
			return true
		}
	}
	return false
}

// routeBareName makes a message that is only a bare name a sure pick of the tool
// that takes it, over whatever Jev answered (COI-5375: it answered 0).
func (a *Agent) routeBareName(ctx context.Context, decision *RouteDecision, message string) {
	hit, ok := a.bareNameHit(ctx, message)
	if !ok {
		return
	}
	a.telemetry.Info(ctx, "route.bare_name",
		slog.String("server", hit.server), slog.String("tool", hit.tool), slog.String("arg", hit.arg),
		slog.String("jev_tool", decision.Tool), slog.Float64("jev_prob", decision.ToolProb))
	decision.ToolServer, decision.Tool, decision.ToolProb = hit.server, hit.tool, 1
	decision.ToolRival, decision.ToolRivalProb = "", 0
	decision.ToolEvidence = true
	decision.clearFallback(RouteFamilyTool)
}

func (d *RouteDecision) clearFallback(family RouteFamily) { delete(d.Fallbacks, family) }
