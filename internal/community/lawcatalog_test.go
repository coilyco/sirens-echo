package community

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A trimmed catalog in the schema v2 shape, with names that match no real one.
const lawCatalogFixture = `
schema_version: 2
systems:
  - id: example-road-system
    credit: {display_name: "Example Mayor [EX]", channel: "#law-examples"}
    date: "2024-01-13"
    variants: ["road-block-pay", "tree-felling-prevent"]
    images: ["a.png", "b.png"]
variants:
  - key: road-block-pay
    rank: 1
    title: Pay citizens for building road
    kinds: [Pay, Reward]
    trigger: [Tamp Road]
    condition_shape: ["Action Location inside <road district>"]
    effect: ["Pay Citizen <amount> from Treasury"]
    law_text_origin: in-game
    law_text: |
      On event Tamp Road
       then Pay Citizen 0.01
    sub_variants: ["per-material price list"]
    counts: {mentions: 69, repeals: 0, law_examples_posts: 9}
    preventguard: {verdict: pass, basis: "No Prevent effect", verified: false}
    current_version: true
    civics: {file: "docs/law-catalog/civics/road-block-pay.json", status: pending-seed, dependencies: []}
    sources:
      - {origin: "discord #eco-chat", date: "2024-12-30"}
      - {origin: "discord #eco-chat", date: "2025-02-03"}
      - {origin: "main Eco Discord #law-examples", date: "2023-05-04", credit: {display_name: "Example Mayor [EX]", channel: "#law-examples"}}
  - key: tree-felling-prevent
    rank: 2
    title: Stop felling trees near town
    kinds: [Prevent]
    trigger: [Chop Tree]
    condition_shape: ["Tree inside <district>"]
    effect: ["Prevent"]
    law_text: "On event Chop Tree then Prevent"
    counts: {mentions: 12, repeals: 3}
    preventguard: {verdict: repeal, basis: "Prevent on a harvest", verified: true}
    current_version: unknown
    eco_era: "9.x"
    mods_required: [PreventGuard]
    civics: {file: "docs/law-catalog/civics/tree-felling-prevent.json", status: authored, dependencies: ["currency 'Example Credit' exists on the world"]}
    sources:
      - {origin: "discord #eco-chat", date: "2025-01-01"}
`

