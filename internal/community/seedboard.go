package community

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/coilyco/sirens-echo/internal/seedsync"
)

// SeedConfig wires one business forum to one Notion page. Zero is off. See
// docs/sirens-echo-seed.md.
type SeedConfig struct {
	ForumID, NotionToken, NotionPage string
	Location                         *time.Location
}

// Enabled reports a wired sync.
func (c SeedConfig) Enabled() bool { return c.ForumID != "" }

// LoadSeedConfig takes all three settings or none: a half-wired sync stops boot.
func LoadSeedConfig(getenv func(string) string) (SeedConfig, error) {
	names := []string{"SIRENS_ECHO_SEED_FORUM_ID", "SIRENS_ECHO_SEED_NOTION_TOKEN", "SIRENS_ECHO_SEED_NOTION_PAGE"}
	values := make([]string, len(names))
	var missing []string
	for i, name := range names {
		if values[i] = strings.TrimSpace(getenv(name)); values[i] == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) == len(names) {
		return SeedConfig{}, nil
	}
	if len(missing) > 0 {
		return SeedConfig{}, fmt.Errorf("seed sync is partly wired, missing env: %v", missing)
	}
	if !discordSnowflake.MatchString(values[0]) {
		return SeedConfig{}, fmt.Errorf("%s must be a numeric snowflake", names[0])
	}
	zone := strings.TrimSpace(getenv("SIRENS_ECHO_SEED_TIMEZONE"))
	location, err := time.LoadLocation(zone)
	if err != nil {
		return SeedConfig{}, fmt.Errorf("SIRENS_ECHO_SEED_TIMEZONE: %w", err)
	}
	return SeedConfig{ForumID: values[0], NotionToken: values[1], NotionPage: values[2], Location: location}, nil
}

// NewSeedSync builds the sync over a Discord reader.
func NewSeedSync(discord seedsync.Discord, cfg SeedConfig) *seedsync.Sync {
	return &seedsync.Sync{
		Discord: discord, ForumID: cfg.ForumID, PageID: cfg.NotionPage, Location: cfg.Location,
		Notion: &seedsync.Notion{
			Token: cfg.NotionToken, HTTP: &http.Client{Timeout: seedSyncTimeout},
			Retries: seedSyncRetries, RetryCap: seedSyncRetryCap,
		},
	}
}

// keepSeedBoard runs the sync at startup and on a timer, and returns a stop.
func (a *Agent) keepSeedBoard(ctx context.Context) func() {
	if !a.cfg.Seed.Enabled() || a.session == nil {
		return func() {}
	}
	board := NewSeedSync(a.session, a.cfg.Seed)
	running, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(seedSyncEvery)
		defer ticker.Stop()
		for {
			a.syncSeedBoard(running, board)
			select {
			case <-running.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// syncSeedBoard logs counts, tag names and post ids, never message text.
func (a *Agent) syncSeedBoard(ctx context.Context, board *seedsync.Sync) {
	ctx, cancel := context.WithTimeout(ctx, seedSyncTimeout)
	defer cancel()
	result, err := board.Run(ctx, false, time.Now())
	if err != nil {
		result.Failures = append(result.Failures, err.Error())
	}
	for _, failure := range result.Failures {
		a.telemetry.Error(ctx, "seed_sync.failed", slog.String("error", failure))
	}
	if err != nil {
		return
	}
	attrs := []slog.Attr{
		slog.Int("forum_posts", result.Forum), slog.Int("request_posts", result.RequestPosts),
	}
	if plan := result.Requests; plan != nil && len(result.Failures) == 0 {
		attrs = append(attrs, slog.Int("rows_created", len(plan.Create)), slog.Int("rows_updated", len(plan.Update)),
			slog.Int("rows_ignored", len(plan.Ignore)), slog.Int("lines_unmatched", plan.Unmatched))
	}
	if plan := result.Categories; plan != nil {
		posts := make([]string, 0, len(plan.UnmatchedThreads))
		for _, thread := range plan.UnmatchedThreads {
			posts = append(posts, thread.ID)
		}
		attrs = append(attrs, slog.Int("businesses_changed", len(plan.Changes)),
			slog.Any("unmatched_tags", plan.UnmatchedTags), slog.Any("unmatched_posts", posts))
	}
	a.telemetry.Info(ctx, "seed_sync.completed", attrs...)
}
