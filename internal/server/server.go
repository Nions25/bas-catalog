// Package server exposes the catalog over HTTP: a JSON API an AI agent queries
// as a grounding tool (search / component / check / recommend / grounding) and a
// self-contained browser viewer for humans to navigate it.
package server

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"bas-catalog/internal/api"
	"bas-catalog/internal/coverage"
	"bas-catalog/internal/export"
	"bas-catalog/internal/query"
	"bas-catalog/internal/recommend"
	"bas-catalog/internal/store"
)

//go:embed viewer.html
var viewerHTML []byte

type Server struct{ st *store.Store }

func New(st *store.Store) *Server { return &Server{st} }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.viewer)
	mux.HandleFunc("/api/stats", s.stats)
	mux.HandleFunc("/api/components", s.components)
	mux.HandleFunc("/api/component/", s.component)
	mux.HandleFunc("/api/recommend", s.recommend)
	mux.HandleFunc("/api/check", s.check)
	mux.HandleFunc("/api/grounding", s.grounding)
	mux.HandleFunc("/api/sources", s.sources)
	mux.HandleFunc("/api/search", s.search)
	mux.HandleFunc("/api/manufacturers", s.manufacturers)
	mux.HandleFunc("/api/categories", s.categories)
	mux.HandleFunc("/api/coverage", s.coverage)
	mux.HandleFunc("/api/tool", s.tool)
	return mux
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

func (s *Server) viewer(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(viewerHTML)
}

type compactComponent struct {
	Slug         string            `json:"slug"`
	Name         string            `json:"name"`
	Manufacturer string            `json:"manufacturer"`
	Category     string            `json:"category"`
	ProductURL   string            `json:"product_url"`
	Specs        map[string]string `json:"specs"`
	Review       int               `json:"review"` // # of needs_review fields
}

func (s *Server) listCompact() ([]compactComponent, error) {
	rows, err := s.st.ListComponents()
	if err != nil {
		return nil, err
	}
	out := make([]compactComponent, 0, len(rows))
	for _, r := range rows {
		canon, _ := s.st.ComponentCanon(r.Slug)
		specs := map[string]string{}
		review := 0
		for k, p := range canon {
			specs[k] = p.Text
			if p.NeedsReview {
				review++
			}
		}
		out = append(out, compactComponent{
			Slug: r.Slug, Name: r.Name, Manufacturer: r.Manufacturer,
			Category: r.Category, ProductURL: r.ProductURL, Specs: specs, Review: review,
		})
	}
	return out, nil
}

func (s *Server) components(w http.ResponseWriter, r *http.Request) {
	all, err := s.listCompact()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	cat := r.URL.Query().Get("category")
	brand := strings.ToLower(r.URL.Query().Get("brand"))
	q := strings.ToLower(r.URL.Query().Get("q"))
	var res []compactComponent
	for _, c := range all {
		if cat != "" && c.Category != cat {
			continue
		}
		if brand != "" && !strings.Contains(strings.ToLower(c.Manufacturer), brand) {
			continue
		}
		if q != "" && !matchesQuery(c, q) {
			continue
		}
		res = append(res, c)
	}
	writeJSON(w, res)
}

func matchesQuery(c compactComponent, q string) bool {
	if strings.Contains(strings.ToLower(c.Name), q) ||
		strings.Contains(strings.ToLower(c.Slug), q) {
		return true
	}
	for k, v := range c.Specs {
		if strings.Contains(strings.ToLower(k), q) || strings.Contains(strings.ToLower(v), q) {
			return true
		}
	}
	return false
}

func (s *Server) component(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimPrefix(r.URL.Path, "/api/component/")
	c, err := s.st.FindComponent(slug)
	if err != nil || c == nil {
		http.Error(w, "not found", 404)
		return
	}
	canon, _ := s.st.ComponentCanon(c.Slug)
	fetchedAt, _ := s.st.RevisionMeta(c.ID)
	keys := make([]string, 0, len(canon))
	for k := range canon {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	params := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		p := canon[k]
		params = append(params, map[string]any{
			"key": k, "text": p.Text, "unit": p.Unit, "low": p.Low, "high": p.High,
			"confidence": p.Confidence, "needs_review": p.NeedsReview, "source": p.Source,
		})
	}
	writeJSON(w, map[string]any{
		"slug": c.Slug, "name": c.Name, "manufacturer": c.Manufacturer,
		"category": c.Category, "product_url": c.ProductURL, "fetched_at": fetchedAt,
		"parameters": params,
	})
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	st, err := api.Stats(s.st)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	writeJSON(w, st)
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// search is the ranked, token-efficient search an agent should use.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := api.Search(s.st, api.SearchReq{Query: q.Get("q"), Category: q.Get("category"),
		Brand: q.Get("brand"), Limit: atoi(q.Get("limit")), Full: q.Get("full") == "1"})
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	writeJSON(w, res)
}

