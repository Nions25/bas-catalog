// Package crawl is the real site spider: it discovers product pages (sitemap.xml,
// sitemap indexes, and by following links from category pages), fetches each via
// the rotating proxy, decides whether a page is a product (enough spec pairs),
// and stores it. Politeness: robots.txt, same-host by default, depth/page limits.
package crawl

import (
	"encoding/xml"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/html"

	"bas-catalog/internal/brands"
	"bas-catalog/internal/bulk"
	"bas-catalog/internal/fetchx"
	"bas-catalog/internal/htmlparse"
	"bas-catalog/internal/model"
	"bas-catalog/internal/profiles"
	"bas-catalog/internal/quality"
	"bas-catalog/internal/robots"
	"bas-catalog/internal/shopify"
	"bas-catalog/internal/store"
)

type Options struct {
	Store         *store.Store
	Fetcher       *fetchx.Fetcher
	MaxPages      int
	MaxDepth      int
	SameHost      bool
	MinSpecs      int
	Pattern       *regexp.Regexp // only save as product if URL matches (optional)
	RespectRobots bool
	Category      string
	Gate          bool // apply the quality/relevance gate before saving
	Trusted       bool // the site is a known drone brand (category may come from spec keys)
	// Focus reads component URLs first, uses every sitemap the site announces,
	// and stops when the site refuses or stops yielding.
	Focus    bool
	Patience int             // stop after this many pages in a row without a component (0 = never)
	MaxTime  time.Duration   // wall-clock budget per site (0 = none)
	Known    map[string]bool // product URLs already in the catalog: not read again
	Log      func(string)
}

type Stats struct {
	Fetched, Components, SkippedRobots, NonProduct, Errors, Rejected int
}

// CanonCount is the number of distinct canonical specs a parsed component has.
func CanonCount(c *model.Component) int {
	seen := map[string]bool{}
	for _, p := range c.Params {
		if p.CanonKey != "" {
			seen[p.CanonKey] = true
		}
	}
	return len(seen)
}

type item struct {
	url   string
	depth int
}

func defaults(o *Options) {
	if o.MaxPages == 0 {
		o.MaxPages = 50
	}
	if o.MaxDepth == 0 {
		o.MaxDepth = 2
	}
	if o.MinSpecs == 0 {
		o.MinSpecs = 4
	}
	if o.Log == nil {
		o.Log = func(string) {}
	}
}

func normalize(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Fragment = ""
	return u.String()
}

func isSitemap(raw string) bool {
	low := strings.ToLower(raw)
	return strings.HasSuffix(low, ".xml") || strings.Contains(low, "sitemap")
}

