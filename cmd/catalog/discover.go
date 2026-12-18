package main

import (
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"bas-catalog/internal/bulk"
	"bas-catalog/internal/crawl"
	"bas-catalog/internal/discover"
	"bas-catalog/internal/fetchx"
	"bas-catalog/internal/robots"
	"bas-catalog/internal/store"
)

// cmdDiscover grows the site directory by walking the link graph from sites
// we already know: every checked site that deals in drone hardware is added
// to the directory (manufacturer, shop or supplier), and the sites it links
// to are queued. The frontier lives in the database, so a run can be stopped
// and resumed; it ends when -target relevant Chinese sites are known or the
// frontier is empty.
func cmdDiscover(args []string) {
	fs := flag.NewFlagSet("discover", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	target := fs.Int("target", 10000, "stop when this many relevant Chinese sites are known")
	workers := fs.Int("workers", 32, "sites checked in parallel")
	maxDepth := fs.Int("max-depth", 6, "max link distance from a seed")
	checks := fs.Int("checks", 0, "stop after this many checks in this run (0 = no limit)")
	seedsFile := fs.String("seeds", "", "comma-separated files with extra seed domains/URLs")
	hubsFile := fs.String("hubs", "", "file with hub URLs (directories, B2B portals, forums) crawled deeper")
	hubPages := fs.Int("hub-pages", 300, "page budget per hub")
	hubTime := fs.Duration("hub-time", 15*time.Minute, "time budget for all hubs together")
	linkPages := fs.Int("link-pages", 3, "extra internal pages per site (links / partners / dealers)")
	timeout := fs.Duration("timeout", 20*time.Second, "per-request timeout")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	die(st.EnsureDiscover())
	die(st.DiscoverRequeue())

	// seeds: the drone and Chinese part of the directory, hosts we already
	// have components from, and any extra lists
	var seeds []store.Candidate
	seedAt := map[string]int{} // one entry per domain, highest priority wins
	addSeed := func(raw string, prio int) {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "#") {
			return
		}
		raw = strings.Fields(raw)[0]
		h := raw
		if strings.Contains(raw, "/") {
			h = hostOf(raw)
		}
		key := discover.Key(h)
		if key == "" || discover.Ignored(key) {
			return
		}
		if i, ok := seedAt[key]; ok {
			if prio > seeds[i].Prio {
				seeds[i].Prio = prio
			}
			return
		}
		seedAt[key] = len(seeds)
		seeds = append(seeds, store.Candidate{Domain: key, Prio: prio, Via: "seed"})
	}
	srcs, err := st.FindSources(store.SourceFilter{Limit: 20000})
	die(err)
	for _, s := range srcs {
		switch {
		case s.Drone:
			addSeed(s.Domain, 3)
		case s.China:
			addSeed(s.Domain, 1)
		}
	}
	if rows, err := st.ListComponents(); err == nil {
		for _, r := range rows {
			addSeed(hostOf(r.ProductURL), 3)
		}
	}
	for _, fn := range strings.Split(*seedsFile, ",") {
		if fn = strings.TrimSpace(fn); fn == "" {
			continue
		}
		b, err := os.ReadFile(fn)
		die(err)
		for _, ln := range strings.Split(string(b), "\n") {
			addSeed(ln, 3)
		}
	}
	n, err := st.DiscoverEnqueue(seeds)
	die(err)
	fmt.Printf("discover: семян %d (новых в очереди %d)\n", len(seeds), n)

	newFetcher := func() *fetchx.Fetcher {
		return &fetchx.Fetcher{Retries: 0, BrowserUA: true, Timeout: *timeout}
	}

	if *hubsFile != "" {
		b, err := os.ReadFile(*hubsFile)
		die(err)
		type hubRes struct {
			url   string
			found []string
			pages int
		}
		hubOut := make(chan hubRes, 64)
		nHubs := 0
		hubLeft := map[string]bool{}
		for _, ln := range strings.Split(string(b), "\n") {
			ln = strings.TrimSpace(ln)
			if ln == "" || strings.HasPrefix(ln, "#") {
				continue
			}
			ln = strings.Fields(ln)[0]
			if st.DiscoverSeen("hub:" + ln) {
				continue
			}
			nHubs++
			hubLeft[ln] = true
			go func(u string) { // hubs are different sites: crawl them side by side
				found, pages := crawlHub(newFetcher(), u, *hubPages)
				hubOut <- hubRes{u, found, pages}
			}(ln)
		}
		// a slow hub must not hold up the checks: after the budget, what is
		// still running is dropped and marked, so it is not retried every run
		hubDeadline := time.After(*hubTime)
	hubs:
		for i := 0; i < nHubs; i++ {
			var h hubRes
			select {
			case h = <-hubOut:
			case <-hubDeadline:
				for u := range hubLeft {
					die(st.DiscoverMark("hub:"+u, "hub"))
					fmt.Printf("hub %s: не уложился в %s, пропущен\n", u, *hubTime)
				}
				break hubs
			}
			delete(hubLeft, h.url)
			ln, found, pages, mark := h.url, h.found, h.pages, "hub:"+h.url
			var cs []store.Candidate
			for _, k := range found {
				cs = append(cs, store.Candidate{Domain: k, Prio: 2, Depth: 1, Via: hostOf(ln)})
			}
			added, err := st.DiscoverEnqueue(cs)
			die(err)
			die(st.DiscoverMark(mark, "hub"))
			fmt.Printf("hub %s: страниц %d, сайтов найдено %d, новых %d\n", ln, pages, len(found), added)
		}
	}

	type outcome struct {
		c     store.Candidate
		res   store.Checked
		links []string
	}
	jobs := make(chan store.Candidate)
	out := make(chan outcome)
	var wg sync.WaitGroup
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f := newFetcher()
			for c := range jobs {
				res, links := checkCandidate(f, c.Domain, *linkPages)
				out <- outcome{c, res, links}
			}
		}()
	}

	start := time.Now()
	cnt := st.DiscoverCounts()
	fmt.Printf("старт: проверено ранее %d, в очереди %d, релевантных %d (Китай %d)\n",
		cnt["ok"]+cnt["dead"]+cnt["blocked"]+cnt["robots"]+cnt["parked"]+cnt["moved"], cnt["queued"], cnt["relevant"], cnt["relevant_cn"])
	relevantCN := cnt["relevant_cn"]
	done, inflight := 0, 0
	var pending []store.Checked
	var pendingQ []store.Candidate
	flush := func() {
		die(st.DiscoverDone(pending))
		_, err := st.DiscoverEnqueue(pendingQ)
		die(err)
		pending, pendingQ = pending[:0], pendingQ[:0]
	}
	var batch []store.Candidate
	stop := false
	for {
		// keep the workers fed
		for !stop && inflight < *workers*2 {
			if len(batch) == 0 {
				if len(pending) > 0 {
					flush() // new links may outrank what is queued
				}
				batch, err = st.DiscoverNext(*workers*4, *maxDepth)
				die(err)
				if len(batch) == 0 {
					break
				}
			}
			select {
			case jobs <- batch[0]:
				batch = batch[1:]
				inflight++
				continue
			case o := <-out:
				inflight--
				handle(o.c, o.res, o.links, &pending, &pendingQ, &relevantCN, &done)
				if relevantCN >= *target || (*checks > 0 && done >= *checks) {
					stop = true
				}
			}
		}
		if inflight == 0 {
			break
		}
		o := <-out
		inflight--
		handle(o.c, o.res, o.links, &pending, &pendingQ, &relevantCN, &done)
		if len(pending) >= 200 {
			flush()
		}
		if done%500 == 0 {
			c := st.DiscoverCounts()
			rate := float64(done) / time.Since(start).Minutes()
			fmt.Printf("[%s] проверено %d (%.0f/мин) · релевантных всего %d, из них Китай %d · в очереди %d\n",
				time.Now().UTC().Format("15:04"), done, rate, c["relevant"], c["relevant_cn"], c["queued"])
		}
		if !stop && (relevantCN >= *target || (*checks > 0 && done >= *checks)) {
			stop = true
		}
	}
	close(jobs)
	wg.Wait()
	flush()
	// unclaimed part of the last batch goes back to the queue
	die(st.DiscoverRequeue())
	c := st.DiscoverCounts()
	fmt.Printf("discover готов: проверено %d за %s · релевантных всего %d, из них Китай %d · в очереди %d\n",
		done, time.Since(start).Round(time.Second), c["relevant"], c["relevant_cn"], c["queued"])
}

