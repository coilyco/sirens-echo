package community

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gopkg.in/yaml.v3"
)

// A widget is one channel message this service keeps current by editing it.
// No model is involved. See docs/sirens-echo-seed.md.

const widgetsSchema = "coilyco-harness.widgets.v1"

var widgetName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Widget is one entry of the deployment-owned widgets file.
type Widget struct {
	// Name marks the message in the channel, so renaming one posts a new message.
	Name string `yaml:"name"`
	// Channel is a channel name or a numeric id. A name is looked up on each
	// refresh until it resolves, so the channel may be created after rollout.
	Channel string        `yaml:"channel"`
	Every   string        `yaml:"every"`
	Title   string        `yaml:"title"`
	URL     string        `yaml:"url"`
	Image   string        `yaml:"image"`
	Source  *WidgetSource `yaml:"source"`
	Body    string        `yaml:"body"`
	Rows    *WidgetRows   `yaml:"rows"`
	// Action names a control the message carries: law-search.
	Action string `yaml:"action"`
	// Pin keeps the message pinned in its channel.
	Pin bool `yaml:"pin"`

	interval time.Duration
}

// WidgetSource is the one read that fills a widget: an MCP call (server, tool)
// or a GET of a JSON document (url), never both. The URL is file-only.
type WidgetSource struct {
	Server    string         `yaml:"server"`
	Tool      string         `yaml:"tool"`
	Arguments map[string]any `yaml:"arguments"`
	URL       string         `yaml:"url"`
}

// WidgetRows renders one line per element of a list in the tool's result.
type WidgetRows struct {
	Path  string `yaml:"path"`
	Limit int    `yaml:"limit"`
	Line  string `yaml:"line"`
}

// widgetComponents is the controls under the message, none for most widgets.
func widgetComponents(w Widget) []discordgo.MessageComponent {
	if build, known := widgetActions[w.Action]; known {
		return build()
	}
	return nil
}

// Interval is how often the widget is refreshed.
func (w Widget) Interval() time.Duration { return w.interval }

// LoadWidgets reads and validates the deployment's widgets: one file, or every
// *.yaml in a directory merged in file-name order. Names are unique across all.
func LoadWidgets(path string) ([]Widget, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("read widgets file: %w", err)
	}
	if !info.IsDir() {
		return loadWidgetsFile(path)
	}
	names, err := widgetFileNames(path)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("widgets directory %s holds no *.yaml file", path)
	}
	var merged []Widget
	owner := map[string]string{}
	for _, name := range names {
		widgets, err := loadWidgetsFile(filepath.Join(path, name))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		for _, widget := range widgets {
			if first, taken := owner[widget.Name]; taken {
				return nil, fmt.Errorf("widget name %q is used in %s and %s", widget.Name, first, name)
			}
			owner[widget.Name] = name
		}
		merged = append(merged, widgets...)
	}
	return merged, nil
}

// widgetFileNames lists a directory's *.yaml files in name order. A mounted
// ConfigMap keeps ..data beside its keys, so dot names go and a symlink is followed.
func widgetFileNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read widgets directory: %w", err)
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".yaml") {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("read widgets file %s: %w", name, err)
		}
		if !info.IsDir() {
			names = append(names, name)
		}
	}
	return names, nil
}

// RetiredMessage is one past message of this bot, named by channel and message
// id, that is deleted once at each start until the entry is removed from config.
type RetiredMessage struct {
	Channel string `yaml:"channel"`
	Message string `yaml:"message"`
}

type widgetsFile struct {
	Schema         string           `yaml:"schema"`
	Widgets        []Widget         `yaml:"widgets"`
	RetireMessages []RetiredMessage `yaml:"retire_messages"`
}

// LoadRetiredMessages returns every retire_messages entry from the widgets
// file or directory, in file-name order.
func LoadRetiredMessages(path string) ([]RetiredMessage, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("read widgets file: %w", err)
	}
	paths := []string{path}
	if info.IsDir() {
		names, err := widgetFileNames(path)
		if err != nil {
			return nil, err
		}
		paths = paths[:0]
		for _, name := range names {
			paths = append(paths, filepath.Join(path, name))
		}
	}
	var retired []RetiredMessage
	for _, file := range paths {
		parsed, err := readWidgetsFile(file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(file), err)
		}
		retired = append(retired, parsed.RetireMessages...)
	}
	return retired, nil
}

