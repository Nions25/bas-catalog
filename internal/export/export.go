// Package export produces the agent-facing grounding payload: every value with
// its unit, confidence, needs_review flag and source URL, so an LLM agent that
// queries this inherits provenance instead of hallucinating specs.
package export

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"time"

	"bas-catalog/internal/store"
)

type Param struct {
	Low         *float64 `json:"low"`
	High        *float64 `json:"high"`
	Unit        string   `json:"unit"`
	Text        string   `json:"text"`
	Confidence  float64  `json:"confidence"`
	NeedsReview bool     `json:"needs_review"`
	Source      string   `json:"source"`
}

type Component struct {
	Slug         string           `json:"slug"`
	Name         string           `json:"name"`
	Manufacturer string           `json:"manufacturer"` // real brand; "" = the source named none
	Seller       string           `json:"seller"`       // site the card was taken from
	Category     string           `json:"category"`
	ProductURL   string           `json:"product_url"`
	FetchedAt    string           `json:"fetched_at"`
	Parameters   map[string]Param `json:"parameters"`
}

type Grounding struct {
	Schema      string      `json:"schema"`
	GeneratedAt string      `json:"generated_at"`
	Note        string      `json:"note"`
	Components  []Component `json:"components"`
}

func Build(st *store.Store) (*Grounding, error) {
	rows, err := st.ListComponents()
	if err != nil {
		return nil, err
	}
	g := &Grounding{
		Schema:      "bas-catalog/grounding/0.1",
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Note: "Values carry provenance and confidence. needs_review=true means a human " +
			"must verify before trusting (critical or low-confidence field).",
	}
	for _, r := range rows {
		fetchedAt, _ := st.RevisionMeta(r.ID)
		canon, err := st.ComponentCanon(r.Slug)
		if err != nil {
			return nil, err
		}
		params := map[string]Param{}
		for k, p := range canon {
			params[k] = Param{p.Low, p.High, p.Unit, p.Text, p.Confidence, p.NeedsReview, p.Source}
		}
		g.Components = append(g.Components, Component{
			Slug: r.Slug, Name: r.Name, Manufacturer: r.Brand, Seller: r.Seller, Category: r.Category,
			ProductURL: r.ProductURL, FetchedAt: fetchedAt, Parameters: params})
	}
	return g, nil
}

func ToJSON(st *store.Store) (string, error) {
	g, err := Build(st)
	if err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(g, "", "  ")
	return string(b), err
}

func ToCSV(st *store.Store) (string, error) {
	g, err := Build(st)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write([]string{"slug", "category", "canon_key", "value_low", "value_high",
		"unit", "text", "confidence", "needs_review", "source"})
	num := func(p *float64) string {
		if p == nil {
			return ""
		}
		return fmt.Sprintf("%g", *p)
	}
	for _, c := range g.Components {
		for k, p := range c.Parameters {
			nr := "0"
			if p.NeedsReview {
				nr = "1"
			}
			w.Write([]string{c.Slug, c.Category, k, num(p.Low), num(p.High),
				p.Unit, p.Text, fmt.Sprintf("%g", p.Confidence), nr, p.Source})
		}
	}
	w.Flush()
	return buf.String(), w.Error()
}