// handle books one check: the result, and the links to queue. Only sites
// that deal in drone hardware spread the search further.
func handle(c store.Candidate, r store.Checked, links []string, pending *[]store.Checked, q *[]store.Candidate, relevantCN, done *int) {
	*done++
	*pending = append(*pending, r)
	if r.Status == "moved" && r.BaseURL != "" {
		if k := discover.Key(hostOf(r.BaseURL)); !discover.Ignored(k) {
			*q = append(*q, store.Candidate{Domain: k, Prio: c.Prio, Depth: c.Depth, Via: c.Domain})
		}
		return
	}
	if r.Status != "ok" {
		return
	}
	if r.Drone && r.China {
		*relevantCN++
	}
	prio := 0
	switch {
	case r.Drone && r.China:
		prio = 3
	case r.China && r.DroneScore >= 3:
		prio = 2
	case r.Drone:
		prio = 1 // a foreign drone site: its links to Chinese makers still count
	default:
		return // unrelated site: do not follow its links
	}
	for _, k := range links {
		p := prio
		if strings.HasSuffix(k, ".cn") || strings.HasSuffix(k, ".hk") {
			p++
		}
		*q = append(*q, store.Candidate{Domain: k, Prio: p, Depth: c.Depth + 1, Via: c.Domain})
	}
}

