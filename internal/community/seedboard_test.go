package community

import (
	"strings"
	"testing"
)

func TestSeedSyncTakesAllItsSettingsOrNone(t *testing.T) {
	t.Parallel()
	wired := map[string]string{
		"SIRENS_ECHO_SEED_FORUM_ID":     "100000000000000001",
		"SIRENS_ECHO_SEED_NOTION_TOKEN": "token",
		"SIRENS_ECHO_SEED_NOTION_PAGE":  "page",
		"SIRENS_ECHO_SEED_TIMEZONE":     "America/Los_Angeles",
	}
	load := func(drop string) (SeedConfig, error) {
		return LoadSeedConfig(func(name string) string {
			if name == drop {
				return ""
			}
			return wired[name]
		})
	}
	cfg, err := load("")
	if err != nil || !cfg.Enabled() || cfg.Location.String() != "America/Los_Angeles" {
		t.Fatalf("wired = %+v, %v", cfg, err)
	}
	if _, err := load("SIRENS_ECHO_SEED_NOTION_TOKEN"); err == nil ||
		!strings.Contains(err.Error(), "SIRENS_ECHO_SEED_NOTION_TOKEN") {
		t.Fatalf("partly wired = %v", err)
	}
	off, err := LoadSeedConfig(func(string) string { return "" })
	if err != nil || off.Enabled() {
		t.Fatalf("unwired = %+v, %v", off, err)
	}
}
