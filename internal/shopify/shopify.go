// Package shopify reads products from Shopify stores through their public
// per-product JSON (/products/<handle>.json). Many FPV manufacturers (BetaFPV,
// GEPRC, Flywoo, iFlight's shop, ...) run on Shopify; the JSON gives the clean
// title, the description HTML that holds the spec list, and the shop's own
// product_type — far more reliable than scraping the themed storefront page,
// whose biggest table is often the shipping policy.
package shopify

import (
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"

	"bas-catalog/internal/fetchx"
	"bas-catalog/internal/htmlparse"
	"bas-catalog/internal/model"
)

var productPath = regexp.MustCompile(`^(?:/[a-z]{2}(?:-[a-z]{2})?)?(?:/collections/[^/]+)?/products/([^/?#.]+)/?$`)

// JSONURL returns the product-JSON URL for a Shopify product page URL.
func JSONURL(pageURL string) (string, bool) {
	u, err := url.Parse(pageURL)
	if err != nil || u.Host == "" {
		return "", false
	}
	m := productPath.FindStringSubmatch(strings.ToLower(u.Path))
	if m == nil {
		return "", false
	}
	return u.Scheme + "://" + u.Host + "/products/" + m[1] + ".json", true
}

type payload struct {
	Product struct {
		Title       string `json:"title"`
		BodyHTML    string `json:"body_html"`
		Vendor      string `json:"vendor"`
		ProductType string `json:"product_type"`
		Handle      string `json:"handle"`
	} `json:"product"`
}

// Decode turns a product-JSON body into a Component (pure, unit-testable).
func Decode(body []byte, pageURL, fetchedAt string) (*model.Component, error) {
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("not shopify product json: %w", err)
	}
	if p.Product.Title == "" {
		return nil, fmt.Errorf("not shopify product json: empty title")
	}
	t := html.EscapeString(p.Product.Title)
	doc := "<html><head><title>" + t + "</title></head><body><h1>" + t + "</h1>" +
		p.Product.BodyHTML + "</body></html>"
	comp := htmlparse.ParseHinted(doc, pageURL, fetchedAt, "", "", "utf-8", p.Product.ProductType)
	comp.Notes = append(comp.Notes, "source: shopify product json")
	return comp, nil
}

// Fetch fetches and decodes a product through its JSON endpoint.
func Fetch(f *fetchx.Fetcher, pageURL string) (*model.Component, error) {
	ju, ok := JSONURL(pageURL)
	if !ok {
		return nil, fmt.Errorf("not a shopify product url")
	}
	res, err := f.Do(ju)
	if err != nil {
		return nil, err
	}
	if res.Status != 200 {
		return nil, fmt.Errorf("status %d", res.Status)
	}
	canonical := strings.TrimSuffix(ju, ".json")
	return Decode(res.Content, canonical, res.FetchedAt)
}
