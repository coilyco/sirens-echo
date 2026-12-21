package community

import (
	"context"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// A catalog law's card picture comes from a URL the deployment names.

const cardTemplate = "https://cards.test/laws/{key}.png"

func TestTheCardTemplateNeedsOneKeyAndAWebAddress(t *testing.T) {
	t.Parallel()
	for raw, ok := range map[string]bool{
		"":                                   true,
		"  " + cardTemplate + " ":            true,
		"https://cards.test/og?key={key}":    true,
		"https://cards.test/laws/key.png":    false,
		"https://cards.test/{key}/{key}.png": false,
		"ftp://cards.test/{key}.png":         false,
		"/laws/{key}.png":                    false,
	} {
		got, err := parseLawCardURL(raw)
		if (err == nil) != ok {
			t.Errorf("%q: err = %v, want ok %v", raw, err, ok)
		}
		if ok && got != strings.TrimSpace(raw) {
			t.Errorf("%q parsed to %q", raw, got)
		}
	}
}

func TestOnlyACatalogLawWithASafeKeyGetsACardAddress(t *testing.T) {
	t.Parallel()
	law := func(key string) ContentEntry { return ContentEntry{Type: lawType, ExternalKey: key} }
	for name, tc := range map[string]struct {
		template string
		entry    ContentEntry
		want     string
	}{
		"catalog law":     {cardTemplate, law("road-block-pay"), "https://cards.test/laws/road-block-pay.png"},
		"no template":     {"", law("road-block-pay"), ""},
		"member's law":    {cardTemplate, law(""), ""},
		"path in the key": {cardTemplate, law("../secret"), ""},
		"another type":    {cardTemplate, ContentEntry{Type: lawSystemType, ExternalKey: "example-road-system"}, ""},
	} {
		if got := lawCardImageURL(tc.template, tc.entry); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func cardedHarness(t *testing.T, template string) *Agent {
	t.Helper()
	store := NewMemoryContentStore(nil)
	catalog, err := ParseLawCatalog([]byte(lawCatalogFixture))
	if err != nil {
		t.Fatal(err)
	}
	dir := writeCatalogDir(t, map[string]string{"tree-felling-prevent.json": `{"version":[1,0]}`})
	if _, err := SeedLawCatalog(context.Background(), store, catalog, dir, true); err != nil {
		t.Fatalf("seed: %v", err)
	}
	widget, err := newLawWidgetCarded(store, nil, nil, nil, template, func(widgetRequest) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	router, _ := newWidgetRouter(widget)
	agent := &Agent{
		telemetry: telemetryOrNoop(nil), widgets: router,
		access: &AccessPolicy{DirectMessages: DirectMessageAccess{Allow: []string{"u-1"}}},
	}
	agent.ensureRuntimeDefaults()
	return agent
}

func TestASearchResultShowsTheCardFromItsURLAndAttachesNothing(t *testing.T) {
	t.Parallel()
	data := find(t, cardedHarness(t, cardTemplate), "pay players for building roads")
	if len(data.Embeds) == 0 || data.Embeds[0].Image == nil ||
		data.Embeds[0].Image.URL != "https://cards.test/laws/road-block-pay.png" {
		t.Fatalf("embeds = %+v", data.Embeds)
	}
	if len(data.Files) != 0 {
		t.Fatalf("a card from a URL also attached %d file(s)", len(data.Files))
	}
}

func TestWithNoTemplateASearchResultCarriesNoCardPicture(t *testing.T) {
	t.Parallel()
	data := find(t, cardedHarness(t, ""), "pay players for building roads")
	if len(data.Embeds) == 0 || data.Embeds[0].Image != nil {
		t.Fatalf("embeds = %+v", data.Embeds)
	}
}

func TestAnEmbedThatAlreadyHasACardKeepsItAgainstAStoredScreenshot(t *testing.T) {
	t.Parallel()
	entries := []ContentEntry{{Images: []ContentImage{{Sha256: "stored"}}}}
	embeds := []*discordgo.MessageEmbed{{Image: &discordgo.MessageEmbedImage{URL: "https://cards.test/laws/a.png"}}}
	files := attachPictures(context.Background(), NewMemoryContentStore(nil), entries, embeds)
	if len(files) != 0 || embeds[0].Image.URL != "https://cards.test/laws/a.png" {
		t.Fatalf("files %d, image %+v", len(files), embeds[0].Image)
	}
}
