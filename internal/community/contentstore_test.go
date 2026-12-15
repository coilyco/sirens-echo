package community

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Player content cannot be regenerated, so the store's contract is pinned once
// and run against every implementation.

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newTestClock() *testClock {
	return &testClock{now: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}
}

func TestMemoryContentStoreHoldsTheContract(t *testing.T) {
	t.Parallel()
	runContentStoreContract(t, func(t *testing.T, clock *testClock) ContentStore {
		return NewMemoryContentStore(clock.Now)
	})
}

// TestPostgresContentStoreHoldsTheContract needs a database and says so rather
// than passing without one. It is on scripts/test-skips.allow for that reason.
func TestPostgresContentStoreHoldsTheContract(t *testing.T) {
	dsn := os.Getenv("SIRENS_ECHO_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SIRENS_ECHO_TEST_POSTGRES_DSN is unset, so the Postgres store is unexercised")
	}
	runContentStoreContract(t, func(t *testing.T, clock *testClock) ContentStore {
		ctx := context.Background()
		admin, err := pgxpool.New(ctx, dsn)
		if err != nil {
			t.Fatalf("connect: %v", redactDSN(err))
		}
		t.Cleanup(admin.Close)
		schema := "t_" + strings.ReplaceAll(newContentID("s"), "-", "_")
		if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
			t.Fatalf("schema: %v", err)
		}
		t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") })
		config, err := pgxpool.ParseConfig(dsn)
		if err != nil {
			t.Fatalf("parse: %v", redactDSN(err))
		}
		config.ConnConfig.RuntimeParams["search_path"] = schema
		pool, err := pgxpool.NewWithConfig(ctx, config)
		if err != nil {
			t.Fatalf("pool: %v", redactDSN(err))
		}
		t.Cleanup(pool.Close)
		store, err := newPostgresContentStore(ctx, pool)
		if err != nil {
			t.Fatalf("store: %v", err)
		}
		store.now = clock.Now
		return store
	})
}

func lawEntry(author, title string) ContentEntry {
	return ContentEntry{
		Type: "law", Title: title, Author: author, Status: "unverified",
		Fields: map[string]string{"kind": "prevent"},
		Source: json.RawMessage(`{"version":[1,0],"type":"Eco.Gameplay.Civics.Laws.Law"}`),
		Images: []ContentImage{{Key: "k1", Sha256: "ab", Width: 800, Height: 600}},
	}
}

