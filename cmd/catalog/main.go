// Command catalog is the CLI for the BAS Komplekt component catalog.
//
//	catalog parse      <url>  [-db ...] [-manufacturer ...] [-category ...]
//	catalog parse-file <path> [-url ...] [-db ...] [-manufacturer ...] [-category ...]
//	catalog list       [-db ...]
//	catalog show       <slug|id> [-db ...]
//	catalog check      <slug|id>... [-motors N] [-v]
//	catalog find       [-category ...] [-covers-cells N] [-min-current A] [-protocol X]
//	catalog export     [-format json|csv] [-out file]
//	catalog diff       <slug|id>
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"bas-catalog/internal/bench"
	"bas-catalog/internal/brands"
	"bas-catalog/internal/categories"
	"bas-catalog/internal/compat"
	"bas-catalog/internal/coverage"
	"bas-catalog/internal/crawl"
	"bas-catalog/internal/enrich"
	"bas-catalog/internal/export"
	"bas-catalog/internal/fetchx"
	"bas-catalog/internal/htmlparse"
	"bas-catalog/internal/mcp"
	"bas-catalog/internal/model"
	"bas-catalog/internal/normalize"
	"bas-catalog/internal/quality"
	"bas-catalog/internal/query"
	"bas-catalog/internal/recommend"
	"bas-catalog/internal/server"
	"bas-catalog/internal/store"
)

var marks = map[string]string{
	compat.OK: "[OK]  ", compat.WARN: "[WARN]", compat.FAIL: "[FAIL]",
	compat.UNKNOWN: "[????]", compat.SKIP: "[skip]",
}

func die(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func main() {
	loadDotenv("proxy.env")
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	args := os.Args[2:]
	switch os.Args[1] {
	case "parse":
		cmdParse(args)
	case "parse-file":
		cmdParseFile(args)
	case "crawl":
		cmdCrawl(args)
	case "spider":
		cmdSpider(args)
	case "list":
		cmdList(args)
	case "show":
		cmdShow(args)
	case "check":
		cmdCheck(args)
	case "find":
		cmdFind(args)
	case "recommend":
		cmdRecommend(args)
	case "export":
		cmdExport(args)
	case "diff":
		cmdDiff(args)
	case "proxy-test":
		cmdProxyTest(args)
	case "serve":
		cmdServe(args)
	case "clean":
		cmdClean(args)
	case "brands":
		cmdBrands(args)
	case "audit":
		cmdAudit(args)
	case "bulk":
		cmdBulk(args)
	case "harvest":
		cmdHarvest(args)
	case "coverage":
		cmdCoverage(args)
	case "bench":
		cmdBench(args)
	case "bench-score":
		cmdBenchScore(args)
	case "mcp":
		cmdMCP(args)
	case "discover":
		cmdDiscover(args)
	case "crawl-found":
		cmdCrawlFound(args)
	case "dupes":
		cmdDupes(args)
	case "discover-stats":
		cmdDiscoverStats(args)
	case "sponsor":
		cmdSponsor(args)
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: catalog <parse|parse-file|crawl|spider|list|show|check|find|recommend|export|diff|clean|brands|harvest|bulk|discover|crawl-found|sponsor|coverage|bench|bench-score|mcp|serve|proxy-test> ...")
}

// loadDotenv loads KEY=VALUE lines from a file into the env (does not override).
func loadDotenv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if os.Getenv(k) == "" {
			os.Setenv(k, v)
		}
	}
}

type proxyFlags struct {
	url, country    *string
	sticky, retries *int
	noProxy         *bool
}

func addProxyFlags(fs *flag.FlagSet) proxyFlags {
	return proxyFlags{
		url:     fs.String("proxy", "", "proxy URL (default $BAS_PROXY / proxy.env)"),
		country: fs.String("country", "", "exit country code (default random)"),
		sticky:  fs.Int("sticky", 0, "sticky session minutes (0 = rotate on retry)"),
		retries: fs.Int("retries", 3, "retry+rotate attempts on ban"),
		noProxy: fs.Bool("no-proxy", false, "force a direct connection (ignore proxy.env)"),
	}
}

func (p proxyFlags) opts() (*fetchx.ProxyOpts, error) {
	if *p.noProxy {
		return nil, nil
	}
	raw := *p.url
	if raw == "" {
		raw = os.Getenv("BAS_PROXY")
	}
	po, err := fetchx.ParseProxyURL(raw)
	if err != nil || po == nil {
		return po, err
	}
	if *p.country != "" {
		po.Country = *p.country
	} else {
		po.Country = os.Getenv("BAS_PROXY_COUNTRY")
	}
	if *p.sticky > 0 {
		po.StickyMinutes = *p.sticky
	} else if s := os.Getenv("BAS_PROXY_STICKY_MIN"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			po.StickyMinutes = n
		}
	}
	return po, nil
}

func (p proxyFlags) fetcher(delaySec float64) (*fetchx.Fetcher, error) {
	po, err := p.opts()
	if err != nil {
		return nil, err
	}
	return &fetchx.Fetcher{Proxy: po, Delay: time.Duration(delaySec * float64(time.Second)), Retries: *p.retries, BrowserUA: true}, nil
}

func fnum(p *float64) string {
	if p == nil {
		return ""
	}
	return fmt.Sprintf("%g", *p)
}