// Spider crawls starting from a URL (a page, a sitemap, or a sitemap index).
func Spider(start string, opt Options) (Stats, error) {
	defaults(&opt)
	var stats Stats

	startU, err := url.Parse(start)
	if err != nil {
		return stats, err
	}
	host := startU.Host

	// robots.txt for the host (best-effort; fetched through the proxy)
	var rules *robots.Rules
	if opt.RespectRobots {
		robotsURL := startU.Scheme + "://" + host + "/robots.txt"
		if res, err := opt.Fetcher.Do(robotsURL); err == nil && res.Status == 200 {
			rules = robots.Parse(res.Text, fetchx.UserAgent)
			if d := time.Duration(rules.CrawlDelay * float64(time.Second)); d > opt.Fetcher.Delay {
				opt.Fetcher.Delay = min(d, 30*time.Second) // the site asks for a slower pace
			}
		}
	}
	allowed := func(u *url.URL) bool {
		return rules == nil || rules.Allowed(u.RequestURI())
	}

	visited := map[string]bool{}
	queued := map[string]bool{} // focused crawl: links already in the frontier
	noShopify := map[string]bool{}
	var queue frontier
	rank := func(string) int { return 0 } // plain crawl: one queue, in order
	if opt.Focus {
		rank = focusRank
	}

	home := startU.Scheme + "://" + host + "/"
	if isSitemap(start) {
		var locs []string
		leaf := opt.MaxDepth // leaves: parse, don't expand
		if opt.Focus {
			var announced []string
			if rules != nil {
				announced = rules.Sitemaps
			}
			locs = siteURLs(start, announced, opt.Fetcher, opt.Log)
			leaf = max(opt.MaxDepth-1, 0) // a sitemap may list only categories
		} else {
			locs = fetchSitemap(start, &opt, 0)
			sortProductFirst(locs)
		}
		for _, loc := range locs {
			queue.push(item{loc, leaf}, rank(loc))
		}
		opt.Log("sitemap: " + itoa(queue.n) + " URL(s)")
		if queue.n == 0 { // no sitemap — discover from the homepage instead
			opt.Log("no sitemap, falling back to " + home)
			queue.push(item{home, 0}, 0)
		}
	} else {
		queue.push(item{start, 0}, 0)
	}

	began := time.Now()
	lastHit, errRow := 0, 0
	for queue.n > 0 && stats.Fetched < opt.MaxPages {
		if opt.Patience > 0 && stats.Fetched-lastHit > opt.Patience {
			opt.Log("stop: no new components for a while")
			break
		}
		if opt.MaxTime > 0 && time.Since(began) > opt.MaxTime {
			opt.Log("stop: time budget used")
			break
		}
		if opt.Focus && errRow >= 15 {
			opt.Log("stop: the site keeps refusing") // do not hammer it
			break
		}
		it := queue.pop()
		nu := normalize(it.url)
		if visited[nu] {
			continue
		}
		visited[nu] = true
		if opt.Known[nu] {
			continue
		}

		pu, err := url.Parse(nu)
		if err != nil {
			continue
		}
		if opt.SameHost && !SameSite(pu.Host, host) {
			continue
		}
		if !allowed(pu) {
			stats.SkippedRobots++
			opt.Log("robots-skip: " + nu)
			continue
		}

		// Shopify stores: read the clean product JSON instead of the themed page.
		var comp *model.Component
		pageText := ""
		if !noShopify[pu.Host] {
			if _, ok := shopify.JSONURL(nu); ok {
				if c, err := shopify.Fetch(opt.Fetcher, nu); err == nil {
					comp = c
					stats.Fetched++
					errRow = 0
					// the JSON carries only the description; the spec table is often
					// rendered into the page from product metafields
					if bulk.NeedsPage(comp, 5) {
						if res, err := opt.Fetcher.Do(nu); err == nil && res.Status == 200 {
							page := htmlparse.Parse(res.Text, nu, res.FetchedAt, "", opt.Category, res.Encoding)
							comp = bulk.Merge(comp, page)
							pageText = res.Text
							stats.Fetched++
						}
					}
				} else {
					noShopify[pu.Host] = true // not a Shopify store; use HTML from now on
				}
			}
		}
		if comp == nil {
			res, err := opt.Fetcher.Do(nu)
			if err != nil {
				stats.Errors++
				errRow++
				opt.Log("error: " + nu + " — " + err.Error())
				continue
			}
			if res.Status >= 400 {
				stats.Errors++
				if res.Status != 404 && res.Status != 410 { // a stale sitemap entry is not a refusal
					errRow++
				}
				opt.Log("error: " + nu + " — HTTP " + itoa(res.Status))
				continue
			}
			stats.Fetched++
			errRow = 0
			pageText = res.Text
			comp = htmlparse.Parse(res.Text, nu, res.FetchedAt, "", opt.Category, res.Encoding)
		}
		isProduct := len(comp.Params) >= opt.MinSpecs &&
			(opt.Pattern == nil || opt.Pattern.MatchString(nu))
		if isProduct && opt.Gate {
			if v := quality.AssessPage(comp.Name, comp.Category, CanonCount(comp), opt.Trusted || Trusted(nu, nil), nu); !v.OK {
				isProduct = false
				stats.Rejected++
				opt.Log("gate-reject: " + nu + " — " + v.Reason)
			}
		}
		if isProduct {
			if _, err := opt.Store.Save(comp); err != nil {
				stats.Errors++
				opt.Log("save-error: " + nu + " — " + err.Error())
			} else {
				stats.Components++
				lastHit = stats.Fetched
				opt.Log("COMPONENT [" + comp.Category + "] " + comp.Name + " (" + itoa(len(comp.Params)) + " params)")
			}
		} else {
			stats.NonProduct++
			if opt.Focus && listHint.MatchString(nu) {
				lastHit++ // reading a listing is not a miss
			}
			opt.Log("page: " + nu + " (" + itoa(len(comp.Params)) + " pairs)")
		}

		if it.depth < opt.MaxDepth && pageText != "" {
			links := extractLinks(pageText, pu)
			if !opt.Focus {
				sortProductFirst(links)
			}
			for _, link := range links {
				ln := normalize(link)
				if visited[ln] || (opt.Focus && queued[ln]) {
					continue
				}
				if opt.Focus {
					queued[ln] = true
					if lu, err := url.Parse(ln); err != nil || !SameSite(lu.Host, host) {
						continue
					}
				}
				queue.push(item{ln, it.depth + 1}, rank(ln))
			}
		}
	}
	return stats, nil
}

// --- sitemap ---

