package community

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/jackc/pgx/v5/pgxpool"
)

// COI-5342: a /law add template has to outlive every timed delete and a restart.
// Runs in CI through scripts/ci-job-store-sql.sh, which picks up TestThePostgres*.

// scratchLawAgent opens an agent whose law widget sits on a real Postgres
// store, in a schema of its own so a parallel run cannot see another's rows.
func scratchLawAgent(t *testing.T, pool *pgxpool.Pool) (*Agent, *PostgresContentStore) {
	t.Helper()
	ctx := context.Background()
	store, err := newPostgresContentStore(ctx, pool)
	if err != nil {
		t.Fatalf("content store: %v", err)
	}
	widget, err := newLawWidget(store, nil, func(r widgetRequest) bool { return r.Principal == "staff-1" })
	if err != nil {
		t.Fatalf("widget: %v", err)
	}
	router, _ := newWidgetRouter(widget)
	agent := &Agent{
		telemetry: telemetryOrNoop(nil), widgets: router, content: store,
		access: &AccessPolicy{DirectMessages: DirectMessageAccess{Allow: []string{"u-1", "staff-1"}}},
	}
	agent.ensureRuntimeDefaults()
	return agent, store
}

func scratchSchemaPool(t *testing.T, dsn, schema string) *pgxpool.Pool {
	t.Helper()
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse: %v", redactDSN(err))
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatalf("pool: %v", redactDSN(err))
	}
	return pool
}

func addLaw(t *testing.T, agent *Agent, fields map[string][]string) {
	t.Helper()
	id, _ := encodeCustomID("law", "save", "new")
	responder := &recordingResponder{}
	agent.routeWidgetInteraction(context.Background(), responder,
		dmInteraction("u-1", discordgo.InteractionModalSubmit, nil), &modalSubmit{CustomID: id, Fields: fields})
	if len(responder.responses) != 1 {
		t.Fatalf("responses = %d", len(responder.responses))
	}
}

func TestThePostgresLawTemplateSurvivesThePurgesAndARestart(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SIRENS_ECHO_TEST_JOB_STORE_DSN"))
	if dsn == "" {
		t.Skip("set SIRENS_ECHO_TEST_JOB_STORE_DSN to a scratch database to exercise the SQL")
	}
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

	// The longest text the modal accepts, with line breaks and non-ASCII, so a
	// column or a cast that trims or mangles it shows here.
	line := "On event Harvest, if Not (Is On Owned Deed) then Prevent. Pay 0.5 – éè\n"
	runes := []rune(strings.Repeat(line, 60))[:3000]
	runes[2999] = 'x' // the widget trims trailing space, so end on a letter
	body := string(runes)
	if len([]rune(body)) != 3000 {
		t.Fatalf("fixture length = %d", len([]rune(body)))
	}

	pool := scratchSchemaPool(t, dsn, schema)
	agent, store := scratchLawAgent(t, pool)
	queue, err := newPostgresDiscordEventQueue(ctx, pool)
	if err != nil {
		t.Fatalf("queue: %v", err)
	}
	addLaw(t, agent, map[string][]string{
		"title": {"Keep outsiders off our beach"}, "kind": {"prevent"}, "body": {body},
		"notes": {"stop tourists building near the shore"},
	})
	addLaw(t, agent, map[string][]string{
		"title": {"A template I will delete"}, "kind": {"prevent"}, "body": {"On event Dig then Prevent"},
	})
	mine, _ := store.List(ctx, ContentFilter{Type: "law", Author: "u-1"})
	if len(mine) != 2 {
		t.Fatalf("/law add stored %d entries, want 2", len(mine))
	}
	var kept, doomed ContentEntry
	for _, entry := range mine {
		if entry.Title == "A template I will delete" {
			doomed = entry
		} else {
			kept = entry
		}
	}
	if kept.Body != body {
		at := 0
		for at < len(kept.Body) && at < len(body) && kept.Body[at] == body[at] {
			at++
		}
		t.Fatalf("stored text differs at byte %d (stored %d bytes, pasted %d): stored %q pasted %q",
			at, len(kept.Body), len(body), kept.Body[max(at-10, 0):min(at+20, len(kept.Body))], body[max(at-10, 0):min(at+20, len(body))])
	}
	if err := store.Delete(ctx, doomed.ID, "u-1"); err != nil {
		t.Fatalf("delete: %v", err)
	}

	// The 24h queue sweep, on the same database, for an event a year old.
	old := time.Now().UTC().Add(-400 * 24 * time.Hour)
	if _, err := queue.Offer(ctx, DiscordEvent{Key: "k1", Kind: discordEventMessage, Payload: []byte(`{}`), ReceivedAt: old}); err != nil {
		t.Fatalf("offer: %v", err)
	}
	swept, err := queue.Sweep(ctx, time.Now().Add(-discordQueueRetention))
	if err != nil || swept != 1 {
		t.Fatalf("the queue sweep did not run: swept=%d err=%v", swept, err)
	}

	// The content purge at its harshest: a retention in the past purges every
	// deleted entry, so a live one surviving is not the cutoff being generous.
	saved := contentDeleteRetention
	t.Cleanup(func() { contentDeleteRetention = saved })
	contentDeleteRetention = -24 * time.Hour
	agent.purgeContent(ctx)
	gone, _ := store.List(ctx, ContentFilter{Type: "law", Deleted: true, Author: "u-1"})
	if len(gone) != 0 {
		t.Fatalf("the purge did not run: %d deleted entries remain", len(gone))
	}

	// A restart: a new pool, the schema applied again, a new agent.
	pool.Close()
	pool = scratchSchemaPool(t, dsn, schema)
	t.Cleanup(pool.Close)
	reopened, reopenedStore := scratchLawAgent(t, pool)
	got, err := reopenedStore.Get(ctx, kept.ID)
	if err != nil {
		t.Fatalf("the template is gone after the purges and a restart: %v", err)
	}
	if got.Body != body || got.Title != kept.Title || got.Author != "u-1" || got.Status != "unverified" {
		t.Errorf("the template changed: title=%q status=%q author=%q len=%d", got.Title, got.Status, got.Author, len(got.Body))
	}
	listed, _ := reopenedStore.List(ctx, ContentFilter{Type: "law", Author: "u-1"})
	if len(listed) != 1 {
		t.Errorf("the author's list after the restart has %d entries, want 1", len(listed))
	}
	data := find(t, reopened, "tourists on the shore")
	if len(data.Embeds) == 0 || data.Embeds[0].Title != "Keep outsiders off our beach" {
		t.Errorf("the template is stored but /law find cannot reach it: %+v", data.Embeds)
	}
}