func emit(c *model.Component, r store.SaveResult) {
	mapped, review := 0, 0
	for _, p := range c.Params {
		if p.CanonKey != "" {
			mapped++
		}
		if p.NeedsReview {
			review++
		}
	}
	fmt.Printf("  name        : %s\n", c.Name)
	fmt.Printf("  manufacturer: %s   category: %s\n", c.Manufacturer, c.Category)
	fmt.Printf("  lang/enc    : %s / %s\n", c.Lang, c.RawEncoding)
	fmt.Printf("  source      : %s\n", c.SourceURL)
	fmt.Printf("  params      : %d  (mapped %d, needs-review %d)\n", len(c.Params), mapped, review)
	rev := "unchanged"
	if r.NewRevision {
		rev = "NEW"
	}
	hash := c.RawHash
	if len(hash) > 12 {
		hash = hash[:12]
	}
	fmt.Printf("  revision    : %s (id %d), raw_hash %s\n", rev, r.RevisionID, hash)
	for _, p := range c.Params {
		flag := " "
		if p.NeedsReview {
			flag = "!"
		}
		canon := p.CanonKey
		if canon == "" {
			canon = "-"
		}
		num := ""
		if p.ValueCanon != nil {
			num = "  [" + fnum(p.ValueCanon)
			if p.ValueCanon2 != nil {
				num += ".." + fnum(p.ValueCanon2)
			}
			if p.UnitCanon != "" {
				num += " " + p.UnitCanon
			}
			num += "]"
		}
		fmt.Printf("   %s %-14s <= %-16s = %s%s  (conf %g)\n", flag, canon, p.RawKey, p.ValueText, num, p.Confidence)
	}
	for _, n := range c.Notes {
		fmt.Printf("   note: %s\n", n)
	}
}

