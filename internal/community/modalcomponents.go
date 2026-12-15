package community

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

// Modal components newer than discordgo v0.29.0 (Label, File Upload, Radio
// Group). Limits are Discord's, read 2026-12-15: docs/sirens-echo-content-widgets.md.

// modalLimits holds platform facts, not tuning, and is a composite literal so
// the knob test does not mistake them for deployment numbers.
var modalLimits = struct {
	Components, Title, Label, Description, TextMax, CustomID int
	SelectOptions, RadioMin, RadioMax, Files                 int
}{
	Components: 5, Title: 45, Label: 45, Description: 100, TextMax: 4000, CustomID: 100,
	SelectOptions: 25, RadioMin: 2, RadioMax: 10, Files: 10,
}

var modalType = struct {
	Label, FileUpload, RadioGroup discordgo.ComponentType
}{18, 19, 21}

// modalInput is a component that may sit inside a Label.
type modalInput interface {
	discordgo.MessageComponent
	customID() string
	validate() error
}

func checkCustomID(id string) error {
	if n := utf8.RuneCountInString(id); n < 1 || n > modalLimits.CustomID {
		return fmt.Errorf("custom_id %q must be 1 to %d characters", id, modalLimits.CustomID)
	}
	return nil
}

// modalText is a Text Input inside a Label, so it carries no label of its own.
type modalText struct {
	CustomID    string
	Paragraph   bool
	Placeholder string
	Value       string
	Optional    bool
	MinLength   int
	MaxLength   int
}

func (modalText) Type() discordgo.ComponentType { return discordgo.TextInputComponent }
func (m modalText) customID() string            { return m.CustomID }

func (m modalText) validate() error {
	if err := checkCustomID(m.CustomID); err != nil {
		return err
	}
	if m.MaxLength > modalLimits.TextMax || m.MinLength < 0 ||
		(m.MaxLength > 0 && m.MinLength > m.MaxLength) {
		return fmt.Errorf("text input %s has length bounds %d to %d outside 0 to %d",
			m.CustomID, m.MinLength, m.MaxLength, modalLimits.TextMax)
	}
	return nil
}

func (m modalText) MarshalJSON() ([]byte, error) {
	style := discordgo.TextInputShort
	if m.Paragraph {
		style = discordgo.TextInputParagraph
	}
	return json.Marshal(struct {
		Type        discordgo.ComponentType  `json:"type"`
		CustomID    string                   `json:"custom_id"`
		Style       discordgo.TextInputStyle `json:"style"`
		Placeholder string                   `json:"placeholder,omitempty"`
		Value       string                   `json:"value,omitempty"`
		Required    bool                     `json:"required"`
		MinLength   int                      `json:"min_length,omitempty"`
		MaxLength   int                      `json:"max_length,omitempty"`
	}{m.Type(), m.CustomID, style, m.Placeholder, m.Value, !m.Optional, m.MinLength, m.MaxLength})
}

// modalSelect is a String Select inside a Label.
type modalSelect struct {
	CustomID    string
	Placeholder string
	Options     []discordgo.SelectMenuOption
	Optional    bool
}

func (modalSelect) Type() discordgo.ComponentType { return discordgo.SelectMenuComponent }
func (m modalSelect) customID() string            { return m.CustomID }

func (m modalSelect) validate() error {
	if err := checkCustomID(m.CustomID); err != nil {
		return err
	}
	if n := len(m.Options); n < 1 || n > modalLimits.SelectOptions {
		return fmt.Errorf("select %s has %d options, want 1 to %d (use autocomplete beyond that)",
			m.CustomID, n, modalLimits.SelectOptions)
	}
	return nil
}

func (m modalSelect) MarshalJSON() ([]byte, error) {
	minValues := 1
	if m.Optional {
		minValues = 0
	}
	return json.Marshal(struct {
		Type        discordgo.ComponentType      `json:"type"`
		CustomID    string                       `json:"custom_id"`
		Placeholder string                       `json:"placeholder,omitempty"`
		Options     []discordgo.SelectMenuOption `json:"options"`
		MinValues   int                          `json:"min_values"`
		MaxValues   int                          `json:"max_values"`
		Required    bool                         `json:"required"`
	}{m.Type(), m.CustomID, m.Placeholder, m.Options, minValues, 1, !m.Optional})
}

// modalChoice is one Radio Group option.
type modalChoice struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// modalRadio is a Radio Group inside a Label.
type modalRadio struct {
	CustomID string
	Options  []modalChoice
	Optional bool
}

func (modalRadio) Type() discordgo.ComponentType { return modalType.RadioGroup }
func (m modalRadio) customID() string            { return m.CustomID }

