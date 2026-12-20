package community

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// The model half of /law find: query expansion at search time and the summary
// and phrases written once per law. docs/sirens-echo-law-widget.md.

// lawNotesActor is the audit actor for notes written by the model.
const lawNotesActor = "law-notes"

// lawChat is one system and user message to the chat route, no tools, and the
// reply text. A seam so tests need no network.
type lawChat interface {
	Chat(ctx context.Context, system, user string) (string, error)
}

// proxyLawChat sends the call through the same Agent Proxy route and key the
// bot's own turns use, so there is no second route to configure.
type proxyLawChat struct{ client ProxyClient }

// NewLawChat builds the chat call from the process environment, for the seed
// verb. A bot reads the same three variables through its Config.
func NewLawChat() (lawChat, error) {
	cfg := Config{
		AgentProxyURL:    valueOrDefault(os.Getenv("AGENT_PROXY_URL"), DefaultAgentProxyURL),
		AgentProxyAPIKey: strings.TrimSpace(os.Getenv("AGENT_PROXY_API_KEY")),
		AgentProxyModel:  strings.TrimSpace(os.Getenv("AGENT_PROXY_MODEL")),
	}
	if cfg.AgentProxyModel == "" {
		return nil, errors.New("AGENT_PROXY_MODEL names no chat route")
	}
	return newProxyLawChat(cfg, nil, nil), nil
}

func newProxyLawChat(cfg Config, httpClient *http.Client, telemetry *Telemetry) proxyLawChat {
	return proxyLawChat{client: ProxyClient{
		BaseURL:     cfg.AgentProxyURL,
		APIKey:      cfg.AgentProxyAPIKey,
		Model:       cfg.AgentProxyModel,
		AuditRole:   cfg.Definition.AuditRole,
		Attribution: cfg.Definition.Identity,
		Harness:     deploymentHarness(cfg),
		Origin:      cfg.AgentOrigin,
		HTTPClient:  httpClient,
		Telemetry:   telemetry,
	}}
}

func (p proxyLawChat) Chat(ctx context.Context, system, user string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, lawModelTimeout)
	defer cancel()
	requestID := fmt.Sprintf("law-%x", time.Now().UnixNano())
	choice, err := p.client.completeWithRetry(ctx, chatRequest{
		Model: p.client.Model,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Stream:      true,
		Temperature: 0,
		MaxTokens:   lawModelTokens,
		Metadata:    chatMetadata{RequestID: requestID, Role: p.client.AuditRole, Seat: p.client.Attribution},
	}, requestID, 1)
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(choice.Message.Content.Text)
	if text == "" {
		return "", errors.New("the chat route returned no text")
	}
	return text, nil
}

// jsonBlock cuts the first JSON value of the given opening and closing
// bytes out of a reply, which a model may wrap in a code fence or a sentence.
func jsonBlock(reply string, open, closing byte) string {
	start, end := strings.IndexByte(reply, open), strings.LastIndexByte(reply, closing)
	if start < 0 || end <= start {
		return ""
	}
	return reply[start : end+1]
}

// proxyLawExpander is the lawQueryExpander the bot ships. Its words only feed
// the search terms, so a wrong answer widens a search and nothing else.
type proxyLawExpander struct{ chat lawChat }

const lawExpandSystem = "You help players of the game Eco find a law in a collection. " +
	"Given what a player typed, list other words and short phrases the law's text, its " +
	"title or the law editor might use for the same idea. Answer with a JSON array of at " +
	"most 8 short strings and nothing else."

func (e proxyLawExpander) Expand(ctx context.Context, query string) ([]string, error) {
	reply, err := e.chat.Chat(ctx, lawExpandSystem, query)
	if err != nil {
		return nil, err
	}
	var terms []string
	if err := json.Unmarshal([]byte(jsonBlock(reply, '[', ']')), &terms); err != nil {
		return nil, fmt.Errorf("the expansion was not a list of words: %w", err)
	}
	out := make([]string, 0, len(terms))
	for _, term := range terms {
		if term = strings.TrimSpace(term); term != "" && len(out) < 8 {
			out = append(out, truncateRunes(term, 60))
		}
	}
	return out, nil
}

// lawNotes is what the model writes once per law.
type lawNotes struct {
	Summary string   `json:"summary"`
	Phrases []string `json:"phrases"`
}

const lawNotesSystem = "You write search notes for one law from the game Eco, for players who do " +
	"not know the law editor's words. Answer with one JSON object and nothing else: " +
	`{"summary": at most 300 characters in plain player words saying what the law does, ` +
	`"phrases": at most 10 short phrases a player might type to find it}.`

