// Package query resolves builds from slugs, runs compatibility, and filters the
// catalog.
package query

import (
	"strings"

	"bas-catalog/internal/compat"
	"bas-catalog/internal/store"
)

func ResolveBuild(st *store.Store, idents []string) ([]compat.BuildComp, []string, error) {
	var build []compat.BuildComp
	var missing []string
	for _, id := range idents {
		c, err := st.FindComponent(id)
		if err != nil {
			return nil, nil, err
		}
		if c == nil {
			missing = append(missing, id)
			continue
		}
		params, err := st.ComponentCanon(c.Slug)
		if err != nil {
			return nil, nil, err
		}
		build = append(build, compat.BuildComp{
			Slug: c.Slug, Name: c.Name, Category: c.Category, Params: params})
	}
	return build, missing, nil
}

func Check(st *store.Store, idents []string, motorCount int) ([]compat.BuildComp, []string, []compat.Finding, compat.Summary, error) {
	build, missing, err := ResolveBuild(st, idents)
	if err != nil {
		return nil, nil, nil, compat.Summary{}, err
	}
	fs := compat.CheckBuild(build, motorCount)
	return build, missing, fs, compat.Summarize(fs), nil
}

type Filter struct {
	Category    string
	CoversCells *float64
	MinCurrent  *float64
	Protocol    string
	// Text: every word must occur in the model name, slug or maker ("msc 21x6.3").
	Text string
	// Propeller diameter window, inches.
	MinDiameter, MaxDiameter *float64
}

func covers(p compat.CanonParam, v float64) bool {
	if p.Low == nil {
		return false
	}
	hi := *p.Low
	if p.High != nil {
		hi = *p.High
	}
	return *p.Low <= v && v <= hi
}

func Find(st *store.Store, f Filter) ([]compat.BuildComp, error) {
	rows, err := st.ListComponents()
	if err != nil {
		return nil, err
	}
	var out []compat.BuildComp
	for _, r := range rows {
		if f.Category != "" && r.Category != f.Category {
			continue
		}
		if f.Text != "" && !matchText(f.Text, r.Name+" "+r.Slug+" "+r.Manufacturer) {
			continue
		}
		params, err := st.ComponentCanon(r.Slug)
		if err != nil {
			return nil, err
		}
		if f.CoversCells != nil {
			p, ok := params["battery_cells"]
			if !ok || !covers(p, *f.CoversCells) {
				continue
			}
		}
		if f.MinCurrent != nil {
			p, ok := params["current"]
			if !ok || p.Low == nil || *p.Low < *f.MinCurrent {
				continue
			}
		}
		if f.MinDiameter != nil || f.MaxDiameter != nil {
			p, ok := params["prop_diameter"]
			if !ok || p.Low == nil ||
				f.MinDiameter != nil && *p.Low < *f.MinDiameter ||
				f.MaxDiameter != nil && *p.Low > *f.MaxDiameter {
				continue
			}
		}
		if f.Protocol != "" {
			txt := params["protocol"].Text + " " + params["rx_protocol"].Text
			if !strings.Contains(strings.ToLower(txt), strings.ToLower(f.Protocol)) {
				continue
			}
		}
		out = append(out, compat.BuildComp{Slug: r.Slug, Name: r.Name, Category: r.Category, Params: params})
	}
	return out, nil
}

// squash lowercases and drops separators so "MSC 21x6.3", "msc-21x63" and
// "21×6,3" compare equal.
func squash(s string) string {
	s = strings.ToLower(s)
	return strings.NewReplacer("×", "x", ".", "", ",", "", "-", "", "_", "", " ", "", "″", "", "\"", "").Replace(s)
}

// matchText reports whether every whitespace-separated word of q occurs in hay.
func matchText(q, hay string) bool {
	h := squash(hay)
	for _, w := range strings.Fields(q) {
		if !strings.Contains(h, squash(w)) {
			return false
		}
	}
	return true
}
