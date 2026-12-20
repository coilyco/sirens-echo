package community

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// The one store behind every player-authored type, which is a string and a
// field map: docs/sirens-echo-content-widgets.md.

var (
	// ErrContentNotFound covers an absent id and a soft-deleted one, so a
	// caller cannot tell whether a hidden entry ever existed.
	ErrContentNotFound = errors.New("content entry not found")
	// ErrContentExists means the type already holds that external key.
	ErrContentExists = errors.New("content entry already exists")
)

// ContentImage is one stored picture. Its bytes are the blob under Sha256.
type ContentImage struct {
	Key    string `json:"key"`
	Sha256 string `json:"sha256"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// ContentEntry is one row. Source holds a type's own canonical form, which for
// a law is the civics export JSON, and is never edited by a player.
type ContentEntry struct {
	ID          string            `json:"id"`
	Type        string            `json:"type"`
	Area        string            `json:"area,omitempty"`
	Title       string            `json:"title"`
	Body        string            `json:"body,omitempty"`
	Fields      map[string]string `json:"fields,omitempty"`
	Images      []ContentImage    `json:"images,omitempty"`
	Source      json.RawMessage   `json:"source,omitempty"`
	Status      string            `json:"status"`
	Author      string            `json:"author"`
	ExternalKey string            `json:"external_key,omitempty"`
	Locked      bool              `json:"locked,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
	DeletedAt   *time.Time        `json:"deleted_at,omitempty"`
}

// ContentFilter selects entries. Zero fields select everything not deleted.
type ContentFilter struct {
	Type    string
	Author  string
	Area    string
	Status  string
	Deleted bool
	// After pages by id, so a long list never repeats or skips a row.
	After string
	Limit int
}

// ContentSearch is a ranked lookup. Terms are the player's words plus any
// expansion of them, and an entry matching any term is a candidate.
type ContentSearch struct {
	Type  string
	Terms []string
	Limit int
}

// ContentHit is one ranked result. Scores compare within one search only.
type ContentHit struct {
	Entry ContentEntry
	Score float64
}

// ContentFeedback is one Helped or Not it press. Query is filled on a read.
type ContentFeedback struct {
	Type    string
	EntryID string
	QueryID string
	Query   string
	Helped  bool
	At      time.Time
}

// queryID names a search phrase by its words alone.
func queryID(typ, text string) (string, string) {
	normal := strings.Join(strings.Fields(strings.ToLower(text)), " ")
	sum := sha256.Sum256([]byte(typ + "\n" + normal))
	return hex.EncodeToString(sum[:])[:12], normal
}

// ContentBlob is one stored picture. Mime is what the bytes were re-encoded to.
type ContentBlob struct {
	Sha256 string
	Mime   string
	Bytes  []byte
}

// ContentDraft is an entry mid-way through a multi-step submit. It expires, so
// an abandoned modal leaves nothing behind.
type ContentDraft struct {
	ID        string
	Type      string
	Author    string
	Step      string
	Data      map[string]string
	ExpiresAt time.Time
}

// ContentAudit is one change. Hashes let staff see that an entry changed
// without the log holding a second copy of player text.
type ContentAudit struct {
	EntryID    string
	Actor      string
	Action     string
	At         time.Time
	BeforeHash string
	AfterHash  string
}

// ContentStore is what the widgets read and write.
type ContentStore interface {
	Create(ctx context.Context, entry ContentEntry) (ContentEntry, error)
	Get(ctx context.Context, id string) (ContentEntry, error)
	FindExternal(ctx context.Context, typ, key string) (ContentEntry, error)
	// Update runs change under a lock on the row and records the audit line.
	Update(ctx context.Context, id, actor string, change func(*ContentEntry) error) (ContentEntry, error)
	Delete(ctx context.Context, id, actor string) error
	Restore(ctx context.Context, id, actor string) error
	List(ctx context.Context, filter ContentFilter) ([]ContentEntry, error)
	// CountSince counts entries an author created, deleted ones included, so
	// deleting does not refund a daily cap.
	CountSince(ctx context.Context, typ, author string, since time.Time) (int, error)
	Audit(ctx context.Context, id string) ([]ContentAudit, error)
	// PurgeDeleted removes entries deleted before cutoff and their audit lines.
	PurgeDeleted(ctx context.Context, cutoff time.Time) (int, error)

	// Search ranks entries of one type against plain words. Title and the
	// phrases fields weigh most, the summary fields next, body least.
	Search(ctx context.Context, query ContentSearch) ([]ContentHit, error)

	// PutBlob stores re-encoded image bytes under their content hash. Putting
	// the same hash twice is a no-op, so an entry may share a picture.
	PutBlob(ctx context.Context, blob ContentBlob) error
	GetBlob(ctx context.Context, sha256 string) (ContentBlob, error)
	// PutQuery stores a search phrase and returns its short id, the same id for
	// the same words, so a feedback button can name it inside a custom_id.
	PutQuery(ctx context.Context, typ, text string) (string, error)
	// AddFeedback records that a result did or did not help. It carries no member id.
	AddFeedback(ctx context.Context, feedback ContentFeedback) error
	// Feedback lists the newest rows first, each with its query text.
	Feedback(ctx context.Context, typ string, limit int) ([]ContentFeedback, error)
	// BlobBytes is the total size of every stored picture.
	BlobBytes(ctx context.Context) (int, error)

	PutDraft(ctx context.Context, draft ContentDraft) (ContentDraft, error)
	GetDraft(ctx context.Context, id string) (ContentDraft, error)
	DeleteDraft(ctx context.Context, id string) error
	CountDrafts(ctx context.Context, typ, author string) (int, error)
	PurgeExpiredDrafts(ctx context.Context) (int, error)
}

