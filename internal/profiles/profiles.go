// Package profiles holds per-site extraction profiles. A generic parser is noisy
// on heterogeneous real pages (it reads the wrong table, mismaps labels); a
// profile pins down, for one manufacturer, which table is the spec table and how
// its exact labels map to canonical keys. Add a profile per site to get
// trustworthy data instead of plausible noise.
package profiles

import (
	"net/url"
	"strings"
)

// CatHint forces a category when a distinctive label is present on the page.
type CatHint struct{ Sub, Cat string }

type Profile struct {
	Name          string
	Manufacturer  string
	Hosts         []string          // domain suffixes this profile applies to
	Labels        map[string]string // normalized label substring -> canon key (longest match wins)
	MinHits       int               // min matching rows for a table to be THE spec table
	CategoryHints []CatHint         // ordered; first distinctive label match wins
}

// CategoryFromLabels returns the category a distinctive label implies, or "".
func (p *Profile) CategoryFromLabels(labels []string) string {
	for _, h := range p.CategoryHints {
		for _, l := range labels {
			if strings.Contains(strings.ToLower(l), h.Sub) {
				return h.Cat
			}
		}
	}
	return ""
}

var registry []*Profile

// Register adds a profile (called from each site file's init).
func Register(p *Profile) { registry = append(registry, p) }

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(p.Host), "www.")
}

// For returns the profile matching a URL's host, or nil.
func For(u string) *Profile {
	host := hostOf(u)
	for _, p := range registry {
		for _, h := range p.Hosts {
			if host == h || strings.HasSuffix(host, "."+h) {
				return p
			}
		}
	}
	return nil
}

// Resolve maps a raw label to a canon key via the profile (longest substring
// match), or "" if the profile does not know it.
func (p *Profile) Resolve(label string) string {
	l := strings.ToLower(strings.TrimSpace(label))
	best, bestLen := "", 0
	for sub, canon := range p.Labels {
		if len(sub) > bestLen && strings.Contains(l, sub) {
			best, bestLen = canon, len(sub)
		}
	}
	return best
}