// checkCandidate reads a site's home page and a few link pages (robots.txt
// respected), classifies it and returns the sites it links to.
func checkCandidate(f *fetchx.Fetcher, key string, linkPages int) (store.Checked, []string) {
	r := store.Checked{Domain: key, Status: "dead"}
	var bases []string
	if strings.Count(key, ".") >= 2 {
		bases = []string{"https://" + key + "/", "http://" + key + "/"}
	} else {
		bases = []string{"https://www." + key + "/", "https://" + key + "/", "http://www." + key + "/"}
	}
	var home *fetchx.Result
	for _, b := range bases {
		res, err := f.Do(b)
		if err != nil {
			continue
		}
		switch {
		case res.Status < 400 && len(res.Text) > 300:
			home = res
		case res.Status == 401 || res.Status == 403 || res.Status == 429 || res.Status == 503:
			r.Status = "blocked"
		}
		if home != nil {
			break
		}
	}
	if home == nil {
		return r, nil
	}
	final, err := url.Parse(home.FinalURL)
	if err != nil || final.Host == "" {
		return r, nil
	}
	if fk := discover.Key(final.Host); fk != key && fk != "" {
		r.Status, r.BaseURL = "moved", home.FinalURL
		return r, nil
	}
	if parkedHost.MatchString(home.FinalURL) || parkedText.MatchString(head(home.Text, 30000)) {
		r.Status = "parked"
		return r, nil
	}
	base := final.Scheme + "://" + final.Host + "/"
	var rules *robots.Rules
	if res, err := f.Do(base + "robots.txt"); err == nil && res.Status == 200 && len(res.Text) < 500000 {
		rules = robots.Parse(res.Text, fetchx.UserAgent)
	}
	if rules != nil && !rules.Allowed("/") {
		r.Status = "robots"
		return r, nil
	}
	pages := []discover.Page{discover.Parse(home.Text, final)}
	for _, lp := range discover.LinkPages(pages[0], final.Host, linkPages) {
		u, err := url.Parse(lp)
		if err != nil || (rules != nil && !rules.Allowed(u.Path)) {
			continue
		}
		res, err := f.Do(lp)
		if err != nil || res.Status >= 400 {
			continue
		}
		pages = append(pages, discover.Parse(res.Text, u))
	}
	v := discover.Classify(final.Host, pages...)
	r.Status, r.China, r.Drone = "ok", v.China, v.Drone
	r.ChinaScore, r.DroneScore, r.Segment = v.ChinaScore, v.DroneScore, v.Segment
	r.Title, r.BaseURL, r.Keys = v.Name, base, strings.Join(v.Keys, " ")
	var links []string
	seen := map[string]bool{}
	for _, p := range pages {
		for _, k := range discover.External(p, key) {
			if !seen[k] {
				seen[k] = true
				links = append(links, k)
			}
		}
	}
	return r, links
}