func newContentID(prefix string) string {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return prefix + "-" + hex.EncodeToString(raw[:])
}

// contentHash identifies an entry's content, not its timestamps.
func contentHash(entry ContentEntry) string {
	entry.CreatedAt, entry.UpdatedAt, entry.DeletedAt = time.Time{}, time.Time{}, nil
	raw, _ := json.Marshal(entry)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func validateContentEntry(entry ContentEntry) error {
	if !commandNamePattern.MatchString(entry.Type) {
		return fmt.Errorf("content type %q must be lowercase with dashes", entry.Type)
	}
	if entry.Author == "" || entry.Title == "" || entry.Status == "" {
		return errors.New("a content entry needs an author, a title, and a status")
	}
	return nil
}

// MemoryContentStore backs tests and a deployment with no database.
type MemoryContentStore struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]ContentEntry
	audit   map[string][]ContentAudit
	drafts  map[string]ContentDraft
	blobs   map[string]ContentBlob
	queries map[string]string
	votes   []ContentFeedback
}

func NewMemoryContentStore(now func() time.Time) *MemoryContentStore {
	if now == nil {
		now = time.Now
	}
	return &MemoryContentStore{
		now:     now,
		entries: map[string]ContentEntry{},
		audit:   map[string][]ContentAudit{},
		drafts:  map[string]ContentDraft{},
		blobs:   map[string]ContentBlob{},
		queries: map[string]string{},
	}
}

func cloneEntry(entry ContentEntry) ContentEntry {
	fields := make(map[string]string, len(entry.Fields))
	for key, value := range entry.Fields {
		fields[key] = value
	}
	entry.Fields = fields
	entry.Images = append([]ContentImage(nil), entry.Images...)
	entry.Source = append(json.RawMessage(nil), entry.Source...)
	if entry.DeletedAt != nil {
		deleted := *entry.DeletedAt
		entry.DeletedAt = &deleted
	}
	return entry
}

func (s *MemoryContentStore) record(id, actor, action, before, after string) {
	s.audit[id] = append(s.audit[id], ContentAudit{
		EntryID: id, Actor: actor, Action: action, At: s.now().UTC(), BeforeHash: before, AfterHash: after,
	})
}

func (s *MemoryContentStore) Create(_ context.Context, entry ContentEntry) (ContentEntry, error) {
	if err := validateContentEntry(entry); err != nil {
		return ContentEntry{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.ExternalKey != "" {
		for _, existing := range s.entries {
			if existing.Type == entry.Type && existing.ExternalKey == entry.ExternalKey && existing.DeletedAt == nil {
				return ContentEntry{}, ErrContentExists
			}
		}
	}
	entry = cloneEntry(entry)
	entry.ID = newContentID("e")
	entry.CreatedAt = s.now().UTC()
	entry.UpdatedAt = entry.CreatedAt
	entry.DeletedAt = nil
	s.entries[entry.ID] = entry
	s.record(entry.ID, entry.Author, "create", "", contentHash(entry))
	return cloneEntry(entry), nil
}

func (s *MemoryContentStore) Get(_ context.Context, id string) (ContentEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok || entry.DeletedAt != nil {
		return ContentEntry{}, ErrContentNotFound
	}
	return cloneEntry(entry), nil
}

func (s *MemoryContentStore) FindExternal(_ context.Context, typ, key string) (ContentEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, entry := range s.entries {
		if entry.Type == typ && entry.ExternalKey == key && key != "" && entry.DeletedAt == nil {
			return cloneEntry(entry), nil
		}
	}
	return ContentEntry{}, ErrContentNotFound
}

func (s *MemoryContentStore) Update(_ context.Context, id, actor string, change func(*ContentEntry) error) (ContentEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok || entry.DeletedAt != nil {
		return ContentEntry{}, ErrContentNotFound
	}
	before := contentHash(entry)
	next := cloneEntry(entry)
	if err := change(&next); err != nil {
		return ContentEntry{}, err
	}
	// The identity and authorship of a row are not the caller's to rewrite.
	next.ID, next.Type, next.Author, next.CreatedAt, next.DeletedAt = entry.ID, entry.Type, entry.Author, entry.CreatedAt, nil
	if err := validateContentEntry(next); err != nil {
		return ContentEntry{}, err
	}
	next.UpdatedAt = s.now().UTC()
	s.entries[id] = next
	s.record(id, actor, "update", before, contentHash(next))
	return cloneEntry(next), nil
}

func (s *MemoryContentStore) setDeleted(id, actor string, deleted bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok || (entry.DeletedAt != nil) == deleted {
		return ErrContentNotFound
	}
	now := s.now().UTC()
	action := "restore"
	if deleted {
		entry.DeletedAt, action = &now, "delete"
	} else {
		entry.DeletedAt = nil
	}
	entry.UpdatedAt = now
	s.entries[id] = entry
	s.record(id, actor, action, "", "")
	return nil
}

func (s *MemoryContentStore) Delete(_ context.Context, id, actor string) error {
	return s.setDeleted(id, actor, true)
}

func (s *MemoryContentStore) Restore(_ context.Context, id, actor string) error {
	return s.setDeleted(id, actor, false)
}

func (s *MemoryContentStore) List(_ context.Context, filter ContentFilter) ([]ContentEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	matched := make([]ContentEntry, 0)
	for _, entry := range s.entries {
		if (filter.Type != "" && entry.Type != filter.Type) ||
			(filter.Author != "" && entry.Author != filter.Author) ||
			(filter.Area != "" && entry.Area != filter.Area) ||
			(filter.Status != "" && entry.Status != filter.Status) ||
			(entry.DeletedAt != nil) != filter.Deleted ||
			(filter.After != "" && entry.ID <= filter.After) {
			continue
		}
		matched = append(matched, cloneEntry(entry))
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].ID < matched[j].ID })
	if filter.Limit > 0 && len(matched) > filter.Limit {
		matched = matched[:filter.Limit]
	}
	return matched, nil
}

