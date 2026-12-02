package seedsync

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

type fakeForum struct{ blank bool }

func (fakeForum) Channel(id string, _ ...discordgo.RequestOption) (*discordgo.Channel, error) {
	return &discordgo.Channel{
		ID: id, GuildID: "g1",
		AvailableTags: []discordgo.ForumTag{{ID: "tag1", Name: "category:metals"}},
	}, nil
}

func (fakeForum) GuildThreadsActive(string, ...discordgo.RequestOption) (*discordgo.ThreadsList, error) {
	return &discordgo.ThreadsList{Threads: []*discordgo.Channel{
		{ID: "t1", ParentID: "forum", Name: "Mage Systems", AppliedTags: []string{"tag1"}},
		{ID: "elsewhere", ParentID: "other", Name: "Not a business"},
	}}, nil
}

func (fakeForum) ThreadsArchived(
	string, *time.Time, int, ...discordgo.RequestOption,
) (*discordgo.ThreadsList, error) {
	return &discordgo.ThreadsList{}, nil
}

func (f fakeForum) ChannelMessages(
	string, int, string, string, string, ...discordgo.RequestOption,
) ([]*discordgo.Message, error) {
	content := "I request from your business\n- 40 iron nails"
	if f.blank {
		content = ""
	}
	at := time.Date(2026, 12, 2, 7, 30, 0, 0, time.UTC)
	return []*discordgo.Message{
		{ID: "m1", Content: content, Timestamp: at, Author: &discordgo.User{}},
		{ID: "m2", Content: content, Timestamp: at, Author: &discordgo.User{Bot: true}},
	}, nil
}

type sent struct {
	method, route, body string
}

type fakeNotion struct {
	mu      sync.Mutex
	writes  []sent
	ledger  bool
	refuse  bool
	limited int
}

const notionReplies = `{
 "blocks/page/children": {"results": [
   {"id": "idb", "child_database": {"title": "Items"}} %s]},
 "databases/idb": {"data_sources": [{"id": "items"}]},
 "databases/rdb": {"data_sources": [{"id": "requests"}]},
 "data_sources/items": {"properties": {"Industry": {"relation": {"data_source_id": "industries"}}}},
 "data_sources/industries": {"properties": {"Businesses": {"relation": {"data_source_id": "businesses"}}}},
 "data_sources/items/query": {"results": [
   {"id": "i-nails", "properties": {"Name": {"type": "title", "title": [{"plain_text": "Iron Nails"}]}}}]},
 "data_sources/industries/query": {"results": [
   {"id": "c-metals", "properties": {"Name": {"type": "title", "title": [{"plain_text": "Metals"}]}}}]},
 "data_sources/businesses/query": {"results": [
   {"id": "b1", "properties": {
     "Name": {"type": "title", "title": [{"plain_text": "Mage Systems LLC"}]},
     "Forum post": {"type": "url", "url": "https://discord.com/channels/g1/t1/"},
     "Categories": {"type": "relation", "relation": []}}}]},
 "data_sources/requests/query": {"results": []}
}`

func (n *fakeNotion) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.limited > 0 {
		n.limited--
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	route := strings.TrimPrefix(r.URL.Path, "/")
	write := r.Method == http.MethodPatch || (r.Method == http.MethodPost && route == "pages")
	if write {
		body, _ := io.ReadAll(r.Body)
		n.writes = append(n.writes, sent{r.Method, route, string(body)})
		if n.refuse {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"code":"restricted_resource","message":"Insufficient permissions"}`)
			return
		}
		_, _ = io.WriteString(w, `{}`)
		return
	}
	ledger := ""
	if n.ledger {
		ledger = `, {"id": "rdb", "child_database": {"title": "Requests"}}`
	}
	var replies map[string]json.RawMessage
	if err := json.Unmarshal([]byte(strings.Replace(notionReplies, "%s", ledger, 1)), &replies); err != nil {
		panic(err)
	}
	reply, ok := replies[route]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_, _ = w.Write(reply)
}

func run(t *testing.T, notion *fakeNotion, forum fakeForum, dryRun bool) (Result, error) {
	t.Helper()
	server := httptest.NewServer(notion)
	t.Cleanup(server.Close)
	losAngeles, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	var waited []time.Duration
	s := &Sync{
		Discord: forum, ForumID: "forum", PageID: "page", Location: losAngeles,
		Notion: &Notion{
			Token: "secret", BaseURL: server.URL, HTTP: server.Client(),
			Retries: 4, RetryCap: time.Minute,
			Wait: func(_ context.Context, d time.Duration) error { waited = append(waited, d); return nil },
		},
	}
	return s.Run(context.Background(), dryRun, time.Date(2026, 12, 2, 23, 0, 0, 0, time.UTC))
}

func TestRunWritesTheLedgerAndTheCategories(t *testing.T) {
	t.Parallel()
	notion := &fakeNotion{ledger: true, limited: 1}
	result, err := run(t, notion, fakeForum{}, false)
	if err != nil || len(result.Failures) != 0 {
		t.Fatalf("err = %v, failures = %v", err, result.Failures)
	}
	if result.Forum != 1 || result.RequestPosts != 1 || len(notion.writes) != 3 {
		t.Fatalf("result = %+v, writes = %+v", result, notion.writes)
	}
	category, row, stamp := notion.writes[0], notion.writes[1], notion.writes[2]
	if category.route != "pages/b1" || !strings.Contains(category.body, `"c-metals"`) {
		t.Errorf("category write = %+v", category)
	}
	// 07:30 UTC is the evening before in Los Angeles, and the linked row names the business.
	for _, want := range []string{`"Mage Systems LLC"`, `"m1:iron nail"`, `"2026-12-01"`, `"number":40`, `"i-nails"`} {
		if !strings.Contains(row.body, want) {
			t.Errorf("request row lacks %s: %s", want, row.body)
		}
	}
	if !strings.Contains(stamp.body, SyncKey) || !strings.Contains(stamp.body, `"checkbox":true`) {
		t.Errorf("freshness row = %s", stamp.body)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	t.Parallel()
	for _, ledger := range []bool{true, false} {
		notion := &fakeNotion{ledger: ledger}
		result, err := run(t, notion, fakeForum{}, true)
		if err != nil || len(result.Failures) != 0 || len(notion.writes) != 0 {
			t.Fatalf("ledger %v: err = %v, result = %+v, writes = %+v", ledger, err, result, notion.writes)
		}
		report := strings.Join(result.Report(), "\n")
		if !strings.Contains(report, "1 rows would be created") {
			t.Errorf("report = %s", report)
		}
	}
}

func TestARefusedWriteIsReportedForEachHalf(t *testing.T) {
	t.Parallel()
	notion := &fakeNotion{ledger: true, refuse: true}
	result, err := run(t, notion, fakeForum{}, false)
	if err != nil || len(result.Failures) != 2 {
		t.Fatalf("err = %v, failures = %v", err, result.Failures)
	}
	for _, failure := range result.Failures {
		if !strings.Contains(failure, strconv.Itoa(http.StatusForbidden)+" restricted_resource") ||
			strings.Contains(failure, "pages/") {
			t.Errorf("failure = %q", failure)
		}
	}
}

func TestForumWithNoTextIsAnError(t *testing.T) {
	t.Parallel()
	_, err := run(t, &fakeNotion{ledger: true}, fakeForum{blank: true}, true)
	if err == nil || !strings.Contains(err.Error(), "Message Content intent") {
		t.Fatalf("err = %v", err)
	}
}
