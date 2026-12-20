package community

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// recallLabel is one human-written query and the catalog keys a human picked
// for it. The labels are the human's input, so this file only measures them.
type recallLabel struct {
	Query string   `json:"query"`
	Laws  []string `json:"laws"`
}

// recallMinimum is the smallest label set the design accepts for a reading.
const recallMinimum = 30

// lawRecall is the mean share of each query's picked laws that search returns
// in its top five. It reports a number and judges nothing.
func lawRecall(ctx context.Context, store ContentStore, labels []recallLabel, expander lawQueryExpander) (recall float64, missed []string, err error) {
	if len(labels) == 0 {
		return 0, nil, nil
	}
	var total float64
	for _, label := range labels {
		terms := []string{label.Query}
		if expander != nil {
			// A failed expansion searches the raw words, as /law find does.
			if extra, err := expander.Expand(ctx, label.Query); err == nil {
				terms = append(terms, extra...)
			}
		}
		hits, err := store.Search(ctx, ContentSearch{Type: lawType, Terms: terms, Limit: 5})
		if err != nil {
			return 0, nil, err
		}
		found := map[string]bool{}
		for _, hit := range hits {
			found[hit.Entry.ExternalKey] = true
		}
		var got int
		for _, key := range label.Laws {
			if found[key] {
				got++
			} else {
				missed = append(missed, label.Query+" -> "+key)
			}
		}
		if len(label.Laws) > 0 {
			total += float64(got) / float64(len(label.Laws))
		}
	}
	return total / float64(len(labels)), missed, nil
}

func TestLawRecallCountsThePickedLawsFoundInTheTopFive(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := NewMemoryContentStore(nil)
	catalog, _ := ParseLawCatalog([]byte(lawCatalogFixture))
	dir := writeCatalogDir(t, map[string]string{"tree-felling-prevent.json": `{}`, "road-block-pay.json": `{}`})
	if _, err := SeedLawCatalog(ctx, store, catalog, dir, true); err != nil {
		t.Fatal(err)
	}
	labels := []recallLabel{
		{Query: "stop people felling trees", Laws: []string{"tree-felling-prevent"}},
		{Query: "pay citizens for building road", Laws: []string{"road-block-pay", "tree-felling-prevent"}},
		{Query: "zzzz nothing matches", Laws: []string{"road-block-pay"}},
	}
	recall, missed, err := lawRecall(ctx, store, labels, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 1 of 1, then 1 of 2, then 0 of 1 over three queries.
	if want := (1.0 + 0.5 + 0.0) / 3; recall < want-1e-9 || recall > want+1e-9 {
		t.Errorf("recall = %v, want %v, missed %v", recall, want, missed)
	}
	if len(missed) < 2 {
		t.Errorf("missed = %v, want the two laws no search returned", missed)
	}
}

// TestLawRecallAtFiveOverHumanLabels skips until a person supplies the labels
// and the catalog folder, and it logs the number rather than failing on it.
func TestLawRecallAtFiveOverHumanLabels(t *testing.T) {
	labelsPath := filepath.Join("testdata", "law-recall.json")
	catalogDir := os.Getenv("LAW_RECALL_CATALOG")
	raw, err := os.ReadFile(labelsPath)
	if err != nil || catalogDir == "" {
		t.Skipf("needs %s and LAW_RECALL_CATALOG (the docs/law-catalog folder)", labelsPath)
	}
	var labels []recallLabel
	if err := json.Unmarshal(raw, &labels); err != nil {
		t.Fatalf("%s: %v", labelsPath, err)
	}
	if len(labels) < recallMinimum {
		t.Skipf("%d labelled queries, the design needs %d human-written ones", len(labels), recallMinimum)
	}
	ctx := context.Background()
	store := NewMemoryContentStore(nil)
	body, err := os.ReadFile(filepath.Join(catalogDir, "variants.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := ParseLawCatalog(body)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SeedLawCatalog(ctx, store, catalog, catalogDir, true); err != nil {
		t.Fatal(err)
	}
	recall, missed, err := lawRecall(ctx, store, labels, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("recall at five without the expander = %.3f over %d queries, %d picked laws not returned", recall, len(labels), len(missed))
	for _, line := range missed {
		t.Log("missed:", line)
	}
	// The expander needs the same chat route the bot uses, so a run with none
	// configured reports the first number alone.
	chat, err := NewLawChat()
	if err != nil {
		t.Log("recall at five with the expander: not run,", err)
		return
	}
	withExpander, missedWith, err := lawRecall(ctx, store, labels, proxyLawExpander{chat: chat})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("recall at five with the expander = %.3f over %d queries, %d picked laws not returned", withExpander, len(labels), len(missedWith))
}

func TestRecallWithAnExpanderCountsTheLawsItsWordsReach(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := NewMemoryContentStore(nil)
	catalog, _ := ParseLawCatalog([]byte(lawCatalogFixture))
	dir := writeCatalogDir(t, map[string]string{"tree-felling-prevent.json": `{}`, "road-block-pay.json": `{}`})
	if _, err := SeedLawCatalog(ctx, store, catalog, dir, true); err != nil {
		t.Fatal(err)
	}
	labels := []recallLabel{{Query: "zzzz nothing matches", Laws: []string{"road-block-pay"}}}
	without, _, _ := lawRecall(ctx, store, labels, nil)
	with, _, err := lawRecall(ctx, store, labels, &fakeExpander{terms: []string{"road", "tamp"}})
	if err != nil || without != 0 || with != 1 {
		t.Errorf("recall without %v and with %v, err %v", without, with, err)
	}
	// A failed expansion falls back to the raw words, so recall is the plain number.
	failed, _, _ := lawRecall(ctx, store, labels, &fakeExpander{err: errors.New("route down")})
	if failed != without {
		t.Errorf("a failed expander changed recall to %v", failed)
	}
}