func runContentStoreContract(t *testing.T, open func(*testing.T, *testClock) ContentStore) {
	ctx := context.Background()
	fresh := func(t *testing.T) (ContentStore, *testClock) {
		clock := newTestClock()
		return open(t, clock), clock
	}

	t.Run("a created entry reads back whole", func(t *testing.T) {
		store, clock := fresh(t)
		made, err := store.Create(ctx, lawEntry("u-1", "No cutting near town"))
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		got, err := store.Get(ctx, made.ID)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if got.ID == "" || got.Title != "No cutting near town" || got.Fields["kind"] != "prevent" ||
			len(got.Images) != 1 || got.Images[0].Width != 800 || !got.CreatedAt.Equal(clock.Now()) {
			t.Errorf("entry = %+v", got)
		}
		var source map[string]any
		if err := json.Unmarshal(got.Source, &source); err != nil || source["type"] != "Eco.Gameplay.Civics.Laws.Law" {
			t.Errorf("source did not survive: %s (%v)", got.Source, err)
		}
	})

	t.Run("an entry with no author or type is refused", func(t *testing.T) {
		store, _ := fresh(t)
		for _, bad := range []ContentEntry{
			{Type: "law", Title: "x", Status: "s"},
			{Type: "Law", Title: "x", Author: "u", Status: "s"},
			{Type: "law", Author: "u", Status: "s"},
		} {
			if _, err := store.Create(ctx, bad); err == nil {
				t.Errorf("accepted %+v", bad)
			}
		}
	})

	t.Run("an external key is unique per type and updates in place", func(t *testing.T) {
		store, _ := fresh(t)
		seeded := lawEntry("seed", "Catalog law")
		seeded.ExternalKey = "harvest-prevent"
		first, err := store.Create(ctx, seeded)
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if _, err := store.Create(ctx, seeded); !errors.Is(err, ErrContentExists) {
			t.Errorf("duplicate key err = %v", err)
		}
		other := seeded
		other.Type = "guide"
		if _, err := store.Create(ctx, other); err != nil {
			t.Errorf("the same key under another type was refused: %v", err)
		}
		found, err := store.FindExternal(ctx, "law", "harvest-prevent")
		if err != nil || found.ID != first.ID {
			t.Errorf("find = %v, %v", found.ID, err)
		}
		if _, err := store.FindExternal(ctx, "law", ""); !errors.Is(err, ErrContentNotFound) {
			t.Errorf("an empty key matched: %v", err)
		}
	})

	t.Run("update changes content, not identity, and writes an audit line", func(t *testing.T) {
		store, clock := fresh(t)
		made, _ := store.Create(ctx, lawEntry("u-1", "Old"))
		clock.Advance(time.Minute)
		updated, err := store.Update(ctx, made.ID, "staff-1", func(e *ContentEntry) error {
			e.Title = "New"
			e.Author = "someone-else"
			e.Type = "guide"
			e.Fields["kind"] = "tax"
			return nil
		})
		if err != nil {
			t.Fatalf("update: %v", err)
		}
		if updated.Title != "New" || updated.Fields["kind"] != "tax" || updated.Author != "u-1" || updated.Type != "law" {
			t.Errorf("updated = %+v", updated)
		}
		if !updated.UpdatedAt.After(updated.CreatedAt) {
			t.Error("updated_at did not move")
		}
		lines, err := store.Audit(ctx, made.ID)
		if err != nil || len(lines) != 2 || lines[0].Action != "create" || lines[1].Action != "update" ||
			lines[1].Actor != "staff-1" || lines[1].BeforeHash == lines[1].AfterHash {
			t.Errorf("audit = %+v, %v", lines, err)
		}
	})

	t.Run("a refused change leaves the row alone", func(t *testing.T) {
		store, _ := fresh(t)
		made, _ := store.Create(ctx, lawEntry("u-1", "Keep"))
		boom := errors.New("refused")
		if _, err := store.Update(ctx, made.ID, "u-1", func(e *ContentEntry) error { e.Title = "Gone"; return boom }); !errors.Is(err, boom) {
			t.Errorf("err = %v", err)
		}
		if _, err := store.Update(ctx, made.ID, "u-1", func(e *ContentEntry) error { e.Title = ""; return nil }); err == nil {
			t.Error("a blank title was saved")
		}
		got, _ := store.Get(ctx, made.ID)
		if got.Title != "Keep" {
			t.Errorf("title = %q", got.Title)
		}
		if lines, _ := store.Audit(ctx, made.ID); len(lines) != 1 {
			t.Errorf("audit grew to %d on a refused change", len(lines))
		}
	})

	t.Run("delete hides, restore returns, purge removes after retention", func(t *testing.T) {
		store, clock := fresh(t)
		made, _ := store.Create(ctx, lawEntry("u-1", "Doomed"))
		if err := store.Delete(ctx, made.ID, "u-1"); err != nil {
			t.Fatalf("delete: %v", err)
		}
		if _, err := store.Get(ctx, made.ID); !errors.Is(err, ErrContentNotFound) {
			t.Errorf("a deleted entry read as %v", err)
		}
		if err := store.Delete(ctx, made.ID, "u-1"); !errors.Is(err, ErrContentNotFound) {
			t.Errorf("a second delete = %v", err)
		}
		if live, _ := store.List(ctx, ContentFilter{Type: "law"}); len(live) != 0 {
			t.Errorf("list showed %d deleted entries", len(live))
		}
		if gone, _ := store.List(ctx, ContentFilter{Type: "law", Deleted: true}); len(gone) != 1 {
			t.Errorf("deleted list = %d", len(gone))
		}
		if err := store.Restore(ctx, made.ID, "staff-1"); err != nil {
			t.Fatalf("restore: %v", err)
		}
		if _, err := store.Get(ctx, made.ID); err != nil {
			t.Errorf("restored entry: %v", err)
		}
		_ = store.Delete(ctx, made.ID, "u-1")
		clock.Advance(contentDeleteRetention + time.Hour)
		purged, err := store.PurgeDeleted(ctx, clock.Now().Add(-contentDeleteRetention))
		if err != nil || purged != 1 {
			t.Errorf("purged %d, %v", purged, err)
		}
		if lines, _ := store.Audit(ctx, made.ID); len(lines) != 0 {
			t.Errorf("audit outlived its entry: %+v", lines)
		}
	})

	t.Run("a recent deletion survives a purge", func(t *testing.T) {
		store, clock := fresh(t)
		made, _ := store.Create(ctx, lawEntry("u-1", "Recent"))
		_ = store.Delete(ctx, made.ID, "u-1")
		clock.Advance(time.Hour)
		if purged, _ := store.PurgeDeleted(ctx, clock.Now().Add(-contentDeleteRetention)); purged != 0 {
			t.Errorf("purged %d recent deletions", purged)
		}
	})

	t.Run("list filters and pages by id", func(t *testing.T) {
		store, _ := fresh(t)
		for i := 0; i < 5; i++ {
			e := lawEntry("u-1", fmt.Sprintf("law %d", i))
			if i == 4 {
				e.Author, e.Status, e.Area = "u-2", "kept", "capital"
			}
			if _, err := store.Create(ctx, e); err != nil {
				t.Fatalf("create: %v", err)
			}
		}
		if got, _ := store.List(ctx, ContentFilter{Author: "u-2"}); len(got) != 1 || got[0].Status != "kept" {
			t.Errorf("by author = %+v", got)
		}
		if got, _ := store.List(ctx, ContentFilter{Status: "kept", Area: "capital"}); len(got) != 1 {
			t.Errorf("by status and area = %d", len(got))
		}
		if got, _ := store.List(ctx, ContentFilter{Type: "guide"}); len(got) != 0 {
			t.Errorf("by another type = %d", len(got))
		}
		first, _ := store.List(ctx, ContentFilter{Type: "law", Limit: 2})
		second, _ := store.List(ctx, ContentFilter{Type: "law", Limit: 2, After: first[len(first)-1].ID})
		third, _ := store.List(ctx, ContentFilter{Type: "law", Limit: 2, After: second[len(second)-1].ID})
		seen := map[string]bool{}
		for _, page := range [][]ContentEntry{first, second, third} {
			for _, e := range page {
				if seen[e.ID] {
					t.Errorf("%s appeared on two pages", e.ID)
				}
				seen[e.ID] = true
			}
		}
		if len(first) != 2 || len(second) != 2 || len(third) != 1 || len(seen) != 5 {
			t.Errorf("pages = %d %d %d, seen %d", len(first), len(second), len(third), len(seen))
		}
	})

	t.Run("the daily count includes what was deleted", func(t *testing.T) {
		store, clock := fresh(t)
		start := clock.Now()
		a, _ := store.Create(ctx, lawEntry("u-1", "a"))
		_, _ = store.Create(ctx, lawEntry("u-1", "b"))
		_, _ = store.Create(ctx, lawEntry("u-2", "c"))
		_ = store.Delete(ctx, a.ID, "u-1")
		clock.Advance(48 * time.Hour)
		_, _ = store.Create(ctx, lawEntry("u-1", "d"))
		if n, _ := store.CountSince(ctx, "law", "u-1", start); n != 3 {
			t.Errorf("since start = %d, want 3 including the deleted one", n)
		}
		if n, _ := store.CountSince(ctx, "law", "u-1", clock.Now().Add(-24*time.Hour)); n != 1 {
			t.Errorf("since yesterday = %d, want 1", n)
		}
	})

	t.Run("drafts expire and are counted per author", func(t *testing.T) {
		store, clock := fresh(t)
		draft, err := store.PutDraft(ctx, ContentDraft{Type: "guide", Author: "u-1", Step: "2", Data: map[string]string{"title": "Soil"}})
		if err != nil {
			t.Fatalf("put: %v", err)
		}
		got, err := store.GetDraft(ctx, draft.ID)
		if err != nil || got.Data["title"] != "Soil" || got.Step != "2" {
			t.Errorf("draft = %+v, %v", got, err)
		}
		draft.Step = "3"
		if _, err := store.PutDraft(ctx, draft); err != nil {
			t.Fatalf("re-put: %v", err)
		}
		if got, _ := store.GetDraft(ctx, draft.ID); got.Step != "3" {
			t.Errorf("step = %q after an update", got.Step)
		}
		if n, _ := store.CountDrafts(ctx, "guide", "u-1"); n != 1 {
			t.Errorf("drafts = %d", n)
		}
		if n, _ := store.CountDrafts(ctx, "guide", "u-2"); n != 0 {
			t.Errorf("another author's drafts = %d", n)
		}
		clock.Advance(contentDraftTTL + time.Minute)
		if _, err := store.GetDraft(ctx, draft.ID); !errors.Is(err, ErrContentNotFound) {
			t.Errorf("an expired draft read as %v", err)
		}
		if n, _ := store.CountDrafts(ctx, "guide", "u-1"); n != 0 {
			t.Errorf("expired drafts still counted: %d", n)
		}
		if purged, _ := store.PurgeExpiredDrafts(ctx); purged != 1 {
			t.Errorf("purged %d drafts", purged)
		}
	})

	t.Run("search ranks plain words and skips deleted and other types", func(t *testing.T) {
		store, _ := fresh(t)
		add := func(typ, title, phrases, body string) ContentEntry {
			e := lawEntry("seed", title)
			e.Type, e.Body, e.Fields = typ, body, map[string]string{"phrases": phrases}
			made, err := store.Create(ctx, e)
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			return made
		}
		trees := add("law", "Tree felling prevent", "stop people cutting trees\nprotect forest", "On event Chop Tree then Prevent")
		add("law", "Road block pay", "pay citizens for roads", "On event Tamp Road then Pay Citizen")
		gone := add("law", "Old tree law", "cutting trees", "Prevent tree cutting")
		_ = store.Delete(ctx, gone.ID, "staff")
		add("guide", "Trees for beginners", "cutting trees", "A guide")

		hits, err := store.Search(ctx, ContentSearch{Type: "law", Terms: []string{"stop people cutting trees near town"}})
		if err != nil || len(hits) == 0 || hits[0].Entry.ID != trees.ID {
			t.Fatalf("hits = %+v, err %v", hits, err)
		}
		for _, hit := range hits {
			if hit.Entry.Type != "law" || hit.Entry.ID == gone.ID {
				t.Errorf("returned %s (%s)", hit.Entry.Title, hit.Entry.Type)
			}
		}
		if len(hits) > 1 && hits[0].Score <= hits[1].Score {
			t.Errorf("scores do not rank: %v then %v", hits[0].Score, hits[1].Score)
		}
		if hits, _ := store.Search(ctx, ContentSearch{Type: "law", Terms: []string{"protect forest"}}); len(hits) != 1 || hits[0].Entry.ID != trees.ID {
			t.Errorf("a phrase did not find its law: %+v", hits)
		}
		if hits, _ := store.Search(ctx, ContentSearch{Type: "law", Terms: []string{"the and of"}}); len(hits) != 0 {
			t.Errorf("stop words matched %d entries", len(hits))
		}
		if hits, _ := store.Search(ctx, ContentSearch{Type: "law", Terms: []string{"x'); DROP TABLE content_entries;--"}}); len(hits) != 0 {
			t.Errorf("hostile text matched %d", len(hits))
		}
		if hits, _ := store.Search(ctx, ContentSearch{Type: "law", Terms: []string{"road tree"}, Limit: 1}); len(hits) != 1 {
			t.Errorf("limit gave %d", len(hits))
		}
		if hits, _ := store.Search(ctx, ContentSearch{Type: "law", Terms: []string{"pay roads"}}); len(hits) != 1 || hits[0].Entry.Title != "Road block pay" {
			t.Errorf("expansion terms OR together: %+v", hits)
		}
	})

	t.Run("feedback keeps the entry and the query, in order", func(t *testing.T) {
		store, _ := fresh(t)
		first, err := store.PutQuery(ctx, "law", "Stop  TREE cutting")
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		if again, _ := store.PutQuery(ctx, "law", "stop tree cutting"); again != first {
			t.Errorf("the same words got two ids: %s %s", first, again)
		}
		_ = store.AddFeedback(ctx, ContentFeedback{Type: "law", EntryID: "e-aaaaaaaaaaaa", QueryID: first, Helped: true})
		_ = store.AddFeedback(ctx, ContentFeedback{Type: "law", EntryID: "e-bbbbbbbbbbbb", QueryID: first})
		_ = store.AddFeedback(ctx, ContentFeedback{Type: "guide", EntryID: "e-cccccccccccc", QueryID: first})
		rows, err := store.Feedback(ctx, "law", 10)
		if err != nil || len(rows) != 2 || rows[0].EntryID != "e-bbbbbbbbbbbb" || rows[0].Helped || rows[1].Query != "stop tree cutting" {
			t.Errorf("rows = %+v, %v", rows, err)
		}
	})

	t.Run("a blob reads back and a second put changes nothing", func(t *testing.T) {
		store, _ := fresh(t)
		blob := ContentBlob{Sha256: "abc123", Mime: "image/png", Bytes: []byte{1, 2, 3}}
		if err := store.PutBlob(ctx, blob); err != nil {
			t.Fatalf("put: %v", err)
		}
		if err := store.PutBlob(ctx, ContentBlob{Sha256: "abc123", Mime: "image/jpeg", Bytes: []byte{9}}); err != nil {
			t.Fatalf("second put: %v", err)
		}
		got, err := store.GetBlob(ctx, "abc123")
		if err != nil || got.Mime != "image/png" || !bytes.Equal(got.Bytes, []byte{1, 2, 3}) {
			t.Errorf("blob = %+v, %v", got, err)
		}
		if _, err := store.GetBlob(ctx, "nope"); !errors.Is(err, ErrContentNotFound) {
			t.Errorf("missing blob: %v", err)
		}
		if total, err := store.BlobBytes(ctx); err != nil || total != 3 {
			t.Errorf("blob total = %d, %v", total, err)
		}
	})

	t.Run("a finished draft can be dropped", func(t *testing.T) {
		store, _ := fresh(t)
		draft, _ := store.PutDraft(ctx, ContentDraft{Type: "guide", Author: "u-1", Step: "1"})
		if err := store.DeleteDraft(ctx, draft.ID); err != nil {
			t.Fatalf("delete: %v", err)
		}
		if _, err := store.GetDraft(ctx, draft.ID); !errors.Is(err, ErrContentNotFound) {
			t.Errorf("a dropped draft read as %v", err)
		}
	})
}