type sitemapDoc struct {
	URLs []struct {
		Loc string `xml:"loc"`
	} `xml:"url"`
	Sitemaps []struct {
		Loc string `xml:"loc"`
	} `xml:"sitemap"`
}

func fetchSitemap(u string, opt *Options, depth int) []string {
	if depth > 3 {
		return nil
	}
	res, err := opt.Fetcher.Do(u)
	if err != nil {
		opt.Log("sitemap-error: " + u + " — " + err.Error())
		return nil
	}
	var doc sitemapDoc
	if err := xml.Unmarshal([]byte(res.Text), &doc); err != nil {
		return nil
	}
	var out []string
	for _, s := range doc.Sitemaps { // sitemap index -> recurse
		if s.Loc != "" {
			out = append(out, fetchSitemap(strings.TrimSpace(s.Loc), opt, depth+1)...)
		}
	}
	for _, u := range doc.URLs {
		if u.Loc != "" {
			out = append(out, strings.TrimSpace(u.Loc))
		}
	}
	return out
}

// --- link extraction ---

func extractLinks(htmlText string, base *url.URL) []string {
	root, err := html.Parse(strings.NewReader(htmlText))
	if err != nil {
		return nil
	}
	var out []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			for _, a := range n.Attr {
				if a.Key == "href" && a.Val != "" {
					if r, err := base.Parse(a.Val); err == nil &&
						(r.Scheme == "http" || r.Scheme == "https") {
						r.Fragment = ""
						out = append(out, r.String())
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// productHint matches URLs that usually are product detail pages.
var productHint = regexp.MustCompile(`(?i)/(products?|goods|item|items|detail|p|shop|store|motors?|esc|batter(y|ies)|propellers?|flight-controllers?)/[^/?#]+|[?&](id|product_id|goods_id)=\d+|/\d{2,}\.html?$|\.html?$`)

// sortProductFirst stably moves product-looking URLs to the front, so a page
// budget is spent on products rather than blog posts and policy pages.
func sortProductFirst(urls []string) {
	rank := func(u string) int {
		switch {
		case blogHint.MatchString(u):
			return 3
		case detailHint.MatchString(u):
			return 0 // an explicit product card beats a listing that merely ends in .html
		case productHint.MatchString(u):
			return 1
		}
		return 2
	}
	sort.SliceStable(urls, func(i, j int) bool { return rank(urls[i]) < rank(urls[j]) })
}

// detailHint matches URLs that are unmistakably a single product card — common
// on Chinese CMS sites (e_productshow/?267-…html, product_detail, goods_detail),
// whose sitemaps list category pages first and would exhaust a page budget.
var detailHint = regexp.MustCompile(`(?i)(product_?show|show_?product|products?[-_]?detail|goods[-_]?(detail|show)|/item/\d|/dp/|[?&](id|product_id|goods_id|pid)=\d+)`)

// blogHint matches articles, news and guides — crawled last, if at all.
var blogHint = regexp.MustCompile(`(?i)/(blogs?|news|articles?|guides?|faq|support|download|tutorials?)/|/(how|why|what|which|choosing|choose)-|-(vs|versus)-|championship`)

// SameSite compares registrable domains, so www.x.com, shop.x.com and
// store.x.com count as one manufacturer site.
func SameSite(a, b string) bool { return baseDomain(a) == baseDomain(b) }

// BaseDomainOf is the registrable domain of a host (www.x.com.cn → x.com.cn).
func BaseDomainOf(h string) string { return baseDomain(h) }

func baseDomain(h string) string {
	h = strings.ToLower(h)
	if i := strings.LastIndex(h, ":"); i > 0 {
		h = h[:i]
	}
	parts := strings.Split(h, ".")
	n := 2
	if len(parts) >= 3 {
		switch parts[len(parts)-2] {
		case "com", "co", "net", "org", "ac", "gov", "edu":
			if len(parts[len(parts)-1]) == 2 {
				n = 3 // x.com.cn, x.co.uk, x.com.au
			}
		}
	}
	if len(parts) <= n {
		return h
	}
	return strings.Join(parts[len(parts)-n:], ".")
}

// Trusted reports whether a URL belongs to a known drone-electronics maker:
// a per-site profile, the curated brand list, or a directory entry flagged
// drone (pass that set as drone; nil is fine).
func Trusted(rawURL string, drone map[string]bool) bool {
	if profiles.For(rawURL) != nil {
		return true
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return false
	}
	if _, ok := brands.ByDomain(u.Host); ok {
		return true
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	for d := range drone {
		if SameSite(host, d) {
			return true
		}
	}
	return false
}
