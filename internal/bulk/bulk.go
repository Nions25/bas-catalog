// Package bulk imports a manufacturer's whole product catalog through the
// public store APIs that e-commerce platforms expose, instead of crawling
// themed HTML page by page:
//
//   - Shopify:     /products.json?limit=250&page=N   (title, body_html, product_type, options)
//   - WooCommerce: /wp-json/wc/store/v1/products     (name, description, categories, attributes)
//
// One request returns up to 250 products, so a 600-product shop costs three
// requests rather than 600 page fetches — and the data is the shop's own
// structured record, not a guess about which table on a page holds the specs.
// Every product still goes through the same parser, normalizer and quality
// gate as crawled pages; the canonical product URL is kept as provenance.
package bulk

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strings"

	"bas-catalog/internal/brands"
	"bas-catalog/internal/categories"
	"bas-catalog/internal/fetchx"
	"bas-catalog/internal/htmlparse"
	"bas-catalog/internal/model"
)

// Product is one store record turned into parseable HTML plus metadata.
type Product struct {
	Name, URL, Type, Vendor string
	HTML                    string
}

// Platform identifies a store API.
type Platform string

const (
	Shopify Platform = "shopify"
	Woo     Platform = "woocommerce"
	None    Platform = ""
)

// --- Shopify ---

type shopifyList struct {
	Products []struct {
		Title       string `json:"title"`
		Handle      string `json:"handle"`
		BodyHTML    string `json:"body_html"`
		Vendor      string `json:"vendor"`
		ProductType string `json:"product_type"`
		Tags        any    `json:"tags"`
		Options     []struct {
			Name   string   `json:"name"`
			Values []string `json:"values"`
		} `json:"options"`
	} `json:"products"`
}

// DecodeShopify parses one /products.json page.
func DecodeShopify(body []byte, base string) ([]Product, error) {
	var l shopifyList
	if err := json.Unmarshal(body, &l); err != nil {
		return nil, fmt.Errorf("not a shopify product list: %w", err)
	}
	if l.Products == nil {
		return nil, fmt.Errorf("not a shopify product list")
	}
	out := make([]Product, 0, len(l.Products))
	for _, p := range l.Products {
		var rows [][2]string
		for _, o := range p.Options {
			// variant options ("KV: 1750KV, 1950KV") carry specs the
			// description often omits; "Title: Default Title" carries nothing.
			if o.Name == "" || strings.EqualFold(o.Name, "title") || len(o.Values) == 0 {
				continue
			}
			rows = append(rows, [2]string{o.Name, strings.Join(o.Values, ", ")})
		}
		out = append(out, Product{
			Name: p.Title, URL: strings.TrimRight(base, "/") + "/products/" + p.Handle,
			Type: p.ProductType, Vendor: p.Vendor,
			HTML: page(p.Title, p.BodyHTML, rows),
		})
	}
	return out, nil
}

// --- WooCommerce Store API ---

type wooProduct struct {
	Name             string `json:"name"`
	Permalink        string `json:"permalink"`
	Description      string `json:"description"`
	ShortDescription string `json:"short_description"`
	Categories       []struct {
		Name string `json:"name"`
	} `json:"categories"`
	Attributes []struct {
		Name  string `json:"name"`
		Terms []struct {
			Name string `json:"name"`
		} `json:"terms"`
	} `json:"attributes"`
}

// DecodeWoo parses one Store API product page.
func DecodeWoo(body []byte) ([]Product, error) {
	var l []wooProduct
	if err := json.Unmarshal(body, &l); err != nil {
		return nil, fmt.Errorf("not a woocommerce product list: %w", err)
	}
	out := make([]Product, 0, len(l))
	for _, p := range l {
		var rows [][2]string
		for _, a := range p.Attributes {
			var vals []string
			for _, t := range a.Terms {
				vals = append(vals, t.Name)
			}
			if a.Name != "" && len(vals) > 0 {
				rows = append(rows, [2]string{a.Name, strings.Join(vals, ", ")})
			}
		}
		var cats []string
		for _, c := range p.Categories {
			cats = append(cats, c.Name)
		}
		name := html.UnescapeString(p.Name)
		out = append(out, Product{
			Name: name, URL: p.Permalink, Type: strings.Join(cats, " "),
			HTML: page(name, p.ShortDescription+p.Description, rows),
		})
	}
	return out, nil
}

// page renders a product as HTML: title, description, and the structured
// attributes as a two-column spec table the generic parser reads first.
func page(title, body string, rows [][2]string) string {
	t := html.EscapeString(title)
	var b strings.Builder
	b.WriteString("<html><head><title>" + t + "</title></head><body><h1>" + t + "</h1>")
	if len(rows) > 0 {
		b.WriteString("<table class=\"store-attributes\">")
		for _, r := range rows {
			b.WriteString("<tr><th>" + html.EscapeString(r[0]) + "</th><td>" + html.EscapeString(r[1]) + "</td></tr>")
		}
		b.WriteString("</table>")
	}
	b.WriteString(body)
	b.WriteString("</body></html>")
	return b.String()
}

