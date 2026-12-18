package crawl

import (
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"bas-catalog/internal/fetchx"
)

// Focused crawling. A general hobby shop has tens of thousands of pages and
// only some of them are drone components, so the order in which pages are read
// decides what a page budget buys. With Options.Focus the spider reads URLs
// that name a component first, skips pages already in the catalog, and keeps
// going for as long as the site keeps yielding components.

// partURL matches URL slugs that name a drone component (English plus the
// languages of the shops in the directory).
var partURL = regexp.MustCompile(`(?i)(^|[-_/=.])(` + strings.Join([]string{
	`e?motors?`, `motoren`, `moteurs?`, `motore`, `silnik\w*`, `brushless`, `\d{3,5}-?kv`,
	`escs?`, `regler`, `variador\w*`, `regolator\w*`, `speed-controllers?`, `4-?in-?1`, `blheli\w*`,
	`lipos?`, `li-?po`, `li-?ion`, `lihv`, `batter(y|ies|ie|ia|ien)`, `bateri\w*`, `akkus?`, `\d{3,5}mah`, `accu`,
	`propell?ers?`, `props?`, `propell?er\w*`, `helices?`, `eliche`, `smigl\w*`, `vrtul\w*`,
	`flight-?controllers?`, `flugsteuerung`, `fc`, `f405\w*`, `f7\d\d\w*`, `h743\w*`, `stacks?`, `aio`, `pixhawk\w*`, `autopilots?`,
	`vtx`, `video-?transmitters?`, `videosender`, `walksnail\w*`, `hdzero\w*`,
	`gps`, `gnss`, `rtk`, `m8n`, `m10\w*`, `compass`,
	`receivers?`, `empfa?e?nger`, `recepteurs?`, `receptor\w*`, `elrs`, `expresslrs`, `crossfire`, `frsky\w*`,
	`frames?`, `rahmen`, `chassis`, `telaio`, `ram[ay]`,
	`fpv`, `cameras?`, `kamer\w*`, `gimbals?`, `quad(copter)?s?`, `drones?`, `uav`, `bnf`, `pnp`,
	`power-?modules?`, `pdb`, `bec`, `ubec`, `servos?`,
}, "|") + `)([-_/.?]|$)`)

// skipURL matches pages that are never a product.
var skipURL = regexp.MustCompile(`(?i)(/(cart|checkout|account|login|register|wishlist|compare|search|tag|author|feed|wp-json|cdn-cgi|policies|pages/(about|contact))(/|\?|$)|add-to-cart|add_to_cart|[?&](orderby|sort\w*|filter\w*|dir|limit|replytocom)=|\.(jpe?g|png|webp|gif|svg|pdf|zip|rar|mp4|css|js|stl|step|bin|hex)(\?|$))`)

// listHint matches listings: sections, brands, galleries. They hold links, not
// specs, so they are read after the products that are already known.
var listHint = regexp.MustCompile(`(?i)/(?:product[-_])?(categor\w*|kategor\w*|categor[ií]a\w*|collections?|brands?|produsent|manufacturers?|marken|filter|galler(y|ies)|comparison|downloads?|c)([-/]|$)(.*/)?|pagina=lista`)

// soldHint adds the product-card URL forms of shops that do not say "product"
// in English: /vare-123/, /produkt/, /producto/, /artikel/, /p1234.
var soldHint = regexp.MustCompile(`(?i)/(vare|prod|produkte?|productos?|producte|produit|prodotto|artikel|sku)[-/]|/p-?\d+/?$|-p-?\d+(\.html)?$|[-_]\d{4,}(\.html)?/?$`)

// focusRank orders URLs for a focused crawl; 0 is read first, -1 is dropped.
func focusRank(u string) int {
	if skipURL.MatchString(u) {
		return -1
	}
	if blogHint.MatchString(u) {
		return 4
	}
	part := partURL.MatchString(pathOf(u))
	product := detailHint.MatchString(u) || productHint.MatchString(u) || soldHint.MatchString(u)
	// /collections/x/products/y is a card; /product-category/x is a listing
	if listHint.MatchString(u) && !strings.Contains(u, "/products/") {
		if part {
			return 2 // may lead to cards the sitemap does not list
		}
		return 3
	}
	switch {
	case part && product:
		return 0
	case part:
		return 1
	case product:
		return 2
	}
	return 3
}

// pathOf drops scheme and host, so "dronestore.com" does not make every page
// of the shop look like a component.
func pathOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.RequestURI()
}

// frontier is a set of FIFO queues, one per rank.
type frontier struct {
	q [5][]item
	n int
}

func (f *frontier) push(it item, rank int) {
	if rank < 0 {
		return
	}
	f.q[rank] = append(f.q[rank], it)
	f.n++
}

