package community

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// contentStoreSchema is applied at open. Search indexes arrive with the type
// that needs them, so this holds only what every type shares.
const contentStoreSchema = `
CREATE TABLE IF NOT EXISTS content_entries (
    id           TEXT PRIMARY KEY,
    type         TEXT NOT NULL,
    area         TEXT NOT NULL DEFAULT '',
    title        TEXT NOT NULL,
    body         TEXT NOT NULL DEFAULT '',
    fields       JSONB NOT NULL DEFAULT '{}',
    images       JSONB NOT NULL DEFAULT '[]',
    source       JSONB,
    status       TEXT NOT NULL,
    author       TEXT NOT NULL,
    external_key TEXT NOT NULL DEFAULT '',
    locked       BOOLEAN NOT NULL DEFAULT false,
    created_at   TIMESTAMPTZ NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL,
    deleted_at   TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS content_entries_external
    ON content_entries (type, external_key) WHERE external_key <> '' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS content_entries_author ON content_entries (type, author, created_at);
CREATE TABLE IF NOT EXISTS content_audit (
    entry_id    TEXT NOT NULL,
    actor       TEXT NOT NULL,
    action      TEXT NOT NULL,
    at          TIMESTAMPTZ NOT NULL,
    before_hash TEXT NOT NULL,
    after_hash  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS content_audit_entry ON content_audit (entry_id, at);
CREATE TABLE IF NOT EXISTS content_blobs (
    sha256     TEXT PRIMARY KEY,
    mime       TEXT NOT NULL,
    bytes      BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS content_queries (
    id         TEXT PRIMARY KEY,
    text       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS content_feedback (
    id         BIGSERIAL PRIMARY KEY,
    type       TEXT NOT NULL,
    entry_id   TEXT NOT NULL,
    query_id   TEXT NOT NULL,
    helped     BOOLEAN NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS content_drafts (
    id         TEXT PRIMARY KEY,
    type       TEXT NOT NULL,
    author     TEXT NOT NULL,
    step       TEXT NOT NULL,
    data       JSONB NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);
`

const contentColumns = `id, type, area, title, body, fields, images, source, status, author,
    external_key, locked, created_at, updated_at, deleted_at`

// PostgresContentStore keeps content on the database the job store uses.
type PostgresContentStore struct {
	pool  *pgxpool.Pool
	owned bool
	now   func() time.Time
}

// OpenPostgresContentStore dials its own pool and applies the schema.
func OpenPostgresContentStore(ctx context.Context, dsn string) (*PostgresContentStore, error) {
	if dsn == "" {
		return nil, errors.New("the content store needs SIRENS_ECHO_JOB_STORE_DSN")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("open content store: %w", redactDSN(err))
	}
	store, err := newPostgresContentStore(ctx, pool)
	if err != nil {
		pool.Close()
		return nil, err
	}
	store.owned = true
	return store, nil
}

// newPostgresContentStore ensures the schema on a pool the caller owns.
func newPostgresContentStore(ctx context.Context, pool *pgxpool.Pool) (*PostgresContentStore, error) {
	if pool == nil {
		return nil, errors.New("the content store needs a database pool")
	}
	if _, err := pool.Exec(ctx, contentStoreSchema); err != nil {
		return nil, fmt.Errorf("create content store schema: %w", redactDSN(err))
	}
	return &PostgresContentStore{pool: pool, now: time.Now}, nil
}

func (s *PostgresContentStore) Close() {
	if s.owned && s.pool != nil {
		s.pool.Close()
	}
}

func scanEntry(row pgx.Row) (ContentEntry, error) {
	var entry ContentEntry
	var fields, images, source []byte
	err := row.Scan(&entry.ID, &entry.Type, &entry.Area, &entry.Title, &entry.Body, &fields, &images, &source,
		&entry.Status, &entry.Author, &entry.ExternalKey, &entry.Locked, &entry.CreatedAt, &entry.UpdatedAt, &entry.DeletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ContentEntry{}, ErrContentNotFound
	}
	if err != nil {
		return ContentEntry{}, fmt.Errorf("read content entry: %w", redactDSN(err))
	}
	if err := decodeEntryJSON(&entry, fields, images, source); err != nil {
		return ContentEntry{}, err
	}
	return entry, nil
}

func decodeEntryJSON(entry *ContentEntry, fields, images, source []byte) error {
	if err := json.Unmarshal(fields, &entry.Fields); err != nil {
		return fmt.Errorf("decode fields: %w", err)
	}
	if err := json.Unmarshal(images, &entry.Images); err != nil {
		return fmt.Errorf("decode images: %w", err)
	}
	entry.Source = source
	return nil
}

