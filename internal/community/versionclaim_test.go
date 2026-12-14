package community

import (
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestToolResultTextWithholdsBinaryParts(t *testing.T) {
	data := []byte(strings.Repeat("A", 20000))
	text, err := toolResultText(&mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: "took the screenshot"},
		&mcp.ImageContent{Data: data, MIMEType: "image/png"},
		&mcp.AudioContent{Data: data, MIMEType: "audio/wav"},
		&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{
			URI: "file:///a.pdf", MIMEType: "application/pdf", Blob: data,
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"took the screenshot", "image withheld", "audio withheld", "file withheld",
		`20000 bytes of "image/png"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
	if strings.Contains(text, "QUFB") || len(text) > 1000 {
		t.Errorf("binary bytes reached the text: %d bytes", len(text))
	}
}

func TestGroundingRefusesAnInventedVersion(t *testing.T) {
	read := func(result string) []ExecutedTool {
		return []ExecutedTool{{Name: "web__browser_snapshot", Result: result}}
	}
	for _, test := range []struct {
		name, reply, supplied string
		executed              []ExecutedTool
		refused               bool
	}{
		{"not in any source", "The latest is 1.52.0.", "", read("image withheld"), true},
		{"argument is not a source", "It is 1.52.0.", "", []ExecutedTool{
			{Name: "web__fetch", Arguments: `{"v":"1.52.0"}`, Result: "not found"},
		}, true},
		{"read from a result", "The latest is v1.63.0.", "", read("playwright 1.63.0"), false},
		{"member supplied it", "You are on 1.52.0.", "i run 1.52.0", read("nothing"), false},
		{"shortened form", "The server runs 0.12.0.", "", read("Eco 0.12.0.6-beta"), false},
		{"no tool called", "Python 3.12.1 added it.", "", nil, false},
		{"two parts", "It costs 4.50 and needs 3.11.", "", read("nothing"), false},
		{"dotted date", "Seen on 14.12.2026.", "", read("2026-12-14"), false},
		{"inside a link", "See https://example.com/v/9.9.9 for it.", "", read("x"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateGrounding(test.reply, test.supplied, test.executed...)
			var refusal checkRefusal
			got := errors.As(err, &refusal) && refusal.rule == replyCheckInventedVersion
			if got != test.refused {
				t.Fatalf("refused = %v, want %v (%v)", got, test.refused, err)
			}
		})
	}
}
