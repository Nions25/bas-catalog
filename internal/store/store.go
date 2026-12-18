// Package store persists components to SQLite (pure-Go driver) with provenance
// and revision de-duplication: a re-parse with the same raw_hash adds no new
// revision — a new hash means the source changed.
package store

import (
	"database/sql"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"bas-catalog/internal/compat"
	"bas-catalog/internal/model"
)

const ddl = `
CREATE TABLE IF NOT EXISTS components (
  id INTEGER PRIMARY KEY, slug TEXT UNIQUE NOT NULL, manufacturer TEXT,
  name TEXT, category TEXT, product_url TEXT, lang TEXT, created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS revisions (
  id INTEGER PRIMARY KEY,
  component_id INTEGER NOT NULL REFERENCES components(id) ON DELETE CASCADE,
  rev_label TEXT, source_url TEXT NOT NULL, fetched_at TEXT NOT NULL,
  raw_encoding TEXT, raw_hash TEXT NOT NULL, UNIQUE(component_id, raw_hash));
CREATE TABLE IF NOT EXISTS parameters (
  id INTEGER PRIMARY KEY,
  revision_id INTEGER NOT NULL REFERENCES revisions(id) ON DELETE CASCADE,
  canon_key TEXT, raw_key TEXT NOT NULL, value_text TEXT,
  value_num REAL, value_num2 REAL, unit TEXT,
  value_canon REAL, value_canon2 REAL, unit_canon TEXT,
  confidence REAL NOT NULL DEFAULT 0.3, needs_review INTEGER NOT NULL DEFAULT 0,
  source_url TEXT);
CREATE INDEX IF NOT EXISTS ix_param_rev ON parameters(revision_id);
CREATE INDEX IF NOT EXISTS ix_param_canon ON parameters(canon_key);
CREATE INDEX IF NOT EXISTS ix_rev_comp ON revisions(component_id);

CREATE TABLE IF NOT EXISTS sources (
  id INTEGER PRIMARY KEY, domain TEXT UNIQUE NOT NULL, brand TEXT,
  homepage TEXT, product_url TEXT, category TEXT, region TEXT,
  china INTEGER NOT NULL DEFAULT 0, fields_count INTEGER NOT NULL DEFAULT 0,
  crawled INTEGER NOT NULL DEFAULT 0, added_at TEXT);
CREATE INDEX IF NOT EXISTS ix_src_region ON sources(region);
CREATE INDEX IF NOT EXISTS ix_src_china ON sources(china);`

type Store struct {
	db    *sql.DB
	cache *readCache // nil unless EnableReadCache (serve mode)
}

