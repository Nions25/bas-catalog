package main

import (
	"flag"
	"fmt"
	"math/rand"
	"sort"
	"strings"

	"bas-catalog/internal/categories"
	"bas-catalog/internal/store"
)

// cmdAudit prints a reproducible random sample per category — name, maker,
// the category's expected specs as stored, and the source page — so a human
// can check the catalog against the manufacturers' pages.
func cmdAudit(args []string) {
	fs := flag.NewFlagSet("audit", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	n := fs.Int("n", 5, "items per category")
	seed := fs.Int64("seed", 1, "random seed (same seed = same sample)")
	only := fs.String("category", "", "only this category")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	rows, err := st.ListComponents()
	die(err)
	by := map[string][]store.CompRow{}
	for _, r := range rows {
		by[r.Category] = append(by[r.Category], r)
	}
	var cats []string
	for c := range by {
		if *only == "" || c == *only {
			cats = append(cats, c)
		}
	}
	sort.Strings(cats)
	rng := rand.New(rand.NewSource(*seed))
	for _, c := range cats {
		list := by[c]
		cat := categories.All[c]
		fmt.Printf("\n=== %s (%s): %d шт ===\n", cat.Label, c, len(list))
		rng.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
		for _, r := range list[:min(*n, len(list))] {
			p, _ := st.ComponentCanon(r.Slug)
			var specs []string
			for _, k := range cat.Expected {
				if v, ok := p[k]; ok {
					t := strings.TrimSpace(v.Text)
					if len([]rune(t)) > 22 {
						t = string([]rune(t)[:22]) + "…"
					}
					mark := ""
					if v.Confidence < 0.75 {
						mark = "~"
					}
					specs = append(specs, k+"="+t+mark)
				}
			}
			fmt.Printf("  • %s — %s\n    %s\n    %s\n", r.Name, r.Manufacturer, strings.Join(specs, " · "), r.ProductURL)
		}
	}
}
