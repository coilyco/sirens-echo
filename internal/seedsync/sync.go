package seedsync

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Discord is read and never written, and only post names and tags: this interface
// holds no verb that posts or that reads a message (COI-4277).
type Discord interface {
	Channel(channelID string, options ...discordgo.RequestOption) (*discordgo.Channel, error)
	GuildThreadsActive(guildID string, options ...discordgo.RequestOption) (*discordgo.ThreadsList, error)
	ThreadsArchived(
		channelID string, before *time.Time, limit int, options ...discordgo.RequestOption,
	) (*discordgo.ThreadsList, error)
}

// Sync is one wiring of a forum to a Notion page.
type Sync struct {
	Discord Discord
	Notion  *Notion
	// ForumID is the forum whose posts are businesses.
	ForumID string
	// PageID is the Notion page holding the databases.
	PageID string
}

// Result is what one run read, and wrote or would write.
type Result struct {
	DryRun bool
	Forum  int
	// Categories is nil when the category sync failed.
	Categories *CategoryPlan
	Failures   []string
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

// readForum is every post in the forum, with its tag names.
func (s *Sync) readForum(ctx context.Context) ([]Thread, error) {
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
	var posts []Thread
	seen := map[string]bool{}
	for _, thread := range append(active.Threads, archived...) {
		if thread.ParentID != s.ForumID || seen[thread.ID] {
			continue
		}
		seen[thread.ID] = true
		post := Thread{ID: thread.ID, Name: thread.Name}
		for _, id := range thread.AppliedTags {
			if name := tags[id]; name != "" {
				post.Tags = append(post.Tags, name)
			}
		}
		posts = append(posts, post)
	}
	return posts, nil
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

func (s *Sync) categories(
	ctx context.Context, itemSource string, threads []Thread, dryRun bool,
) (*CategoryPlan, error) {
	industries, err := s.Notion.related(ctx, itemSource, "Industry")
	if err != nil {
		return nil, err
	}
	businesses, err := s.businesses(ctx, industries)
	if err != nil {
		return nil, err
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

// Run reads the forum and brings Notion up to it. A dry run writes nothing.
func (s *Sync) Run(ctx context.Context, dryRun bool) (Result, error) {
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
	// Industries has no database block here: it is reached through Items.
	itemSource, err := s.Notion.dataSource(ctx, children, "Items")
	if err != nil {
		return result, err
	}
	if result.Categories, err = s.categories(ctx, itemSource, posts, dryRun); err != nil {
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
