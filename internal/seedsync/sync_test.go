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

type fakeForum struct{}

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

type sent struct {
	method, route, body string
}

type fakeNotion struct {
	mu      sync.Mutex
	routes  []string
	writes  []sent
	refuse  bool
	limited int
}

const notionReplies = `{
 "blocks/page/children": {"results": [
   {"id": "idb", "child_database": {"title": "Items"}},
   {"id": "rdb", "child_database": {"title": "Requests"}}]},
 "databases/idb": {"data_sources": [{"id": "items"}]},
 "databases/rdb": {"data_sources": [{"id": "requests"}]},
 "data_sources/items": {"properties": {"Industry": {"relation": {"data_source_id": "industries"}}}},
 "data_sources/industries": {"properties": {"Businesses": {"relation": {"data_source_id": "businesses"}}}},
 "data_sources/industries/query": {"results": [
   {"id": "c-metals", "properties": {"Name": {"type": "title", "title": [{"plain_text": "Metals"}]}}}]},
 "data_sources/businesses/query": {"results": [
   {"id": "b1", "properties": {
     "Name": {"type": "title", "title": [{"plain_text": "Mage Systems LLC"}]},
     "Forum post": {"type": "url", "url": "https://discord.com/channels/g1/t1/"},
     "Categories": {"type": "relation", "relation": []}}}]}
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
	n.routes = append(n.routes, route)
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
	var replies map[string]json.RawMessage
	if err := json.Unmarshal([]byte(notionReplies), &replies); err != nil {
		panic(err)
	}
	reply, ok := replies[route]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_, _ = w.Write(reply)
}

func run(t *testing.T, notion *fakeNotion, dryRun bool) (Result, error) {
	t.Helper()
	server := httptest.NewServer(notion)
	t.Cleanup(server.Close)
	s := &Sync{
		Discord: fakeForum{}, ForumID: "forum", PageID: "page",
		Notion: &Notion{
			Token: "secret", BaseURL: server.URL, HTTP: server.Client(),
			Retries: 4, RetryCap: time.Minute,
			Wait: func(context.Context, time.Duration) error { return nil },
		},
	}
	return s.Run(context.Background(), dryRun)
}

// The page still holds a Requests database here, and the sync never goes near it.
func TestRunWritesCategoriesAndNeverTouchesRequests(t *testing.T) {
	t.Parallel()
	notion := &fakeNotion{limited: 1}
	result, err := run(t, notion, false)
	if err != nil || len(result.Failures) != 0 {
		t.Fatalf("err = %v, failures = %v", err, result.Failures)
	}
	if result.Forum != 1 || len(notion.writes) != 1 {
		t.Fatalf("result = %+v, writes = %+v", result, notion.writes)
	}
	if category := notion.writes[0]; category.route != "pages/b1" || !strings.Contains(category.body, `"c-metals"`) {
		t.Errorf("category write = %+v", category)
	}
	for _, route := range notion.routes {
		if strings.Contains(route, "rdb") || strings.Contains(route, "requests") || route == "pages" {
			t.Errorf("the sync reached %q", route)
		}
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	t.Parallel()
	notion := &fakeNotion{}
	result, err := run(t, notion, true)
	if err != nil || len(result.Failures) != 0 || len(notion.writes) != 0 {
		t.Fatalf("err = %v, result = %+v, writes = %+v", err, result, notion.writes)
	}
	if report := strings.Join(result.Report(), "\n"); !strings.Contains(report, "1 businesses would be changed") {
		t.Errorf("report = %s", report)
	}
}

func TestARefusedWriteIsReportedWithoutItsRoute(t *testing.T) {
	t.Parallel()
	result, err := run(t, &fakeNotion{refuse: true}, false)
	if err != nil || len(result.Failures) != 1 {
		t.Fatalf("err = %v, failures = %v", err, result.Failures)
	}
	failure := result.Failures[0]
	if !strings.Contains(failure, strconv.Itoa(http.StatusForbidden)+" restricted_resource") ||
		strings.Contains(failure, "pages/") {
		t.Errorf("failure = %q", failure)
	}
}
