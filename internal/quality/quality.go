// Package quality is the relevance gate: it decides whether a parsed page is a
// real drone component worth putting in the catalog, or noise (a nav page, a
// "Products" listing, an unrelated factory's boilerplate). One profiled drone
// brand beats a thousand random pages — the gate keeps the catalog trustworthy.
package quality

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"bas-catalog/internal/categories"
)

// MinCanon is the minimum number of mapped (canonical) specs a component needs.
const MinCanon = 2

// generic names are listing/nav page titles, not product names.
var generic = []string{
	"unnamed", "unparsable", "products", "our products", "product", "product center", "product list",
	"products list", "all products", "home", "homepage", "about us", "contact",
	"contact us", "news", "solutions", "download", "downloads", "catalog",
	"产品中心", "产品展示", "产品列表", "产品", "首页", "关于我们", "联系我们", "新闻中心",
	"解决方案", "下载中心", "products & solutions", "product categories",
}

// GenericName reports whether a name is a listing/nav title rather than a model.
func GenericName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	n = strings.Trim(n, " -–—|_:·")
	if n == "" {
		return true
	}
	for _, g := range generic {
		if n == g {
			return true
		}
	}
	// "Something - Products", "Products | Company" style titles
	for _, sep := range []string{" - ", " | ", "|", " – ", "_"} {
		if parts := strings.Split(n, sep); len(parts) > 1 {
			for _, g := range generic {
				if strings.TrimSpace(parts[0]) == g {
					return true
				}
			}
		}
	}
	// SEO keyword-stuffed titles: very long with many separators
	if utf8.RuneCountInString(n) > 60 && strings.Count(n, "|")+strings.Count(n, " - ")+strings.Count(n, "_") >= 3 {
		return true
	}
	return false
}

// Verdict is the gate's decision with a human-readable reason.
type Verdict struct {
	OK     bool
	Reason string
}

// Assess decides whether a component belongs in the catalog.
// canonCount is the number of specs mapped to canonical keys.
func Assess(name, category string, canonCount int) Verdict {
	if categories.Accessory(name) {
		return Verdict{false, "аксессуар, не компонент"}
	}
	// "ready-to-fly aircraft" must be confirmed by the title, not by spec keys
	if category == "drone" && categories.FromText(name) == "" && !categories.DroneWord(name) {
		return Verdict{false, "не похоже на готовый БПЛА"}
	}
	if categories.GroundOrWater(name) {
		return Verdict{false, "не для БАС (авто/водные модели)"}
	}
	if strings.TrimSpace(name) == "" {
		return Verdict{false, "нет названия"}
	}
	if GenericName(name) {
		return Verdict{false, "служебная страница (не товар): " + trim(name, 40)}
	}
	if ArticleTitle(name) {
		return Verdict{false, "статья/блог (не карточка товара): " + trim(name, 40)}
	}
	if ServiceItem(name) {
		return Verdict{false, "услуга/счёт магазина (не компонент): " + trim(name, 40)}
	}
	if _, ok := categories.All[category]; !ok {
		return Verdict{false, "не дрон-категория"}
	}
	if canonCount < MinCanon {
		return Verdict{false, "мало распознанных характеристик"}
	}
	return Verdict{true, ""}
}

func trim(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// articleStart/articleWord catch blog posts and guides that carry a spec table
// ("Why Choose the GEMFAN 5129 ... ?", "How to Choose an 11-Inch Propeller").
var (
	articleStart = regexp.MustCompile(`(?i)^(how|why|what|which|when|choosing|choose|top \d+|best|the best|guide|a guide|introducing|review|news|understanding|everything|tips)\s`)
	articleWord  = regexp.MustCompile(`(?i)\b(how to|vs\.?|versus|review:?|reviewed|a closer look|guide to|explained|deserves attention|for beginners|step by step|championship|announces|launch(es|ed)?)\b|如何|怎么|为什么|指南|新闻`)
)

// serviceItem catches shop line items that are not hardware: repair invoices,
// gift cards, shipping and insurance fees, deposits, labour.
var serviceItem = regexp.MustCompile(`(?i)^(repair invoice|invoice|order\s*#|gift ?card|e-?gift|shipping (fee|cost|insurance)|shipping protection|route (package )?protection|insurance|extra fee|service fee|payment (link|difference)|price difference|deposit|custom payment|repair service|labou?r|build service|tuning service|warranty)\b|^(维修|运费|补差价|定金)`)

// ServiceItem reports whether a name is a shop service line, not a product.
func ServiceItem(name string) bool {
	return serviceItem.MatchString(strings.TrimSpace(name))
}

// ArticleTitle reports whether a name reads like an article, not a product.
func ArticleTitle(name string) bool {
	n := strings.TrimSpace(name)
	if strings.ContainsAny(n, "?？") || articleStart.MatchString(n) || articleWord.MatchString(n) {
		return true
	}
	// marketplace-style keyword titles are long but still name a product
	return utf8.RuneCountInString(n) > 110 && categories.FromText(n) == ""
}

// AssessSite is Assess plus a source-trust rule. On a known drone brand's site
// (curated directory, a per-site profile) the category may come from spec keys.
// On any other site a stray key ("module" -> GPS on a CCTV encoder) is not
// enough: the product title itself must name a drone component.
func AssessSite(name, category string, canonCount int, trustedSite bool) Verdict {
	v := Assess(name, category, canonCount)
	if !v.OK || trustedSite {
		return v
	}
	if categories.FromText(name) == "" {
		return Verdict{false, "не дрон-бренд и в названии нет дрон-компонента"}
	}
	return v
}
