package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"bas-catalog/internal/bulk"
	"bas-catalog/internal/crawl"
	"bas-catalog/internal/fetchx"
	"bas-catalog/internal/quality"
	"bas-catalog/internal/store"
)

type bulkOpts struct {
	max, pageMin   int
	pages, verbose bool
}

type bulkResult struct {
	domain, base       string
	plat               bulk.Platform
	read, saved, rejct int
	pages, pageAdds    int
	reasons            map[string]int
	err                error
}

// bulkImport detects a public store API on one site and imports its whole
// catalog through the same parser, normalizer and quality gate as crawled
// pages. mu serializes writes (SQLite has one writer).
func bulkImport(f *fetchx.Fetcher, st *store.Store, mu *sync.Mutex, d, verified string, trusted map[string]bool, o bulkOpts) bulkResult {
	r := bulkResult{domain: d, reasons: map[string]int{}}
	f.Retries = 1
	for _, base := range bulk.Bases(d, verified) {
		if p := bulk.Detect(f, base); p != bulk.None {
			r.base, r.plat = base, p
			break
		}
	}
	if r.plat == bulk.None {
		return r
	}
	f.Retries = 4 // detection is cheap to fail; a lost page mid-catalog is not
	isTrusted := trusted[d] || crawl.Trusted(r.base, trusted)
	_, r.err = bulk.Pages(f, r.base, r.plat, o.max, func(p bulk.Product, fetchedAt string) {
		r.read++
		c := p.Parse(fetchedAt, r.plat)
		// thin record whose title is a real product: read its page too
		if o.pages && bulk.NeedsPage(c, o.pageMin) && quality.Assess(c.Name, "motor", 99).OK {
			before := crawl.CanonCount(c)
			if m, err := bulk.WithPage(f, c, p); err == nil {
				c = m
				r.pages++
				if crawl.CanonCount(c) > before {
					r.pageAdds++
				}
			}
		}
		v := quality.AssessPage(c.Name, c.Category, crawl.CanonCount(c), isTrusted, p.URL)
		if !v.OK {
			r.rejct++
			reason := v.Reason
			if i := strings.Index(reason, ":"); i > 0 {
				reason = reason[:i]
			}
			r.reasons[reason]++
			if o.verbose {
				fmt.Printf("    - %s: %s\n", p.Name, v.Reason)
			}
			return
		}
		mu.Lock()
		_, err := st.Save(c)
		mu.Unlock()
		if err == nil {
			r.saved++
		}
	})
	return r
}

// cmdBulk imports whole manufacturer catalogs through public store APIs
// (Shopify products.json, WooCommerce Store API). Every product goes through
// the same parser, normalizer and quality gate as crawled pages.
func cmdBulk(args []string) {
	fs := flag.NewFlagSet("bulk", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	only := fs.String("only", "", "comma-separated domains (default: every drone brand in the directory)")
	sitesFile := fs.String("sites", "", "file with extra domains/URLs, one per line (e.g. retailers)")
	max := fs.Int("max", 0, "max products per store (0 = all)")
	workers := fs.Int("workers", 8, "stores imported in parallel")
	delay := fs.Float64("delay", 0.3, "politeness delay per request, seconds")
	verbose := fs.Bool("v", false, "log every rejected product")
	pages := fs.Bool("pages", true, "also read the product page when the API record is thin")
	pageMin := fs.Int("page-min", 5, "read the page when fewer canonical specs than this")
	px := addProxyFlags(fs)
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()

	// targets: domain -> verified base URL
	status := st.SiteStatus()
	targets := map[string]string{}
	if *only != "" {
		for _, d := range strings.Split(*only, ",") {
			if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
				targets[d] = status[d][1]
			}
		}
	} else {
		noAPI := st.DiscoverNoAPI()
		for d := range st.DroneDomains() {
			s := status[d]
			if noAPI[d] {
				continue // the spider looks after these
			}
			if s[0] == "parked" || s[0] == "dead" {
				continue
			}
			targets[d] = s[1]
		}
	}
	if *sitesFile != "" {
		b, err := os.ReadFile(*sitesFile)
		die(err)
		for _, ln := range strings.Split(string(b), "\n") {
			ln = strings.TrimSpace(ln)
			if ln == "" || strings.HasPrefix(ln, "#") {
				continue
			}
			if h := hostOf(ln); h != "" {
				targets[h] = ln
			} else {
				targets[strings.ToLower(ln)] = ""
			}
		}
	}
	var domains []string
	for d := range targets {
		domains = append(domains, d)
	}
	sort.Strings(domains)
	trusted := st.TrustedDomains()
	fmt.Printf("bulk: %d сайтов, %d потоков\n", len(domains), *workers)
	o := bulkOpts{max: *max, pageMin: *pageMin, pages: *pages, verbose: *verbose}

	jobs := make(chan string)
	results := make(chan bulkResult)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := range jobs {
				f, err := px.fetcher(*delay)
				if err != nil {
					results <- bulkResult{domain: d, err: err}
					continue
				}
				results <- bulkImport(f, st, &mu, d, targets[d], trusted, o)
			}
		}()
	}
	go func() {
		for _, d := range domains {
			jobs <- d
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()
	total, stores, i := 0, 0, 0
	for r := range results {
		i++
		switch {
		case r.err != nil && r.read == 0:
			fmt.Printf("[%3d/%d] %-26s ошибка: %v\n", i, len(domains), r.domain, r.err)
		case r.plat == bulk.None:
			fmt.Printf("[%3d/%d] %-26s нет открытого API магазина\n", i, len(domains), r.domain)
		default:
			stores++
			total += r.saved
			fmt.Printf("[%3d/%d] %-26s %-11s %s: товаров %d, в каталог %d, отсеяно %d, страниц дочитано %d (дали спеки %d) [%s]\n",
				i, len(domains), r.domain, r.plat, r.base, r.read, r.saved, r.rejct, r.pages, r.pageAdds, reasonList(r.reasons))
		}
	}
	die(st.RecountCrawled(hostOf))
	sc := st.StatusCounts()
	fmt.Printf("bulk готов: магазинов с API %d, сохранено %d; в каталоге живых %d\n", stores, total, sc["ok"])
}

func reasonList(m map[string]int) string {
	var rs []string
	for k, v := range m {
		rs = append(rs, fmt.Sprintf("%s %d", k, v))
	}
	sort.Strings(rs)
	return strings.Join(rs, "; ")
}
