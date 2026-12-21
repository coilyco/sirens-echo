package community

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Reads the eco-ops law catalog (schema v2, COI-5179) from a checkout path and
// fetches nothing. Its contract is docs/law-catalog/schema.yaml there.

const (
	lawType       = "law"
	lawSystemType = "law-system"
	// lawCatalogAuthor owns seeded rows. It is no Discord id, so no member can
	// match it and edit one as its author.
	lawCatalogAuthor = "catalog"
	lawCatalogSchema = 2
)

// catalogKeyPattern is kebab-case with no length cap, because variant keys name
// a whole shape and run long.
var catalogKeyPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type catalogCredit struct {
	DisplayName string `yaml:"display_name"`
	Channel     string `yaml:"channel"`
}

type catalogSource struct {
	Origin string        `yaml:"origin"`
	Date   string        `yaml:"date"`
	Credit catalogCredit `yaml:"credit"`
	Image  string        `yaml:"image"`
}

type catalogVariant struct {
	Key            string   `yaml:"key"`
	Rank           int      `yaml:"rank"`
	Title          string   `yaml:"title"`
	Kinds          []string `yaml:"kinds"`
	Trigger        []string `yaml:"trigger"`
	ConditionShape []string `yaml:"condition_shape"`
	Effect         []string `yaml:"effect"`
	LawText        string   `yaml:"law_text"`
	LawTextOrigin  string   `yaml:"law_text_origin"`
	SubVariants    []string `yaml:"sub_variants"`
	Counts         struct {
		Mentions         int `yaml:"mentions"`
		Repeals          int `yaml:"repeals"`
		LawExamplesPosts int `yaml:"law_examples_posts"`
	} `yaml:"counts"`
	PreventGuard struct {
		Verdict  string `yaml:"verdict"`
		Basis    string `yaml:"basis"`
		Verified bool   `yaml:"verified"`
	} `yaml:"preventguard"`
	// CurrentVersion is true, false, or the word unknown.
	CurrentVersion any      `yaml:"current_version"`
	EcoEra         string   `yaml:"eco_era"`
	ModsRequired   []string `yaml:"mods_required"`
	Civics         struct {
		File         string   `yaml:"file"`
		Status       string   `yaml:"status"`
		Dependencies []string `yaml:"dependencies"`
	} `yaml:"civics"`
	Sources []catalogSource `yaml:"sources"`
}

type catalogSystem struct {
	ID       string        `yaml:"id"`
	Credit   catalogCredit `yaml:"credit"`
	Date     string        `yaml:"date"`
	Variants []string      `yaml:"variants"`
	Images   []string      `yaml:"images"`
}

// LawCatalog is the parsed file.
type LawCatalog struct {
	SchemaVersion int              `yaml:"schema_version"`
	Systems       []catalogSystem  `yaml:"systems"`
	Variants      []catalogVariant `yaml:"variants"`
}

// ParseLawCatalog reads variants.yaml. A schema version other than the one
// this reads is refused, because the catalog says a breaking change bumps it.
func ParseLawCatalog(raw []byte) (LawCatalog, error) {
	var catalog LawCatalog
	if err := yaml.Unmarshal(raw, &catalog); err != nil {
		return LawCatalog{}, fmt.Errorf("law catalog: %w", err)
	}
	if catalog.SchemaVersion != lawCatalogSchema {
		return LawCatalog{}, fmt.Errorf("law catalog schema_version is %d, this reads %d", catalog.SchemaVersion, lawCatalogSchema)
	}
	seen := map[string]bool{}
	for _, variant := range catalog.Variants {
		if !catalogKeyPattern.MatchString(variant.Key) {
			return LawCatalog{}, fmt.Errorf("law catalog variant key %q is not kebab-case", variant.Key)
		}
		if seen[variant.Key] {
			return LawCatalog{}, fmt.Errorf("law catalog repeats variant key %q", variant.Key)
		}
		seen[variant.Key] = true
	}
	for _, system := range catalog.Systems {
		for _, key := range system.Variants {
			if !seen[key] {
				return LawCatalog{}, fmt.Errorf("law catalog system %q names unknown variant %q", system.ID, key)
			}
		}
	}
	return catalog, nil
}

func lines(values []string) string { return strings.Join(values, "\n") }

// verdictStatus maps the catalog's guard verdict onto the status a card shows.
func verdictStatus(verdict string) string {
	switch verdict {
	case "keep":
		return "kept"
	case "repeal":
		return "repealed"
	case "pass":
		return "ignored"
	}
	return "unverified"
}

