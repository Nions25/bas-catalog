// Package coverage measures how good the catalog is, not just how big: per
// category, how many components and brands, what share of the expected specs
// are filled, how fresh the data is, and how much of it is verified vs
// derived/needs-review. It also names the gaps — where to crawl next.
package coverage

import (
	"sort"
	"time"

	"bas-catalog/internal/categories"
	"bas-catalog/internal/store"
)

type Category struct {
	Key          string             `json:"key"`
	Label        string             `json:"label"`
	Components   int                `json:"components"`
	Brands       int                `json:"brands"`
	Fill         float64            `json:"fill"`          // avg share of expected specs present
	CriticalFill float64            `json:"critical_fill"` // avg share of critical specs present
	FieldFill    map[string]float64 `json:"field_fill"`
	Weakest      []string           `json:"weakest,omitempty"` // expected specs filled < 30%
}

type Report struct {
	GeneratedAt string     `json:"generated_at"`
	Components  int        `json:"components"`
	Categories  []Category `json:"categories"`
	Freshness   struct {
		Newest      string  `json:"newest"`
		Oldest      string  `json:"oldest"`
		MedianDays  float64 `json:"median_age_days"`
		Older90Days int     `json:"older_than_90_days"`
	} `json:"freshness"`
	Provenance struct {
		Values      int     `json:"values"`
		NeedsReview float64 `json:"needs_review_share"`
		Derived     float64 `json:"name_derived_share"`
		WithSource  float64 `json:"with_source_share"`
	} `json:"provenance"`
	Directory map[string]int `json:"directory"`
	Gaps      []string       `json:"gaps"`
}

func round(f float64) float64 { return float64(int(f*1000+0.5)) / 1000 }

// Compute builds the report from the live catalog.
func Compute(st *store.Store) (*Report, error) {
	rows, err := st.ListComponents()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	rep := &Report{GeneratedAt: now.Format(time.RFC3339), Components: len(rows)}
	type acc struct {
		n, crit       int
		fill, critSum float64
		field         map[string]int
		brands        map[string]bool
	}
	by := map[string]*acc{}
	var ages []float64
	for _, r := range rows {
		cat, ok := categories.All[r.Category]
		if !ok {
			continue
		}
		a := by[r.Category]
		if a == nil {
			a = &acc{field: map[string]int{}, brands: map[string]bool{}}
			by[r.Category] = a
		}
		canon, _ := st.ComponentCanon(r.Slug)
		a.n++
		if r.Brand != "" {
			a.brands[r.Brand] = true
		}
		have := 0
		for _, f := range cat.Expected {
			if _, ok := canon[f]; ok {
				have++
				a.field[f]++
			}
		}
		if len(cat.Expected) > 0 {
			a.fill += float64(have) / float64(len(cat.Expected))
		}
		if len(cat.Critical) > 0 {
			ch := 0
			for _, f := range cat.Critical {
				if _, ok := canon[f]; ok {
					ch++
				}
			}
			a.critSum += float64(ch) / float64(len(cat.Critical))
			a.crit++
		}
		if fa, _ := st.RevisionMeta(r.ID); fa != "" {
			if t, err := time.Parse(time.RFC3339, fa); err == nil {
				ages = append(ages, now.Sub(t).Hours()/24)
				if rep.Freshness.Newest == "" || fa > rep.Freshness.Newest {
					rep.Freshness.Newest = fa
				}
				if rep.Freshness.Oldest == "" || fa < rep.Freshness.Oldest {
					rep.Freshness.Oldest = fa
				}
			}
		}
	}
	for key, cat := range categories.All {
		a := by[key]
		c := Category{Key: key, Label: cat.Label, FieldFill: map[string]float64{}}
		if a != nil {
			c.Components, c.Brands = a.n, len(a.brands)
			c.Fill = round(a.fill / float64(a.n))
			if a.crit > 0 {
				c.CriticalFill = round(a.critSum / float64(a.crit))
			}
			for _, f := range cat.Expected {
				share := float64(a.field[f]) / float64(a.n)
				c.FieldFill[f] = round(share)
				if share < 0.3 {
					c.Weakest = append(c.Weakest, f)
				}
			}
		}
		rep.Categories = append(rep.Categories, c)
		switch {
		case c.Components == 0:
			rep.Gaps = append(rep.Gaps, "нет ни одного компонента категории «"+cat.Label+"»")
		case c.Components < 5:
			rep.Gaps = append(rep.Gaps, "мало компонентов категории «"+cat.Label+"»")
		case c.Brands < 2:
			rep.Gaps = append(rep.Gaps, "категория «"+cat.Label+"» представлена одним брендом")
		}
	}
	sort.Slice(rep.Categories, func(i, j int) bool { return rep.Categories[i].Components > rep.Categories[j].Components })
	sort.Strings(rep.Gaps)

	sort.Float64s(ages)
	if len(ages) > 0 {
		rep.Freshness.MedianDays = round(ages[len(ages)/2])
		for _, a := range ages {
			if a > 90 {
				rep.Freshness.Older90Days++
			}
		}
	}
	total, review, derived, sourced := st.ParamStats()
	rep.Provenance.Values = total
	if total > 0 {
		rep.Provenance.NeedsReview = round(float64(review) / float64(total))
		rep.Provenance.Derived = round(float64(derived) / float64(total))
		rep.Provenance.WithSource = round(float64(sourced) / float64(total))
	}
	rep.Directory = st.SourceCounts()
	if d := rep.Directory["drone"] - rep.Directory["with_components"]; d > 0 {
		rep.Gaps = append(rep.Gaps, "дрон-брендов в директории без спарсенных компонентов: "+itoa(d))
	}
	return rep, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
