// Package model holds the canonical data types for the catalog.
package model

import (
	"strings"
	"unicode"
)

// Parameter is one spec reading: the raw key/value exactly as the source wrote
// it, the canonical key/number/unit, and provenance (confidence, needs_review,
// source URL). Optional numbers are pointers so "absent" differs from zero.
type Parameter struct {
	RawKey      string
	CanonKey    string // "" if unmapped
	ValueText   string
	ValueNum    *float64
	ValueNum2   *float64 // high end of a range
	Unit        string
	ValueCanon  *float64 // ValueNum in canonical base unit
	ValueCanon2 *float64
	UnitCanon   string
	Confidence  float64
	NeedsReview bool
	SourceURL   string
}

// Component is one catalog item with its parsed parameters and provenance.
type Component struct {
	Name         string
	Manufacturer string
	Category     string
	SourceURL    string
	FetchedAt    string // ISO-8601 UTC
	Lang         string
	RawEncoding  string
	RevLabel     string
	RawHash      string
	Params       []Parameter
	RawSpecs     map[string]string
	Notes        []string
}

// Slug is a stable identifier derived from manufacturer + name.
func (c *Component) Slug() string {
	base := nz(c.Manufacturer, "unknown") + "-" + nz(c.Name, "unnamed")
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(base)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_' || r == '/':
			b.WriteByte('-')
		}
	}
	s := b.String()
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	s = strings.Trim(s, "-")
	if s == "" {
		return "component"
	}
	r := []rune(s)
	if len(r) > 120 {
		r = r[:120]
	}
	return string(r)
}

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// Ptr returns a pointer to f — a convenience for optional numbers.
func Ptr(f float64) *float64 { return &f }
