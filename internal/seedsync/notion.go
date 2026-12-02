package seedsync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	notionAPI     = "https://api.notion.com/v1"
	notionVersion = "2025-09-03"
	// pageSize is the most one Notion or Discord list call returns.
	pageSize = 100
)

// Notion is the part of the Notion API the sync uses.
type Notion struct {
	Token string
	// BaseURL is the public API when empty.
	BaseURL string
	HTTP    *http.Client
	// Retries and RetryCap bound the answer to a 429.
	Retries  int
	RetryCap time.Duration
	// Wait pauses before a retry. Nil sleeps.
	Wait func(context.Context, time.Duration) error
}

type object = map[string]any

type property struct {
	Type     string     `json:"type"`
	Title    []richText `json:"title"`
	RichText []richText `json:"rich_text"`
	Relation []struct {
		ID string `json:"id"`
	} `json:"relation"`
	Checkbox bool    `json:"checkbox"`
	URL      *string `json:"url"`
	Select   *struct {
		Name string `json:"name"`
	} `json:"select"`
}

type richText struct {
	PlainText string `json:"plain_text"`
}

type record struct {
	ID            string              `json:"id"`
	Type          string              `json:"type"`
	Properties    map[string]property `json:"properties"`
	ChildDatabase *struct {
		Title string `json:"title"`
	} `json:"child_database"`
}

func sleep(ctx context.Context, wait time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}

// call names a failure by its label, so an error carries no route.
func (n *Notion) call(ctx context.Context, label, method, route string, body, into any) error {
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("notion %s: encode: %w", label, err)
		}
		payload = encoded
	}
	base, client, wait := n.BaseURL, n.HTTP, n.Wait
	if base == "" {
		base = notionAPI
	}
	if client == nil {
		client = http.DefaultClient
	}
	if wait == nil {
		wait = sleep
	}
	for attempt := 0; ; attempt++ {
		request, err := http.NewRequestWithContext(ctx, method, base+"/"+route, bytes.NewReader(payload))
		if err != nil {
			return fmt.Errorf("notion %s: build request: %w", label, err)
		}
		request.Header.Set("Authorization", "Bearer "+n.Token)
		request.Header.Set("Notion-Version", notionVersion)
		request.Header.Set("Content-Type", "application/json")
		response, err := client.Do(request)
		if err != nil {
			return fmt.Errorf("notion %s: transport failed: %w", label, ctx.Err())
		}
		raw, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil {
			return fmt.Errorf("notion %s: read reply: %w", label, err)
		}
		if response.StatusCode == http.StatusTooManyRequests && attempt < n.Retries {
			seconds, err := strconv.Atoi(response.Header.Get("Retry-After"))
			if err != nil || seconds < 1 {
				seconds = 1
			}
			if pause := time.Duration(seconds) * time.Second; pause <= n.RetryCap {
				if err := wait(ctx, pause); err != nil {
					return fmt.Errorf("notion %s: %w", label, err)
				}
				continue
			}
		}
		if response.StatusCode >= http.StatusMultipleChoices {
			var failure struct{ Code, Message string }
			_ = json.Unmarshal(raw, &failure)
			return fmt.Errorf("notion %s failed: HTTP %d %s %s",
				label, response.StatusCode, failure.Code, failure.Message)
		}
		if into == nil {
			return nil
		}
		if err := json.Unmarshal(raw, into); err != nil {
			return fmt.Errorf("notion %s: decode: %w", label, err)
		}
		return nil
	}
}

type listing struct {
	Results    []record `json:"results"`
	HasMore    bool     `json:"has_more"`
	NextCursor string   `json:"next_cursor"`
}

func (n *Notion) children(ctx context.Context, page string) ([]record, error) {
	var all []record
	for cursor := ""; ; {
		route := "blocks/" + page + "/children?page_size=" + strconv.Itoa(pageSize)
		if cursor != "" {
			route += "&start_cursor=" + url.QueryEscape(cursor)
		}
		var got listing
		if err := n.call(ctx, "page children", http.MethodGet, route, nil, &got); err != nil {
			return nil, err
		}
		all = append(all, got.Results...)
		if !got.HasMore {
			return all, nil
		}
		cursor = got.NextCursor
	}
}

func (n *Notion) rows(ctx context.Context, label, source string) ([]record, error) {
	var all []record
	body := object{"page_size": pageSize}
	for {
		var got listing
		route := "data_sources/" + source + "/query"
		if err := n.call(ctx, label+" query", http.MethodPost, route, body, &got); err != nil {
			return nil, err
		}
		all = append(all, got.Results...)
		if !got.HasMore {
			return all, nil
		}
		body["start_cursor"] = got.NextCursor
	}
}

func databaseBlock(children []record, title string) (string, bool) {
	for _, block := range children {
		if block.ChildDatabase != nil && block.ChildDatabase.Title == title {
			return block.ID, true
		}
	}
	return "", false
}

// dataSource finds a database by its title under the page, so no id is configured.
func (n *Notion) dataSource(ctx context.Context, children []record, title string) (string, error) {
	block, ok := databaseBlock(children, title)
	if !ok {
		return "", fmt.Errorf("notion page has no %q database the integration can see", title)
	}
	var database struct {
		DataSources []struct {
			ID string `json:"id"`
		} `json:"data_sources"`
	}
	if err := n.call(ctx, title+" database", http.MethodGet, "databases/"+block, nil, &database); err != nil {
		return "", err
	}
	if len(database.DataSources) == 0 {
		return "", fmt.Errorf("notion %q database has no data source", title)
	}
	return database.DataSources[0].ID, nil
}

// related follows a relation property to the data source it points at.
func (n *Notion) related(ctx context.Context, source, name string) (string, error) {
	var schema struct {
		Properties map[string]struct {
			Relation *struct {
				DataSourceID string `json:"data_source_id"`
			} `json:"relation"`
		} `json:"properties"`
	}
	if err := n.call(ctx, name+" schema", http.MethodGet, "data_sources/"+source, nil, &schema); err != nil {
		return "", err
	}
	target := schema.Properties[name].Relation
	if target == nil || target.DataSourceID == "" {
		return "", fmt.Errorf("notion %q relation is not visible: share its database with the integration", name)
	}
	return target.DataSourceID, nil
}

func plain(value property) string {
	parts := value.Title
	if len(parts) == 0 {
		parts = value.RichText
	}
	var text strings.Builder
	for _, part := range parts {
		text.WriteString(part.PlainText)
	}
	return strings.TrimSpace(text.String())
}

func titleOf(properties map[string]property) string {
	for _, value := range properties {
		if value.Type == "title" {
			return plain(value)
		}
	}
	return ""
}

func relationIDs(value property) []string {
	ids := make([]string, 0, len(value.Relation))
	for _, entry := range value.Relation {
		ids = append(ids, entry.ID)
	}
	return ids
}

func textValue(content string) []object {
	return []object{{"type": "text", "text": object{"content": content}}}
}

func relationValue(ids ...string) object {
	entries := []object{}
	for _, id := range ids {
		if id != "" {
			entries = append(entries, object{"id": id})
		}
	}
	return object{"relation": entries}
}