func entryJSON(entry ContentEntry) (fields, images []byte, source any, err error) {
	if fields, err = json.Marshal(nonNilFields(entry.Fields)); err != nil {
		return nil, nil, nil, err
	}
	if images, err = json.Marshal(nonNilImages(entry.Images)); err != nil {
		return nil, nil, nil, err
	}
	if len(entry.Source) > 0 {
		source = []byte(entry.Source)
	}
	return fields, images, source, nil
}

func nonNilFields(fields map[string]string) map[string]string {
	if fields == nil {
		return map[string]string{}
	}
	return fields
}

func nonNilImages(images []ContentImage) []ContentImage {
	if images == nil {
		return []ContentImage{}
	}
	return images
}

func (s *PostgresContentStore) audit(ctx context.Context, tx pgx.Tx, id, actor, action, before, after string) error {
	_, err := tx.Exec(ctx, `INSERT INTO content_audit (entry_id, actor, action, at, before_hash, after_hash)
VALUES ($1, $2, $3, $4, $5, $6)`, id, actor, action, s.now().UTC(), before, after)
	return err
}

func (s *PostgresContentStore) Create(ctx context.Context, entry ContentEntry) (ContentEntry, error) {
	if err := validateContentEntry(entry); err != nil {
		return ContentEntry{}, err
	}
	fields, images, source, err := entryJSON(entry)
	if err != nil {
		return ContentEntry{}, err
	}
	entry.ID = newContentID("e")
	entry.CreatedAt = s.now().UTC()
	entry.UpdatedAt, entry.DeletedAt = entry.CreatedAt, nil
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ContentEntry{}, fmt.Errorf("begin: %w", redactDSN(err))
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `INSERT INTO content_entries (`+contentColumns+`)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,NULL)`,
		entry.ID, entry.Type, entry.Area, entry.Title, entry.Body, fields, images, source,
		entry.Status, entry.Author, entry.ExternalKey, entry.Locked, entry.CreatedAt, entry.UpdatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ContentEntry{}, ErrContentExists
	}
	if err != nil {
		return ContentEntry{}, fmt.Errorf("create content entry: %w", redactDSN(err))
	}
	if err := s.audit(ctx, tx, entry.ID, entry.Author, "create", "", contentHash(entry)); err != nil {
		return ContentEntry{}, fmt.Errorf("audit create: %w", redactDSN(err))
	}
	if err := tx.Commit(ctx); err != nil {
		return ContentEntry{}, fmt.Errorf("commit: %w", redactDSN(err))
	}
	return s.Get(ctx, entry.ID)
}

func (s *PostgresContentStore) Get(ctx context.Context, id string) (ContentEntry, error) {
	return scanEntry(s.pool.QueryRow(ctx,
		`SELECT `+contentColumns+` FROM content_entries WHERE id = $1 AND deleted_at IS NULL`, id))
}

func (s *PostgresContentStore) FindExternal(ctx context.Context, typ, key string) (ContentEntry, error) {
	if key == "" {
		return ContentEntry{}, ErrContentNotFound
	}
	return scanEntry(s.pool.QueryRow(ctx, `SELECT `+contentColumns+` FROM content_entries
WHERE type = $1 AND external_key = $2 AND deleted_at IS NULL`, typ, key))
}

