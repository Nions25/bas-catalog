// Command importgpt reads a third-party discovery snapshot (the ChatGPT
// "10000 sites" catalog.sqlite) READ-ONLY and turns it into a prioritized seed
// list for our spider. China / .cn / sensor-focus domains rank first.
//
// Optionally (-specs) it imports the snapshot's already-extracted spec rows into
// our catalog, grouped by product page, mapped through our normalizer. Note that
// snapshot is test-&-measurement oriented, not UAS parts — use -specs knowingly.
package main

import (
	"bufio"
	"database/sql"
	"flag"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"

	_ "modernc.org/sqlite"

	"bas-catalog/internal/htmlparse"
	"bas-catalog/internal/store"
)

type site struct {
	domain, catalogURL, region string
	fields                     int
}

func (s site) isCN() bool {
	return strings.HasSuffix(s.domain, ".cn") || strings.Contains(strings.ToLower(s.region), "china")
}

func (s site) score() float64 {
	sc := 0.0
	if s.isCN() {
		sc += 10
	}
	if s.fields > 0 {
		sc += 2
	}
	return sc
}

func die(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func main() {
	db := flag.String("db", "", "path to the snapshot catalog.sqlite (read-only)")
	out := flag.String("out", "gpt_seeds.txt", "seed list output (URLs for spider -list)")
	limit := flag.Int("limit", 0, "max seeds (0 = all)")
	cnOnly := flag.Bool("cn-only", false, "only China / .cn domains")
	specs := flag.Bool("specs", false, "also import extracted spec rows into -store")
	storePath := flag.String("store", "catalog.db", "our catalog DB (for -specs/-sources)")
	sources := flag.Bool("sources", false, "import snapshot sites into -store sources table (brand directory)")
	flag.Parse()
	if *db == "" {
		die(fmt.Errorf("need -db <snapshot catalog.sqlite>"))
	}

	src, err := sql.Open("sqlite", *db+"?_pragma=query_only(true)")
	die(err)
	defer src.Close()

	if *sources {
		importSources(src, *storePath)
		return
	}

	rows, err := src.Query("SELECT domain, catalog_url, region_hint, fields_count FROM sites")
	die(err)
	var sites []site
	for rows.Next() {
		var s site
		var reg, cat sql.NullString
		var fields sql.NullInt64
		die(rows.Scan(&s.domain, &cat, &reg, &fields))
		s.catalogURL = cat.String
		s.region = reg.String
		s.fields = int(fields.Int64)
		if s.catalogURL == "" {
			continue
		}
		if *cnOnly && !s.isCN() {
			continue
		}
		sites = append(sites, s)
	}
	rows.Close()

	sort.SliceStable(sites, func(i, j int) bool { return sites[i].score() > sites[j].score() })
	if *limit > 0 && len(sites) > *limit {
		sites = sites[:*limit]
	}

	f, err := os.Create(*out)
	die(err)
	w := bufio.NewWriter(f)
	cn := 0
	for _, s := range sites {
		if s.isCN() {
			cn++
		}
		fmt.Fprintln(w, s.catalogURL)
	}
	w.Flush()
	f.Close()
	fmt.Printf("seed list: %s — %d URL (из них CN %d)\n", *out, len(sites), cn)

	if *specs {
		importSpecs(src, *storePath)
	}
}

// importSources loads the snapshot's 10k sites into our brand directory.
func importSources(src *sql.DB, storePath string) {
	st, err := store.Open(storePath)
	die(err)
	defer st.Close()

	rows, err := src.Query(`SELECT domain, seed_company, source_url, catalog_url, category,
	  region_hint, chinese_text, fields_count FROM sites`)
	die(err)
	defer rows.Close()
	var out []store.Source
	for rows.Next() {
		var dom string
		var brand, home, prod, cat, reg, cn sql.NullString
		var fields sql.NullInt64
		die(rows.Scan(&dom, &brand, &home, &prod, &cat, &reg, &cn, &fields))
		if dom == "" {
			continue
		}
		_ = cn // chinese_text is a constant marker in the snapshot — not a signal
		china := strings.HasSuffix(dom, ".cn") ||
			strings.Contains(strings.ToLower(reg.String), "china")
		b := brand.String
		if strings.TrimSpace(b) == "" {
			b = dom
		}
		out = append(out, store.Source{
			Domain: dom, Brand: b, Homepage: home.String, ProductURL: prod.String,
			Category: cat.String, Region: reg.String, China: china, FieldsCount: int(fields.Int64),
		})
	}
	n, err := st.UpsertSources(out)
	die(err)
	total, chinaN := st.SourceStats()
	fmt.Printf("источники импортированы: %d (всего в каталоге %d, из них CN %d)\n", n, total, chinaN)
}

// importSpecs groups the snapshot's specification rows by product page into our
// components and saves them (mapping each field through our normalizer).
func importSpecs(src *sql.DB, storePath string) {
	st, err := store.Open(storePath)
	die(err)
	defer st.Close()

	rows, err := src.Query(
		"SELECT source_url, raw_label, raw_value FROM specifications ORDER BY source_url, table_no, row_no")
	die(err)
	groups := map[string][][2]string{}
	var order []string
	for rows.Next() {
		var u, k, v string
		die(rows.Scan(&u, &k, &v))
		if _, ok := groups[u]; !ok {
			order = append(order, u)
		}
		groups[u] = append(groups[u], [2]string{k, v})
	}
	rows.Close()

	saved := 0
	for _, u := range order {
		var title sql.NullString
		src.QueryRow("SELECT title FROM pages WHERE page_url=? LIMIT 1", u).Scan(&title)
		name := title.String
		if name == "" {
			name = hostOf(u)
		}
		comp := htmlparse.FromPairs(name, hostOf(u), u, groups[u])
		if _, err := st.Save(comp); err == nil {
			saved++
		}
	}
	fmt.Printf("specs: импортировано %d страниц-компонентов в %s\n", saved, storePath)
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return strings.TrimPrefix(u.Host, "www.")
}
