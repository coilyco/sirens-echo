package community

import (
	"context"
	"encoding/json"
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

// lawRecall is the mean, over the labelled queries, of the share of each
// query's picked laws that /law find's search returns in its top five. It
// reports a number and judges nothing. missed names each picked law a search
// left out, for the person reading the number.
func lawRecall(ctx context.Context, store ContentStore, labels []recallLabel) (recall float64, missed []string, err error) {
	if len(labels) == 0 {
		return 0, nil, nil
	}
	var total float64
	for _, label := range labels {
		hits, err := store.Search(ctx, ContentSearch{Type: lawType, Terms: []string{label.Query}, Limit: 5})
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
	recall, missed, err := lawRecall(ctx, store, labels)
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

// TestLawRecallAtFiveOverHumanLabels reads the labels and a checkout of the law
// catalog that a person supplies. It skips until both exist, and it logs the
// number rather than failing under any value.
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
	recall, missed, err := lawRecall(ctx, store, labels)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("recall at five = %.3f over %d queries, %d picked laws not returned", recall, len(labels), len(missed))
	for _, line := range missed {
		t.Log("missed:", line)
	}
}
