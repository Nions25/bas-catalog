package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"bas-catalog/internal/crawl"
	"bas-catalog/internal/dedup"
	"bas-catalog/internal/store"
)

// cmdDupes audits the catalog for the same model stored more than once
// (maker's page + shop listings, title variants, a shop named as the
// manufacturer) and, with -apply, moves the duplicates to quarantine with a
// pointer to the record that stays. Nothing is deleted.
func cmdDupes(args []string) {
	fs := flag.NewFlagSet("dupes", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	apply := fs.Bool("apply", false, "quarantine the duplicates (default: report only)")
	report := fs.String("report", "", "write a markdown audit report to this file")
	show := fs.Int("show", 25, "groups to print")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	res := findDupes(st)
	printDupes(res, *show)
	if *report != "" {
		die(os.WriteFile(*report, []byte(dupesReport(res)), 0o644))
		fmt.Printf("отчёт: %s\n", *report)
	}
	if *apply {
		n := applyDupes(st, res)
		die(st.RecountCrawled(hostOf))
		sc := st.StatusCounts()
		fmt.Printf("в карантин как дубликаты: %d; каталог: живых %d, в карантине %d\n", n, sc["ok"], sc["quarantine"])
	}
}

type dupesResult struct {
	items  []dedup.Item
	groups []dedup.Group
}

func findDupes(st *store.Store) dupesResult {
	rows, err := st.ListComponents()
	die(err)
	trusted := st.TrustedDomains()
	items := make([]dedup.Item, 0, len(rows))
	for _, r := range rows {
		specs, _ := st.ComponentCanon(r.Slug)
		items = append(items, dedup.Item{
			ID: r.ID, Slug: r.Slug, Name: r.Name, Maker: r.Manufacturer, Brand: r.Brand, Category: r.Category,
			URL: r.ProductURL, Specs: specs, Canon: len(specs), Revs: r.Revs,
			FromMaker: crawl.Trusted(r.ProductURL, trusted),
		})
	}
	return dupesResult{items, dedup.Find(items)}
}

func applyDupes(st *store.Store, res dupesResult) int {
	n := 0
	for _, g := range res.groups {
		keep := res.items[g.Keep]
		for _, i := range g.Members {
			if i == g.Keep {
				continue
			}
			die(st.SetStatus(res.items[i].ID, "quarantine", "auto: дубликат модели "+keep.Slug+" ("+g.Why+")"))
			n++
		}
	}
	return n
}

func dupesStats(res dupesResult) (dups int, byCat, byWhy map[string]int, crossMaker int) {
	byCat, byWhy = map[string]int{}, map[string]int{}
	for _, g := range res.groups {
		d := len(g.Members) - 1
		dups += d
		byCat[res.items[g.Keep].Category] += d
		byWhy[g.Why] += d
		makers := map[string]bool{}
		for _, i := range g.Members {
			makers[strings.ToLower(res.items[i].Maker)] = true
		}
		if len(makers) > 1 {
			crossMaker++
		}
	}
	return
}

func sortedCounts(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m[keys[i]] > m[keys[j]] || m[keys[i]] == m[keys[j]] && keys[i] < keys[j] })
	return keys
}

func printDupes(res dupesResult, show int) {
	dups, byCat, byWhy, cross := dupesStats(res)
	fmt.Printf("живых записей %d · групп одной модели %d · лишних записей %d · групп с разными «производителями» %d\n",
		len(res.items), len(res.groups), dups, cross)
	for _, k := range sortedCounts(byWhy) {
		fmt.Printf("   %5d  %s\n", byWhy[k], k)
	}
	fmt.Print("по категориям:")
	for _, k := range sortedCounts(byCat) {
		fmt.Printf(" %s %d;", k, byCat[k])
	}
	fmt.Println()
	gs := append([]dedup.Group(nil), res.groups...)
	sort.Slice(gs, func(i, j int) bool { return len(gs[i].Members) > len(gs[j].Members) })
	for n, g := range gs {
		if n >= show {
			break
		}
		k := res.items[g.Keep]
		fmt.Printf("+ %s [%s] %s — %s\n", k.Name, k.Maker, k.Category, g.Why)
		for _, i := range g.Members {
			if i != g.Keep {
				fmt.Printf("    = %s [%s] %s\n", res.items[i].Name, res.items[i].Maker, res.items[i].URL)
			}
		}
	}
}

func dupesReport(res dupesResult) string {
	var b strings.Builder
	dups, byCat, byWhy, cross := dupesStats(res)
	fmt.Fprintf(&b, "# Аудит дублей каталога\n\nЖивых записей: %d. Групп одной модели: %d. Лишних записей: %d. Групп, где одна модель записана под разными «производителями»: %d.\n\n",
		len(res.items), len(res.groups), dups, cross)
	b.WriteString("## Почему записи признаны одной моделью\n\n| Причина | Лишних записей |\n|---|---:|\n")
	for _, k := range sortedCounts(byWhy) {
		fmt.Fprintf(&b, "| %s | %d |\n", k, byWhy[k])
	}
	b.WriteString("\n## По категориям\n\n| Категория | Лишних записей |\n|---|---:|\n")
	for _, k := range sortedCounts(byCat) {
		fmt.Fprintf(&b, "| %s | %d |\n", k, byCat[k])
	}
	b.WriteString("\n## Все группы\n\nОстаётся запись, отмеченная **+**; остальные уходят в карантин (обратимо).\n\n")
	for _, g := range res.groups {
		k := res.items[g.Keep]
		fmt.Fprintf(&b, "- **+ %s** [%s] — %s\n", k.Name, k.Maker, g.Why)
		for _, i := range g.Members {
			if i != g.Keep {
				fmt.Fprintf(&b, "  - %s [%s] %s\n", res.items[i].Name, res.items[i].Maker, res.items[i].URL)
			}
		}
	}
	return b.String()
}