// lawNotesKey names the text the notes were written from, so an edited law is
// written again and an untouched one never is.
func lawNotesKey(entry ContentEntry) string {
	sum := sha256.Sum256([]byte(entry.Title + "\n" + entry.Body))
	return hex.EncodeToString(sum[:8])
}

// lawNotesStale reports a law whose notes are missing or were written from
// other text.
func lawNotesStale(entry ContentEntry) bool {
	if entry.Fields[lawNotesByStaff] == "true" {
		return false
	}
	return entry.Fields["ai_notes_for"] != lawNotesKey(entry)
}

func writeLawNotes(ctx context.Context, chat lawChat, entry ContentEntry) (lawNotes, error) {
	prompt := "Title: " + entry.Title + "\nKinds: " + entry.Fields["kinds"] + entry.Fields["kind"] +
		"\nWhat it does: " + entry.Fields["effect"] + "\nLaw text:\n" + truncateRunes(entry.Body, 1500)
	reply, err := chat.Chat(ctx, lawNotesSystem, prompt)
	if err != nil {
		return lawNotes{}, err
	}
	var notes lawNotes
	if err := json.Unmarshal([]byte(jsonBlock(reply, '{', '}')), &notes); err != nil {
		return lawNotes{}, fmt.Errorf("the notes were not a JSON object: %w", err)
	}
	notes.Summary = truncateRunes(strings.TrimSpace(notes.Summary), 300)
	notes.Phrases = capPhrases(notes.Phrases)
	if notes.Summary == "" && len(notes.Phrases) == 0 {
		return lawNotes{}, errors.New("the notes were empty")
	}
	return notes, nil
}

// capPhrases trims, drops blanks, and bounds a phrase list.
func capPhrases(raw []string) []string {
	phrases := make([]string, 0, len(raw))
	for _, phrase := range raw {
		if phrase = strings.TrimSpace(phrase); phrase != "" && len(phrases) < 10 {
			phrases = append(phrases, truncateRunes(phrase, 60))
		}
	}
	return phrases
}

// setLawNotes stores notes beside the catalog's own phrases and summary, which
// a re-seed keeps replacing while it leaves these alone.
func setLawNotes(entry *ContentEntry, notes lawNotes) {
	// Checked at write time too: staff can save while the model call is in flight.
	if entry.Fields[lawNotesByStaff] == "true" {
		return
	}
	if entry.Fields == nil {
		entry.Fields = map[string]string{}
	}
	entry.Fields["ai_summary"] = notes.Summary
	entry.Fields["ai_phrases"] = strings.Join(notes.Phrases, "\n")
	entry.Fields["ai_notes_for"] = lawNotesKey(*entry)
}

// NotesReport counts what a notes run did.
type NotesReport struct {
	Written, Current int
	// Failed names each law the model call or the store refused, with why.
	Failed []string
}

// AddLawNotes writes notes for every law without current ones. A dry run counts
// them and makes no model call. One failed law never stops the rest.
func AddLawNotes(ctx context.Context, store ContentStore, chat lawChat, write bool) (NotesReport, error) {
	var report NotesReport
	after := ""
	for {
		page, err := store.List(ctx, ContentFilter{Type: lawType, After: after, Limit: 100})
		if err != nil {
			return report, err
		}
		if len(page) == 0 {
			return report, nil
		}
		for _, entry := range page {
			after = entry.ID
			if !lawNotesStale(entry) {
				report.Current++
				continue
			}
			if !write {
				report.Written++
				continue
			}
			notes, err := writeLawNotes(ctx, chat, entry)
			if err == nil {
				_, err = store.Update(ctx, entry.ID, lawNotesActor, func(e *ContentEntry) error {
					setLawNotes(e, notes)
					return nil
				})
			}
			if err != nil {
				report.Failed = append(report.Failed, entry.ExternalKey+" "+entry.ID+": "+err.Error())
				continue
			}
			report.Written++
		}
	}
}

// noteNewLaw writes notes for a law a player just saved. It fails open: the law
// is stored and findable by its own words whether or not the model answers.
func noteNewLaw(ctx context.Context, store ContentStore, chat lawChat, entry ContentEntry) error {
	if !lawNotesStale(entry) {
		return nil
	}
	notes, err := writeLawNotes(ctx, chat, entry)
	if err != nil {
		return err
	}
	_, err = store.Update(ctx, entry.ID, lawNotesActor, func(e *ContentEntry) error {
		setLawNotes(e, notes)
		return nil
	})
	return err
}