func (s *MemoryContentStore) CountSince(_ context.Context, typ, author string, since time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, entry := range s.entries {
		if entry.Type == typ && entry.Author == author && !entry.CreatedAt.Before(since) {
			count++
		}
	}
	return count, nil
}

func (s *MemoryContentStore) Audit(_ context.Context, id string) ([]ContentAudit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ContentAudit(nil), s.audit[id]...), nil
}

func (s *MemoryContentStore) PurgeDeleted(_ context.Context, cutoff time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	purged := 0
	for id, entry := range s.entries {
		if entry.DeletedAt != nil && entry.DeletedAt.Before(cutoff) {
			delete(s.entries, id)
			delete(s.audit, id)
			purged++
		}
	}
	return purged, nil
}

func (s *MemoryContentStore) PutDraft(_ context.Context, draft ContentDraft) (ContentDraft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if draft.ID == "" {
		draft.ID = newContentID("d")
	}
	if draft.ExpiresAt.IsZero() {
		draft.ExpiresAt = s.now().Add(contentDraftTTL)
	}
	copied := make(map[string]string, len(draft.Data))
	for key, value := range draft.Data {
		copied[key] = value
	}
	draft.Data = copied
	s.drafts[draft.ID] = draft
	return draft, nil
}

func (s *MemoryContentStore) GetDraft(_ context.Context, id string) (ContentDraft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	draft, ok := s.drafts[id]
	if !ok || !draft.ExpiresAt.After(s.now()) {
		return ContentDraft{}, ErrContentNotFound
	}
	return draft, nil
}

func (s *MemoryContentStore) DeleteDraft(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.drafts, id)
	return nil
}

func (s *MemoryContentStore) CountDrafts(_ context.Context, typ, author string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, draft := range s.drafts {
		if draft.Type == typ && draft.Author == author && draft.ExpiresAt.After(s.now()) {
			count++
		}
	}
	return count, nil
}

func (s *MemoryContentStore) PurgeExpiredDrafts(_ context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	purged := 0
	for id, draft := range s.drafts {
		if !draft.ExpiresAt.After(s.now()) {
			delete(s.drafts, id)
			purged++
		}
	}
	return purged, nil
}

func (s *MemoryContentStore) PutBlob(_ context.Context, blob ContentBlob) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, have := s.blobs[blob.Sha256]; !have {
		blob.Bytes = append([]byte(nil), blob.Bytes...)
		s.blobs[blob.Sha256] = blob
	}
	return nil
}

func (s *MemoryContentStore) GetBlob(_ context.Context, sha256 string) (ContentBlob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	blob, ok := s.blobs[sha256]
	if !ok {
		return ContentBlob{}, ErrContentNotFound
	}
	return blob, nil
}

func (s *MemoryContentStore) BlobBytes(context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0
	for _, blob := range s.blobs {
		total += len(blob.Bytes)
	}
	return total, nil
}

func (s *MemoryContentStore) PutQuery(_ context.Context, typ, text string) (string, error) {
	id, normal := queryID(typ, text)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries[id] = normal
	return id, nil
}

func (s *MemoryContentStore) AddFeedback(_ context.Context, feedback ContentFeedback) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	feedback.At = s.now()
	s.votes = append(s.votes, feedback)
	return nil
}

func (s *MemoryContentStore) Feedback(_ context.Context, typ string, limit int) ([]ContentFeedback, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rows []ContentFeedback
	for i := len(s.votes) - 1; i >= 0 && (limit <= 0 || len(rows) < limit); i-- {
		if s.votes[i].Type == typ {
			row := s.votes[i]
			row.Query = s.queries[row.QueryID]
			rows = append(rows, row)
		}
	}
	return rows, nil
}
