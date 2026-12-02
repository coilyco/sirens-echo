package seedsync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	// The image's zone database is not a contract this package can lean on.
	_ "time/tzdata"

	"github.com/bwmarrin/discordgo"
)

// Discord is read and never written: this interface holds no verb that posts.
type Discord interface {
	Channel(channelID string, options ...discordgo.RequestOption) (*discordgo.Channel, error)
	GuildThreadsActive(guildID string, options ...discordgo.RequestOption) (*discordgo.ThreadsList, error)
	ThreadsArchived(
		channelID string, before *time.Time, limit int, options ...discordgo.RequestOption,
	) (*discordgo.ThreadsList, error)
	ChannelMessages(
		channelID string, limit int, beforeID, afterID, aroundID string, options ...discordgo.RequestOption,
	) ([]*discordgo.Message, error)
}

// Sync is one wiring of a forum to a Notion page.
type Sync struct {
	Discord Discord
	Notion  *Notion
	// ForumID is the forum whose posts are businesses.
	ForumID string
	// PageID is the Notion page holding the databases.
	PageID string
	// Location dates a request. Nil is UTC.
	Location *time.Location
}

// Result is what one run read, and wrote or would write.
type Result struct {
	DryRun       bool
	Forum        int
	RequestPosts int
	HasLedger    bool
	// Categories and Requests are nil when that half failed.
	Categories *CategoryPlan
	Requests   *RequestPlan
	Failures   []string
}

type forumPost struct {
	Thread
	messages []*discordgo.Message
}

func (s *Sync) archived(ctx context.Context) ([]*discordgo.Channel, error) {
	var all []*discordgo.Channel
	var before *time.Time
	for {
		page, err := s.Discord.ThreadsArchived(s.ForumID, before, pageSize, discordgo.WithContext(ctx))
		if err != nil {
			return nil, fmt.Errorf("discord archived posts: %w", err)
		}
		all = append(all, page.Threads...)
		if !page.HasMore || len(page.Threads) == 0 {
			return all, nil
		}
		last := page.Threads[len(page.Threads)-1].ThreadMetadata
		if last == nil {
			return all, nil
		}
		before = &last.ArchiveTimestamp
	}
}

func (s *Sync) messages(ctx context.Context, thread string) ([]*discordgo.Message, error) {
	var all []*discordgo.Message
	before := ""
	for {
		page, err := s.Discord.ChannelMessages(thread, pageSize, before, "", "", discordgo.WithContext(ctx))
		if err != nil {
			return nil, fmt.Errorf("discord post messages: %w", err)
		}
		all = append(all, page...)
		if len(page) < pageSize {
			return all, nil
		}
		before = page[len(page)-1].ID
	}
}

// readForum is every post in the forum, with its tag names and its messages.
func (s *Sync) readForum(ctx context.Context) ([]forumPost, error) {
	forum, err := s.Discord.Channel(s.ForumID, discordgo.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("discord forum: %w", err)
	}
	tags := map[string]string{}
	for _, tag := range forum.AvailableTags {
		tags[tag.ID] = tag.Name
	}
	active, err := s.Discord.GuildThreadsActive(forum.GuildID, discordgo.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("discord active posts: %w", err)
	}
	archived, err := s.archived(ctx)
	if err != nil {
		return nil, err
	}
	var posts []forumPost
	seen := map[string]bool{}
	total, withText := 0, 0
	for _, thread := range append(active.Threads, archived...) {
		if thread.ParentID != s.ForumID || seen[thread.ID] {
			continue
		}
		seen[thread.ID] = true
		post := forumPost{Thread: Thread{ID: thread.ID, Name: thread.Name}}
		for _, id := range thread.AppliedTags {
			if name := tags[id]; name != "" {
				post.Tags = append(post.Tags, name)
			}
		}
		if post.messages, err = s.messages(ctx, thread.ID); err != nil {
			return nil, err
		}
		for _, message := range post.messages {
			total++
			if message.Content != "" {
				withText++
			}
		}
		posts = append(posts, post)
	}
	if total > 0 && withText == 0 {
		return nil, errors.New("discord returned no message text: the bot needs the Message Content intent")
	}
	return posts, nil
}

func (s *Sync) items(ctx context.Context, source string) ([]Item, error) {
	records, err := s.Notion.rows(ctx, "Items", source)
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, record := range records {
		if name := plain(record.Properties["Name"]); name != "" {
			items = append(items, Item{ID: record.ID, Name: name})
		}
	}
	return items, nil
}