// Parse runs a store product through the shared parser.
func (p Product) Parse(fetchedAt string, plat Platform) *model.Component {
	c := htmlparse.ParseHinted(p.HTML, p.URL, fetchedAt, "", "", "utf-8", p.Type)
	// shops resell partner brands ("Gemfan D63 props" on betafpv.com): the
	// maker is the shop's vendor field or the brand the title starts with.
	// The title wins over vendor: resellers put their own name in vendor.
	if br, ok := brands.ByName(p.Name); ok {
		c.Manufacturer = br.Name
	} else if br, ok := brands.ByName(p.Vendor); ok && !strings.EqualFold(br.Name, c.Manufacturer) {
		c.Manufacturer = br.Name
	}
	if categories.FromText(p.Name) == "" {
		if sc := brands.SingleCategory(c.Manufacturer); sc != "" {
			c.Category = sc
		}
	}
	c.Notes = append(c.Notes, "source: "+string(plat)+" store api")
	return c
}

// --- discovery + paging ---

func get(f *fetchx.Fetcher, u string) ([]byte, string, bool) {
	res, err := f.Do(u)
	if err != nil || res.Status != 200 {
		return nil, "", false
	}
	return res.Content, res.FetchedAt, true
}

// Detect finds which store API a site exposes. base is scheme://host.
func Detect(f *fetchx.Fetcher, base string) Platform {
	base = strings.TrimRight(base, "/")
	if b, _, ok := get(f, base+"/products.json?limit=1"); ok {
		if _, err := DecodeShopify(b, base); err == nil {
			return Shopify
		}
	}
	if b, _, ok := get(f, base+"/wp-json/wc/store/v1/products?per_page=1"); ok {
		if _, err := DecodeWoo(b); err == nil {
			return Woo
		}
	}
	return None
}

// Pages yields every product of the store, page by page, until the store runs
// out or max products are read (0 = no limit).
func Pages(f *fetchx.Fetcher, base string, plat Platform, max int, each func(Product, string)) (int, error) {
	base = strings.TrimRight(base, "/")
	n := 0
	for page := 1; page <= 200; page++ {
		var u string
		switch plat {
		case Shopify:
			u = fmt.Sprintf("%s/products.json?limit=250&page=%d", base, page)
		case Woo:
			u = fmt.Sprintf("%s/wp-json/wc/store/v1/products?per_page=100&page=%d", base, page)
		default:
			return 0, fmt.Errorf("no store api")
		}
		body, fetched, ok := get(f, u)
		if !ok {
			if page == 1 {
				return 0, fmt.Errorf("store api unavailable: %s", u)
			}
			break // woo answers 400 past the last page
		}
		var ps []Product
		var err error
		if plat == Shopify {
			ps, err = DecodeShopify(body, base)
		} else {
			ps, err = DecodeWoo(body)
		}
		if err != nil || len(ps) == 0 {
			break
		}
		for _, p := range ps {
			each(p, fetched)
			n++
			if max > 0 && n >= max {
				return n, nil
			}
		}
	}
	return n, nil
}

// Bases lists the hosts to try for a domain: the verified base URL first,
// then www and bare https hosts, then common shop subdomains.
func Bases(domain, verified string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return
		}
		k := u.Scheme + "://" + u.Host
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	if verified != "" {
		add(verified)
	}
	for _, p := range []string{"https://www.", "https://", "https://shop.", "https://store."} {
		add(p + domain)
	}
	return out
}

// NeedsPage reports whether a store-API record is too thin to stand alone and
// its product page should be read too. Shopify's products.json carries only
// the description; many themes render the real spec table from hidden product
// metafields into the HTML page (KDE Direct: 0 specs in the API, 23 on the page).
func NeedsPage(c *model.Component, minCanon int) bool {
	return c.Category == "" || canonCount(c) < minCanon
}

func canonCount(c *model.Component) int {
	seen := map[string]bool{}
	for _, p := range c.Params {
		if p.CanonKey != "" {
			seen[p.CanonKey] = true
		}
	}
	return len(seen)
}

// WithPage fetches the product page and merges it into c. The API record wins
// on every key it has; the page only fills what is missing. Both texts feed
// the revision hash, so a change on either side is a new revision.
func WithPage(f *fetchx.Fetcher, c *model.Component, p Product) (*model.Component, error) {
	res, err := f.Do(p.URL)
	if err != nil {
		return c, err
	}
	if res.Status != 200 {
		return c, fmt.Errorf("page status %d", res.Status)
	}
	page := htmlparse.ParseHinted(res.Text, p.URL, res.FetchedAt, "", "", res.Encoding, p.Type)
	return Merge(c, page), nil
}

// Merge adds the page's parameters that the API record lacks (pure, testable).
func Merge(c, page *model.Component) *model.Component {
	haveCanon, haveRaw := map[string]bool{}, map[string]bool{}
	for _, x := range c.Params {
		if x.CanonKey != "" {
			haveCanon[x.CanonKey] = true
		}
		haveRaw[strings.ToLower(strings.TrimSpace(x.RawKey))] = true
	}
	added := 0
	for _, x := range page.Params {
		raw := strings.ToLower(strings.TrimSpace(x.RawKey))
		if (x.CanonKey != "" && haveCanon[x.CanonKey]) || haveRaw[raw] {
			continue
		}
		c.Params = append(c.Params, x)
		haveRaw[raw] = true
		if x.CanonKey != "" {
			haveCanon[x.CanonKey] = true
		}
		added++
	}
	if c.Category == "" {
		c.Category = page.Category
		if c.Category == "" {
			c.Category = categories.Classify(haveCanon)
		}
	}
	sum := sha256.Sum256([]byte(c.RawHash + page.RawHash))
	c.RawHash = hex.EncodeToString(sum[:])
	c.Notes = append(c.Notes, fmt.Sprintf("+ product page: %d spec(s) added", added))
	return c
}