func (m modalRadio) validate() error {
	if err := checkCustomID(m.CustomID); err != nil {
		return err
	}
	if n := len(m.Options); n < modalLimits.RadioMin || n > modalLimits.RadioMax {
		return fmt.Errorf("radio group %s has %d options, want %d to %d",
			m.CustomID, n, modalLimits.RadioMin, modalLimits.RadioMax)
	}
	return nil
}

func (m modalRadio) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Type     discordgo.ComponentType `json:"type"`
		CustomID string                  `json:"custom_id"`
		Options  []modalChoice           `json:"options"`
		Required bool                    `json:"required"`
	}{m.Type(), m.CustomID, m.Options, !m.Optional})
}

// modalFileUpload takes images through Discord itself, so a player never leaves
// it. The bytes arrive later as a CDN address in the submit's resolved data.
type modalFileUpload struct {
	CustomID  string
	MaxFiles  int
	Optional  bool
	FileTypes []string
}

func (modalFileUpload) Type() discordgo.ComponentType { return modalType.FileUpload }
func (m modalFileUpload) customID() string            { return m.CustomID }

func (m modalFileUpload) validate() error {
	if err := checkCustomID(m.CustomID); err != nil {
		return err
	}
	if m.MaxFiles < 1 || m.MaxFiles > modalLimits.Files {
		return fmt.Errorf("file upload %s allows %d files, want 1 to %d",
			m.CustomID, m.MaxFiles, modalLimits.Files)
	}
	if len(m.FileTypes) > modalLimits.Files {
		return fmt.Errorf("file upload %s names %d file types, want at most %d",
			m.CustomID, len(m.FileTypes), modalLimits.Files)
	}
	return nil
}

func (m modalFileUpload) MarshalJSON() ([]byte, error) {
	minValues := 1
	if m.Optional {
		minValues = 0
	}
	return json.Marshal(struct {
		Type      discordgo.ComponentType `json:"type"`
		CustomID  string                  `json:"custom_id"`
		MinValues int                     `json:"min_values"`
		MaxValues int                     `json:"max_values"`
		Required  bool                    `json:"required"`
		FileTypes []string                `json:"file_types,omitempty"`
	}{m.Type(), m.CustomID, minValues, m.MaxFiles, !m.Optional, m.FileTypes})
}

// modalField is one Label and the single input it wraps.
type modalField struct {
	Label       string
	Description string
	Input       modalInput
}

type modalLabel struct {
	modalField
}

func (modalLabel) Type() discordgo.ComponentType { return modalType.Label }

func (l modalLabel) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Type        discordgo.ComponentType    `json:"type"`
		Label       string                     `json:"label"`
		Description string                     `json:"description,omitempty"`
		Component   discordgo.MessageComponent `json:"component"`
	}{l.Type(), l.Label, l.Description, l.Input})
}

// newModal checks Discord's limits before anything is sent, because a refused
// modal answers the player with nothing and costs the three-second window.
func newModal(customID, title string, fields ...modalField) (*discordgo.InteractionResponseData, error) {
	if err := checkCustomID(customID); err != nil {
		return nil, err
	}
	if n := utf8.RuneCountInString(title); n < 1 || n > modalLimits.Title {
		return nil, fmt.Errorf("modal title must be 1 to %d characters", modalLimits.Title)
	}
	if n := len(fields); n < 1 || n > modalLimits.Components {
		return nil, fmt.Errorf("a modal holds 1 to %d components, got %d (take a second step on a button)",
			modalLimits.Components, n)
	}
	seen := make(map[string]bool, len(fields))
	components := make([]discordgo.MessageComponent, 0, len(fields))
	for _, field := range fields {
		if n := utf8.RuneCountInString(field.Label); n < 1 || n > modalLimits.Label {
			return nil, fmt.Errorf("label %q must be 1 to %d characters", field.Label, modalLimits.Label)
		}
		if utf8.RuneCountInString(field.Description) > modalLimits.Description {
			return nil, fmt.Errorf("description of %q is over %d characters", field.Label, modalLimits.Description)
		}
		if field.Input == nil {
			return nil, fmt.Errorf("label %q wraps nothing", field.Label)
		}
		if err := field.Input.validate(); err != nil {
			return nil, err
		}
		if seen[field.Input.customID()] {
			return nil, fmt.Errorf("custom_id %q is used twice", field.Input.customID())
		}
		seen[field.Input.customID()] = true
		components = append(components, modalLabel{field})
	}
	return &discordgo.InteractionResponseData{CustomID: customID, Title: title, Components: components}, nil
}
