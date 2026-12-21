package community

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

// Widget rendering. Values come from a tool result and carry player-written
// names, so each is flattened and escaped. See docs/sirens-echo-seed.md.

const (
	widgetMarkerPrefix = "Live widget: "
	widgetNoRows       = "Nothing yet."
)

// ecoRichText is the game's own markup, which Discord would print literally.
var ecoRichText = regexp.MustCompile(`</?(color|style|icon|b|i|size|link)\b[^>]*>`)

var widgetMarkdown = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "~", `\~`, "|", `\|`, "[", `\[`, "]", `\]`,
)

func widgetMarker(name string) string { return widgetMarkerPrefix + name }

// renderWidget builds the embed. imageVersion changes when the image bytes do,
// which is what makes Discord fetch it again.
func renderWidget(widget Widget, payload any, imageVersion string) (*discordgo.MessageEmbed, error) {
	var args map[string]any
	if widget.Source != nil {
		args = widget.Source.Arguments
	}
	lines := []string{}
	if widget.Body != "" {
		body, err := fillWidgetTemplate(widget.Body, payload, args)
		if err != nil {
			return nil, err
		}
		lines = append(lines, strings.TrimSpace(body))
	}
	if widget.Rows != nil {
		rows, err := renderWidgetRows(*widget.Rows, payload, args)
		if err != nil {
			return nil, err
		}
		lines = append(lines, rows...)
	}
	embed := &discordgo.MessageEmbed{
		Title:       widget.Title,
		URL:         widget.URL,
		Description: joinWithinRunes(lines, widgetDescriptionRunes),
		Footer:      &discordgo.MessageEmbedFooter{Text: widgetMarker(widget.Name)},
	}
	if widget.Image != "" {
		versioned, err := url.Parse(widget.Image)
		if err != nil {
			return nil, fmt.Errorf("image URL: %w", err)
		}
		query := versioned.Query()
		query.Set("v", imageVersion)
		versioned.RawQuery = query.Encode()
		embed.Image = &discordgo.MessageEmbedImage{URL: versioned.String()}
	}
	return embed, nil
}

func renderWidgetRows(rows WidgetRows, payload any, args map[string]any) ([]string, error) {
	list, ok := resolveWidgetPath(rows.Path, payload, args).([]any)
	if !ok {
		return nil, fmt.Errorf("rows path %q is not a list", rows.Path)
	}
	if len(list) == 0 {
		return []string{widgetNoRows}, nil
	}
	if len(list) > rows.Limit {
		list = list[:rows.Limit]
	}
	lines := make([]string, 0, len(list))
	for _, element := range list {
		line, err := fillWidgetTemplate(rows.Line, element, args)
		if err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// fillWidgetTemplate fails on a missing value, so a changed tool shape keeps
// the last good message instead of publishing holes.
func fillWidgetTemplate(template string, payload any, args map[string]any) (string, error) {
	var missing []string
	filled := widgetPlaceholder.ReplaceAllStringFunc(template, func(match string) string {
		path := strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}")
		path, lines := strings.CutSuffix(path, widgetLinesFilter)
		value, ok := formatWidgetList(resolveWidgetPath(path, payload, args), listSeparator(lines))
		if !ok {
			missing = append(missing, path)
		}
		return value
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("tool result has no value at %s", strings.Join(missing, ", "))
	}
	return filled, nil
}

// resolveWidgetPath is resolveTemplatePath plus field projection: on a list, a
// non-index segment names that field of every element. One miss misses the path.
func resolveWidgetPath(path string, payload any, args map[string]any) any {
	segments := strings.Split(path, ".")
	var node any = payload
	if segments[0] == "args" {
		node, segments = args, segments[1:]
	}
	return walkWidgetPath(node, segments)
}

func walkWidgetPath(node any, segments []string) any {
	for position, segment := range segments {
		switch typed := node.(type) {
		case map[string]any:
			node = typed[segment]
		case []any:
			if index, err := strconv.Atoi(segment); err == nil {
				if index < 0 || index >= len(typed) {
					return nil
				}
				node = typed[index]
				continue
			}
			picked := make([]any, 0, len(typed))
			for _, element := range typed {
				value := walkWidgetPath(element, segments[position:])
				if value == nil {
					return nil
				}
				picked = append(picked, value)
			}
			return picked
		default:
			return nil
		}
	}
	return node
}

// widgetPlaceholder is a template field, with `|lines` to put a list one item per line.
var widgetPlaceholder = regexp.MustCompile(`\{\{([A-Za-z0-9_.]+(?:\|lines)?)\}\}`)

const widgetLinesFilter = "|lines"

func listSeparator(lines bool) string {
	if lines {
		return "\n"
	}
	return ", "
}

// formatWidgetValue is formatTemplateValue plus lists of scalars, escaped.
func formatWidgetValue(value any) (string, bool) {
	return formatWidgetList(value, ", ")
}

func formatWidgetList(value any, separator string) (string, bool) {
	if list, ok := value.([]any); ok {
		if len(list) == 0 {
			return "none", true
		}
		parts := make([]string, 0, len(list))
		for _, element := range list {
			part, ok := formatWidgetValue(element)
			if !ok {
				return "", false
			}
			parts = append(parts, part)
		}
		return strings.Join(parts, separator), true
	}
	text, ok := formatTemplateValue(value)
	if !ok {
		return "", false
	}
	flat := strings.Join(strings.Fields(ecoRichText.ReplaceAllString(text, "")), " ")
	return widgetMarkdown.Replace(flat), flat != ""
}

// joinWithinRunes keeps whole lines, so a cut never splits an escape.
func joinWithinRunes(lines []string, limit int) string {
	used, kept := 0, 0
	for _, line := range lines {
		next := used + utf8.RuneCountInString(line)
		if kept > 0 {
			next++
		}
		if next > limit {
			break
		}
		used, kept = next, kept+1
	}
	return strings.TrimSpace(strings.Join(lines[:kept], "\n"))
}

// widgetComponentsUnchanged compares the buttons by label and custom ID.
func widgetComponentsUnchanged(held, next []discordgo.MessageComponent) bool {
	return strings.Join(componentKeys(held), ",") == strings.Join(componentKeys(next), ",")
}

func componentKeys(components []discordgo.MessageComponent) []string {
	var keys []string
	for _, component := range components {
		switch c := component.(type) {
		case discordgo.ActionsRow:
			keys = append(keys, componentKeys(c.Components)...)
		case *discordgo.ActionsRow:
			keys = append(keys, componentKeys(c.Components)...)
		case discordgo.Button:
			keys = append(keys, c.CustomID+"|"+c.Label)
		case *discordgo.Button:
			keys = append(keys, c.CustomID+"|"+c.Label)
		}
	}
	return keys
}

// widgetUnchanged compares what Discord holds with what would be written.
func widgetUnchanged(held, next *discordgo.MessageEmbed) bool {
	image := func(embed *discordgo.MessageEmbed) string {
		if embed.Image == nil {
			return ""
		}
		return embed.Image.URL
	}
	return held.Title == next.Title && held.URL == next.URL &&
		held.Description == next.Description && image(held) == image(next)
}