func (s *PostgresContentStore) Update(ctx context.Context, id, actor string, change func(*ContentEntry) error) (ContentEntry, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ContentEntry{}, fmt.Errorf("begin: %w", redactDSN(err))
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	entry, err := scanEntry(tx.QueryRow(ctx, `SELECT `+contentColumns+` FROM content_entries
WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id))
	if err != nil {
		return ContentEntry{}, err
	}
	before := contentHash(entry)
	next := cloneEntry(entry)
	if err := change(&next); err != nil {
		return ContentEntry{}, err
	}
	next.ID, next.Type, next.Author, next.CreatedAt, next.DeletedAt = entry.ID, entry.Type, entry.Author, entry.CreatedAt, nil
	if err := validateContentEntry(next); err != nil {
		return ContentEntry{}, err
	}
	next.UpdatedAt = s.now().UTC()
	fields, images, source, err := entryJSON(next)
	if err != nil {
		return ContentEntry{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE content_entries SET area=$2, title=$3, body=$4, fields=$5, images=$6,
source=$7, status=$8, external_key=$9, locked=$10, updated_at=$11 WHERE id=$1`,
		id, next.Area, next.Title, next.Body, fields, images, source, next.Status, next.ExternalKey, next.Locked, next.UpdatedAt); err != nil {
		return ContentEntry{}, fmt.Errorf("update content entry: %w", redactDSN(err))
	}
	if err := s.audit(ctx, tx, id, actor, "update", before, contentHash(next)); err != nil {
		return ContentEntry{}, fmt.Errorf("audit update: %w", redactDSN(err))
	}
	if err := tx.Commit(ctx); err != nil {
		return ContentEntry{}, fmt.Errorf("commit: %w", redactDSN(err))
	}
	return next, nil
}

func (s *PostgresContentStore) setDeleted(ctx context.Context, id, actor string, deleted bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", redactDSN(err))
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	now := s.now().UTC()
	query, action := `UPDATE content_entries SET deleted_at = NULL, updated_at = $2 WHERE id = $1 AND deleted_at IS NOT NULL`, "restore"
	if deleted {
		query, action = `UPDATE content_entries SET deleted_at = $2, updated_at = $2 WHERE id = $1 AND deleted_at IS NULL`, "delete"
	}
	tag, err := tx.Exec(ctx, query, id, now)
	if err != nil {
		return fmt.Errorf("%s content entry: %w", action, redactDSN(err))
	}
	if tag.RowsAffected() == 0 {
		return ErrContentNotFound
	}
	if err := s.audit(ctx, tx, id, actor, action, "", ""); err != nil {
		return fmt.Errorf("audit %s: %w", action, redactDSN(err))
	}
	return tx.Commit(ctx)
}

func (s *PostgresContentStore) Delete(ctx context.Context, id, actor string) error {
	return s.setDeleted(ctx, id, actor, true)
}

func (s *PostgresContentStore) Restore(ctx context.Context, id, actor string) error {
	return s.setDeleted(ctx, id, actor, false)
}

func (s *PostgresContentStore) List(ctx context.Context, filter ContentFilter) ([]ContentEntry, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 1 << 30
	}
	rows, err := s.pool.Query(ctx, `SELECT `+contentColumns+` FROM content_entries
WHERE ($1 = '' OR type = $1) AND ($2 = '' OR author = $2) AND ($3 = '' OR area = $3)
  AND ($4 = '' OR status = $4) AND ((deleted_at IS NOT NULL) = $5) AND ($6 = '' OR id > $6)
ORDER BY id LIMIT $7`,
		filter.Type, filter.Author, filter.Area, filter.Status, filter.Deleted, filter.After, limit)
	if err != nil {
		return nil, fmt.Errorf("list content: %w", redactDSN(err))
	}
	defer rows.Close()
	entries := make([]ContentEntry, 0)
	for rows.Next() {
		entry, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (s *PostgresContentStore) CountSince(ctx context.Context, typ, author string, since time.Time) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM content_entries
WHERE type = $1 AND author = $2 AND created_at >= $3`, typ, author, since).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count content: %w", redactDSN(err))
	}
	return count, nil
}

func (s *PostgresContentStore) Audit(ctx context.Context, id string) ([]ContentAudit, error) {
	rows, err := s.pool.Query(ctx, `SELECT entry_id, actor, action, at, before_hash, after_hash
FROM content_audit WHERE entry_id = $1 ORDER BY at, action`, id)
	if err != nil {
		return nil, fmt.Errorf("read audit: %w", redactDSN(err))
	}
	defer rows.Close()
	lines := make([]ContentAudit, 0)
	for rows.Next() {
		var line ContentAudit
		if err := rows.Scan(&line.EntryID, &line.Actor, &line.Action, &line.At, &line.BeforeHash, &line.AfterHash); err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
	return lines, rows.Err()
}

func (s *PostgresContentStore) PurgeDeleted(ctx context.Context, cutoff time.Time) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin: %w", redactDSN(err))
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `DELETE FROM content_audit WHERE entry_id IN
(SELECT id FROM content_entries WHERE deleted_at < $1)`, cutoff); err != nil {
		return 0, fmt.Errorf("purge audit: %w", redactDSN(err))
	}
	tag, err := tx.Exec(ctx, `DELETE FROM content_entries WHERE deleted_at < $1`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("purge content: %w", redactDSN(err))
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit: %w", redactDSN(err))
	}
	return int(tag.RowsAffected()), nil
}

func (s *PostgresContentStore) PutDraft(ctx context.Context, draft ContentDraft) (ContentDraft, error) {
	if draft.ID == "" {
		draft.ID = newContentID("d")
	}
	if draft.ExpiresAt.IsZero() {
		draft.ExpiresAt = s.now().Add(contentDraftTTL)
	}
	data, err := json.Marshal(nonNilFields(draft.Data))
	if err != nil {
		return ContentDraft{}, err
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO content_drafts (id, type, author, step, data, expires_at)
VALUES ($1,$2,$3,$4,$5,$6)
ON CONFLICT (id) DO UPDATE SET step = EXCLUDED.step, data = EXCLUDED.data, expires_at = EXCLUDED.expires_at`,
		draft.ID, draft.Type, draft.Author, draft.Step, data, draft.ExpiresAt); err != nil {
		return ContentDraft{}, fmt.Errorf("save draft: %w", redactDSN(err))
	}
	return draft, nil
}