func writeCatalogDir(t *testing.T, civics map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "civics"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range civics {
		if err := os.WriteFile(filepath.Join(dir, "civics", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestTheCatalogParsesIntoLawsAndSystems(t *testing.T) {
	t.Parallel()
	catalog, err := ParseLawCatalog([]byte(lawCatalogFixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(catalog.Variants) != 2 || len(catalog.Systems) != 1 {
		t.Fatalf("variants %d, systems %d", len(catalog.Variants), len(catalog.Systems))
	}
	road := catalog.Variants[0].LawEntry(nil)
	if road.ExternalKey != "road-block-pay" || road.Status != "ignored" || road.Fields["verified"] != "false" ||
		road.Fields["current_version"] != "true" || road.Fields["rank"] != "1" || len(road.Source) != 0 {
		t.Errorf("road = %+v", road)
	}
	if road.Fields["credits"] != "Example Mayor [EX] in #law-examples, 2023-05-04" {
		t.Errorf("credits = %q", road.Fields["credits"])
	}
	if !strings.Contains(road.Fields["origins"], "discord #eco-chat, 2 posts, 2024-12-30 to 2025-02-03") {
		t.Errorf("origins = %q", road.Fields["origins"])
	}
	tree := catalog.Variants[1].LawEntry([]byte(`{"version":[1,0]}`))
	if tree.Status != "repealed" || tree.Fields["current_version"] != "unknown" || tree.Fields["eco_era"] != "9.x" ||
		tree.Fields["mods_required"] != "PreventGuard" || string(tree.Source) != `{"version":[1,0]}` {
		t.Errorf("tree = %+v", tree)
	}
	if tree.Fields["credits"] != "" {
		t.Errorf("an unnamed source produced a credit: %q", tree.Fields["credits"])
	}
	system := catalog.Systems[0].SystemEntry()
	if system.Type != "law-system" || system.Title != "example road system" ||
		system.Fields["components"] != "road-block-pay,tree-felling-prevent" {
		t.Errorf("system = %+v", system)
	}
}

func TestACatalogThisCannotReadIsRefused(t *testing.T) {
	t.Parallel()
	bad := map[string]string{
		"a later schema":    strings.Replace(lawCatalogFixture, "schema_version: 2", "schema_version: 3", 1),
		"a repeated key":    lawCatalogFixture + "  - key: road-block-pay\n    title: again\n",
		"an unknown system": strings.Replace(lawCatalogFixture, `variants: ["road-block-pay", "tree-felling-prevent"]`, `variants: ["nope"]`, 1),
		"a bad key":         strings.Replace(lawCatalogFixture, "key: road-block-pay", "key: Road_Block", 1),
		"not yaml":          "schema_version: [",
	}
	for name, raw := range bad {
		if _, err := ParseLawCatalog([]byte(raw)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestSeedingIsIdempotentAndKeepsStaffDecisions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := NewMemoryContentStore(nil)
	catalog, _ := ParseLawCatalog([]byte(lawCatalogFixture))
	dir := writeCatalogDir(t, map[string]string{"tree-felling-prevent.json": `{"version":[1,0],"type":"Law"}`})

	dry, err := SeedLawCatalog(ctx, store, catalog, dir, false)
	if err != nil || dry.Created != 3 {
		t.Fatalf("dry run = %+v, %v", dry, err)
	}
	if got, _ := store.List(ctx, ContentFilter{}); len(got) != 0 {
		t.Fatalf("a dry run stored %d rows", len(got))
	}
	first, err := SeedLawCatalog(ctx, store, catalog, dir, true)
	if err != nil || first.Created != 3 || first.Updated != 0 {
		t.Fatalf("first = %+v, %v", first, err)
	}
	again, _ := SeedLawCatalog(ctx, store, catalog, dir, true)
	if again.Created != 0 || again.Updated != 0 || again.Unchanged != 3 {
		t.Errorf("a re-run = %+v", again)
	}
	tree, _ := store.FindExternal(ctx, "law", "tree-felling-prevent")
	if string(tree.Source) != `{"version":[1,0],"type":"Law"}` {
		t.Errorf("source = %s", tree.Source)
	}
	road, _ := store.FindExternal(ctx, "law", "road-block-pay")
	if len(road.Source) != 0 {
		t.Errorf("a pending-seed law stored source %s", road.Source)
	}

	// Staff correct a status and a card field the seed does not produce.
	_, _ = store.Update(ctx, road.ID, "staff", func(e *ContentEntry) error {
		e.Status, e.Fields["staff_status"], e.Fields["note"] = "kept", "true", "checked in game"
		return nil
	})
	changed := strings.Replace(lawCatalogFixture, "Pay citizens for building road", "Pay citizens for roads", 1)
	catalog2, _ := ParseLawCatalog([]byte(changed))
	report, _ := SeedLawCatalog(ctx, store, catalog2, dir, true)
	if report.Updated != 1 {
		t.Errorf("report = %+v, want one update", report)
	}
	road, _ = store.FindExternal(ctx, "law", "road-block-pay")
	if road.Title != "Pay citizens for roads" || road.Status != "kept" || road.Fields["note"] != "checked in game" {
		t.Errorf("road = %+v", road)
	}
}

func TestACivicsFileThatIsMissingOrBrokenStopsTheSeed(t *testing.T) {
	t.Parallel()
	catalog, _ := ParseLawCatalog([]byte(lawCatalogFixture))
	for name, dir := range map[string]string{
		"missing": writeCatalogDir(t, nil),
		"broken":  writeCatalogDir(t, map[string]string{"tree-felling-prevent.json": `{not json`}),
	} {
		if _, err := SeedLawCatalog(context.Background(), NewMemoryContentStore(nil), catalog, dir, true); err == nil {
			t.Errorf("%s civics file was accepted", name)
		}
	}
}

// Credit goes only to a named #law-examples poster. The catalog carries no
// handle for the Sirens channel, and the seed must not invent one.
func TestNoCreditAppearsWithoutANamedSource(t *testing.T) {
	t.Parallel()
	catalog, _ := ParseLawCatalog([]byte(lawCatalogFixture))
	for _, variant := range catalog.Variants {
		entry := variant.LawEntry(nil)
		for _, line := range strings.Split(entry.Fields["credits"], "\n") {
			if line != "" && !strings.Contains(line, "#law-examples") {
				t.Errorf("%s credits %q, which is not a #law-examples source", variant.Key, line)
			}
		}
	}
}

func TestSeedStoresCatalogScreenshotsAndNamesTheMissingOnes(t *testing.T) {
	t.Parallel()
	catalog, err := ParseLawCatalog([]byte(lawCatalogFixture))
	if err != nil {
		t.Fatal(err)
	}
	dir := writeCatalogDir(t, map[string]string{"tree-felling-prevent.json": `{"version":[1,0]}`})
	if err := os.MkdirAll(filepath.Join(dir, "sources", "law-examples"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sources", "law-examples", "a.png"), testPNG(t, 3, 3), 0o644); err != nil {
		t.Fatal(err)
	}
	store := NewMemoryContentStore(nil)
	report, err := SeedLawCatalog(context.Background(), store, catalog, dir, true)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	system, err := store.FindExternal(context.Background(), lawSystemType, "example-road-system")
	if err != nil || len(system.Images) != 1 {
		t.Fatalf("system = %+v, %v", system, err)
	}
	if _, err := store.GetBlob(context.Background(), system.Images[0].Sha256); err != nil {
		t.Errorf("the picture was not stored: %v", err)
	}
	if len(report.ImageProblems) != 1 || !strings.Contains(report.ImageProblems[0], "b.png: the file is missing") {
		t.Errorf("problems = %v", report.ImageProblems)
	}
	again, _ := SeedLawCatalog(context.Background(), store, catalog, dir, true)
	if again.Created != 0 || again.Updated != 0 {
		t.Errorf("a re-run changed rows: %+v", again)
	}
}

func TestACatalogImagePathCannotLeaveTheCatalog(t *testing.T) {
	t.Parallel()
	dir := writeCatalogDir(t, nil)
	if _, err := readCatalogFile(dir, "../../etc/passwd"); err == nil || !strings.Contains(err.Error(), "leaves") {
		t.Errorf("err = %v", err)
	}
	if _, err := readCatalogFile(dir, "/etc/passwd"); err == nil {
		t.Error("an absolute path was read")
	}
}