func head(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// crawlHub walks a directory / B2B portal / forum within its own site,
// following drone-topic and pagination links, and returns every outside
// resource (and portal supplier sub-site) it links to.
func crawlHub(f *fetchx.Fetcher, start string, budget int) ([]string, int) {
	su, err := url.Parse(start)
	if err != nil || su.Host == "" {
		return nil, 0
	}
	hubKey := crawl.BaseDomainOf(su.Host)
	var rules *robots.Rules
	if res, err := f.Do(su.Scheme + "://" + su.Host + "/robots.txt"); err == nil && res.Status == 200 {
		rules = robots.Parse(res.Text, fetchx.UserAgent)
	}
	queue := []string{start}
	visited := map[string]bool{start: true}
	found := map[string]bool{}
	var out []string
	pages := 0
	for len(queue) > 0 && pages < budget {
		u := queue[0]
		queue = queue[1:]
		pu, err := url.Parse(u)
		if err != nil || (rules != nil && !rules.Allowed(pu.Path)) {
			continue
		}
		f.Delay = 500 * time.Millisecond // one site: stay polite
		res, err := f.Do(u)
		if err != nil || res.Status >= 400 {
			continue
		}
		pages++
		final, _ := url.Parse(res.FinalURL)
		if final == nil {
			final = pu
		}
		p := discover.Parse(res.Text, final)
		for _, l := range p.Links {
			lu, err := url.Parse(l.URL)
			if err != nil {
				continue
			}
			if crawl.BaseDomainOf(lu.Host) == hubKey {
				if k := discover.Key(lu.Host); k != "" && !discover.Ignored(k) && !found[k] && k != discover.Key(su.Host) {
					found[k] = true // a supplier sub-site of the portal
					out = append(out, k)
				}
				if discover.HubFollow(l) && !visited[l.URL] && len(visited) < budget*20 {
					visited[l.URL] = true
					queue = append(queue, l.URL)
				}
				continue
			}
			if k := discover.Key(lu.Host); !discover.Ignored(k) && !found[k] {
				found[k] = true
				out = append(out, k)
			}
		}
	}
	return out, pages
}

// cmdCrawlFound turns discovered sites into components: a public store API is
// imported whole (Shopify / WooCommerce); other sites are spidered from their
// sitemap. Shops and suppliers are not trusted, so only products whose name
// is a drone component pass the quality gate.
func cmdCrawlFound(args []string) {
	fs := flag.NewFlagSet("crawl-found", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	n := fs.Int("n", 200, "sites to crawl in this run")
	workers := fs.Int("workers", 8, "sites crawled in parallel")
	per := fs.Int("per", 1500, "page budget per site without a store API")
	patience := fs.Int("patience", 80, "leave a site after this many pages in a row without a component")
	siteTime := fs.Duration("site-time", 40*time.Minute, "time budget per site without a store API")
	deep := fs.Bool("deep", false, "instead of new sites, revisit those the old shallow spider (40 pages) went through")
	only := fs.String("only", "", "comma-separated discovered domains to crawl, whatever their state")
	verbose := fs.Bool("v", false, "log every page of the spider")
	max := fs.Int("max", 20000, "max products per store API")
	delay := fs.Float64("delay", 0.4, "politeness delay per request, seconds")
	px := addProxyFlags(fs)
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	die(st.EnsureDiscover())
	var wanted []string
	for _, d := range strings.Split(*only, ",") {
		if d = strings.TrimSpace(d); d != "" {
			wanted = append(wanted, d)
		}
	}
	todo, err := st.DiscoverUncrawled(*n, *deep, wanted)
	die(err)
	// pages already in the catalog (live or quarantined) are not read again
	known := map[string]bool{}
	rows, err := st.ListAllComponents()
	die(err)
	for _, r := range rows {
		known[r.ProductURL] = true
	}
	rows = nil
	trusted := st.TrustedDomains()
	fmt.Printf("crawl-found: %d сайтов, %d потоков\n", len(todo), *workers)

	type result struct {
		f      store.Found
		how    string
		comps  int
		detail string
	}
	// supplier sub-sites of one portal share its servers: they get a small
	// pool of their own instead of every worker at once
	perBase := map[string]int{}
	for _, s := range todo {
		perBase[crawl.BaseDomainOf(s.Domain)]++
	}
	portal := func(s store.Found) bool { return perBase[crawl.BaseDomainOf(s.Domain)] > 3 }
	jobs, portalJobs := make(chan store.Found), make(chan store.Found)
	out := make(chan result)
	var wg sync.WaitGroup
	var mu sync.Mutex
	o := bulkOpts{max: *max, pageMin: 5, pages: true}
	const portalWorkers = 4
	for w := 0; w < *workers+portalWorkers; w++ {
		wg.Add(1)
		in := jobs
		if w >= *workers {
			in = portalJobs
		}
		go func() {
			defer wg.Done()
			for s := range in {
				f, err := px.fetcher(*delay)
				if err != nil {
					out <- result{s, "error", 0, err.Error()}
					continue
				}
				f.Timeout = 30 * time.Second
				br := bulkImport(f, st, &mu, s.Domain, s.BaseURL, trusted, o)
				if br.plat != bulk.None {
					out <- result{s, "api", br.saved, fmt.Sprintf("%s: товаров %d, в каталог %d, отсеяно %d", br.plat, br.read, br.saved, br.rejct)}
					continue
				}
				base := strings.TrimRight(s.BaseURL, "/")
				if base == "" {
					base = "https://" + s.Domain
				}
				f.Retries = 2
				isTrusted := s.Segment == "maker" && (trusted[s.Domain] || crawl.Trusted(base, trusted))
				stats, err := crawl.Spider(base+"/sitemap.xml", crawl.Options{
					Store: st, Fetcher: f, MaxPages: *per, MaxDepth: 2, SameHost: true,
					MinSpecs: 4, RespectRobots: true, Gate: true, Trusted: isTrusted,
					Focus: true, Patience: *patience, MaxTime: *siteTime, Known: known,
					Log: func(m string) {
						if *verbose {
							fmt.Printf("    %s: %s\n", s.Domain, m)
						}
					},
				})
				if err != nil {
					out <- result{s, "error", stats.Components, err.Error()}
					continue
				}
				out <- result{s, store.DeepSpider, stats.Components, fmt.Sprintf("стр %d, компонентов %d, отсеяно %d", stats.Fetched, stats.Components, stats.Rejected)}
			}
		}()
	}
	feed := func(ch chan store.Found, want bool) {
		for _, s := range todo {
			if portal(s) == want {
				ch <- s
			}
		}
		close(ch)
	}
	go feed(jobs, false)
	go feed(portalJobs, true)
	go func() {
		wg.Wait()
		close(out)
	}()
	total, i := 0, 0
	for r := range out {
		i++
		total += r.comps
		die(st.DiscoverCrawled(r.f.Domain, r.how, r.comps))
		cn := ""
		if r.f.China {
			cn = "CN"
		}
		fmt.Printf("[%3d/%d] %-2s %-8s %-30s %-6s %s\n", i, len(todo), cn, r.f.Segment, r.f.Domain, r.how, r.detail)
	}
	die(st.RecountCrawled(hostOf))
	sc := st.StatusCounts()
	fmt.Printf("crawl-found готов: +%d компонентов; в каталоге живых %d\n", total, sc["ok"])
}

// cmdDiscoverStats prints the frontier totals and the latest checked sites.
func cmdDiscoverStats(args []string) {
	fs := flag.NewFlagSet("discover-stats", flag.ExitOnError)
	db := fs.String("db", "catalog.db", "SQLite path")
	n := fs.Int("n", 30, "latest sites to list")
	all := fs.Bool("all", false, "list every checked site, not only relevant ones")
	left := fs.Bool("left", false, "print only: queued, relevant-not-crawled, relevant-Chinese (for scripts)")
	fs.Parse(args)
	st, err := store.Open(*db)
	die(err)
	defer st.Close()
	die(st.EnsureDiscover())
	c := st.DiscoverCounts()
	if *left {
		fmt.Println(c["queued"]+c["working"], c["relevant"]-c["crawled"], c["relevant_cn"])
		return
	}
	fmt.Printf("очередь %d · в работе %d · ok %d · мёртвых %d · блок %d · robots %d · припарк. %d · переехали %d\n",
		c["queued"], c["working"], c["ok"], c["dead"], c["blocked"], c["robots"], c["parked"], c["moved"])
	fmt.Printf("релевантных %d, из них Китай %d · обойдено на компоненты %d, дали компоненты %d\n",
		c["relevant"], c["relevant_cn"], c["crawled"], c["with_components"])
	seg := st.SegmentCounts()
	fmt.Printf("справочник (дрон-сайты) по типам: %v\n", seg)
	rows, err := st.DiscoverSample(!*all, *n)
	die(err)
	for _, r := range rows {
		flag := ""
		if r.China {
			flag = "CN"
		}
		if r.Drone {
			flag += "+D"
		}
		fmt.Printf("  %-7s %-5s c%-2d d%-2d %-8s %-34s %s\n", r.Status, flag, r.ChinaScore, r.DroneScore, r.Segment, r.Domain, r.Title)
	}
}