// loadWidgetsFile reads and validates one widgets file.
func loadWidgetsFile(path string) ([]Widget, error) {
	file, err := readWidgetsFile(path)
	return file.Widgets, err
}

func readWidgetsFile(path string) (widgetsFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return widgetsFile{}, fmt.Errorf("read widgets file: %w", err)
	}
	var file widgetsFile
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&file); err != nil {
		return widgetsFile{}, fmt.Errorf("parse widgets file: %w", err)
	}
	if file.Schema != widgetsSchema {
		return widgetsFile{}, fmt.Errorf("widgets file schema is %q, want %q", file.Schema, widgetsSchema)
	}
	for index, retired := range file.RetireMessages {
		if !discordSnowflake.MatchString(retired.Channel) || !discordSnowflake.MatchString(retired.Message) {
			return widgetsFile{}, fmt.Errorf("retire_messages entry %d needs numeric channel and message ids", index)
		}
	}
	seen := make(map[string]bool, len(file.Widgets))
	for index := range file.Widgets {
		widget := &file.Widgets[index]
		if err := widget.validate(); err != nil {
			return widgetsFile{}, fmt.Errorf("widget %d (%q): %w", index, widget.Name, err)
		}
		if seen[widget.Name] {
			return widgetsFile{}, fmt.Errorf("widget name %q is used twice", widget.Name)
		}
		seen[widget.Name] = true
	}
	return file, nil
}

func (w *Widget) validate() error {
	if !widgetName.MatchString(w.Name) {
		return fmt.Errorf("name must be lowercase letters, digits, and hyphens")
	}
	if strings.TrimSpace(w.Channel) == "" || strings.TrimSpace(w.Title) == "" {
		return fmt.Errorf("channel and title are required")
	}
	w.Channel = strings.TrimPrefix(strings.TrimSpace(w.Channel), "#")
	w.interval = widgetDefaultEvery
	if w.Every != "" {
		every, err := time.ParseDuration(w.Every)
		if err != nil {
			return fmt.Errorf("every: %w", err)
		}
		w.interval = every
	}
	// Discord caps edits to a message older than an hour, and a widget is one.
	if w.interval < widgetMinEvery {
		return fmt.Errorf("every %s is under the %s floor", w.interval, widgetMinEvery)
	}
	for field, value := range map[string]string{"url": w.URL, "image": w.Image} {
		if value != "" && !isHTTPURL(value) {
			return fmt.Errorf("%s must be an http or https URL", field)
		}
	}
	templated := w.Body != "" || w.Rows != nil
	if w.Image == "" && !templated {
		return fmt.Errorf("needs an image, a body, or rows")
	}
	// A body with no placeholders is fixed text and needs no source.
	if w.Source == nil && (w.Rows != nil || widgetPlaceholder.MatchString(w.Body)) {
		return fmt.Errorf("rows and body placeholders need a source")
	}
	if w.Source != nil && !templated {
		return fmt.Errorf("a source needs a body or rows")
	}
	if _, known := widgetActions[w.Action]; w.Action != "" && !known {
		return fmt.Errorf("action %q is not one of: %s", w.Action, lawBoardAction)
	}
	if w.Source != nil {
		if err := w.Source.validate(); err != nil {
			return err
		}
	}
	if w.Rows != nil {
		if w.Rows.Path == "" || w.Rows.Line == "" {
			return fmt.Errorf("rows need a path and a line")
		}
		if w.Rows.Limit <= 0 {
			w.Rows.Limit = widgetRowLimit
		}
	}
	return nil
}

func (s WidgetSource) validate() error {
	if s.URL == "" {
		if s.Server == "" || s.Tool == "" {
			return fmt.Errorf("source needs a server and a tool, or a url")
		}
		return nil
	}
	if s.Server != "" || s.Tool != "" || len(s.Arguments) > 0 {
		return fmt.Errorf("source takes a url or a server and a tool, not both")
	}
	if !isHTTPURL(s.URL) {
		return fmt.Errorf("source url must be an http or https URL")
	}
	return nil
}

func isHTTPURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}
