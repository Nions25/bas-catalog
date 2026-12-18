package store

import (
	"database/sql"
	"sync"
	"time"

	"bas-catalog/internal/compat"
)

// readCache keeps every live component's latest-revision canon params in
// memory for read-heavy callers (the HTTP server). Without it each search,
// coverage or recommend request issues three queries per component, which is
// seconds once the catalog grows past ten thousand rows.
//
// The cache is stale-while-revalidate: once older than ttl, the next reader
// triggers a background reload and keeps using the previous snapshot until the
// new one is ready, so no request waits for a reload after the first one.
// Writers (crawl, clean) never enable it and always read the database directly.
type readCache struct {
	ttl      time.Duration
	mu       sync.Mutex
	at       time.Time
	canon    map[string]map[string]compat.CanonParam // by slug
	rows     []CompRow                               // live components, as ListComponents returns them
	building bool
}

// EnableReadCache turns on the in-memory snapshot (serve mode only) and loads
// it once so the first request is already fast.
func (s *Store) EnableReadCache(ttl time.Duration) error {
	c := &readCache{ttl: ttl}
	canon, err := s.loadCanonSnapshot()
	if err != nil {
		return err
	}
	rows, err := s.listComponents(false)
	if err != nil {
		return err
	}
	c.canon, c.rows, c.at = canon, rows, time.Now()
	s.cache = c
	return nil
}

// cachedCanon returns the snapshot entry for slug, refreshing in the background
// when the snapshot is stale. ok is false when the cache is off or the slug is
// unknown to the snapshot (a component added since the last reload).
func (s *Store) cachedCanon(slug string) (map[string]compat.CanonParam, bool) {
	c := s.cache
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	snap := c.canon
	s.refreshLocked()
	c.mu.Unlock()
	m, ok := snap[slug]
	return m, ok
}

// cachedRows returns a copy of the live component list, so a caller may change
// its rows; ok is false when the cache is off.
func (s *Store) cachedRows() ([]CompRow, bool) {
	c := s.cache
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	rows := c.rows
	s.refreshLocked()
	c.mu.Unlock()
	return append([]CompRow(nil), rows...), true
}

// refreshLocked starts a background reload when the snapshot is stale; the
// caller holds the cache lock.
func (s *Store) refreshLocked() {
	c := s.cache
	if time.Since(c.at) > c.ttl && !c.building {
		c.building = true
		go func() {
			fresh, err := s.loadCanonSnapshot()
			var rows []CompRow
			if err == nil {
				rows, err = s.listComponents(false)
			}
			c.mu.Lock()
			if err == nil {
				c.canon, c.rows, c.at = fresh, rows, time.Now()
			} else {
				c.at = time.Now() // retry after another ttl, keep serving the old one
			}
			c.building = false
			c.mu.Unlock()
		}()
	}
}

// loadCanonSnapshot reads the canon params of every component's latest
// revision in one query.
func (s *Store) loadCanonSnapshot() (map[string]map[string]compat.CanonParam, error) {
	out := map[string]map[string]compat.CanonParam{}
	slugs, err := s.db.Query(`SELECT slug FROM components`)
	if err != nil {
		return nil, err
	}
	for slugs.Next() {
		var slug string
		if err := slugs.Scan(&slug); err != nil {
			slugs.Close()
			return nil, err
		}
		out[slug] = map[string]compat.CanonParam{}
	}
	slugs.Close()

	rows, err := s.db.Query(`SELECT c.slug, p.canon_key, p.value_text, p.value_canon, p.value_canon2,
		  p.unit_canon, p.confidence, p.needs_review, p.source_url
		FROM parameters p
		JOIN (SELECT component_id, MAX(id) AS rid FROM revisions GROUP BY component_id) lr ON p.revision_id = lr.rid
		JOIN components c ON c.id = lr.component_id
		WHERE p.canon_key IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var slug string
		var key, text, unit, src sql.NullString
		var low, high sql.NullFloat64
		var conf float64
		var nr int
		if err := rows.Scan(&slug, &key, &text, &low, &high, &unit, &conf, &nr, &src); err != nil {
			return nil, err
		}
		cp := compat.CanonParam{Unit: unit.String, Text: text.String, Confidence: conf,
			NeedsReview: nr != 0, Source: src.String}
		if low.Valid {
			v := low.Float64
			cp.Low = &v
		}
		if high.Valid {
			v := high.Float64
			cp.High = &v
		}
		m := out[slug]
		if m == nil {
			m = map[string]compat.CanonParam{}
			out[slug] = m
		}
		m[key.String] = cp
	}
	return out, rows.Err()
}
