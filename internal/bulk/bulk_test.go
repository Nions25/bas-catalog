package bulk

import (
	"strings"
	"testing"

	"bas-catalog/internal/htmlparse"
)

func TestDecodeShopify(t *testing.T) {
	body := `{"products":[{"title":"XING2 2207 FPV Motor","handle":"xing2-2207","product_type":"Motor","vendor":"iFlight",
	 "body_html":"<ul><li>Stator: 22x07mm</li><li>Weight: 31.9g</li><li>Shaft: 5mm</li><li>Configuration: 12N14P</li></ul>",
	 "options":[{"name":"KV","values":["1855KV","2755KV"]},{"name":"Title","values":["Default Title"]}]}]}`
	ps, err := DecodeShopify([]byte(body), "https://shop.example.com/")
	if err != nil || len(ps) != 1 {
		t.Fatalf("decode: %v %d", err, len(ps))
	}
	p := ps[0]
	if p.URL != "https://shop.example.com/products/xing2-2207" {
		t.Errorf("url %s", p.URL)
	}
	if !strings.Contains(p.HTML, "<th>KV</th><td>1855KV, 2755KV</td>") || strings.Contains(p.HTML, "Default Title") {
		t.Errorf("options table wrong: %s", p.HTML)
	}
	c := p.Parse("2026-12-17T00:00:00Z", Shopify)
	if c.Category != "motor" {
		t.Errorf("category %q", c.Category)
	}
	keys := map[string]bool{}
	for _, x := range c.Params {
		keys[x.CanonKey] = true
	}
	for _, k := range []string{"kv", "weight", "shaft"} {
		if !keys[k] {
			t.Errorf("missing %s in %v", k, keys)
		}
	}
}

func TestDecodeWoo(t *testing.T) {
	body := `[{"name":"F405 Flight Controller &amp; 40A ESC","permalink":"https://x.com/product/f405/",
	 "description":"<p>Great FC</p>","categories":[{"name":"Flight Controllers"}],
	 "attributes":[{"name":"MCU","terms":[{"name":"STM32F405"}]},{"name":"Input voltage","terms":[{"name":"3-6S"}]},
	 {"name":"Gyro","terms":[{"name":"ICM42688"}]}]}]`
	ps, err := DecodeWoo([]byte(body))
	if err != nil || len(ps) != 1 {
		t.Fatalf("decode: %v", err)
	}
	if ps[0].Name != "F405 Flight Controller & 40A ESC" || ps[0].Type != "Flight Controllers" {
		t.Errorf("%+v", ps[0])
	}
	c := ps[0].Parse("2026-12-17T00:00:00Z", Woo)
	if c.Category != "fc" {
		t.Errorf("category %q", c.Category)
	}
}

func TestBases(t *testing.T) {
	b := Bases("tmotor.com", "https://store.tmotor.com/")
	if b[0] != "https://store.tmotor.com" || b[1] != "https://www.tmotor.com" || len(b) != 4 {
		t.Errorf("%v", b)
	}
}

func TestMergePageFillsOnlyMissing(t *testing.T) {
	api := `{"products":[{"title":"KDE2315XF-965 Brushless Motor","handle":"kde2315xf-965","body_html":"<p>Designed in the USA.</p><ul><li>Weight: 70 g</li></ul>"}]}`
	ps, _ := DecodeShopify([]byte(api), "https://www.kdedirect.com")
	c := ps[0].Parse("t", Shopify)
	if !NeedsPage(c, 5) {
		t.Fatalf("thin record should need its page")
	}
	pageHTML := `<html><head><title>KDE2315XF-965</title></head><body><table>
	<tr><td>Kv (Motor Velocity Constant)</td><td>965 RPM/V</td></tr>
	<tr><td>Maximum Continuous Current</td><td>26 A</td></tr>
	<tr><td>Maximum Continuous Power</td><td>385 W</td></tr>
	<tr><td>Weight</td><td>999 g</td></tr>
	<tr><td>Shaft Diameter</td><td>4 mm</td></tr></table></body></html>`
	page := htmlparse.ParseHinted(pageHTML, ps[0].URL, "t", "", "", "utf-8", "")
	before := c.RawHash
	m := Merge(c, page)
	got := map[string]string{}
	for _, x := range m.Params {
		if x.CanonKey != "" {
			got[x.CanonKey] = x.ValueText
		}
	}
	for _, k := range []string{"kv", "current", "power", "shaft"} {
		if got[k] == "" {
			t.Errorf("page spec %s not merged: %v", k, got)
		}
	}
	if !strings.HasPrefix(got["weight"], "70") {
		t.Errorf("API value must win, weight = %q", got["weight"])
	}
	if m.RawHash == before {
		t.Errorf("revision hash must change when page data is merged")
	}
}
