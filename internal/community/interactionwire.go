package community

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// The custom_id that routes a click to its widget, and the decode of a modal
// submit that discordgo v0.29.0 refuses (it has no Label type).

// customIDPattern keeps a custom_id splittable. A part holds no colon.
var customIDPart = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
var customIDRef = regexp.MustCompile(`^[A-Za-z0-9_.-]*$`)

// encodeCustomID builds w:<widget>:<step>:<ref>, at most 100 characters.
func encodeCustomID(widget, step, ref string) (string, error) {
	if !customIDPart.MatchString(widget) || !customIDPart.MatchString(step) {
		return "", fmt.Errorf("widget %q and step %q must be lowercase letters, digits, and dashes", widget, step)
	}
	if !customIDRef.MatchString(ref) {
		return "", fmt.Errorf("ref %q holds a character a custom_id cannot", ref)
	}
	id := "w:" + widget + ":" + step + ":" + ref
	if len(id) > modalLimits.CustomID {
		return "", fmt.Errorf("custom_id is %d characters, over %d, so the state belongs in a draft row", len(id), modalLimits.CustomID)
	}
	return id, nil
}

// decodeCustomID is the inverse. A custom_id this service did not write is not
// an error worth acting on, so it reports false.
func decodeCustomID(id string) (widget, step, ref string, ok bool) {
	parts := strings.SplitN(id, ":", 4)
	if len(parts) != 4 || parts[0] != "w" ||
		!customIDPart.MatchString(parts[1]) || !customIDPart.MatchString(parts[2]) ||
		!customIDRef.MatchString(parts[3]) {
		return "", "", "", false
	}
	return parts[1], parts[2], parts[3], true
}

// modalFile is one upload resolved by Discord. Its URL is on Discord's CDN and
// may expire, so the caller downloads at submit time.
type modalFile struct {
	ID          string `json:"id"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int    `json:"size"`
	URL         string `json:"url"`
}

// modalSubmit is what a submitted modal carries, flattened by custom_id so a
// handler never walks the Label nesting.
type modalSubmit struct {
	CustomID string
	Fields   map[string][]string
	Files    map[string][]modalFile
}

// Value returns the one value of a field, or empty when the field was left
// unset.
func (m modalSubmit) Value(customID string) string {
	if values := m.Fields[customID]; len(values) > 0 {
		return values[0]
	}
	return ""
}

type modalNode struct {
	Type       int               `json:"type"`
	CustomID   string            `json:"custom_id"`
	Value      json.RawMessage   `json:"value"`
	Values     []string          `json:"values"`
	Component  json.RawMessage   `json:"component"`
	Components []json.RawMessage `json:"components"`
}

// parseModalSubmit reads the data object of a modal-submit interaction.
func parseModalSubmit(data json.RawMessage) (modalSubmit, error) {
	var raw struct {
		CustomID   string            `json:"custom_id"`
		Components []json.RawMessage `json:"components"`
		Resolved   struct {
			Attachments map[string]modalFile `json:"attachments"`
		} `json:"resolved"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return modalSubmit{}, fmt.Errorf("modal submit data: %w", err)
	}
	submit := modalSubmit{
		CustomID: raw.CustomID,
		Fields:   map[string][]string{},
		Files:    map[string][]modalFile{},
	}
	var walk func(json.RawMessage, int) error
	walk = func(node json.RawMessage, depth int) error {
		if depth > 4 {
			return errors.New("modal components nest deeper than Discord allows")
		}
		var component modalNode
		if err := json.Unmarshal(node, &component); err != nil {
			return err
		}
		switch component.Type {
		case 1:
			for _, child := range component.Components {
				if err := walk(child, depth+1); err != nil {
					return err
				}
			}
		case 18:
			if len(component.Component) > 0 {
				return walk(component.Component, depth+1)
			}
		case 4, 21:
			var value *string
			if len(component.Value) > 0 {
				if err := json.Unmarshal(component.Value, &value); err != nil {
					return err
				}
			}
			if value != nil {
				submit.Fields[component.CustomID] = []string{*value}
			}
		case 3, 22:
			submit.Fields[component.CustomID] = component.Values
		case 23:
			submit.Fields[component.CustomID] = []string{strings.Trim(string(component.Value), `"`)}
		case 19:
			for _, id := range component.Values {
				if file, ok := raw.Resolved.Attachments[id]; ok {
					submit.Files[component.CustomID] = append(submit.Files[component.CustomID], file)
				}
			}
		}
		return nil
	}
	for _, node := range raw.Components {
		if err := walk(node, 0); err != nil {
			return modalSubmit{}, err
		}
	}
	return submit, nil
}

// decodeInteraction reads one queued or raw interaction. A modal submit keeps
// discordgo's header and takes its data from here.
func decodeInteraction(raw []byte) (*discordgo.InteractionCreate, *modalSubmit, error) {
	var interaction discordgo.Interaction
	err := json.Unmarshal(raw, &interaction)
	if interaction.Type == discordgo.InteractionModalSubmit && interaction.ID != "" {
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if decodeErr := json.Unmarshal(raw, &envelope); decodeErr != nil {
			return nil, nil, decodeErr
		}
		submit, parseErr := parseModalSubmit(envelope.Data)
		if parseErr != nil {
			return nil, nil, parseErr
		}
		return &discordgo.InteractionCreate{Interaction: &interaction}, &submit, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return &discordgo.InteractionCreate{Interaction: &interaction}, nil, nil
}

// rawModalSubmit reports the id and payload of a gateway event that is a modal
// submit, so intake can queue it whole.
func rawModalSubmit(event *discordgo.Event) (string, json.RawMessage, bool) {
	if event == nil || event.Type != "INTERACTION_CREATE" {
		return "", nil, false
	}
	var head struct {
		ID   string                    `json:"id"`
		Type discordgo.InteractionType `json:"type"`
	}
	if err := json.Unmarshal(event.RawData, &head); err != nil ||
		head.Type != discordgo.InteractionModalSubmit || head.ID == "" {
		return "", nil, false
	}
	return head.ID, event.RawData, true
}

// onRawEvent is the direct-mode counterpart: the gateway session answers a
// modal submit itself.
func (a *Agent) onRawEvent(session *discordgo.Session, event *discordgo.Event) {
	if _, raw, ok := rawModalSubmit(event); ok {
		created, submit, err := decodeInteraction(raw)
		if err != nil {
			return
		}
		a.onWidgetInteraction(session, created, submit)
	}
}