func (s *PostgresContentStore) GetDraft(ctx context.Context, id string) (ContentDraft, error) {
	var draft ContentDraft
	var data []byte
	err := s.pool.QueryRow(ctx, `SELECT id, type, author, step, data, expires_at FROM content_drafts
WHERE id = $1 AND expires_at > $2`, id, s.now()).Scan(&draft.ID, &draft.Type, &draft.Author, &draft.Step, &data, &draft.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ContentDraft{}, ErrContentNotFound
	}
	if err != nil {
		return ContentDraft{}, fmt.Errorf("read draft: %w", redactDSN(err))
	}
	if err := json.Unmarshal(data, &draft.Data); err != nil {
		return ContentDraft{}, fmt.Errorf("decode draft: %w", err)
	}
	return draft, nil
}

func (s *PostgresContentStore) DeleteDraft(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM content_drafts WHERE id = $1`, id)
	return redactDSN(err)
}

func (s *PostgresContentStore) CountDrafts(ctx context.Context, typ, author string) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM content_drafts
WHERE type = $1 AND author = $2 AND expires_at > $3`, typ, author, s.now()).Scan(&count)
	return count, redactDSN(err)
}

func (s *PostgresContentStore) PurgeExpiredDrafts(ctx context.Context) (int, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM content_drafts WHERE expires_at <= $1`, s.now())
	if err != nil {
		return 0, redactDSN(err)
	}
	return int(tag.RowsAffected()), nil
}

func (s *PostgresContentStore) PutBlob(ctx context.Context, blob ContentBlob) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO content_blobs (sha256, mime, bytes) VALUES ($1, $2, $3)
ON CONFLICT (sha256) DO NOTHING`, blob.Sha256, blob.Mime, blob.Bytes)
	return redactDSN(err)
}

func (s *PostgresContentStore) GetBlob(ctx context.Context, sha256 string) (ContentBlob, error) {
	blob := ContentBlob{Sha256: sha256}
	err := s.pool.QueryRow(ctx, `SELECT mime, bytes FROM content_blobs WHERE sha256 = $1`, sha256).Scan(&blob.Mime, &blob.Bytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return ContentBlob{}, ErrContentNotFound
	}
	return blob, redactDSN(err)
}

func (s *PostgresContentStore) BlobBytes(ctx context.Context) (int, error) {
	var total int
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(SUM(octet_length(bytes)), 0)::int FROM content_blobs`).Scan(&total)
	return total, redactDSN(err)
}

func (s *PostgresContentStore) PutQuery(ctx context.Context, typ, text string) (string, error) {
	id, normal := queryID(typ, text)
	_, err := s.pool.Exec(ctx, `INSERT INTO content_queries (id, text) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING`, id, normal)
	return id, redactDSN(err)
}

func (s *PostgresContentStore) AddFeedback(ctx context.Context, f ContentFeedback) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO content_feedback (type, entry_id, query_id, helped) VALUES ($1, $2, $3, $4)`,
		f.Type, f.EntryID, f.QueryID, f.Helped)
	return redactDSN(err)
}

func (s *PostgresContentStore) Feedback(ctx context.Context, typ string, limit int) ([]ContentFeedback, error) {
	if limit <= 0 {
		limit = 1000
	}
	rows, err := s.pool.Query(ctx, `SELECT f.type, f.entry_id, f.query_id, COALESCE(q.text, ''), f.helped, f.created_at
FROM content_feedback f LEFT JOIN content_queries q ON q.id = f.query_id
WHERE f.type = $1 ORDER BY f.id DESC LIMIT $2`, typ, limit)
	if err != nil {
		return nil, redactDSN(err)
	}
	defer rows.Close()
	var out []ContentFeedback
	for rows.Next() {
		var f ContentFeedback
		if err := rows.Scan(&f.Type, &f.EntryID, &f.QueryID, &f.Query, &f.Helped, &f.At); err != nil {
			return nil, redactDSN(err)
		}
		out = append(out, f)
	}
	return out, redactDSN(rows.Err())
}
