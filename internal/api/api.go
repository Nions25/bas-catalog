// Package api is the query layer shared by the HTTP server and the MCP server:
// ranked search, full component detail with provenance, stats and the
// manufacturer directory. Keeping one implementation means an LLM sees exactly
// the same answers whichever transport it uses.
package api

import (
	"net/url"
	"sort"
	"strings"

	"bas-catalog/internal/categories"
	"bas-catalog/internal/store"
)

// Hit is one search result, compact enough to put many into an LLM context.
type Hit struct {
	Slug         string            `json:"slug"`
	Name         string            `json:"name"`
	Manufacturer string            `json:"manufacturer"` // real brand; "" = the source named none
	Seller       string            `json:"seller"`       // site the card was taken from
	Category     string            `json:"category"`
	ProductURL   string            `json:"product_url"`
	Specs        map[string]string `json:"specs"`
	Review       int               `json:"review,omitempty"`    // # of needs_review values
	Sponsored    bool              `json:"sponsored,omitempty"` // paid placement — always disclosed
	Score        float64           `json:"-"`
}

// SearchReq filters and ranks the catalog.
type SearchReq struct {
	Query, Category, Brand string
	Limit, Offset          int
	Full                   bool // all specs instead of the category's key specs
}

// SearchResult carries the total before the limit, so a client knows to narrow.
type SearchResult struct {
	Total int   `json:"total"`
	Hits  []Hit `json:"results"`
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(p.Host), "www.")
}

// Search ranks components: every query token must match somewhere (name,
// manufacturer, category or a spec); name hits weigh most. Sponsored brands
// are lifted to the top of the matching set and flagged, never hidden.
func Search(st *store.Store, req SearchReq) (SearchResult, error) {
	rows, err := st.ListComponents()
	if err != nil {
		return SearchResult{}, err
	}
	sponsored := st.SponsoredBrands()
	tokens := strings.Fields(strings.ToLower(req.Query))
	brand := strings.ToLower(req.Brand)
	var hits []Hit
	for _, r := range rows {
		if req.Category != "" && r.Category != req.Category {
			continue
		}
		if brand != "" && !strings.Contains(strings.ToLower(r.Brand), brand) && !strings.Contains(r.Seller, brand) {
			continue
		}
		canon, _ := st.ComponentCanon(r.Slug)
		name, manu := strings.ToLower(r.Name), strings.ToLower(r.Brand+" "+r.Seller)
		catText := r.Category
		if c, ok := categories.All[r.Category]; ok {
			catText += " " + strings.ToLower(c.Label)
		}
		score, matched := 0.0, true
		for _, t := range tokens {
			s := 0.0
			if strings.Contains(name, t) || strings.Contains(r.Slug, t) {
				s += 3
			}
			if strings.Contains(manu, t) {
				s += 2
			}
			if strings.Contains(catText, t) {
				s += 2
			}
			for k, p := range canon {
				if strings.Contains(k, t) || strings.Contains(strings.ToLower(p.Text), t) {
					s++
					break
				}
			}
			if s == 0 {
				matched = false
				break
			}
			score += s
		}
		if !matched {
			continue
		}
		h := Hit{Slug: r.Slug, Name: r.Name, Manufacturer: r.Brand, Seller: r.Seller, Category: r.Category,
			ProductURL: r.ProductURL, Specs: map[string]string{}, Score: score,
			Sponsored: sponsored[strings.ToLower(r.Manufacturer)] || sponsored[hostOf(r.ProductURL)]}
		key := map[string]bool{}
		if c, ok := categories.All[r.Category]; ok && !req.Full {
			for _, k := range c.Expected {
				key[k] = true
			}
		}
		for k, p := range canon {
			if p.NeedsReview {
				h.Review++
			}
			if len(key) == 0 || key[k] {
				h.Specs[k] = p.Text
			}
		}
		hits = append(hits, h)
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.Sponsored != b.Sponsored {
			return a.Sponsored
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if len(a.Specs) != len(b.Specs) {
			return len(a.Specs) > len(b.Specs)
		}
		return a.Name < b.Name
	})
	total := len(hits)
	if req.Limit <= 0 {
		req.Limit = 20
	}
	if req.Offset > 0 {
		if req.Offset >= len(hits) {
			hits = nil
		} else {
			hits = hits[req.Offset:]
		}
	}
	if len(hits) > req.Limit {
		hits = hits[:req.Limit]
	}
	if hits == nil {
		hits = []Hit{}
	}
	return SearchResult{Total: total, Hits: hits}, nil
}