// credits lists who is named for a variant, with the place and date. A catalog
// source carries a name only for the main Eco Discord's #law-examples.
func (v catalogVariant) credits() []string {
	seen := map[string]bool{}
	out := make([]string, 0)
	for _, source := range v.Sources {
		if source.Credit.DisplayName == "" {
			continue
		}
		line := fmt.Sprintf("%s in %s, %s", source.Credit.DisplayName, source.Credit.Channel, source.Date)
		if !seen[line] {
			seen[line] = true
			out = append(out, line)
		}
	}
	return out
}

// origins summarizes the unnamed sources as a place and a date range.
func (v catalogVariant) origins() string {
	type span struct {
		first, last string
		count       int
	}
	spans := map[string]*span{}
	for _, source := range v.Sources {
		if source.Credit.DisplayName != "" {
			continue
		}
		s := spans[source.Origin]
		if s == nil {
			s = &span{first: source.Date, last: source.Date}
			spans[source.Origin] = s
		}
		s.count++
		if source.Date < s.first {
			s.first = source.Date
		}
		if source.Date > s.last {
			s.last = source.Date
		}
	}
	names := make([]string, 0, len(spans))
	for name := range spans {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]string, 0, len(names))
	for _, name := range names {
		s := spans[name]
		out = append(out, fmt.Sprintf("%s, %d posts, %s to %s", name, s.count, s.first, s.last))
	}
	return lines(out)
}

// LawEntry builds the row for a variant. civicsJSON is the export file's bytes,
// or nil while the catalog still says pending-seed.
func (v catalogVariant) LawEntry(civicsJSON []byte) ContentEntry {
	entry := ContentEntry{
		Type: lawType, ExternalKey: v.Key, Title: v.Title, Body: strings.TrimSpace(v.LawText),
		Author: lawCatalogAuthor, Status: verdictStatus(v.PreventGuard.Verdict),
		Fields: map[string]string{
			"kinds":           strings.Join(v.Kinds, ", "),
			"trigger":         lines(v.Trigger),
			"condition":       lines(v.ConditionShape),
			"effect":          lines(v.Effect),
			"variants":        lines(v.SubVariants),
			"verdict":         v.PreventGuard.Verdict,
			"verdict_basis":   v.PreventGuard.Basis,
			"verified":        fmt.Sprint(v.PreventGuard.Verified),
			"current_version": fmt.Sprint(v.CurrentVersion),
			"rank":            fmt.Sprint(v.Rank),
			"eco_era":         v.EcoEra,
			"mods_required":   strings.Join(v.ModsRequired, ", "),
			"text_origin":     v.LawTextOrigin,
			"civics_status":   v.Civics.Status,
			"credits":         lines(v.credits()),
			"origins":         v.origins(),
			// Player words first: the kinds and the variations are what a
			// description is likely to use, and the effect lines say what it does.
			"phrases": lines(append(append([]string{}, v.Kinds...), v.SubVariants...)),
			"summary": lines(append(append([]string{}, v.Effect...), v.ConditionShape...)),
		},
	}
	if len(civicsJSON) > 0 {
		entry.Source = json.RawMessage(civicsJSON)
	}
	return entry
}

// SystemEntry builds the row for a multi-law design.
func (s catalogSystem) SystemEntry() ContentEntry {
	return ContentEntry{
		Type: lawSystemType, ExternalKey: s.ID, Title: strings.ReplaceAll(s.ID, "-", " "),
		Author: lawCatalogAuthor, Status: "unverified",
		Fields: map[string]string{
			"components": strings.Join(s.Variants, ","),
			"credits":    fmt.Sprintf("%s in %s, %s", s.Credit.DisplayName, s.Credit.Channel, s.Date),
			"images":     fmt.Sprint(len(s.Images)),
		},
	}
}

// SeedReport counts what a seed run did.
type SeedReport struct {
	Created, Updated, Unchanged int
	// ImageProblems names each catalog screenshot left off, with the reason.
	// A missing or refused picture never stops the run, unlike a bad civics file.
	ImageProblems []string
}