func (s *Sync) businesses(ctx context.Context, industries string) ([]Business, error) {
	source, err := s.Notion.related(ctx, industries, "Businesses")
	if err != nil {
		return nil, err
	}
	records, err := s.Notion.rows(ctx, "Businesses", source)
	if err != nil {
		return nil, err
	}
	rows := make([]Business, 0, len(records))
	for _, record := range records {
		row := Business{
			ID: record.ID, Name: titleOf(record.Properties),
			CategoryIDs: relationIDs(record.Properties["Categories"]),
		}
		if link := record.Properties["Forum post"].URL; link != nil {
			parts := strings.Split(strings.TrimRight(*link, "/"), "/")
			row.ThreadID = parts[len(parts)-1]
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// categories also returns each post's business name, for the request ledger.
func (s *Sync) categories(
	ctx context.Context, itemSource string, posts []forumPost, names map[string]string, dryRun bool,
) (*CategoryPlan, error) {
	industries, err := s.Notion.related(ctx, itemSource, "Industry")
	if err != nil {
		return nil, err
	}
	businesses, err := s.businesses(ctx, industries)
	if err != nil {
		return nil, err
	}
	threads := make([]Thread, 0, len(posts))
	for _, post := range posts {
		threads = append(threads, post.Thread)
		if business, ok := BusinessFor(post.Thread, businesses); ok {
			names[post.ID] = business.Name
		}
	}
	records, err := s.Notion.rows(ctx, "Industries", industries)
	if err != nil {
		return nil, err
	}
	rows := make([]Category, 0, len(records))
	for _, record := range records {
		row := Category{
			ID: record.ID, Name: titleOf(record.Properties),
			ForumTag: plain(record.Properties["Forum tag"]),
		}
		if status := record.Properties["Status"].Select; status != nil {
			row.Status = status.Name
		}
		rows = append(rows, row)
	}
	plan := PlanCategories(threads, businesses, rows)
	if dryRun {
		return &plan, nil
	}
	for _, change := range plan.Changes {
		body := object{"properties": object{"Categories": relationValue(change.CategoryIDs...)}}
		if err := s.Notion.call(ctx, "Business update", http.MethodPatch, "pages/"+change.ID, body, nil); err != nil {
			return nil, err
		}
	}
	return &plan, nil
}

func requestPosts(posts []forumPost, names map[string]string, location *time.Location) []Post {
	var out []Post
	for _, post := range posts {
		business := names[post.ID]
		if business == "" {
			business = post.Name
		}
		for _, message := range post.messages {
			if message.Author != nil && message.Author.Bot {
				continue
			}
			lines, ok := ParseRequest(message.Content)
			if !ok {
				continue
			}
			out = append(out, Post{
				ID: message.ID, Business: business, Lines: lines,
				Date: message.Timestamp.In(location).Format(time.DateOnly),
			})
		}
	}
	return out
}

func newRowProperties(row NewRow) object {
	return object{
		"Line":     object{"title": textValue(row.Text)},
		"Key":      object{"rich_text": textValue(row.Key)},
		"Business": object{"rich_text": textValue(row.Business)},
		"Quantity": object{"number": row.Quantity},
		"Item":     relationValue(row.ItemID),
		"Date":     object{"date": object{"start": row.Date}},
	}
}

func editProperties(edit Edit) object {
	properties := object{"Item": relationValue(edit.ItemID)}
	if edit.Relined {
		properties["Line"] = object{"title": textValue(edit.Text)}
		properties["Quantity"] = object{"number": edit.Quantity}
	}
	return properties
}

func (s *Sync) writeRequests(
	ctx context.Context, source string, plan RequestPlan, meta string, now time.Time,
) error {
	create := func(properties object) error {
		body := object{
			"parent":     object{"type": "data_source_id", "data_source_id": source},
			"properties": properties,
		}
		return s.Notion.call(ctx, "Requests create", http.MethodPost, "pages", body, nil)
	}
	change := func(id string, properties object) error {
		body := object{"properties": properties}
		return s.Notion.call(ctx, "Requests update", http.MethodPatch, "pages/"+id, body, nil)
	}
	for _, row := range plan.Create {
		if err := create(newRowProperties(row)); err != nil {
			return err
		}
	}
	for _, edit := range plan.Update {
		if err := change(edit.ID, editProperties(edit)); err != nil {
			return err
		}
	}
	for _, id := range plan.Ignore {
		if err := change(id, object{"Ignore": object{"checkbox": true}}); err != nil {
			return err
		}
	}
	stamp := object{
		"Date":   object{"date": object{"start": now.UTC().Format(time.RFC3339)}},
		"Ignore": object{"checkbox": true},
	}
	if meta != "" {
		return change(meta, stamp)
	}
	stamp["Key"] = object{"rich_text": textValue(SyncKey)}
	stamp["Line"] = object{"title": textValue("last sync")}
	return create(stamp)
}

func (s *Sync) requests(
	ctx context.Context, children []record, items []Item, posts []Post, dryRun bool, now time.Time,
) (*RequestPlan, bool, error) {
	_, has := databaseBlock(children, "Requests")
	var source, meta string
	var existing []Row
	// Only a dry run goes on without the database: a real one fails, named.
	if has || !dryRun {
		var err error
		if source, err = s.Notion.dataSource(ctx, children, "Requests"); err != nil {
			return nil, has, err
		}
		records, err := s.Notion.rows(ctx, "Requests", source)
		if err != nil {
			return nil, has, err
		}
		for _, record := range records {
			p := record.Properties
			row := Row{ID: record.ID, Key: plain(p["Key"]), Text: plain(p["Line"]), Ignore: p["Ignore"].Checkbox}
			if ids := relationIDs(p["Item"]); len(ids) > 0 {
				row.ItemID = ids[0]
			}
			if row.Key == SyncKey {
				meta = row.ID
			}
			existing = append(existing, row)
		}
	}
	plan := PlanRequests(posts, items, existing)
	if dryRun {
		return &plan, has, nil
	}
	if err := s.writeRequests(ctx, source, plan, meta, now); err != nil {
		return nil, has, err
	}
	return &plan, has, nil
}

// Run reads the forum and brings Notion up to it. A dry run writes nothing.
// Categories and requests fail apart, so one does not stop the other.
func (s *Sync) Run(ctx context.Context, dryRun bool, now time.Time) (Result, error) {
	result := Result{DryRun: dryRun}
	posts, err := s.readForum(ctx)
	if err != nil {
		return result, err
	}
	result.Forum = len(posts)
	children, err := s.Notion.children(ctx, s.PageID)
	if err != nil {
		return result, err
	}
	itemSource, err := s.Notion.dataSource(ctx, children, "Items")
	if err != nil {
		return result, err
	}
	items, err := s.items(ctx, itemSource)
	if err != nil {
		return result, err
	}
	names := map[string]string{}
	if result.Categories, err = s.categories(ctx, itemSource, posts, names, dryRun); err != nil {
		result.Failures = append(result.Failures, err.Error())
	}
	location := s.Location
	if location == nil {
		location = time.UTC
	}
	asked := requestPosts(posts, names, location)
	result.RequestPosts = len(asked)
	result.Requests, result.HasLedger, err = s.requests(ctx, children, items, asked, dryRun, now)
	if err != nil {
		result.Failures = append(result.Failures, err.Error())
	}
	return result, nil
}

// Report is the run in lines a person reads.
func (r Result) Report() []string {
	verb := ""
	if r.DryRun {
		verb = "would be "
	}
	lines := []string{fmt.Sprintf("%d forum posts read.", r.Forum)}
	if plan := r.Requests; plan != nil {
		if !r.HasLedger {
			lines = append(lines, "No Requests database yet.")
		}
		lines = append(lines, fmt.Sprintf(
			"Requests: %d request posts, %d rows %screated, %d %supdated, %d %signored, %d lines match no item.",
			r.RequestPosts, len(plan.Create), verb, len(plan.Update), verb, len(plan.Ignore), verb, plan.Unmatched))
	}
	if plan := r.Categories; plan != nil {
		lines = append(lines, fmt.Sprintf("Categories: %d businesses %schanged.", len(plan.Changes), verb))
		for _, change := range plan.Changes {
			lines = append(lines, "  "+change.Name+": "+strings.Join(change.Categories, ", "))
		}
		for _, tag := range plan.UnmatchedTags {
			lines = append(lines, "  Tag with no Industries row: "+tag)
		}
		for _, thread := range plan.UnmatchedThreads {
			lines = append(lines, "  Tagged post with no Businesses row: "+thread.Name)
		}
	}
	for _, failure := range r.Failures {
		lines = append(lines, "FAILED: "+failure)
	}
	return lines
}