// Param is one spec value with full provenance.
type Param struct {
	Key         string   `json:"key"`
	Text        string   `json:"text"`
	Unit        string   `json:"unit,omitempty"`
	Low         *float64 `json:"low,omitempty"`
	High        *float64 `json:"high,omitempty"`
	Confidence  float64  `json:"confidence"`
	NeedsReview bool     `json:"needs_review"`
	Source      string   `json:"source"`
}

// Detail is the full record of one component.
type Detail struct {
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Manufacturer string   `json:"manufacturer"` // real brand; "" = the source named none
	Seller       string   `json:"seller"`       // site the card was taken from
	Category     string   `json:"category"`
	ProductURL   string   `json:"product_url"`
	FetchedAt    string   `json:"fetched_at"`
	Missing      []string `json:"missing_expected,omitempty"` // expected specs the source did not state
	Parameters   []Param  `json:"parameters"`
}

// Get returns one component with provenance, or nil if unknown.
func Get(st *store.Store, ident string) (*Detail, error) {
	c, err := st.FindComponent(ident)
	if err != nil || c == nil {
		return nil, err
	}
	canon, err := st.ComponentCanon(c.Slug)
	if err != nil {
		return nil, err
	}
	fetchedAt, _ := st.RevisionMeta(c.ID)
	d := &Detail{Slug: c.Slug, Name: c.Name, Manufacturer: c.Brand, Seller: c.Seller, Category: c.Category,
		ProductURL: c.ProductURL, FetchedAt: fetchedAt}
	keys := make([]string, 0, len(canon))
	for k := range canon {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		p := canon[k]
		d.Parameters = append(d.Parameters, Param{Key: k, Text: p.Text, Unit: p.Unit, Low: p.Low,
			High: p.High, Confidence: p.Confidence, NeedsReview: p.NeedsReview, Source: p.Source})
	}
	if cat, ok := categories.All[c.Category]; ok {
		for _, f := range cat.Expected {
			if _, ok := canon[f]; !ok {
				d.Missing = append(d.Missing, f)
			}
		}
	}
	return d, nil
}

// Stats summarizes the live catalog and the manufacturer directory.
func Stats(st *store.Store) (map[string]any, error) {
	rows, err := st.ListComponents()
	if err != nil {
		return nil, err
	}
	byCat, byBrand, bySeller := map[string]int{}, map[string]int{}, map[string]int{}
	unbranded := 0
	for _, r := range rows {
		byCat[r.Category]++
		if r.Brand != "" {
			byBrand[r.Brand]++
		} else {
			unbranded++
		}
		if r.Seller != "" {
			bySeller[r.Seller]++
		}
	}
	sc := st.StatusCounts()
	return map[string]any{
		"total": len(rows), "quarantined": sc["quarantine"],
		"by_category": byCat, "by_manufacturer": byBrand, "by_seller": bySeller, "unbranded": unbranded,
		"manufacturers": st.SourceCounts(),
	}, nil
}

// Categories lists the taxonomy with labels and expected specs.
func Categories() []map[string]any {
	keys := make([]string, 0, len(categories.All))
	for k := range categories.All {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		c := categories.All[k]
		out = append(out, map[string]any{"key": k, "label": c.Label, "expected": c.Expected, "critical": c.Critical})
	}
	return out
}