func (f *frontier) pop() item {
	for r := range f.q {
		if len(f.q[r]) > 0 {
			it := f.q[r][0]
			f.q[r] = f.q[r][1:]
			f.n--
			return it
		}
	}
	return item{}
}

// --- sitemaps ---

const (
	maxSitemaps = 80      // sitemap files read per site
	maxLocs     = 120_000 // URLs kept per site
)

var locRe = regexp.MustCompile(`(?is)<loc>\s*(?:<!\[CDATA\[)?\s*([^<\]]+?)\s*(?:\]\]>)?\s*</loc>`)

// parseSitemap reads a sitemap or sitemap index, gzipped or not. A file cut
// off by the download limit still yields the URLs that arrived.
func parseSitemap(content []byte, text string) (urls, children []string) {
	if len(content) > 2 && content[0] == 0x1f && content[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(content))
		if err != nil {
			return nil, nil
		}
		b, _ := io.ReadAll(io.LimitReader(zr, 64<<20)) // keep what decoded
		text = string(b)
	}
	var doc sitemapDoc
	if err := xml.Unmarshal([]byte(text), &doc); err == nil {
		for _, s := range doc.Sitemaps {
			children = append(children, strings.TrimSpace(s.Loc))
		}
		for _, u := range doc.URLs {
			urls = append(urls, strings.TrimSpace(u.Loc))
		}
		return urls, children
	}
	index := strings.Contains(text, "<sitemapindex")
	for _, m := range locRe.FindAllStringSubmatch(text, -1) {
		l := strings.ReplaceAll(m[1], "&amp;", "&")
		if index {
			children = append(children, l)
		} else {
			urls = append(urls, l)
		}
	}
	return urls, children
}

// sitemapRank reads product sitemaps before blog and image ones.
func sitemapRank(u string) int {
	l := strings.ToLower(u)
	switch {
	case strings.Contains(l, "product") || strings.Contains(l, "item") || strings.Contains(l, "goods") || strings.Contains(l, "shop"):
		return 0
	case strings.Contains(l, "blog") || strings.Contains(l, "post") || strings.Contains(l, "news") ||
		strings.Contains(l, "image") || strings.Contains(l, "author") || strings.Contains(l, "tag"):
		return 2
	}
	return 1
}

// siteURLs collects a site's page URLs from every sitemap it announces:
// the given one, those in robots.txt, then the usual names.
func siteURLs(start string, announced []string, f *fetchx.Fetcher, log func(string)) []string {
	var out []string
	done := map[string]bool{}
	read := 0
	var walk func(u string, depth int) bool
	walk = func(u string, depth int) bool {
		if u == "" || done[u] || depth > 3 || read >= maxSitemaps || len(out) >= maxLocs {
			return false
		}
		done[u] = true
		read++
		res, err := f.Do(u)
		if err != nil || res.Status != 200 {
			return false
		}
		urls, children := parseSitemap(res.Content, res.Text)
		out = append(out, urls...)
		sort.SliceStable(children, func(i, j int) bool { return sitemapRank(children[i]) < sitemapRank(children[j]) })
		for _, c := range children {
			walk(c, depth+1)
		}
		return len(urls)+len(children) > 0
	}
	for _, a := range announced {
		walk(a, 0)
	}
	if len(out) == 0 {
		walk(start, 0)
	}
	if len(out) == 0 {
		if u, err := url.Parse(start); err == nil {
			root := u.Scheme + "://" + u.Host
			for _, p := range []string{"/sitemap_index.xml", "/wp-sitemap.xml", "/sitemap-index.xml", "/product-sitemap.xml", "/xmlsitemap.php", "/1_index_sitemap.xml"} {
				if walk(root+p, 0) {
					break
				}
			}
		}
	}
	if len(out) > maxLocs {
		out = out[:maxLocs]
	}
	log("sitemap: файлов " + itoa(read) + ", адресов " + itoa(len(out)))
	return dropTranslations(out)
}

var localePrefix = regexp.MustCompile(`^/[a-z]{2}([-_][a-zA-Z]{2})?/`)

// dropTranslations removes /de/x when /x is listed too: the same product in
// another language would only spend the budget and create duplicates.
func dropTranslations(urls []string) []string {
	have := make(map[string]bool, len(urls))
	for _, u := range urls {
		have[u] = true
	}
	out := urls[:0:0]
	for _, raw := range urls {
		if u, err := url.Parse(raw); err == nil {
			if p := localePrefix.FindString(u.Path); p != "" {
				plain := *u
				plain.Path = u.Path[len(p)-1:]
				plain.RawPath = ""
				if have[plain.String()] {
					continue
				}
			}
		}
		out = append(out, raw)
	}
	return out
}