func cmdParse(args []string) {
	fs := flag.NewFlagSet("parse", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	manu := fs.String("manufacturer", "", "")
	cat := fs.String("category", "", "")
	delay := fs.Float64("delay", 1.0, "politeness delay, seconds")
	px := addProxyFlags(fs)
	fs.Parse(args)
	if fs.NArg() < 1 {
		die(fmt.Errorf("parse needs a URL"))
	}
	url := fs.Arg(0)
	f, err := px.fetcher(*delay)
	die(err)
	fmt.Printf("via %s\n", f.Proxy.Masked())
	res, err := f.Do(url)
	die(err)
	fmt.Printf("fetched %s [%d] encoding=%s via %s\n", res.FinalURL, res.Status, res.Encoding, res.EncodingSource)
	comp := htmlparse.Parse(res.Text, url, res.FetchedAt, *manu, *cat, res.Encoding)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	r, err := st.Save(comp)
	die(err)
	emit(comp, r)
}

func cmdCrawl(args []string) {
	fs := flag.NewFlagSet("crawl", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	list := fs.String("list", "", "file with one URL per line (optional TAB category)")
	delay := fs.Float64("delay", 2.0, "politeness delay, seconds")
	minSpecs := fs.Int("min-specs", 0, "skip pages with fewer than N spec pairs (0 = keep all)")
	gate := fs.Bool("gate", true, "quality gate: reject nav pages / non-drone / spec-less items")
	px := addProxyFlags(fs)
	fs.Parse(args)
	if *list == "" {
		die(fmt.Errorf("crawl needs -list <file>"))
	}
	f, err := px.fetcher(*delay)
	die(err)
	fmt.Printf("via %s\n", f.Proxy.Masked())
	st, err := store.Open(*db)
	die(err)
	defer st.Close()

	fh, err := os.Open(*list)
	die(err)
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	drone := st.DroneDomains()
	ok, fail, skip, rejected := 0, 0, 0, 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		url, cat := line, ""
		if i := strings.IndexAny(line, "\t"); i > 0 {
			url, cat = strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
		}
		res, err := f.Do(url)
		if err != nil {
			fail++
			fmt.Printf("  FAIL %s — %v\n", url, err)
			continue
		}
		comp := htmlparse.Parse(res.Text, url, res.FetchedAt, "", cat, res.Encoding)
		if *minSpecs > 0 && len(comp.Params) < *minSpecs {
			skip++
			continue
		}
		if *gate {
			if v := quality.AssessPage(comp.Name, comp.Category, crawl.CanonCount(comp), crawl.Trusted(url, drone), url); !v.OK {
				rejected++
				fmt.Printf("  GATE %s — %s\n", url, v.Reason)
				continue
			}
		}
		r, err := st.Save(comp)
		if err != nil {
			fail++
			fmt.Printf("  FAIL %s — %v\n", url, err)
			continue
		}
		ok++
		if u, e := neturl.Parse(url); e == nil && u.Host != "" {
			st.BumpCrawled(strings.TrimPrefix(strings.ToLower(u.Host), "www."))
		}
		rev := "unchanged"
		if r.NewRevision {
			rev = "new"
		}
		fmt.Printf("  OK   [%s] %s — %s, %d params (%s)\n", comp.Category, comp.Name, res.Encoding, len(comp.Params), rev)
	}
	fmt.Printf("crawl done: %d ok, %d failed, %d skipped (<min-specs), %d gate-rejected\n", ok, fail, skip, rejected)
}

// cmdBrands syncs the curated drone-manufacturer directory into the sources
// table and tags drone-related sites found in the bulk import.
func cmdBrands(args []string) {
	fs := flag.NewFlagSet("brands", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	starts := fs.String("starts", "", "also write spider start URLs to this file")
	verify := fs.Bool("verify", false, "check every drone brand site: alive / blocked / dead / parked")
	workers := fs.Int("workers", 12, "parallel checks for -verify")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()

	var srcs []store.Source
	var startLines []string
	for _, br := range brands.All {
		start := br.Start
		srcs = append(srcs, store.Source{
			Domain: br.Domain, Brand: br.Name, Homepage: "https://" + br.Domain,
			ProductURL: start, Category: strings.Join(br.Cats, " "), Region: br.Country,
			China: br.Country == "CN" || br.Country == "HK", Drone: true, Segment: br.Segment,
		})
		if start == "" {
			start = "https://www." + br.Domain + "/sitemap.xml"
		}
		startLines = append(startLines, start+"\t"+br.Name)
	}
	n, err := st.UpsertSources(srcs)
	die(err)
	fmt.Printf("курируемых дрон-брендов: %d\n", n)

	all, err := st.FindSources(store.SourceFilter{Limit: 20000})
	die(err)
	var tagged []string
	for _, s := range all {
		if !s.Drone && brands.Tag(s.Domain, s.Brand, s.Category) {
			tagged = append(tagged, s.Domain)
		}
	}
	k, err := st.MarkDrone(tagged, "auto")
	die(err)
	fmt.Printf("найдено дрон-сайтов в общем импорте: %d\n", k)
	c := st.SourceCounts()
	fmt.Printf("директория: всего %d, дрон %d, CN %d, с компонентами %d\n", c["total"], c["drone"], c["china"], c["with_components"])
	if *verify {
		verifySites(st, *workers)
	}
	if *starts != "" {
		die(os.WriteFile(*starts, []byte(strings.Join(startLines, "\n")+"\n"), 0o644))
		fmt.Printf("стартовые URL для spider: %s\n", *starts)
	}
}

// cmdHarvest spiders every curated drone brand's own site in parallel (one
// worker per site at a time, a page budget per brand), through the rotating
// proxy with direct fallback, with the quality gate on.
func cmdHarvest(args []string) {
	fs := flag.NewFlagSet("harvest", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	per := fs.Int("per", 40, "page budget per brand")
	workers := fs.Int("workers", 6, "brands crawled in parallel")
	only := fs.String("only", "", "comma-separated domains (default: all curated brands)")
	delay := fs.Float64("delay", 0.5, "politeness delay per request, seconds")
	skipHave := fs.Bool("skip-have", false, "skip brands that already have live components")
	px := addProxyFlags(fs)
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()

	var todo []brands.Brand
	want := map[string]bool{}
	for _, d := range strings.Split(*only, ",") {
		if d = strings.TrimSpace(d); d != "" {
			want[d] = true
		}
	}
	haveHosts := map[string]bool{}
	if *skipHave {
		rows, err := st.ListComponents()
		die(err)
		for _, r := range rows {
			if h := hostOf(r.ProductURL); h != "" {
				haveHosts[h] = true
			}
		}
	}
	hasComponents := func(domain string) bool {
		for h := range haveHosts {
			if crawl.SameSite(h, domain) {
				return true
			}
		}
		return false
	}
	siteStatus := st.SiteStatus()
	for _, br := range brands.All {
		if (len(want) == 0 || want[br.Domain]) && !hasComponents(br.Domain) {
			if s, ok := siteStatus[br.Domain]; ok {
				if s[0] == "parked" || s[0] == "dead" {
					continue // nothing to crawl
				}
				if br.Start == "" && s[1] != "" {
					br.Start = strings.TrimRight(s[1], "/") + "/sitemap.xml" // verified host (www or bare)
				}
			}
			todo = append(todo, br)
		}
	}
	fmt.Printf("harvest: %d брендов, до %d стр. на бренд, %d потоков\n", len(todo), *per, *workers)

	type result struct {
		br    brands.Brand
		stats crawl.Stats
		err   error
	}
	jobs := make(chan brands.Brand)
	results := make(chan result)
	var wg sync.WaitGroup
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for br := range jobs {
				f, err := px.fetcher(*delay)
				if err != nil {
					results <- result{br, crawl.Stats{}, err}
					continue
				}
				start := br.Start
				if start == "" {
					start = "https://www." + br.Domain + "/sitemap.xml"
				}
				s, err := crawl.Spider(start, crawl.Options{
					Store: st, Fetcher: f, MaxPages: *per, MaxDepth: 2, SameHost: true,
					MinSpecs: 4, RespectRobots: true, Gate: true, Trusted: true,
					Focus: true, Patience: 150, MaxTime: 45 * time.Minute,
				})
				results <- result{br, s, err}
			}
		}()
	}
	go func() {
		for _, br := range todo {
			jobs <- br
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()
	total, i := 0, 0
	for r := range results {
		i++
		total += r.stats.Components
		status := fmt.Sprintf("стр %d, компонентов %d, отсеяно %d, ошибок %d",
			r.stats.Fetched, r.stats.Components, r.stats.Rejected, r.stats.Errors)
		if r.err != nil {
			status = "ошибка: " + r.err.Error()
		}
		fmt.Printf("[%3d/%d] %-24s %s\n", i, len(todo), r.br.Name, status)
	}
	die(st.RecountCrawled(hostOf))
	sc := st.StatusCounts()
	fmt.Printf("harvest готов: +%d компонентов; в каталоге живых %d\n", total, sc["ok"])
}

// cmdSponsor toggles paid placement for a brand (always disclosed in output).
func cmdSponsor(args []string) {
	fs := flag.NewFlagSet("sponsor", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	off := fs.Bool("off", false, "remove sponsorship")
	fs.Parse(args)
	if fs.NArg() < 1 {
		die(fmt.Errorf("sponsor needs a domain"))
	}
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	ok, err := st.SetSponsored(fs.Arg(0), !*off)
	die(err)
	if !ok {
		die(fmt.Errorf("домен %s не найден в директории", fs.Arg(0)))
	}
	fmt.Printf("%s: sponsored=%v (в выдаче помечается как реклама)\n", fs.Arg(0), !*off)
}

func hostOf(u string) string {
	p, err := neturl.Parse(u)
	if err != nil || p.Host == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(p.Host), "www.")
}

// cmdClean applies the quality gate to the stored catalog: noise is moved to
// quarantine (reversible — nothing is deleted), duplicates of the same product
// page are folded, and per-source coverage is recounted from live rows only.
func cmdClean(args []string) {
	fs := flag.NewFlagSet("clean", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	dry := fs.Bool("dry-run", false, "report only, change nothing")
	verbose := fs.Bool("v", false, "list every quarantined item")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	rows, err := st.ListAllComponents()
	die(err)
	drone := st.DroneDomains()

	renorm := renormalize(st, *dry, *verbose)
	reasons := map[string]int{}
	quarantined, restored := 0, 0
	type keep struct {
		id    int64
		slug  string
		canon int
	}
	byURL := map[string]keep{}
	enriched, recat, reattr, rederived := 0, 0, 0, 0
	for i, r := range rows {
		// name-derived specs for rows stored before enrichment existed
		// values read from the title earlier are recomputed: a better reading
		// ("1610" = 1.6", not 16") replaces the stale one; page values stay
		have := map[string]bool{}
		cp, _ := st.ComponentCanon(r.Slug)
		nd, _ := st.NameDerived(r.ID)
		ndText := map[string]string{}
		for _, p := range nd {
			ndText[p.Canon] = p.ValueText
		}
		for k, v := range cp {
			if t, ok := ndText[k]; ok && t == v.Text {
				continue
			}
			have[k] = true
		}
		extra, implied := enrich.FromName(r.Name, r.Category, r.ProductURL, have)
		if sameDerived(nd, extra) {
			extra = nil
		} else if len(nd) > 0 {
			ids := make([]int64, len(nd))
			for j, p := range nd {
				ids[j] = p.ID
			}
			if !*dry {
				die(st.DeleteParams(ids))
			}
			rederived++
		}
		if len(extra) > 0 || (r.Category == "" && implied != "") {
			enriched++
			if !*dry {
				die(st.AddParams(r.ID, extra))
				if r.Category == "" && implied != "" {
					die(st.SetCategory(r.ID, implied))
				}
			}
			if r.Category == "" && implied != "" {
				rows[i].Category, r.Category = implied, implied
			}
		}
		// partner brands resold on another maker's shop: the title names the maker
		if br, ok := brands.ByName(r.Name); ok && br.Name != r.Manufacturer && r.Status == "ok" {
			reattr++
			if !*dry {
				die(st.SetManufacturer(r.ID, br.Name))
			}
			rows[i].Manufacturer, r.Manufacturer = br.Name, br.Name
		}
		// the title is the most reliable category signal; re-derive it with the
		// current rules (head noun wins) so older rows get fixed too.
		if categories.FromText(r.Name) == "" && r.Status == "ok" {
			if sc := brands.SingleCategory(r.Manufacturer); sc != "" && sc != r.Category {
				recat++
				if !*dry {
					die(st.SetCategory(r.ID, sc))
				}
				rows[i].Category, r.Category = sc, sc
			}
		}
		if c := categories.FromText(r.Name); c != "" && c != r.Category && r.Status == "ok" {
			recat++
			if *verbose {
				fmt.Printf("  C  [%d] %-40.40s %s -> %s\n", r.ID, r.Name, r.Category, c)
			}
			if !*dry {
				die(st.SetCategory(r.ID, c))
			}
			rows[i].Category, r.Category = c, c
		}
		canon := st.CanonCount(r.ID)
		if *dry {
			canon += len(extra)
		}
		v := quality.AssessPage(r.Name, r.Category, canon, crawl.Trusted(r.ProductURL, drone), r.ProductURL)
		auto := strings.HasPrefix(r.StatusReason, "auto:")
		switch {
		case !v.OK && r.Status == "ok":
			quarantined++
			key := v.Reason
			if i := strings.Index(key, ":"); i > 0 {
				key = key[:i]
			}
			reasons[key]++
			if *verbose {
				fmt.Printf("  Q  [%d] %-40.40s — %s\n", r.ID, r.Name, v.Reason)
			}
			if !*dry {
				die(st.SetStatus(r.ID, "quarantine", "auto: "+v.Reason))
			}
			continue
		case v.OK && r.Status == "quarantine" && auto && !strings.Contains(r.StatusReason, "дубликат") && !strings.Contains(r.StatusReason, "не дрон-категория") && crawl.Trusted(r.ProductURL, drone):
			restored++
			if *verbose {
				fmt.Printf("  R  [%d] %-40.40s (%s)\n", r.ID, r.Name, r.StatusReason)
			}
			if !*dry {
				die(st.SetStatus(r.ID, "ok", ""))
			}
		case !v.OK:
			continue
		}
		// duplicate detection: same product page parsed under two names
		if r.Status != "ok" {
			continue // already quarantined: not a candidate, not a winner
		}
		if r.ProductURL == "" {
			continue
		}
		u := dedupKey(r.ProductURL)
		if prev, seen := byURL[u]; seen {
			loser, winner := r.ID, prev
			if canon > prev.canon {
				loser, winner = prev.id, keep{r.ID, r.Slug, canon}
			}
			byURL[u] = winner
			quarantined++
			reasons["дубликат"]++
			if !*dry {
				die(st.SetStatus(loser, "quarantine", "auto: дубликат "+winner.slug))
			}
			continue
		}
		byURL[u] = keep{r.ID, r.Slug, canon}
	}
	if !*dry {
		die(st.RecountCrawled(hostOf))
	}
	mode := ""
	if *dry {
		mode = " (dry-run, ничего не изменено)"
	}
	fmt.Printf("проверено %d: дообогащено из названий %d, в карантин %d, восстановлено %d%s\n", len(rows), enriched, quarantined, restored, mode)
	fmt.Printf("перенормализовано значений: %d\n", renorm)
	fmt.Printf("категория исправлена по названию: %d\n", recat)
	fmt.Printf("значения из названия пересчитаны: %d\n", rederived)
	fmt.Printf("производитель уточнён по названию: %d\n", reattr)
	keys := make([]string, 0, len(reasons))
	for k := range reasons {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return reasons[keys[i]] > reasons[keys[j]] })
	for _, k := range keys {
		fmt.Printf("   %4d  %s\n", reasons[k], k)
	}
	sc := st.StatusCounts()
	fmt.Printf("каталог: живых %d, в карантине %d\n", sc["ok"], sc["quarantine"])
}

func cmdSpider(args []string) {
	fs := flag.NewFlagSet("spider", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	max := fs.Int("max", 50, "max pages to fetch")
	depth := fs.Int("depth", 2, "max link-following depth")
	minSpecs := fs.Int("min-specs", 4, "min spec pairs to treat a page as a product")
	sameHost := fs.Bool("same-host", true, "stay on the start host")
	pattern := fs.String("pattern", "", "only save URLs matching this regex as products")
	cat := fs.String("category", "", "force a category on found products")
	ignoreRobots := fs.Bool("ignore-robots", false, "ignore robots.txt")
	delay := fs.Float64("delay", 2.0, "politeness delay, seconds")
	gate := fs.Bool("gate", true, "quality gate: reject nav pages / non-drone / spec-less items")
	px := addProxyFlags(fs)
	fs.Parse(args)
	if fs.NArg() < 1 {
		die(fmt.Errorf("spider needs a start URL (page, sitemap, or sitemap index)"))
	}
	f, err := px.fetcher(*delay)
	die(err)
	fmt.Printf("via %s\n", f.Proxy.Masked())
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	var re *regexp.Regexp
	if *pattern != "" {
		re, err = regexp.Compile(*pattern)
		die(err)
	}
	stats, err := crawl.Spider(fs.Arg(0), crawl.Options{
		Store: st, Fetcher: f, MaxPages: *max, MaxDepth: *depth, SameHost: *sameHost,
		MinSpecs: *minSpecs, Pattern: re, RespectRobots: !*ignoreRobots, Category: *cat,
		Gate: *gate, Log: func(s string) { fmt.Println("  " + s) },
	})
	die(err)
	fmt.Printf("готово: страниц %d, компонентов %d, не-товар %d, отсеяно фильтром %d, robots-skip %d, ошибок %d\n",
		stats.Fetched, stats.Components, stats.NonProduct, stats.Rejected, stats.SkippedRobots, stats.Errors)
}

func cmdServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	addr := fs.String("addr", ":8080", "listen address")
	cacheTTL := fs.Duration("cache", time.Minute, "how long the in-memory snapshot is reused before a background reload")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	die(st.EnableReadCache(*cacheTTL))
	fmt.Printf("каталог: http://localhost%s   API для агента: http://localhost%s/api/tool\n", *addr, *addr)
	srv := server.New(st)
	srv.Warm()
	die(http.ListenAndServe(*addr, srv.Handler()))
}

func cmdProxyTest(args []string) {
	fs := flag.NewFlagSet("proxy-test", flag.ExitOnError)
	n := fs.Int("n", 3, "number of requests (to show rotation)")
	target := fs.String("url", "https://ipinfo.thordata.com", "IP-echo endpoint")
	px := addProxyFlags(fs)
	fs.Parse(args)
	f, err := px.fetcher(0)
	die(err)
	if f.Proxy == nil {
		die(fmt.Errorf("no proxy configured (set BAS_PROXY or -proxy); nothing to test"))
	}
	fmt.Printf("testing %s\n", f.Proxy.Masked())
	for i := 0; i < *n; i++ {
		res, err := f.Do(*target)
		if err != nil {
			fmt.Printf("  #%d FAIL: %v\n", i+1, err)
			continue
		}
		body := strings.TrimSpace(res.Text)
		if len(body) > 200 {
			body = body[:200]
		}
		fmt.Printf("  #%d [%d] %s\n", i+1, res.Status, strings.Join(strings.Fields(body), " "))
	}
}

func cmdRecommend(args []string) {
	fs := flag.NewFlagSet("recommend", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	auw := fs.Float64("auw", 9.0, "all-up weight, kg")
	cells := fs.Float64("cells", 6, "battery cells, S")
	motors := fs.Int("motors", 4, "motor count")
	ratio := fs.Float64("thrust-ratio", 2.0, "total thrust / weight")
	proto := fs.String("protocol", "", "desired ESC protocol (e.g. dshot600)")
	conn := fs.String("connector", "", "desired battery connector (e.g. XT90)")
	top := fs.Int("top", 3, "candidates per slot")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	req := recommend.Req{AUWkg: *auw, Cells: *cells, MotorCount: *motors,
		ThrustRatio: *ratio, Protocol: *proto, Connector: *conn, Top: *top}
	r, err := recommend.Recommend(st, req)
	die(err)
	// Every candidate carries its product link, so a shortlist is checkable
	// without a separate `show` call per item.
	urls := map[string]string{}
	if rows, err := st.ListComponents(); err == nil {
		for _, row := range rows {
			urls[row.Slug] = row.ProductURL
		}
	}
	fmt.Printf("ТЗ: %.1f кг, %gS, %d мотора, тяга/вес ×%.1f", req.AUWkg, req.Cells, req.MotorCount, req.ThrustRatio)
	if req.Payload != "" {
		fmt.Printf(", нагрузка: %s", req.Payload)
	}
	fmt.Printf("\n=> нужна тяга на мотор ≥ %.0f г\n", r.ThrustPerMotorG)
	fmt.Println(strings.Repeat("=", 64))
	for _, slot := range r.Slots {
		fmt.Printf("%s:\n", slot.Label)
		if len(slot.Candidates) == 0 {
			fmt.Println("   — нет кандидатов в каталоге (добавьте сайты)")
			continue
		}
		for i, c := range slot.Candidates {
			fmt.Printf("   %d. %s  (score %.2f)\n", i+1, c.Name, c.Score)
			if len(c.Reasons) > 0 {
				fmt.Printf("      %s\n", strings.Join(c.Reasons, "; "))
			}
			fmt.Printf("      %s  %s\n", c.Slug, urls[c.Slug])
		}
	}
	fmt.Println(strings.Repeat("=", 64))
	var names []string
	for _, b := range r.Build {
		names = append(names, fmt.Sprintf("%s [%s]", b.Name, b.Category))
	}
	fmt.Println("Собранный комплект (топ каждого слота):", strings.Join(names, ", "))
	var cs []string
	for _, v := range []string{compat.OK, compat.WARN, compat.FAIL, compat.UNKNOWN, compat.SKIP} {
		if r.Summary.Counts[v] > 0 {
			cs = append(cs, fmt.Sprintf("%s=%d", v, r.Summary.Counts[v]))
		}
	}
	fmt.Printf("Совместимость: %s  %s\n", strings.TrimSpace(marks[r.Summary.Overall]), strings.Join(cs, "  "))
	for _, fnd := range r.Findings {
		if fnd.Verdict == compat.SKIP {
			continue
		}
		fmt.Printf("  %s %s: %s\n", marks[fnd.Verdict], fnd.Title, fnd.Message)
	}
}

func cmdParseFile(args []string) {
	fs := flag.NewFlagSet("parse-file", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	url := fs.String("url", "", "original URL for provenance")
	manu := fs.String("manufacturer", "", "")
	cat := fs.String("category", "", "")
	fs.Parse(args)
	if fs.NArg() < 1 {
		die(fmt.Errorf("parse-file needs a file path"))
	}
	path := fs.Arg(0)
	content, err := os.ReadFile(path)
	die(err)
	text, enc, how := fetchx.DecodeBytes(content, "")
	src := *url
	if src == "" {
		src = "file://" + path
	}
	fmt.Printf("parsed %s encoding=%s via %s\n", path, enc, how)
	comp := htmlparse.Parse(text, src, time.Now().UTC().Format(time.RFC3339), *manu, *cat, enc)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	r, err := st.Save(comp)
	die(err)
	emit(comp, r)
}

func cmdList(args []string) {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	rows, err := st.ListComponents()
	die(err)
	if len(rows) == 0 {
		fmt.Println("(catalog is empty)")
		return
	}
	for _, r := range rows {
		fmt.Printf("  [%d] %s  — %s / %s / %s  (%d rev)\n", r.ID, r.Slug, r.Manufacturer, r.Category, r.Lang, r.Revs)
	}
}

func cmdShow(args []string) {
	fs := flag.NewFlagSet("show", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	fs.Parse(args)
	if fs.NArg() < 1 {
		die(fmt.Errorf("show needs a slug or id"))
	}
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	c, err := st.FindComponent(fs.Arg(0))
	die(err)
	if c == nil {
		fmt.Println("not found:", fs.Arg(0))
		return
	}
	canon, err := st.ComponentCanon(c.Slug)
	die(err)
	fmt.Printf("%s  — %s [%s]\n  %s\n", c.Slug, c.Name, c.Manufacturer, c.ProductURL)
	keys := make([]string, 0, len(canon))
	for k := range canon {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		p := canon[k]
		flag := " "
		if p.NeedsReview {
			flag = "!"
		}
		fmt.Printf("   %s %-14s = %s", flag, k, p.Text)
		if p.Unit != "" && !strings.HasSuffix(strings.TrimSpace(p.Text), p.Unit) {
			fmt.Printf(" %s", p.Unit)
		}
		fmt.Printf("  (conf %g)\n", p.Confidence)
	}
}

func cmdCheck(args []string) {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	motors := fs.Int("motors", 4, "motor count for power budget")
	verbose := fs.Bool("v", false, "show evidence + provenance")
	fs.Parse(args)
	if fs.NArg() < 1 {
		die(fmt.Errorf("check needs component slugs/ids"))
	}
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	build, missing, findings, summ, err := query.Check(st, fs.Args(), *motors)
	die(err)
	if len(missing) > 0 {
		fmt.Println("не найдены в каталоге:", strings.Join(missing, ", "))
	}
	var names []string
	for _, c := range build {
		names = append(names, fmt.Sprintf("%s [%s]", c.Name, c.Category))
	}
	fmt.Println("комплект:", strings.Join(names, ", "))
	var cs []string
	for _, v := range []string{compat.OK, compat.WARN, compat.FAIL, compat.UNKNOWN, compat.SKIP} {
		if summ.Counts[v] > 0 {
			cs = append(cs, fmt.Sprintf("%s=%d", v, summ.Counts[v]))
		}
	}
	fmt.Printf("ИТОГ: %s  %s\n", strings.TrimSpace(marks[summ.Overall]), strings.Join(cs, "  "))
	fmt.Println(strings.Repeat("-", 60))
	for _, f := range findings {
		if f.Verdict == compat.SKIP && !*verbose {
			continue
		}
		fmt.Printf("%s %s: %s\n", marks[f.Verdict], f.Title, f.Message)
		if *verbose {
			for _, e := range f.Evidence {
				r := ""
				if e.NeedsReview {
					r = " !review"
				}
				fmt.Printf("        · %s.%s = %s  <%s>%s\n", e.Slug, e.CanonKey, e.Value, e.Source, r)
			}
		}
	}
}

func cmdFind(args []string) {
	fs := flag.NewFlagSet("find", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	cat := fs.String("category", "", "")
	cells := fs.Float64("covers-cells", math.NaN(), "")
	minCur := fs.Float64("min-current", math.NaN(), "")
	proto := fs.String("protocol", "", "")
	text := fs.String("q", "", "words that must occur in the model name or maker, e.g. \"msc 21x6.3\"")
	minD := fs.Float64("min-diameter", math.NaN(), "propeller diameter from, inches")
	maxD := fs.Float64("max-diameter", math.NaN(), "propeller diameter up to, inches")
	fs.Parse(args)
	f := query.Filter{Category: *cat, Protocol: *proto, Text: *text}
	if !math.IsNaN(*minD) {
		f.MinDiameter = minD
	}
	if !math.IsNaN(*maxD) {
		f.MaxDiameter = maxD
	}
	if !math.IsNaN(*cells) {
		f.CoversCells = cells
	}
	if !math.IsNaN(*minCur) {
		f.MinCurrent = minCur
	}
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	rows, err := query.Find(st, f)
	die(err)
	if len(rows) == 0 {
		fmt.Println("ничего не найдено")
		return
	}
	for _, r := range rows {
		var extras []string
		for _, k := range []string{"battery_cells", "current", "voltage", "protocol", "rx_protocol", "prop_diameter", "pitch", "max_thrust", "kv"} {
			if p, ok := r.Params[k]; ok {
				extras = append(extras, k+"="+p.Text)
			}
		}
		fmt.Printf("  %s  [%s]  %s\n", r.Slug, r.Category, strings.Join(extras, "; "))
	}
}

func cmdExport(args []string) {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	format := fs.String("format", "json", "json|csv")
	out := fs.String("out", "", "write to a file instead of stdout")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	var data string
	if *format == "csv" {
		data, err = export.ToCSV(st)
	} else {
		data, err = export.ToJSON(st)
	}
	die(err)
	if *out != "" {
		die(os.WriteFile(*out, []byte(data), 0o644))
		fmt.Printf("written %s (%s)\n", *out, *format)
		return
	}
	fmt.Println(data)
}

func cmdDiff(args []string) {
	fs := flag.NewFlagSet("diff", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	fs.Parse(args)
	if fs.NArg() < 1 {
		die(fmt.Errorf("diff needs a slug or id"))
	}
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	d, err := st.RevisionDiff(fs.Arg(0))
	die(err)
	if d == nil {
		fmt.Println("not found:", fs.Arg(0))
		return
	}
	if d.OnlyOneRevision {
		fmt.Println("только одна ревизия — сравнивать не с чем")
		return
	}
	fmt.Printf("ревизии %d -> %d\n", d.OldRev, d.NewRev)
	for _, k := range d.Added {
		fmt.Printf("  + %s\n", k)
	}
	for _, k := range d.Removed {
		fmt.Printf("  - %s\n", k)
	}
	for _, c := range d.Changed {
		fmt.Printf("  ~ %s: %s  ->  %s\n", c[0], c[1], c[2])
	}
	if len(d.Added)+len(d.Removed)+len(d.Changed) == 0 {
		fmt.Println("  без изменений")
	}
}

// cmdMCP serves the catalog as an MCP server over stdio. stdout carries only
// protocol messages; diagnostics go to stderr.
func cmdMCP(args []string) {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	fs.Parse(args)
	if _, err := os.Stat(*db); err != nil {
		die(fmt.Errorf("catalog not found: %s", *db))
	}
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	fmt.Fprintln(os.Stderr, "bas-catalog MCP server on stdio, db:", *db)
	die(mcp.New(st).Serve(os.Stdin, os.Stdout))
}

// cmdCoverage prints how complete, fresh and verified the catalog is.
func cmdCoverage(args []string) {
	fs := flag.NewFlagSet("coverage", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	asJSON := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	rep, err := coverage.Compute(st)
	die(err)
	if *asJSON {
		b, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Println(string(b))
		return
	}
	fmt.Printf("Каталог: %d живых компонентов\n\n", rep.Components)
	fmt.Printf("%-26s %6s %7s %8s %9s  %s\n", "категория", "шт", "брендов", "полнота", "критичн.", "слабые поля")
	for _, c := range rep.Categories {
		fmt.Printf("%-26s %6d %7d %7.0f%% %8.0f%%  %s\n", c.Label, c.Components, c.Brands,
			c.Fill*100, c.CriticalFill*100, strings.Join(c.Weakest, ", "))
	}
	p := rep.Provenance
	fmt.Printf("\nЗначений характеристик: %d — с источником %.0f%%, из названия модели %.0f%%, требуют проверки %.0f%%\n",
		p.Values, p.WithSource*100, p.Derived*100, p.NeedsReview*100)
	fr := rep.Freshness
	fmt.Printf("Свежесть: медианный возраст %.1f дн., старше 90 дн.: %d (самые новые %s)\n", fr.MedianDays, fr.Older90Days, fr.Newest)
	d := rep.Directory
	fmt.Printf("Директория: %d сайтов, дрон-брендов %d, с компонентами %d, CN %d\n", d["total"], d["drone"], d["with_components"], d["china"])
	if len(rep.Gaps) > 0 {
		fmt.Println("\nПробелы (куда краулить дальше):")
		for _, g := range rep.Gaps {
			fmt.Println("  -", g)
		}
	}
}

var parkedHost = regexp.MustCompile(`(?i)hugedomains|sedo\.|dan\.com|afternic|parkingcrew|bodis|domainmarket|undeveloped|buydomains|godaddy\.com/domain|namecheap\.com/domains`)
var parkedText = regexp.MustCompile(`(?i)domain (is|may be) for sale|buy this domain|this domain is parked|domain has expired|域名(出售|转让)`)

// checkSite resolves a manufacturer domain to a live base URL, or classifies
// why it is not usable (blocked by a WAF, dead, or a parked/for-sale domain).
func checkSite(f *fetchx.Fetcher, domain string) store.SiteCheck {
	best := store.SiteCheck{Domain: domain, Status: "dead"}
	for _, base := range []string{"https://www." + domain + "/", "https://" + domain + "/", "http://www." + domain + "/"} {
		res, err := f.Do(base)
		if err != nil {
			continue
		}
		final := hostOf(res.FinalURL)
		text := res.Text
		if len(text) > 20000 {
			text = text[:20000]
		}
		switch {
		case parkedHost.MatchString(res.FinalURL) || (res.Status < 400 && parkedText.MatchString(text)):
			return store.SiteCheck{Domain: domain, Status: "parked", HTTPStatus: res.Status}
		case res.Status < 400 && final != "" && !crawl.SameSite(final, domain):
			// redirected to another company's site — the brand moved; keep it but note
			return store.SiteCheck{Domain: domain, Status: "moved", HTTPStatus: res.Status, BaseURL: res.FinalURL}
		case res.Status < 400:
			u, _ := neturl.Parse(res.FinalURL)
			return store.SiteCheck{Domain: domain, Status: "alive", HTTPStatus: res.Status, BaseURL: u.Scheme + "://" + u.Host + "/"}
		case res.Status == 401 || res.Status == 403 || res.Status == 429 || res.Status == 503:
			best = store.SiteCheck{Domain: domain, Status: "blocked", HTTPStatus: res.Status, BaseURL: base}
		default:
			if best.Status == "dead" {
				best.HTTPStatus = res.Status
			}
		}
	}
	if best.Status == "dead" && best.HTTPStatus == 0 {
		best.Status = "unreachable" // no answer from this network — may be geo-blocked, not gone
	}
	return best
}

func verifySites(st *store.Store, workers int) {
	rows, err := st.FindSources(store.SourceFilter{DroneOnly: true, Limit: 20000})
	die(err)
	jobs := make(chan string)
	out := make(chan store.SiteCheck)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f := &fetchx.Fetcher{Retries: 1, BrowserUA: true} // one direct request per candidate
			for d := range jobs {
				out <- checkSite(f, d)
			}
		}()
	}
	go func() {
		for _, r := range rows {
			jobs <- r.Domain
		}
		close(jobs)
		wg.Wait()
		close(out)
	}()
	var checks []store.SiteCheck
	counts := map[string]int{}
	for c := range out {
		checks = append(checks, c)
		counts[c.Status]++
		if c.Status != "alive" {
			fmt.Printf("  %-8s %-28s HTTP %d %s\n", c.Status, c.Domain, c.HTTPStatus, c.BaseURL)
		}
	}
	die(st.SaveSiteChecks(checks))
	fmt.Printf("проверено сайтов: %d — alive %d, blocked %d, moved %d, parked %d, dead %d, unreachable %d\n",
		len(checks), counts["alive"], counts["blocked"], counts["moved"], counts["parked"], counts["dead"], counts["unreachable"])
}

// cmdBench grounds the fixed question set and writes the defense artifacts:
// report.md (what the catalog contributes per question) and prompts.jsonl
// (with/without-catalog prompt pairs for any LLM).
func cmdBench(args []string) {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	out := fs.String("out", "bench", "output directory")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	ms, err := bench.Run(st)
	die(err)
	die(os.MkdirAll(*out, 0o755))
	report := bench.Report(ms, time.Now().UTC().Format("2006-01-02 15:04 UTC"))
	die(os.WriteFile(filepath.Join(*out, "report.md"), []byte(report), 0o644))
	var lines []string
	for _, p := range bench.Prompts(ms) {
		b, _ := json.Marshal(p)
		lines = append(lines, string(b))
	}
	die(os.WriteFile(filepath.Join(*out, "prompts.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644))
	resolved, vals, src := 0, 0, 0
	for _, m := range ms {
		if m.Resolved {
			resolved++
		}
		vals += m.Values
		src += m.Sourced
	}
	fmt.Printf("вопросов %d, обоснованы каталогом %d; значений в контексте %d, с источником %d\n", len(ms), resolved, vals, src)
	fmt.Printf("записано: %s, %s\n", filepath.Join(*out, "report.md"), filepath.Join(*out, "prompts.jsonl"))
}

// cmdBenchScore checks LLM answers against the catalog.
func cmdBenchScore(args []string) {
	fs := flag.NewFlagSet("bench-score", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	answers := fs.String("answers", "", "JSONL file: {id, variant, answer}")
	fs.Parse(args)
	if *answers == "" {
		die(fmt.Errorf("bench-score needs -answers <file.jsonl>"))
	}
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	fh, err := os.Open(*answers)
	die(err)
	defer fh.Close()
	var as []bench.Answer
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var a bench.Answer
		die(json.Unmarshal(sc.Bytes(), &a))
		as = append(as, a)
	}
	scores, err := bench.ScoreAnswers(st, as)
	die(err)
	fmt.Printf("%-5s %-8s %6s %10s %6s %10s %10s %7s %8s\n", "id", "variant", "URL", "URL-верн.", "моделей", "в каталоге", "непровер.", "цифр", "совпало")
	for _, s := range scores {
		fmt.Printf("%-5s %-8s %6d %10d %6d %10d %10d %7d %8d\n", s.ID, s.Variant, s.URLs, s.URLsInCatalog, s.Parts, s.PartsInCatalog, s.PartsUnverified, s.SpecClaims, s.SpecMatches)
	}
	fmt.Println("\nИТОГО:")
	for _, v := range []string{"without", "with"} {
		t, ok := bench.Totals(scores)[v]
		if !ok {
			continue
		}
		fmt.Printf("  %-8s URL %d (проверяемых %d), моделей %d (в каталоге %d, непроверяемых %d), цифр %d (совпало с каталогом %d)\n",
			v, t.URLs, t.URLsInCatalog, t.Parts, t.PartsInCatalog, t.PartsUnverified, t.SpecClaims, t.SpecMatches)
	}
}

// renormalize re-applies the current normalizer to stored parameters, so
// normalizer fixes (cells in a voltage field, header rows, new aliases) reach
// data crawled before them. The stored canon key acts as the forced mapping
// (keeps per-site profile decisions); unmapped keys get a fresh lookup.
func renormalize(st *store.Store, dry, verbose bool) int {
	ps, err := st.LatestParams()
	die(err)
	var ids []int64
	var out []model.Parameter
	same := func(a, b *float64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	for _, sp := range ps {
		forced := sp.Canon
		if fresh, _, _ := normalize.Canonicalize(sp.RawKey); fresh != "" && fresh != forced && !strings.HasPrefix(sp.RawKey, enrich.RawKeyPrefix) {
			forced = fresh // the dictionary improved (e.g. "Hub Thickness" is no longer the bore)
		}
		np := normalize.MakeParameterForced(sp.RawKey, sp.ValueText, sp.Source, forced)
		if strings.HasPrefix(sp.RawKey, enrich.RawKeyPrefix) {
			np.Confidence = sp.Confidence // name-derived keeps its reduced confidence
		}
		if np.CanonKey == sp.Canon && same(np.ValueCanon, sp.CanonLow) && same(np.ValueCanon2, sp.CanonHigh) &&
			np.UnitCanon == sp.UnitCanon && np.NeedsReview == sp.NeedsReview {
			continue
		}
		if verbose {
			fmt.Printf("  N  %-14s -> %-14s %-22.22s = %.30s\n", sp.Canon, np.CanonKey, sp.RawKey, sp.ValueText)
		}
		ids = append(ids, sp.ID)
		out = append(out, np)
	}
	if !dry && len(out) > 0 {
		die(st.UpdateParams(ids, out))
	}
	return len(out)
}

var collectionsSeg = regexp.MustCompile(`/collections/[^/]+(/products/)`)

// dedupKey identifies one product page across URL spellings: scheme, www,
// query, trailing slash, locale-free Shopify /collections/x/products/y paths.
func dedupKey(raw string) string {
	u, err := neturl.Parse(strings.ToLower(strings.TrimSpace(raw)))
	if err != nil || u.Host == "" {
		return strings.TrimRight(strings.ToLower(raw), "/")
	}
	p := collectionsSeg.ReplaceAllString(u.Path, "$1")
	return strings.TrimPrefix(u.Host, "www.") + strings.TrimRight(p, "/")
}

// sameDerived reports whether the stored name-derived values equal a fresh reading.
func sameDerived(stored []store.StoredParam, fresh []model.Parameter) bool {
	if len(stored) != len(fresh) {
		return false
	}
	a := map[string]int{}
	for _, p := range stored {
		a[p.Canon+"="+p.ValueText]++
	}
	for _, p := range fresh {
		k := p.CanonKey + "=" + p.ValueText
		if a[k] == 0 {
			return false
		}
		a[k]--
	}
	return true
}
