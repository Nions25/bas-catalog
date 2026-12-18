package store

import (
	"database/sql"
	"strings"
	"time"
)

// The discover table is the durable frontier of `catalog discover`: every
// domain ever seen, its priority, and what the check found. A run can be
// stopped at any time and resumes where it left off.
const discoverDDL = `
CREATE TABLE IF NOT EXISTS discover (
  domain TEXT PRIMARY KEY, prio INTEGER NOT NULL DEFAULT 0, depth INTEGER NOT NULL DEFAULT 0,
  via TEXT, status TEXT NOT NULL DEFAULT 'queued',
  china INTEGER NOT NULL DEFAULT 0, drone INTEGER NOT NULL DEFAULT 0,
  china_score INTEGER NOT NULL DEFAULT 0, drone_score INTEGER NOT NULL DEFAULT 0,
  segment TEXT, title TEXT, base_url TEXT, added_at TEXT, checked_at TEXT,
  crawl_status TEXT, crawl_components INTEGER NOT NULL DEFAULT 0, crawled_at TEXT);
CREATE INDEX IF NOT EXISTS ix_disc_queue ON discover(status, prio DESC);
CREATE INDEX IF NOT EXISTS ix_disc_crawl ON discover(drone, crawl_status);`

// EnsureDiscover creates the frontier table (idempotent).
func (s *Store) EnsureDiscover() error {
	_, err := s.db.Exec(discoverDDL)
	return err
}

// Candidate is a domain waiting to be checked.
type Candidate struct {
	Domain string
	Prio   int
	Depth  int
	Via    string // domain or hub where it was found
}

// DiscoverEnqueue adds candidates; a domain already queued keeps the higher
// priority and the shallower depth. Checked domains are never re-queued.
func (s *Store) DiscoverEnqueue(cs []Candidate) (int, error) {
	if len(cs) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	stmt, err := tx.Prepare(`INSERT INTO discover(domain,prio,depth,via,added_at) VALUES(?,?,?,?,?)
	  ON CONFLICT(domain) DO UPDATE SET prio=MAX(prio,excluded.prio), depth=MIN(depth,excluded.depth)
	  WHERE status='queued'`)
	if err != nil {
		tx.Rollback()
		return 0, err
	}
	defer stmt.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	n := 0
	for _, c := range cs {
		res, err := stmt.Exec(c.Domain, c.Prio, c.Depth, c.Via, now)
		if err != nil {
			tx.Rollback()
			return 0, err
		}
		if k, _ := res.RowsAffected(); k > 0 {
			n++
		}
	}
	return n, tx.Commit()
}

