package community

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// A PreventGuard repeal alert follows its line with the law's text and the rule it
// broke, none of it from a model. See docs/sirens-echo-message-post.md.

// repealLine is the exact line the Eco mod posts, reason and all. A line that
// does not match is an ordinary message and posts as it always did.
var repealLine = regexp.MustCompile(
	`^PreventGuard repealed law \*\*(.+)\*\* in (.+): ` +
		`(?:Prevent on (\S+)|(Prevent without a 'not on own property' condition))$`)

// protectedActions is the mod's own list, as the game shows the names.
const protectedActions = "Open Action, Open Door, Mount Action, Trade Action, Item Crafted Action or Work Order Action"

// speciesCeilingCap is the mod's SpeciesCeilingCap, mirrored behind the flag.
const speciesCeilingCap = 50

var (
	preventEffect   = regexp.MustCompile(`(?mi)^\s*(?:then|and|else)?\s*Prevent\b`)
	negatedOwnerRef = regexp.MustCompile(`(?i)\bnot\b[^\n]*\b(?:owned|owner)\b`)
	onEventLine     = regexp.MustCompile(`(?m)^On event (.+?)(?:\s+(?:if|where)\b.*)?$`)
	pollutionEvent  = regexp.MustCompile(`^(?:Pollute Air|Produce Garbage)$`)
	claimEvent      = regexp.MustCompile(`^(?:Pollute Air|Produce Garbage|Claim Or Unclaim Property)$`)
	harvestEvent    = regexp.MustCompile(`^Harvest Or Hunt$`)
	eventHeader     = regexp.MustCompile(`(?i)^\s*(?:on|or) event\b`)
	ifLine          = regexp.MustCompile(`(?i)^\s*if\s+(.+)$`)
	ifTail          = regexp.MustCompile(`(?i)\sif\s+(.+)$`)
	andLine         = regexp.MustCompile(`(?i)^\s*and\s+(.+)$`)
	orLine          = regexp.MustCompile(`(?i)^\s*or\s+(.+)$`)
	thenLine        = regexp.MustCompile(`(?i)^\s*then\b`)
	claimRequired   = regexp.MustCompile(`(?i)^(?:claiming land|on unowned land)\.?$`)
	elseLine        = regexp.MustCompile(`(?mi)^\s*(?:(?:if|then)\s+)?else\b`)
	speciesCeiling  = regexp.MustCompile(
		`(?i)\bpopulation of (?:\S+\s+)*?species\s+(?:is\s+)?(?:<=?|less than(?:\s+or equal to)?)\s+(\d+(?:\.\d+)?)\b`)
	fenceRun = regexp.MustCompile("`{3,}")
)

type repealAlert struct {
	law string
	// trigger is the action a rule 1 repeal names, empty for rule 2.
	trigger string
}

func parseRepealAlert(content string) (repealAlert, bool) {
	found := repealLine.FindStringSubmatch(strings.TrimSpace(content))
	if found == nil {
		return repealAlert{}, false
	}
	return repealAlert{law: found[1], trigger: found[3]}, true
}

type lawSection struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

type lawMatch struct {
	ID       int64        `json:"id"`
	Name     string       `json:"name"`
	Creator  string       `json:"creator"`
	Text     string       `json:"text"`
	Sections []lawSection `json:"sections"`
}

type lawTextResponse struct {
	MatchCount int        `json:"matchCount"`
	Matches    []lawMatch `json:"matches"`
}

var errLawNotFound = errors.New("no repealed law of that name is listed")

// fetchRepealedLaw reads the newest Removed law of that name from eco-app, which
// reads Eco's web API. Nothing here touches the game server.
func (a *Agent) fetchRepealedLaw(ctx context.Context, name string) (lawTextResponse, error) {
	var out lawTextResponse
	query := url.Values{"name": {name}, "state": {"Removed"}}
	endpoint := strings.TrimRight(a.cfg.LawTextURL, "/") + "/preview/law.json?" + query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return out, err
	}
	response, err := (&http.Client{Timeout: lawTextTimeout}).Do(request)
	if err != nil {
		return out, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return out, fmt.Errorf("law text read answered %d", response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&out); err != nil {
		return out, fmt.Errorf("law text read: %w", err)
	}
	if len(out.Matches) == 0 {
		return out, errLawNotFound
	}
	return out, nil
}