// SeedLawCatalog upserts by key. A re-run changes only what the catalog
// changed, and keeps staff's status and any field the seed does not produce.
func SeedLawCatalog(ctx context.Context, store ContentStore, catalog LawCatalog, catalogDir string, write bool) (SeedReport, error) {
	var report SeedReport
	upsert := func(entry ContentEntry) error {
		existing, err := store.FindExternal(ctx, entry.Type, entry.ExternalKey)
		if errors.Is(err, ErrContentNotFound) {
			report.Created++
			if !write {
				return nil
			}
			_, err = store.Create(ctx, entry)
			return err
		}
		if err != nil {
			return err
		}
		next := cloneEntry(existing)
		next.Title, next.Body, next.Source = entry.Title, entry.Body, entry.Source
		if len(entry.Images) > 0 {
			next.Images = entry.Images
		}
		for key, value := range entry.Fields {
			next.Fields[key] = value
		}
		if existing.Fields["staff_status"] != "true" {
			next.Status = entry.Status
		}
		if contentHash(next) == contentHash(existing) {
			report.Unchanged++
			return nil
		}
		report.Updated++
		if !write {
			return nil
		}
		_, err = store.Update(ctx, existing.ID, lawCatalogAuthor, func(e *ContentEntry) error {
			e.Title, e.Body, e.Source, e.Fields, e.Status, e.Images = next.Title, next.Body, next.Source, next.Fields, next.Status, next.Images
			return nil
		})
		return err
	}
	for _, variant := range catalog.Variants {
		civics, err := readCivicsFile(catalogDir, variant)
		if err != nil {
			return report, err
		}
		entry := variant.LawEntry(civics)
		entry.Images = catalogImages(ctx, store, catalogDir, variant.cardAndImagePaths(catalogDir), write, &report)
		if err := upsert(entry); err != nil {
			return report, fmt.Errorf("seed %s: %w", variant.Key, err)
		}
	}
	for _, system := range catalog.Systems {
		entry := system.SystemEntry()
		entry.Images = catalogImages(ctx, store, catalogDir, system.Images, write, &report)
		if err := upsert(entry); err != nil {
			return report, fmt.Errorf("seed system %s: %w", system.ID, err)
		}
	}
	return report, nil
}

// readCivicsFile loads a variant's export JSON once the catalog says one
// exists. A missing or invalid file stops the run rather than store a bad source.
func readCivicsFile(catalogDir string, v catalogVariant) ([]byte, error) {
	if v.Civics.File == "" || v.Civics.Status == "pending-seed" || v.Civics.Status == "" {
		return nil, nil
	}
	path := filepath.Join(catalogDir, filepath.FromSlash(strings.TrimPrefix(v.Civics.File, "docs/law-catalog/")))
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("variant %s is %s but %s is missing", v.Key, v.Civics.Status, v.Civics.File)
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid(raw) {
		return nil, fmt.Errorf("variant %s: %s is not valid JSON", v.Key, v.Civics.File)
	}
	return raw, nil
}

// cardAndImagePaths puts the rendered card first, because a card shows its
// entry's first picture. A variant with no cards/<key>.png keeps its screenshots alone.
func (v catalogVariant) cardAndImagePaths(catalogDir string) []string {
	card := "cards/" + v.Key + ".png"
	if info, err := os.Stat(filepath.Join(catalogDir, filepath.FromSlash(card))); err != nil || !info.Mode().IsRegular() {
		return v.imagePaths()
	}
	return append([]string{card}, v.imagePaths()...)
}

func (v catalogVariant) imagePaths() []string {
	var paths []string
	for _, source := range v.Sources {
		if source.Image != "" {
			paths = append(paths, source.Image)
		}
	}
	return paths
}

// catalogImages stores the screenshots a catalog entry names, up to the
// per-entry cap. A dry run checks them and stores nothing.
func catalogImages(ctx context.Context, store ContentStore, catalogDir string, paths []string, write bool, report *SeedReport) []ContentImage {
	var images []ContentImage
	for _, repoPath := range paths {
		if len(images) >= contentImagesPerEntry {
			report.ImageProblems = append(report.ImageProblems, repoPath+": over the per-entry cap")
			continue
		}
		raw, err := readCatalogFile(catalogDir, repoPath)
		var done processedImage
		if err == nil {
			done, err = processImage(raw)
		}
		if err == nil && write {
			if err = withinBlobBudget(ctx, store, done.Blob); err == nil {
				err = store.PutBlob(ctx, done.Blob)
			}
		}
		if err != nil {
			report.ImageProblems = append(report.ImageProblems, repoPath+": "+err.Error())
			continue
		}
		images = append(images, done.Image)
	}
	return images
}

// readCatalogFile reads a catalog-relative file and refuses any path that
// leaves the catalog directory.
func readCatalogFile(catalogDir, repoPath string) ([]byte, error) {
	// A system lists bare file names, which sit with the #law-examples captures.
	if !strings.Contains(repoPath, "/") {
		repoPath = "sources/law-examples/" + repoPath
	}
	relative := filepath.FromSlash(strings.TrimPrefix(repoPath, "docs/law-catalog/"))
	full := filepath.Join(catalogDir, relative)
	if back, err := filepath.Rel(catalogDir, full); err != nil || back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) {
		return nil, errors.New("the path leaves the catalog")
	}
	raw, err := os.ReadFile(full)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("the file is missing")
	}
	return raw, err
}
