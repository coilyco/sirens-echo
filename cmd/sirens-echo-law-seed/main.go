// Command sirens-echo-law-seed loads a checkout of the eco-ops law catalog
// into Echo's content store. It writes nothing without -write. See
// docs/sirens-echo-content-widgets.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/coilyco/sirens-echo/internal/community"
)

func run(catalogDir string, write bool, timeout time.Duration) error {
	raw, err := os.ReadFile(filepath.Join(catalogDir, "variants.yaml"))
	if err != nil {
		return fmt.Errorf("read the catalog: %w", err)
	}
	catalog, err := community.ParseLawCatalog(raw)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	dsn := strings.TrimSpace(os.Getenv("SIRENS_ECHO_JOB_STORE_DSN"))
	store, err := community.OpenPostgresContentStore(ctx, dsn)
	if err != nil {
		return err
	}
	defer store.Close()
	report, err := community.SeedLawCatalog(ctx, store, catalog, catalogDir, write)
	mode := "would"
	if write {
		mode = "did"
	}
	fmt.Printf("%s: create %d, update %d, unchanged %d (%d variants, %d systems)\n",
		mode, report.Created, report.Updated, report.Unchanged, len(catalog.Variants), len(catalog.Systems))
	for _, problem := range report.ImageProblems {
		fmt.Println("image left off:", problem)
	}
	return err
}

func main() {
	dir := flag.String("catalog", "", "path to the catalog's docs/law-catalog directory")
	write := flag.Bool("write", false, "store the rows instead of reporting what would change")
	timeout := flag.Duration("timeout", 2*time.Minute, "bound on the whole run")
	flag.Parse()
	if *dir == "" {
		fmt.Fprintln(os.Stderr, "set -catalog to a docs/law-catalog directory")
		os.Exit(2)
	}
	if err := run(*dir, *write, *timeout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