// postRepealDetail runs detached after the alert is out, so a slow read never
// delays or loses it. The mod waits ten seconds on its post.
func (a *Agent) postRepealDetail(channelID, slug string, alert repealAlert) {
	defer a.background.Done()
	ctx, cancel := context.WithTimeout(context.Background(), 4*lawTextTimeout)
	defer cancel()
	if a.writeBlocked(ctx, channelID, "repeal.detail") {
		return
	}
	var law *lawTextResponse
	read, err := a.fetchRepealedLaw(ctx, alert.law)
	if err == nil {
		law = &read
	}
	for _, content := range repealDetail(alert, law, err, discordReplyLimit, a.cfg.PreventGuardExemptions) {
		_, sendErr := a.session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
			Content:         content,
			AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
		}, discordgo.WithContext(ctx))
		if sendErr != nil {
			a.telemetry.Error(ctx, "http.message.repeal_detail_failed",
				slog.String("channel", slug), slog.String("error", sendErr.Error()))
			return
		}
	}
}

// repealDetail is every follow-up in order. law is nil when unread, and the rule
// and fix still follow, since they come from the reason alone.
func repealDetail(alert repealAlert, law *lawTextResponse, readErr error, limit int, exemptions bool) []string {
	var messages []string
	var sections []lawSection
	if law != nil {
		best := law.Matches[0]
		sections = best.Sections
		head := fmt.Sprintf("**Full text of %s** (law %d by %s)", best.Name, best.ID, best.Creator)
		if law.MatchCount > 1 {
			head += fmt.Sprintf(". %d repealed laws share this name, this is the newest.", law.MatchCount)
		}
		messages = append(messages, head)
		messages = append(messages, fencedChunks(best.Text, limit)...)
	} else {
		messages = append(messages, "**Law text unavailable.** Echo could not read it back: "+readErr.Error()+".")
	}
	return append(messages, ruleBroken(alert, sections, exemptions), howToFix(alert, exemptions))
}

// fencedChunks wraps text in code fences so tags, links and markdown in a
// player's law stay inert, split on line breaks so no message passes limit.
func fencedChunks(text string, limit int) []string {
	const fence = "```\n"
	room := limit - 2*len([]rune(fence)) - 1
	text = fenceRun.ReplaceAllString(text, "'''")
	var chunks []string
	var current []rune
	flush := func() {
		if len(current) > 0 {
			chunks = append(chunks, fence+strings.TrimRight(string(current), "\n")+"\n```")
			current = nil
		}
	}
	for _, line := range strings.SplitAfter(text, "\n") {
		runes := []rune(line)
		for len(runes) > room {
			flush()
			current = runes[:room]
			runes = runes[room:]
			flush()
		}
		if len(current)+len(runes) > room {
			flush()
		}
		current = append(current, runes...)
	}
	flush()
	return chunks
}

func sectionLabel(index int, section lawSection) string {
	if section.Title == "" {
		return fmt.Sprintf("part %d", index+1)
	}
	return fmt.Sprintf("%q", section.Title)
}

func joinLabels(labels []string) string {
	switch len(labels) {
	case 0:
		return ""
	case 1:
		return labels[0]
	}
	return strings.Join(labels[:len(labels)-1], ", ") + " and " + labels[len(labels)-1]
}

func squash(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), ""))
}

// ruleBroken reads the rendered text where the mod judges the object tree, so a
// section it cannot place is said so rather than guessed at.
func ruleBroken(alert repealAlert, sections []lawSection, exemptions bool) string {
	if alert.trigger != "" {
		return ruleOneBroken(alert, sections)
	}
	var flagged, anyPrevent []string
	for index, section := range sections {
		if !preventEffect.MatchString(section.Text) || exemptSection(section.Text, exemptions) {
			continue
		}
		label := sectionLabel(index, section)
		anyPrevent = append(anyPrevent, label)
		if !negatedOwnerRef.MatchString(section.Text) {
			flagged = append(flagged, label)
		}
	}
	const rule = "a Prevent outside a pollution-only section must sit in an if-block whose " +
		"conditions negate an ownership check"
	switch {
	case len(flagged) > 0:
		return fmt.Sprintf("**Rule broken:** %s has a Prevent with no \"not\" condition on ownership, "+
			"and %s.", joinLabels(flagged), rule)
	case len(anyPrevent) > 0:
		return fmt.Sprintf("**Rule broken:** %s, and I could not place which part from the text. "+
			"A Prevent appears in %s.", rule, joinLabels(anyPrevent))
	}
	return "**Rule broken:** " + rule + ", and I could not place which part from the text."
}

func ruleOneBroken(alert repealAlert, sections []lawSection) string {
	want := squash(alert.trigger)
	var hit []string
	for index, section := range sections {
		if !preventEffect.MatchString(section.Text) {
			continue
		}
		for _, event := range onEventLine.FindAllStringSubmatch(section.Text, -1) {
			if strings.Contains(squash(event[1]), want) {
				hit = append(hit, sectionLabel(index, section))
				break
			}
		}
	}
	rule := fmt.Sprintf("a Prevent may never trigger on %s", protectedActions)
	if len(hit) == 0 {
		return fmt.Sprintf("**Rule broken:** %s, and a section triggers it on %s, which I could not place "+
			"from the text.", rule, alert.trigger)
	}
	return fmt.Sprintf("**Rule broken:** %s prevents the %s action, and %s.", joinLabels(hit), alert.trigger, rule)
}

