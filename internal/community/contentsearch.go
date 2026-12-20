package community

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// searchWords reduces free text to query words. Only lowercase letters and
// digits survive, so the Postgres query text needs no quoting.
func searchWords(terms []string) []string {
	seen := map[string]bool{}
	words := make([]string, 0)
	for _, term := range terms {
		for _, word := range searchWordPattern.FindAllString(strings.ToLower(term), -1) {
			if len(word) < 2 || seen[word] {
				continue
			}
			seen[word] = true
			words = append(words, word)
		}
	}
	return words
}

var searchWordPattern = regexp.MustCompile(`[a-z0-9]+`)

// searchStop is a small stop list for the memory store. Postgres uses its own.
var searchStop = map[string]bool{
	"the": true, "and": true, "for": true, "are": true, "that": true, "with": true,
	"near": true, "from": true, "into": true, "can": true, "all": true, "its": true,
}

// stem is the memory store's stand-in for Postgres's english stemmer. It only
// has to put "cutting" and "cut", or "trees" and "tree", on one key.
func stem(word string) string {
	for _, suffix := range []string{"ing", "ed", "es", "s"} {
		if len(word) > len(suffix)+2 && strings.HasSuffix(word, suffix) {
			word = strings.TrimSuffix(word, suffix)
			break
		}
	}
	if n := len(word); n > 3 && word[n-1] == word[n-2] {
		word = word[:n-1]
	}
	return word
}

func stems(text string) map[string]int {
	counts := map[string]int{}
	for _, word := range searchWordPattern.FindAllString(strings.ToLower(text), -1) {
		counts[stem(word)]++
	}
	return counts
}

func (s *MemoryContentStore) Search(_ context.Context, query ContentSearch) ([]ContentHit, error) {
	wanted := map[string]bool{}
	for _, word := range searchWords(query.Terms) {
		if !searchStop[word] {
			wanted[stem(word)] = true
		}
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	hits := make([]ContentHit, 0)
	for _, entry := range s.entries {
		if entry.Type != query.Type || entry.DeletedAt != nil {
			continue
		}
		var score float64
		for weight, text := range map[float64]string{
			1.0: entry.Title + " " + entry.Fields["phrases"] + " " + entry.Fields["ai_phrases"],
			0.4: entry.Fields["summary"] + " " + entry.Fields["ai_summary"],
			0.1: entry.Body,
		} {
			have := stems(text)
			for word := range wanted {
				if have[word] > 0 {
					score += weight
				}
			}
		}
		if score > 0 {
			hits = append(hits, ContentHit{Entry: cloneEntry(entry), Score: score})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Entry.ID < hits[j].Entry.ID
	})
	if query.Limit > 0 && len(hits) > query.Limit {
		hits = hits[:query.Limit]
	}
	return hits, nil
}

// Search builds its tsvector at query time, which beats a stored column at a few
// hundred rows per type. Store it past about ten thousand.
func (s *PostgresContentStore) Search(ctx context.Context, query ContentSearch) ([]ContentHit, error) {
	words := searchWords(query.Terms)
	if len(words) == 0 {
		return nil, nil
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.pool.Query(ctx, `
SELECT `+contentColumns+`, score FROM (
  SELECT e.*, ts_rank_cd(
      setweight(to_tsvector('english', e.title || ' ' || coalesce(e.fields->>'phrases', '') || ' ' || coalesce(e.fields->>'ai_phrases', '')), 'A') ||
      setweight(to_tsvector('english', coalesce(e.fields->>'summary', '') || ' ' || coalesce(e.fields->>'ai_summary', '')), 'B') ||
      setweight(to_tsvector('english', e.body), 'C'), q.query) AS score
  FROM content_entries e, to_tsquery('english', $2) AS q(query)
  WHERE e.type = $1 AND e.deleted_at IS NULL
) ranked
WHERE score > 0
ORDER BY score DESC, id
LIMIT $3`, query.Type, strings.Join(words, " | "), limit)
	if err != nil {
		return nil, fmt.Errorf("search content: %w", redactDSN(err))
	}
	defer rows.Close()
	hits := make([]ContentHit, 0)
	for rows.Next() {
		var entry ContentEntry
		var fields, images, source []byte
		var score float64
		if err := rows.Scan(&entry.ID, &entry.Type, &entry.Area, &entry.Title, &entry.Body, &fields, &images, &source,
			&entry.Status, &entry.Author, &entry.ExternalKey, &entry.Locked, &entry.CreatedAt, &entry.UpdatedAt, &entry.DeletedAt, &score); err != nil {
			return nil, fmt.Errorf("read hit: %w", redactDSN(err))
		}
		if err := decodeEntryJSON(&entry, fields, images, source); err != nil {
			return nil, err
		}
		hits = append(hits, ContentHit{Entry: entry, Score: score})
	}
	return hits, rows.Err()
}