// DiscoverNext claims up to n queued domains, best first.
func (s *Store) DiscoverNext(n, maxDepth int) ([]Candidate, error) {
	rows, err := s.db.Query(`SELECT domain,prio,depth,COALESCE(via,'') FROM discover
	  WHERE status='queued' AND depth<=? ORDER BY prio DESC, rowid LIMIT ?`, maxDepth, n)
	if err != nil {
		return nil, err
	}
	var out []Candidate
	for rows.Next() {
		var c Candidate
		if err := rows.Scan(&c.Domain, &c.Prio, &c.Depth, &c.Via); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	rows.Close()
	if len(out) == 0 {
		return nil, rows.Err()
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	for _, c := range out {
		if _, err := tx.Exec("UPDATE discover SET status='working' WHERE domain=?", c.Domain); err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	return out, tx.Commit()
}

// DiscoverReady counts queued domains no deeper than maxDepth: the rest are
// recorded for reference and will not be checked.
func (s *Store) DiscoverReady(maxDepth int) int {
	var n int
	s.db.QueryRow("SELECT COUNT(*) FROM discover WHERE status IN ('queued','working') AND depth<=?", maxDepth).Scan(&n)
	return n
}

// DiscoverRequeue returns domains claimed by an interrupted run to the queue.
func (s *Store) DiscoverRequeue() error {
	_, err := s.db.Exec("UPDATE discover SET status='queued' WHERE status='working'")
	return err
}

// Checked is the outcome of one domain check.
type Checked struct {
	Domain, Status                string // ok | dead | blocked | robots | parked | skip
	China, Drone                  bool
	ChinaScore, DroneScore        int
	Segment, Title, BaseURL, Keys string
}

// DiscoverDone records check results and adds every relevant site to the
// directory (sources). Existing directory facts are kept: a curated segment
// or brand is never overwritten by a discovered one.
func (s *Store) DiscoverDone(rs []Checked) error {
	if len(rs) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, r := range rs {
		if _, err := tx.Exec(`UPDATE discover SET status=?, china=?, drone=?, china_score=?, drone_score=?,
		  segment=?, title=?, base_url=?, checked_at=? WHERE domain=?`,
			r.Status, b2i(r.China), b2i(r.Drone), r.ChinaScore, r.DroneScore,
			nullStr(r.Segment), nullStr(r.Title), nullStr(r.BaseURL), now, r.Domain); err != nil {
			tx.Rollback()
			return err
		}
		if r.Status != "ok" || !r.Drone {
			continue
		}
		region := ""
		if r.China {
			region = "CN"
		}
		if _, err := tx.Exec(`INSERT INTO sources(domain,brand,homepage,category,region,china,added_at,drone,segment,site_status,base_url,checked_at)
		  VALUES(?,?,?,?,?,?,?,1,?,'alive',?,?)
		  ON CONFLICT(domain) DO UPDATE SET
		    brand=COALESCE(NULLIF(sources.brand,''),excluded.brand),
		    homepage=COALESCE(NULLIF(sources.homepage,''),excluded.homepage),
		    category=COALESCE(NULLIF(sources.category,''),excluded.category),
		    region=COALESCE(NULLIF(sources.region,''),excluded.region),
		    china=MAX(sources.china,excluded.china),
		    drone=1,
		    segment=COALESCE(sources.segment,excluded.segment),
		    site_status='alive', base_url=COALESCE(sources.base_url,excluded.base_url),
		    checked_at=excluded.checked_at`,
			r.Domain, nullStr(r.Title), nullStr(r.BaseURL), nullStr(r.Keys), nullStr(region), b2i(r.China), now,
			nullStr(r.Segment), nullStr(r.BaseURL), now); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// DiscoverCounts summarizes the frontier.
func (s *Store) DiscoverCounts() map[string]int {
	out := map[string]int{}
	rows, err := s.db.Query("SELECT status, COUNT(*) FROM discover GROUP BY status")
	if err == nil {
		for rows.Next() {
			var st string
			var n int
			rows.Scan(&st, &n)
			out[st] = n
		}
		rows.Close()
	}
	var drone, droneCN, crawled, withComp int
	s.db.QueryRow(`SELECT COALESCE(SUM(drone),0), COALESCE(SUM(drone AND china),0),
	  COALESCE(SUM(crawl_status IS NOT NULL),0), COALESCE(SUM(crawl_components>0),0) FROM discover WHERE status='ok'`).
		Scan(&drone, &droneCN, &crawled, &withComp)
	out["relevant"], out["relevant_cn"], out["crawled"], out["with_components"] = drone, droneCN, crawled, withComp
	return out
}

// Found is a relevant discovered site waiting to be crawled for components.
type Found struct {
	Domain, BaseURL, Segment string
	China                    bool
}

// DiscoverUncrawled lists relevant discovered sites not crawled yet,
// Chinese sites first.
//
// With deep, the sites last read by the old 40-page spider are returned instead; with
// only, exactly the named ones.
func (s *Store) DiscoverUncrawled(n int, deep bool, only []string) ([]Found, error) {
	cond, args := "crawl_status IS NULL", []any{}
	if deep {
		cond = "crawl_status IN ('spider','error')"
	}
	if len(only) > 0 {
		cond = "domain IN (?" + strings.Repeat(",?", len(only)-1) + ")"
		for _, d := range only {
			args = append(args, d)
		}
	}
	rows, err := s.db.Query(`SELECT domain, COALESCE(base_url,''), COALESCE(segment,''), china FROM discover
	  WHERE status='ok' AND drone=1 AND `+cond+` ORDER BY china DESC, drone_score DESC LIMIT ?`, append(args, n)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Found
	for rows.Next() {
		var f Found
		var ch int
		if err := rows.Scan(&f.Domain, &f.BaseURL, &f.Segment, &ch); err != nil {
			return nil, err
		}
		f.China = ch != 0
		out = append(out, f)
	}
	return out, rows.Err()
}

// DiscoverCrawled records the component crawl of a discovered site.
func (s *Store) DiscoverCrawled(domain, status string, components int) error {
	_, err := s.db.Exec("UPDATE discover SET crawl_status=?, crawl_components=?, crawled_at=? WHERE domain=?",
		status, components, time.Now().UTC().Format(time.RFC3339), domain)
	return err
}

// TrustedDomains is DroneDomains without discovered shops and suppliers:
// a shop sells drone parts next to everything else, so its products must
// pass the name check of the quality gate; a maker's catalog need not.
func (s *Store) TrustedDomains() map[string]bool {
	out := map[string]bool{}
	rows, err := s.db.Query("SELECT domain FROM sources WHERE drone=1 AND COALESCE(segment,'') NOT IN ('shop','supplier','other')")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var d string
		rows.Scan(&d)
		out[d] = true
	}
	return out
}

// SegmentCounts counts directory sites by segment (drone sites only).
func (s *Store) SegmentCounts() map[string]int {
	out := map[string]int{}
	rows, err := s.db.Query("SELECT COALESCE(segment,''), COUNT(*) FROM sources WHERE drone=1 GROUP BY 1")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var seg sql.NullString
		var n int
		rows.Scan(&seg, &n)
		out[seg.String] = n
	}
	return out
}

// DiscoverSeen reports whether a domain (or marker) is in the frontier.
func (s *Store) DiscoverSeen(domain string) bool {
	var n int
	s.db.QueryRow("SELECT COUNT(*) FROM discover WHERE domain=?", domain).Scan(&n)
	return n > 0
}

// DiscoverMark records a marker row (e.g. a hub already crawled).
func (s *Store) DiscoverMark(domain, status string) error {
	_, err := s.db.Exec(`INSERT INTO discover(domain,status,added_at,checked_at) VALUES(?,?,?,?)
	  ON CONFLICT(domain) DO UPDATE SET status=excluded.status, checked_at=excluded.checked_at`,
		domain, status, time.Now().UTC().Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339))
	return err
}

// DiscoverSample lists checked sites, newest first (for monitoring).
func (s *Store) DiscoverSample(relevantOnly bool, n int) ([]Checked, error) {
	q := `SELECT domain,status,china,drone,china_score,drone_score,COALESCE(segment,''),COALESCE(title,''),COALESCE(base_url,'')
	  FROM discover WHERE checked_at IS NOT NULL AND domain NOT LIKE 'hub:%'`
	if relevantOnly {
		q += " AND status='ok' AND drone=1"
	}
	q += " ORDER BY checked_at DESC LIMIT ?"
	rows, err := s.db.Query(q, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Checked
	for rows.Next() {
		var c Checked
		var ch, dr int
		if err := rows.Scan(&c.Domain, &c.Status, &ch, &dr, &c.ChinaScore, &c.DroneScore, &c.Segment, &c.Title, &c.BaseURL); err != nil {
			return nil, err
		}
		c.China, c.Drone = ch != 0, dr != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// DiscoverNoAPI lists sites already found to have no public store API, so the
// nightly import does not probe each of them again.
func (s *Store) DiscoverNoAPI() map[string]bool {
	out := map[string]bool{}
	rows, err := s.db.Query("SELECT domain FROM discover WHERE crawl_status IN ('spider','" + DeepSpider + "')")
	if err != nil {
		return out // no discovery table yet
	}
	defer rows.Close()
	for rows.Next() {
		var d string
		if rows.Scan(&d) == nil {
			out[d] = true
		}
	}
	return out
}

// DeepSpider marks a site read by the focused spider (the earlier mark,
// "spider", meant at most 40 pages).
const DeepSpider = "spider2"