// onlyPollution mirrors the mod's exemption: every trigger in the section is
// air pollution or garbage. A section with no event line is not exempt.
func onlyPollution(text string) bool { return onlyEvents(text, pollutionEvent) }

func onlyEvents(text string, allowed *regexp.Regexp) bool {
	events := onEventLine.FindAllStringSubmatch(text, -1)
	for _, event := range events {
		if !allowed.MatchString(strings.TrimSpace(event[1])) {
			return false
		}
	}
	return len(events) > 0
}

// exemptSection leaves a section out of the rule-broken list. The newer exemptions
// wait on the flag, and a claim section needs a land line (COI-5203).
func exemptSection(text string, exemptions bool) bool {
	if onlyPollution(text) {
		return true
	}
	return exemptions && (onlyEvents(text, claimEvent) && claimLandRequired(text) || endangeredSpecies(text))
}

// claimLandRequired mirrors the mod's claim exemption: every Prevent sits in a then
// branch whose If has Claiming Land or On Unowned Land as a line of its own.
func claimLandRequired(text string) bool {
	type block struct {
		conds                []string
		then, prevent, anyOf bool
	}
	var blocks []*block
	var cur *block
	open := func() {
		if cur == nil || cur.then {
			cur = &block{}
			blocks = append(blocks, cur)
		}
	}
	inElse := false
	for _, line := range strings.Split(text, "\n") {
		if elseLine.MatchString(line) {
			inElse = true
		}
		if inElse {
			if preventEffect.MatchString(line) {
				return false
			}
			continue
		}
		switch {
		case eventHeader.MatchString(line):
			open()
			if m := ifTail.FindStringSubmatch(line); m != nil {
				cur.conds = append(cur.conds, m[1])
			}
		case ifLine.MatchString(line):
			open()
			cur.conds = append(cur.conds, ifLine.FindStringSubmatch(line)[1])
		case cur != nil && !cur.then && orLine.MatchString(line):
			cur.anyOf = true
		case cur != nil && !cur.then && andLine.MatchString(line):
			cur.conds = append(cur.conds, andLine.FindStringSubmatch(line)[1])
		case thenLine.MatchString(line):
			if cur == nil {
				open()
			}
			cur.then = true
			cur.prevent = cur.prevent || preventEffect.MatchString(line)
		case cur != nil && cur.then && preventEffect.MatchString(line):
			cur.prevent = true
		}
	}
	found := false
	for _, b := range blocks {
		if !b.prevent {
			continue
		}
		found = true
		if b.anyOf || !slices.ContainsFunc(b.conds, func(c string) bool { return claimRequired.MatchString(strings.TrimSpace(c)) }) {
			return false
		}
	}
	return found
}

// endangeredSpecies mirrors the mod's species exemption: Harvest Or Hunt alone, a
// population ceiling at or under the cap, outside an else branch.
func endangeredSpecies(text string) bool {
	if !onlyEvents(text, harvestEvent) || elseLine.MatchString(text) {
		return false
	}
	for _, found := range speciesCeiling.FindAllStringSubmatch(text, -1) {
		if ceiling, err := strconv.ParseFloat(found[1], 64); err == nil && ceiling <= speciesCeilingCap {
			return true
		}
	}
	return false
}

// Eco keeps a repealed law registered under its name (COI-5366), so it is refused.
const proposeAgain = " Then propose the law again under a new name, because a repealed law keeps its old one."

func howToFix(alert repealAlert, exemptions bool) string {
	if alert.trigger != "" {
		return "**How to fix:** take the Prevent out of that section, or trigger it on an action outside " +
			protectedActions + "." + proposeAgain
	}
	text := "**How to fix:** wrap each such Prevent in an if-block whose condition is `Not(Is On Owned Deed)`, " +
		"so it never applies on the actor's own property. `Not(Is Owner)` passes too. If the Prevent sits in " +
		"the else branch, put the ownership check there without the Not instead. A section triggered only by " +
		"Pollute Air or Produce Garbage needs none."
	if exemptions {
		text += " A section triggered only by Claim Or Unclaim Property needs none when its Prevent also " +
			"requires Claiming Land or On Unowned Land, alone or in an All set. A district check beside it " +
			"is fine, but a district alone does not count. A section triggered only by Harvest Or Hunt needs none " +
			fmt.Sprintf("when its Prevent only fires while Population of Species is less than or equal to %d or "+
				"fewer, alone or in an All set, so protecting the last of a species reaches private land.", speciesCeilingCap)
	}
	return text + proposeAgain
}