func Open(path string) (*Store, error) {
	// Pragmas in the DSN apply to every pooled connection; a plain Exec would set
	// busy_timeout on one connection only, and concurrent crawlers would then hit
	// "database is locked" on the others.
	dsn := path
	if !strings.HasPrefix(path, "file:") && !strings.Contains(path, "?") {
		dsn = "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// WAL + a busy timeout let a background crawler write while the HTTP server
	// reads the same catalog without "database is locked" errors.
	for _, p := range []string{"PRAGMA foreign_keys=ON", "PRAGMA journal_mode=WAL", "PRAGMA busy_timeout=5000"} {
		if _, err := db.Exec(p); err != nil {
			return nil, err
		}
	}
	if _, err := db.Exec(ddl); err != nil {
		return nil, err
	}
	st := &Store{db: db}
	if err := st.migrate(); err != nil {
		return nil, err
	}
	return st, nil
}

// migrate adds columns introduced after the first schema (idempotent).
func (s *Store) migrate() error {
	add := []struct{ table, col, decl string }{
		{"components", "status", "TEXT NOT NULL DEFAULT 'ok'"}, // ok | quarantine
		{"components", "status_reason", "TEXT"},
		{"sources", "drone", "INTEGER NOT NULL DEFAULT 0"},     // drone-electronics brand
		{"sources", "sponsored", "INTEGER NOT NULL DEFAULT 0"}, // paid placement (disclosed)
		{"sources", "segment", "TEXT"},                         // fpv | industrial | power | ...
		{"sources", "site_status", "TEXT"},                     // alive | blocked | dead | parked
		{"sources", "http_status", "INTEGER NOT NULL DEFAULT 0"},
		{"sources", "base_url", "TEXT"},
		{"sources", "checked_at", "TEXT"},
	}
	for _, a := range add {
		has, err := s.hasColumn(a.table, a.col)
		if err != nil {
			return err
		}
		if !has {
			if _, err := s.db.Exec("ALTER TABLE " + a.table + " ADD COLUMN " + a.col + " " + a.decl); err != nil {
				return err
			}
		}
	}
	_, err := s.db.Exec("CREATE INDEX IF NOT EXISTS ix_comp_status ON components(status)")
	return err
}

func (s *Store) hasColumn(table, col string) (bool, error) {
	rows, err := s.db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == col {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *Store) Close() error { return s.db.Close() }

type SaveResult struct {
	ComponentID, RevisionID int64
	NewRevision             bool
	Params                  int
}

func (s *Store) upsertComponent(c *model.Component) (int64, error) {
	slug := c.Slug()
	var id int64
	err := s.db.QueryRow("SELECT id FROM components WHERE slug=?", slug).Scan(&id)
	if err == nil {
		_, err = s.db.Exec(
			"UPDATE components SET manufacturer=?,name=?,category=?,product_url=?,lang=? WHERE id=?",
			c.Manufacturer, c.Name, c.Category, c.SourceURL, c.Lang, id)
		return id, err
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	res, err := s.db.Exec(
		"INSERT INTO components(slug,manufacturer,name,category,product_url,lang,created_at) VALUES(?,?,?,?,?,?,?)",
		slug, c.Manufacturer, c.Name, c.Category, c.SourceURL, c.Lang,
		time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) Save(c *model.Component) (SaveResult, error) {
	compID, err := s.upsertComponent(c)
	if err != nil {
		return SaveResult{}, err
	}
	var revID int64
	err = s.db.QueryRow("SELECT id FROM revisions WHERE component_id=? AND raw_hash=?",
		compID, c.RawHash).Scan(&revID)
	if err == nil {
		return SaveResult{compID, revID, false, 0}, nil
	}
	if err != sql.ErrNoRows {
		return SaveResult{}, err
	}
	res, err := s.db.Exec(
		"INSERT INTO revisions(component_id,rev_label,source_url,fetched_at,raw_encoding,raw_hash) VALUES(?,?,?,?,?,?)",
		compID, c.RevLabel, c.SourceURL, c.FetchedAt, c.RawEncoding, c.RawHash)
	if err != nil {
		return SaveResult{}, err
	}
	revID, _ = res.LastInsertId()
	for _, p := range c.Params {
		nr := 0
		if p.NeedsReview {
			nr = 1
		}
		if _, err := s.db.Exec(
			"INSERT INTO parameters(revision_id,canon_key,raw_key,value_text,value_num,value_num2,unit,value_canon,value_canon2,unit_canon,confidence,needs_review,source_url) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)",
			revID, nullStr(p.CanonKey), p.RawKey, p.ValueText, p.ValueNum, p.ValueNum2,
			nullStr(p.Unit), p.ValueCanon, p.ValueCanon2, nullStr(p.UnitCanon),
			p.Confidence, nr, p.SourceURL); err != nil {
			return SaveResult{}, err
		}
	}
	return SaveResult{compID, revID, true, len(c.Params)}, nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type CompRow struct {
	ID                                       int64
	Slug, Manufacturer, Name, Category, Lang string
	ProductURL                               string
	Revs                                     int
	Status, StatusReason                     string
	// Brand is the real manufacturer ("" when the source named none), Seller the
	// site the card came from. Manufacturer keeps the raw parsed value.
	Brand, Seller string
}

// ListComponents returns the live catalog (quarantined rows excluded).
func (s *Store) ListComponents() ([]CompRow, error) {
	if rows, ok := s.cachedRows(); ok {
		return rows, nil
	}
	return s.listComponents(false)
}

// ListAllComponents includes quarantined rows (for cleanup/audit).
func (s *Store) ListAllComponents() ([]CompRow, error) { return s.listComponents(true) }

func (s *Store) listComponents(all bool) ([]CompRow, error) {
	q := `SELECT c.id,c.slug,COALESCE(c.manufacturer,''),COALESCE(c.name,''),COALESCE(c.category,''),
		 COALESCE(c.lang,''),COALESCE(c.product_url,''),
		 (SELECT COUNT(*) FROM revisions r WHERE r.component_id=c.id),
		 c.status, COALESCE(c.status_reason,'')
		 FROM components c`
	if !all {
		q += " WHERE c.status='ok'"
	}
	s.sites() // warm the directory cache before the rows are open
	rows, err := s.db.Query(q + " ORDER BY c.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CompRow
	for rows.Next() {
		var r CompRow
		if err := rows.Scan(&r.ID, &r.Slug, &r.Manufacturer, &r.Name, &r.Category,
			&r.Lang, &r.ProductURL, &r.Revs, &r.Status, &r.StatusReason); err != nil {
			return nil, err
		}
		r.Brand, r.Seller = s.Origin(r.Manufacturer, r.Name, r.ProductURL)
		out = append(out, r)
	}
	return out, rows.Err()
}

// AddParams appends derived parameters to a component's latest revision.
func (s *Store) AddParams(compID int64, ps []model.Parameter) error {
	rev, ok := s.latestRev(compID)
	if !ok || len(ps) == 0 {
		return nil
	}
	for _, p := range ps {
		if _, err := s.db.Exec(
			"INSERT INTO parameters(revision_id,canon_key,raw_key,value_text,value_num,value_num2,unit,value_canon,value_canon2,unit_canon,confidence,needs_review,source_url) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)",
			rev, nullStr(p.CanonKey), p.RawKey, p.ValueText, p.ValueNum, p.ValueNum2,
			nullStr(p.Unit), p.ValueCanon, p.ValueCanon2, nullStr(p.UnitCanon),
			p.Confidence, b2i(p.NeedsReview), p.SourceURL); err != nil {
			return err
		}
	}
	return nil
}

// SetCategory sets a component's category.
func (s *Store) SetCategory(id int64, cat string) error {
	_, err := s.db.Exec("UPDATE components SET category=? WHERE id=?", cat, id)
	return err
}

// SetStatus moves a component in/out of quarantine (reversible, nothing deleted).
func (s *Store) SetStatus(id int64, status, reason string) error {
	_, err := s.db.Exec("UPDATE components SET status=?, status_reason=? WHERE id=?", status, nullStr(reason), id)
	return err
}

// CanonCount is the number of canonical (mapped) specs in the latest revision.
func (s *Store) CanonCount(compID int64) int {
	rev, ok := s.latestRev(compID)
	if !ok {
		return 0
	}
	var n int
	s.db.QueryRow("SELECT COUNT(DISTINCT canon_key) FROM parameters WHERE revision_id=? AND canon_key IS NOT NULL", rev).Scan(&n)
	return n
}

// StatusCounts returns component counts per status.
func (s *Store) StatusCounts() map[string]int {
	out := map[string]int{}
	rows, err := s.db.Query("SELECT status, COUNT(*) FROM components GROUP BY status")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var n int
		rows.Scan(&st, &n)
		out[st] = n
	}
	return out
}

func (s *Store) FindComponent(ident string) (*CompRow, error) {
	id := -1
	if n, err := strconv.Atoi(ident); err == nil {
		id = n
	}
	var r CompRow
	err := s.db.QueryRow(
		`SELECT id,slug,manufacturer,name,category,lang,product_url FROM components
		 WHERE slug=? OR id=?`, ident, id).Scan(
		&r.ID, &r.Slug, &r.Manufacturer, &r.Name, &r.Category, &r.Lang, &r.ProductURL)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.Brand, r.Seller = s.Origin(r.Manufacturer, r.Name, r.ProductURL)
	return &r, nil
}

func (s *Store) latestRev(compID int64) (int64, bool) {
	var id int64
	err := s.db.QueryRow("SELECT id FROM revisions WHERE component_id=? ORDER BY id DESC LIMIT 1", compID).Scan(&id)
	if err != nil {
		return 0, false
	}
	return id, true
}

// RevisionMeta returns (fetchedAt, sourceURL) of a component's latest revision.
func (s *Store) RevisionMeta(compID int64) (string, string) {
	rev, ok := s.latestRev(compID)
	if !ok {
		return "", ""
	}
	var fa, su string
	s.db.QueryRow("SELECT fetched_at,source_url FROM revisions WHERE id=?", rev).Scan(&fa, &su)
	return fa, su
}

// ComponentCanon returns latest-revision params keyed by canon_key.
func (s *Store) ComponentCanon(ident string) (map[string]compat.CanonParam, error) {
	if m, ok := s.cachedCanon(ident); ok {
		return m, nil
	}
	c, err := s.FindComponent(ident)
	if err != nil || c == nil {
		return map[string]compat.CanonParam{}, err
	}
	rev, ok := s.latestRev(c.ID)
	if !ok {
		return map[string]compat.CanonParam{}, nil
	}
	rows, err := s.db.Query(
		`SELECT canon_key,value_text,value_canon,value_canon2,unit_canon,confidence,needs_review,source_url
		 FROM parameters WHERE revision_id=? AND canon_key IS NOT NULL`, rev)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]compat.CanonParam{}
	for rows.Next() {
		var key, text, unit, src sql.NullString
		var low, high sql.NullFloat64
		var conf float64
		var nr int
		if err := rows.Scan(&key, &text, &low, &high, &unit, &conf, &nr, &src); err != nil {
			return nil, err
		}
		cp := compat.CanonParam{
			Unit: unit.String, Text: text.String, Confidence: conf,
			NeedsReview: nr != 0, Source: src.String,
		}
		if low.Valid {
			v := low.Float64
			cp.Low = &v
		}
		if high.Valid {
			v := high.Float64
			cp.High = &v
		}
		out[key.String] = cp
	}
	return out, rows.Err()
}

type Diff struct {
	NewRev, OldRev  int64
	Added, Removed  []string
	Changed         [][3]string // key, old, new
	OnlyOneRevision bool
}

func (s *Store) RevisionDiff(ident string) (*Diff, error) {
	c, err := s.FindComponent(ident)
	if err != nil || c == nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT id FROM revisions WHERE component_id=? ORDER BY id DESC LIMIT 2", c.ID)
	if err != nil {
		return nil, err
	}
	var revs []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		revs = append(revs, id)
	}
	rows.Close()
	if len(revs) < 2 {
		return &Diff{OnlyOneRevision: true}, nil
	}
	params := func(rev int64) map[string]string {
		m := map[string]string{}
		rr, _ := s.db.Query("SELECT canon_key,raw_key,value_text FROM parameters WHERE revision_id=?", rev)
		defer rr.Close()
		for rr.Next() {
			var ck, rk, vt sql.NullString
			rr.Scan(&ck, &rk, &vt)
			key := ck.String
			if key == "" {
				key = rk.String
			}
			m[key] = vt.String
		}
		return m
	}
	newP, oldP := params(revs[0]), params(revs[1])
	d := &Diff{NewRev: revs[0], OldRev: revs[1]}
	for k := range newP {
		if _, ok := oldP[k]; !ok {
			d.Added = append(d.Added, k)
		} else if oldP[k] != newP[k] {
			d.Changed = append(d.Changed, [3]string{k, oldP[k], newP[k]})
		}
	}
	for k := range oldP {
		if _, ok := newP[k]; !ok {
			d.Removed = append(d.Removed, k)
		}
	}
	return d, nil
}

// ---- sources (brand/site directory) ----

// Source is a manufacturer/supplier site (a brand entry in the directory).
type Source struct {
	Domain, Brand, Homepage, ProductURL, Category, Region string
	China                                                 bool
	FieldsCount                                           int
	Drone                                                 bool   // drone-electronics brand
	Segment                                               string // fpv | industrial | power | ...
}

// UpsertSources bulk-inserts/updates sources in one transaction. Re-imports
// never downgrade curated facts: an empty brand keeps the old one, and the
// drone flag / segment are only ever added, not cleared.
func (s *Store) UpsertSources(srcs []Source) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	stmt, err := tx.Prepare(`INSERT INTO sources(domain,brand,homepage,product_url,category,region,china,fields_count,added_at,drone,segment)
	  VALUES(?,?,?,?,?,?,?,?,?,?,?)
	  ON CONFLICT(domain) DO UPDATE SET
	    brand=COALESCE(NULLIF(excluded.brand,''),sources.brand),
	    homepage=COALESCE(NULLIF(excluded.homepage,''),sources.homepage),
	    product_url=COALESCE(NULLIF(excluded.product_url,''),sources.product_url),
	    category=COALESCE(NULLIF(excluded.category,''),sources.category),
	    region=COALESCE(NULLIF(excluded.region,''),sources.region),
	    china=MAX(sources.china,excluded.china),
	    fields_count=MAX(sources.fields_count,excluded.fields_count),
	    drone=MAX(sources.drone,excluded.drone),
	    segment=COALESCE(excluded.segment,sources.segment)`)
	if err != nil {
		tx.Rollback()
		return 0, err
	}
	defer stmt.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	n := 0
	for _, x := range srcs {
		if _, err := stmt.Exec(strings.ToLower(x.Domain), x.Brand, x.Homepage, x.ProductURL, x.Category,
			x.Region, b2i(x.China), x.FieldsCount, now, b2i(x.Drone), nullStr(x.Segment)); err != nil {
			tx.Rollback()
			return 0, err
		}
		n++
	}
	return n, tx.Commit()
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

type SourceRow struct {
	Domain      string `json:"domain"`
	Brand       string `json:"brand"`
	Homepage    string `json:"homepage"`
	ProductURL  string `json:"product_url"`
	Category    string `json:"category"`
	Region      string `json:"region"`
	Segment     string `json:"segment,omitempty"`
	China       bool   `json:"china"`
	Drone       bool   `json:"drone"`
	Sponsored   bool   `json:"sponsored"`
	FieldsCount int    `json:"fields_count"`
	Crawled     int    `json:"components"`            // live components parsed from this site
	SiteStatus  string `json:"site_status,omitempty"` // alive | blocked | dead | parked (brands -verify)
	CheckedAt   string `json:"checked_at,omitempty"`
}

// SourceFilter narrows the directory listing.
type SourceFilter struct {
	Region, Category, Q, Segment string
	ChinaOnly, DroneOnly         bool
	Limit, Offset                int
}

// ListSources keeps the original positional API.
func (s *Store) ListSources(region, category, q string, chinaOnly bool, limit, offset int) ([]SourceRow, error) {
	return s.FindSources(SourceFilter{Region: region, Category: category, Q: q, ChinaOnly: chinaOnly, Limit: limit, Offset: offset})
}

// FindSources lists the directory. Order: sponsored first (paid placement is
// always disclosed via the Sponsored flag), then drone brands, then sites we
// actually parsed components from, then the richest records.
func (s *Store) FindSources(f SourceFilter) ([]SourceRow, error) {
	query := `SELECT domain,brand,homepage,product_url,category,region,COALESCE(segment,''),
	  china,drone,sponsored,fields_count,crawled,COALESCE(site_status,''),COALESCE(checked_at,'') FROM sources WHERE 1=1`
	var args []any
	if f.Region != "" {
		query += " AND lower(region)=lower(?)"
		args = append(args, f.Region)
	}
	if f.Category != "" {
		query += " AND category=?"
		args = append(args, f.Category)
	}
	if f.Segment != "" {
		query += " AND segment=?"
		args = append(args, f.Segment)
	}
	if f.ChinaOnly {
		query += " AND china=1"
	}
	if f.DroneOnly {
		query += " AND drone=1"
	}
	if f.Q != "" {
		query += " AND (lower(domain) LIKE ? OR lower(brand) LIKE ?)"
		lq := "%" + strings.ToLower(f.Q) + "%"
		args = append(args, lq, lq)
	}
	if f.Limit <= 0 || f.Limit > 20000 {
		f.Limit = 300
	}
	query += " ORDER BY sponsored DESC, drone DESC, crawled DESC, fields_count DESC, china DESC, domain LIMIT ? OFFSET ?"
	args = append(args, f.Limit, f.Offset)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SourceRow
	for rows.Next() {
		var r SourceRow
		var ch, dr, sp int
		var brand, home, prod, cat, reg sql.NullString
		if err := rows.Scan(&r.Domain, &brand, &home, &prod, &cat, &reg, &r.Segment, &ch, &dr, &sp, &r.FieldsCount, &r.Crawled, &r.SiteStatus, &r.CheckedAt); err != nil {
			return nil, err
		}
		r.Brand, r.Homepage, r.ProductURL, r.Category, r.Region = brand.String, home.String, prod.String, cat.String, reg.String
		r.China, r.Drone, r.Sponsored = ch != 0, dr != 0, sp != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// SourceStats returns directory totals.
func (s *Store) SourceStats() (total, china int) {
	s.db.QueryRow("SELECT COUNT(*), COALESCE(SUM(china),0) FROM sources").Scan(&total, &china)
	return
}

// SourceCounts returns extended directory totals.
func (s *Store) SourceCounts() map[string]int {
	var total, china, drone, sponsored, parsed int
	s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(china),0), COALESCE(SUM(drone),0),
	  COALESCE(SUM(sponsored),0), COALESCE(SUM(crawled>0),0) FROM sources`).Scan(&total, &china, &drone, &sponsored, &parsed)
	return map[string]int{"total": total, "china": china, "drone": drone, "sponsored": sponsored, "with_components": parsed}
}

// MarkDrone flags directory entries as drone-related (keeps existing segment).
func (s *Store) MarkDrone(domains []string, segment string) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range domains {
		res, err := tx.Exec("UPDATE sources SET drone=1, segment=COALESCE(segment,?) WHERE domain=? AND drone=0", nullStr(segment), d)
		if err != nil {
			tx.Rollback()
			return 0, err
		}
		k, _ := res.RowsAffected()
		n += int(k)
	}
	return n, tx.Commit()
}

// SetSponsored marks/unmarks a brand's paid placement.
func (s *Store) SetSponsored(domain string, on bool) (bool, error) {
	res, err := s.db.Exec("UPDATE sources SET sponsored=? WHERE domain=?", b2i(on), strings.ToLower(domain))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SponsoredBrands returns lower-cased brand names with paid placement.
func (s *Store) SponsoredBrands() map[string]bool {
	out := map[string]bool{}
	rows, err := s.db.Query("SELECT lower(COALESCE(brand,'')), domain FROM sources WHERE sponsored=1")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var b, d string
		rows.Scan(&b, &d)
		if b != "" {
			out[b] = true
		}
		out[d] = true
	}
	return out
}

// BumpCrawled marks that we parsed a component from a source domain.
func (s *Store) BumpCrawled(domain string) {
	s.db.Exec("UPDATE sources SET crawled=crawled+1 WHERE domain=?", domain)
}

// RecountCrawled recomputes, per source, how many LIVE components came from
// its site (so quarantined noise no longer counts as coverage).
func (s *Store) RecountCrawled(hostOf func(string) string) error {
	rows, err := s.ListComponents()
	if err != nil {
		return err
	}
	// A maker's products often live on a shop subdomain (store.mad-motor.com,
	// shop.iflight.com) while the directory lists the registrable domain, so
	// each product counts for its exact host and for that base domain.
	counts := map[string]int{}
	for _, r := range rows {
		if h := hostOf(r.ProductURL); h != "" {
			counts[h]++
			if b := registrableDomain(h); b != h {
				counts[b]++
			}
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE sources SET crawled=0"); err != nil {
		tx.Rollback()
		return err
	}
	for d, n := range counts {
		if _, err := tx.Exec("UPDATE sources SET crawled=? WHERE domain=?", n, d); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ParamStats summarizes provenance over the live catalog's latest revisions:
// total canonical values, needs_review, name-derived, and with a source URL.
func (s *Store) ParamStats() (total, review, derived, sourced int) {
	s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(p.needs_review),0),
	  COALESCE(SUM(p.raw_key LIKE 'из названия модели%'),0),
	  COALESCE(SUM(p.source_url IS NOT NULL AND p.source_url<>''),0)
	  FROM parameters p JOIN revisions r ON p.revision_id=r.id JOIN components c ON r.component_id=c.id
	  WHERE c.status='ok' AND p.canon_key IS NOT NULL
	    AND r.id=(SELECT MAX(id) FROM revisions WHERE component_id=c.id)`).Scan(&total, &review, &derived, &sourced)
	return
}

// DroneDomains returns the domains flagged as drone-electronics makers.
func (s *Store) DroneDomains() map[string]bool {
	out := map[string]bool{}
	rows, err := s.db.Query("SELECT domain FROM sources WHERE drone=1")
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

// SiteCheck is the result of a liveness check of a manufacturer site.
type SiteCheck struct {
	Domain, Status, BaseURL string
	HTTPStatus              int
}

// SaveSiteChecks records liveness results (one transaction).
func (s *Store) SaveSiteChecks(cs []SiteCheck) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, c := range cs {
		if _, err := tx.Exec("UPDATE sources SET site_status=?, http_status=?, base_url=?, checked_at=? WHERE domain=?",
			c.Status, c.HTTPStatus, nullStr(c.BaseURL), now, c.Domain); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// SiteStatus returns domain -> (status, base URL) for checked sources.
func (s *Store) SiteStatus() map[string][2]string {
	out := map[string][2]string{}
	rows, err := s.db.Query("SELECT domain, COALESCE(site_status,''), COALESCE(base_url,'') FROM sources WHERE site_status IS NOT NULL")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var d, st, b string
		rows.Scan(&d, &st, &b)
		out[d] = [2]string{st, b}
	}
	return out
}

// StoredParam is a parameter row as stored (for re-normalization).
type StoredParam struct {
	ID                               int64
	RawKey, ValueText, Canon, Source string
	Confidence                       float64
	CanonLow, CanonHigh              *float64
	UnitCanon                        string
	NeedsReview                      bool
}

// LatestParams returns every parameter of every component's latest revision.
func (s *Store) LatestParams() ([]StoredParam, error) {
	rows, err := s.db.Query(`SELECT p.id, p.raw_key, COALESCE(p.value_text,''), COALESCE(p.canon_key,''),
	  COALESCE(p.source_url,''), p.confidence, p.value_canon, p.value_canon2, COALESCE(p.unit_canon,''), p.needs_review
	  FROM parameters p JOIN revisions r ON p.revision_id=r.id
	  WHERE r.id=(SELECT MAX(id) FROM revisions WHERE component_id=r.component_id)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredParam
	for rows.Next() {
		var p StoredParam
		var lo, hi sql.NullFloat64
		var nr int
		if err := rows.Scan(&p.ID, &p.RawKey, &p.ValueText, &p.Canon, &p.Source, &p.Confidence, &lo, &hi, &p.UnitCanon, &nr); err != nil {
			return nil, err
		}
		if lo.Valid {
			v := lo.Float64
			p.CanonLow = &v
		}
		if hi.Valid {
			v := hi.Float64
			p.CanonHigh = &v
		}
		p.NeedsReview = nr != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpdateParams rewrites the normalized fields of parameters (one transaction).
func (s *Store) UpdateParams(ids []int64, ps []model.Parameter) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	for i, p := range ps {
		if _, err := tx.Exec(`UPDATE parameters SET canon_key=?, value_num=?, value_num2=?, unit=?, value_canon=?,
		  value_canon2=?, unit_canon=?, confidence=?, needs_review=? WHERE id=?`,
			nullStr(p.CanonKey), p.ValueNum, p.ValueNum2, nullStr(p.Unit), p.ValueCanon, p.ValueCanon2,
			nullStr(p.UnitCanon), p.Confidence, b2i(p.NeedsReview), ids[i]); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// SetManufacturer re-attributes a component (e.g. a partner brand sold on another brand's shop).
func (s *Store) SetManufacturer(id int64, m string) error {
	_, err := s.db.Exec("UPDATE components SET manufacturer=? WHERE id=?", m, id)
	return err
}

// NameDerived returns the latest revision's parameters read from the model name
// (raw key "из названия модели…"), so a later, better reading can replace them.
func (s *Store) NameDerived(compID int64) ([]StoredParam, error) {
	rev, ok := s.latestRev(compID)
	if !ok {
		return nil, nil
	}
	rows, err := s.db.Query(`SELECT id, raw_key, COALESCE(value_text,''), COALESCE(canon_key,'')
	  FROM parameters WHERE revision_id=? AND raw_key LIKE 'из названия модели%'`, rev)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredParam
	for rows.Next() {
		var p StoredParam
		if err := rows.Scan(&p.ID, &p.RawKey, &p.ValueText, &p.Canon); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteParams removes parameters by id. Used only to replace stale
// name-derived values; values read from a page are never deleted.
func (s *Store) DeleteParams(ids []int64) error {
	for _, id := range ids {
		if _, err := s.db.Exec("DELETE FROM parameters WHERE id=? AND raw_key LIKE 'из названия модели%'", id); err != nil {
			return err
		}
	}
	return nil
}

// registrableDomain reduces a host to its registrable domain:
// store.mad-motor.com → mad-motor.com, shop.x.com.cn → x.com.cn.
func registrableDomain(h string) string {
	h = strings.TrimPrefix(strings.ToLower(h), "www.")
	if i := strings.LastIndex(h, ":"); i > 0 {
		h = h[:i]
	}
	parts := strings.Split(h, ".")
	n := 2
	if len(parts) >= 3 {
		switch parts[len(parts)-2] {
		case "com", "co", "net", "org", "ac", "gov", "edu":
			if len(parts[len(parts)-1]) == 2 {
				n = 3
			}
		}
	}
	if len(parts) <= n {
		return h
	}
	return strings.Join(parts[len(parts)-n:], ".")
}