func (s *Server) manufacturers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rows, err := s.st.FindSources(store.SourceFilter{Q: q.Get("q"), Segment: q.Get("segment"),
		Region: q.Get("country"), DroneOnly: q.Get("all") != "1", ChinaOnly: q.Get("china") == "1",
		Limit: atoi(q.Get("limit")), Offset: atoi(q.Get("offset"))})
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	writeJSON(w, map[string]any{"counts": s.st.SourceCounts(), "manufacturers": rows})
}

func (s *Server) categories(w http.ResponseWriter, r *http.Request) { writeJSON(w, api.Categories()) }

func (s *Server) coverage(w http.ResponseWriter, r *http.Request) {
	c, err := coverage.Compute(s.st)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	writeJSON(w, c)
}

func (s *Server) recommend(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := func(k string, def float64) float64 {
		if v, err := strconv.ParseFloat(q.Get(k), 64); err == nil {
			return v
		}
		return def
	}
	req := recommend.Req{
		AUWkg: f("auw", 9), Cells: f("cells", 6), MotorCount: int(f("motors", 4)),
		ThrustRatio: f("thrust_ratio", 2), Protocol: q.Get("protocol"),
		Connector: q.Get("connector"), Top: int(f("top", 3)),
	}
	res, err := recommend.Recommend(s.st, req)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	writeJSON(w, res)
}

func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Components []string `json:"components"`
		Motors     int      `json:"motors"`
	}
	if r.Method == http.MethodPost {
		json.NewDecoder(r.Body).Decode(&body)
	} else {
		body.Components = r.URL.Query()["c"]
	}
	if body.Motors == 0 {
		body.Motors = 4
	}
	build, missing, findings, summ, err := query.Check(s.st, body.Components, body.Motors)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	names := make([]map[string]string, 0, len(build))
	for _, b := range build {
		names = append(names, map[string]string{"slug": b.Slug, "name": b.Name, "category": b.Category})
	}
	writeJSON(w, map[string]any{
		"build": names, "missing": missing, "summary": summ, "findings": findings,
	})
}

func (s *Server) grounding(w http.ResponseWriter, r *http.Request) {
	g, err := export.Build(s.st)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	// Optional focus so an agent pulls just the slice it needs (fewer tokens).
	cat := r.URL.Query().Get("category")
	brand := strings.ToLower(r.URL.Query().Get("brand"))
	if cat != "" || brand != "" {
		kept := g.Components[:0]
		for _, c := range g.Components {
			if cat != "" && c.Category != cat {
				continue
			}
			if brand != "" && !strings.Contains(strings.ToLower(c.Manufacturer), brand) {
				continue
			}
			kept = append(kept, c)
		}
		g.Components = kept
	}
	writeJSON(w, g)
}

func (s *Server) sources(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	china := q.Get("china") == "1" || q.Get("china") == "true"
	rows, err := s.st.FindSources(store.SourceFilter{Region: q.Get("region"), Category: q.Get("category"),
		Q: q.Get("q"), Segment: q.Get("segment"), ChinaOnly: china, DroneOnly: q.Get("drone") == "1",
		Limit: limit, Offset: offset})
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	c := s.st.SourceCounts()
	writeJSON(w, map[string]any{"total": c["total"], "china": c["china"], "drone": c["drone"], "sources": rows})
}

// tool describes the API to an AI agent (a lightweight tool manifest).
func (s *Server) tool(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"name": "bas-catalog",
		"description": "Grounded catalog of UAS (drone) electronics with verified specs, " +
			"provenance and deterministic compatibility checks. Query this instead of " +
			"guessing component specs.",
		"mcp": "run `catalog mcp -db <db>` for a stdio MCP server with the same tools",
		"endpoints": []map[string]string{
			{"method": "GET", "path": "/api/search?q=&category=&brand=&limit=&full=1", "use": "ranked search with key specs (start here)"},
			{"method": "GET", "path": "/api/manufacturers?q=&segment=&country=&all=1", "use": "drone manufacturer directory (sponsored entries flagged)"},
			{"method": "GET", "path": "/api/coverage", "use": "how complete, fresh and verified the catalog is, and its gaps"},
			{"method": "GET", "path": "/api/categories", "use": "taxonomy with expected and critical specs"},
			{"method": "GET", "path": "/api/components?category=&brand=&q=", "use": "search/filter components"},
			{"method": "GET", "path": "/api/component/{slug}", "use": "full verified specs + provenance of one component"},
			{"method": "GET", "path": "/api/recommend?auw=&cells=&motors=&protocol=&connector=", "use": "pick + compatibility-check a build from requirements"},
			{"method": "POST", "path": "/api/check {components:[slug],motors}", "use": "run deterministic compatibility rules on a build"},
			{"method": "GET", "path": "/api/grounding", "use": "whole catalog as a grounding payload (specs+unit+confidence+source)"},
			{"method": "GET", "path": "/api/stats", "use": "counts by category and manufacturer"},
		},
		"notes": "Every value carries a source URL and a needs_review flag; never present a " +
			"needs_review value as verified. Compatibility verdicts are deterministic and traceable.",
		"categories": []string{"motor", "esc", "fc", "battery", "propeller", "gps", "rx", "vtx", "camera", "frame", "power_module", "drone"},
	})
}
