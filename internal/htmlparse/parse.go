// Package htmlparse extracts spec key/value pairs from a product page and builds
// a canonical Component. Structural extraction is language-agnostic; the Chinese
// smarts live in normalize/terms.
package htmlparse

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/html"

	"bas-catalog/internal/brands"
	"bas-catalog/internal/categories"
	"bas-catalog/internal/enrich"
	"bas-catalog/internal/model"
	"bas-catalog/internal/normalize"
	"bas-catalog/internal/profiles"
)

type kv struct{ K, V string }

var lineKV = regexp.MustCompile(`^(.{1,30}?)\s*[:：]\s*(.+)$`)
var wsRe = regexp.MustCompile(`\s+`)

func findAll(n *html.Node, tag string) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		if x.Type == html.ElementNode && x.Data == tag {
			out = append(out, x)
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return out
}

// ownRows returns a table's own <tr> rows, not those of nested tables (nested
// layouts otherwise merge into a false superset table).
func ownRows(table *html.Node) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n != table && n.Type == html.ElementNode && n.Data == "table" {
			return // don't descend into a nested table
		}
		if n.Type == html.ElementNode && n.Data == "tr" {
			out = append(out, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(table)
	return out
}

func cellsInOrder(tr *html.Node) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		if x.Type == html.ElementNode && (x.Data == "td" || x.Data == "th") {
			out = append(out, x)
			return
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(tr)
	return out
}

func textOf(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
			b.WriteByte(' ')
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.TrimSpace(wsRe.ReplaceAllString(b.String(), " "))
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func extractJSONLD(root *html.Node) []kv {
	var out []kv
	var collect func(any) // flatten PropertyValue lists (possibly nested arrays)
	collect = func(v any) {
		switch t := v.(type) {
		case []any:
			for _, e := range t {
				collect(e)
			}
		case map[string]any:
			name, _ := t["name"].(string)
			if val, ok := t["value"]; ok && name != "" {
				out = append(out, kv{name, strings.TrimSpace(toStr(val))})
			}
		}
	}
	var find func(any) // find additionalProperty anywhere (incl. @graph nesting)
	find = func(v any) {
		switch t := v.(type) {
		case []any:
			for _, e := range t {
				find(e)
			}
		case map[string]any:
			if ap, ok := t["additionalProperty"]; ok {
				collect(ap)
			}
			for _, e := range t {
				find(e)
			}
		}
	}
	for _, s := range findAll(root, "script") {
		if !strings.EqualFold(attr(s, "type"), "application/ld+json") || s.FirstChild == nil {
			continue
		}
		var data any
		if err := json.Unmarshal([]byte(s.FirstChild.Data), &data); err != nil {
			continue
		}
		find(data)
	}
	return out
}

func toStr(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "yes"
		}
		return "no"
	default:
		return ""
	}
}

// ExtractPairs collects spec pairs from tables, definition lists, "k: v" lines,
// and JSON-LD, de-duplicated on the normalized key.
func ExtractPairs(root *html.Node) []kv {
	pairs := extractJSONLD(root)

	for _, table := range findAll(root, "table") {
		for _, tr := range ownRows(table) {
			cells := cellsInOrder(tr)
			var texts []string
			for _, c := range cells {
				texts = append(texts, textOf(c))
			}
			if len(texts) < 2 {
				continue
			}
			// First cell is the label; the rest are value columns (a spec
			// matrix: one parameter, several product variants). Take the first
			// value column — ParseValue reads the leading number anyway.
			k, v := texts[0], texts[1]
			if k != "" && v != "" && len([]rune(k)) <= 40 {
				pairs = append(pairs, kv{k, v})
			}
		}
	}

	for _, dl := range findAll(root, "dl") {
		dts, dds := findAll(dl, "dt"), findAll(dl, "dd")
		for i := 0; i < len(dts) && i < len(dds); i++ {
			k, v := textOf(dts[i]), textOf(dds[i])
			if k != "" && v != "" {
				pairs = append(pairs, kv{k, v})
			}
		}
	}

	pairs = dropJunk(pairs)

	// "key: value" lines are a fallback only — they also catch navigation, so
	// use them only when tables/lists produced little.
	if len(pairs) < 3 {
		for _, tag := range []string{"li", "p"} {
			for _, el := range findAll(root, tag) {
				if m := lineKV.FindStringSubmatch(textOf(el)); m != nil {
					k, v := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
					if k != "" && v != "" && len([]rune(v)) <= 80 {
						pairs = append(pairs, kv{k, v})
					}
				}
			}
		}
		pairs = append(pairs, brPairs(root)...)
		pairs = dropJunk(pairs)
	}

	seen := map[string]bool{}
	var out []kv
	for _, p := range pairs {
		nk := strings.ToLower(normalize.NormalizeKey(p.K))
		if nk != "" && !seen[nk] {
			seen[nk] = true
			out = append(out, p)
		}
	}
	return out
}

// allLabels gathers every candidate label on the page (table first cells, dl
// terms, "key: value" line keys) for profile category hints — independent of
// what the profile actually extracts as parameters.
func allLabels(root *html.Node) []string {
	var out []string
	for _, table := range findAll(root, "table") {
		for _, tr := range ownRows(table) {
			if cs := cellsInOrder(tr); len(cs) >= 1 {
				out = append(out, textOf(cs[0]))
			}
		}
	}
	for _, dt := range findAll(root, "dt") {
		out = append(out, textOf(dt))
	}
	for _, tag := range []string{"li", "p"} {
		for _, el := range findAll(root, tag) {
			if m := lineKV.FindStringSubmatch(textOf(el)); m != nil {
				out = append(out, strings.TrimSpace(m[1]))
			}
		}
	}
	for _, p := range extractJSONLD(root) {
		out = append(out, p.K)
	}
	return out
}

// extractProfiled returns pairs only from tables the profile recognizes as spec
// tables (>= MinHits rows whose first cell maps to a canon key), killing the
// nav/variant-table noise that trips the generic extractor.
func extractProfiled(root *html.Node, p *profiles.Profile) []kv {
	seen := map[string]bool{}
	var out []kv
	add := func(label, val string) {
		if p.Resolve(label) == "" { // profiled sites keep ONLY labels they know
			return
		}
		nk := strings.ToLower(normalize.NormalizeKey(label))
		if label != "" && val != "" && nk != "" && !seen[nk] {
			seen[nk] = true
			out = append(out, kv{label, val})
		}
	}

	// 1) best spec table by recognized-label hits (own rows only), then keep
	// only the rows the profile knows — kills pinout/variant/test-data noise.
	var bestRows [][]string
	bestHits := 0
	for _, table := range findAll(root, "table") {
		var rows [][]string
		hits := 0
		for _, tr := range ownRows(table) {
			var texts []string
			for _, c := range cellsInOrder(tr) {
				texts = append(texts, textOf(c))
			}
			if len(texts) >= 2 {
				rows = append(rows, texts)
				if p.Resolve(texts[0]) != "" {
					hits++
				}
			}
		}
		if hits > bestHits {
			bestHits, bestRows = hits, rows
		}
	}
	if bestHits >= p.MinHits {
		for _, r := range bestRows {
			add(r[0], r[1])
		}
		return out
	}

	// 2) fallback for sites whose specs are JSON-LD, definition lists, or
	// "key: value" lines rather than a spec table.
	for _, p := range extractJSONLD(root) {
		add(p.K, p.V)
	}
	for _, dl := range findAll(root, "dl") {
		dts, dds := findAll(dl, "dt"), findAll(dl, "dd")
		for i := 0; i < len(dts) && i < len(dds); i++ {
			add(textOf(dts[i]), textOf(dds[i]))
		}
	}
	for _, tag := range []string{"li", "p"} {
		for _, el := range findAll(root, tag) {
			if m := lineKV.FindStringSubmatch(textOf(el)); m != nil {
				add(strings.TrimSpace(m[1]), strings.TrimSpace(m[2]))
			}
		}
	}
	return out
}

// brPairs reads "KV: 1750<br>Weight: 33g<br>…" blocks, the usual way a shop
// types specs into a description field. One stray line is not a spec block.
func brPairs(root *html.Node) []kv {
	var out []kv
	for _, tag := range []string{"p", "div", "li", "td"} {
		for _, el := range findAll(root, tag) {
			var lines []string
			var cur strings.Builder
			brs := 0
			for c := el.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode && c.Data == "br" {
					brs++
					lines = append(lines, cur.String())
					cur.Reset()
					continue
				}
				if c.Type == html.TextNode {
					cur.WriteString(c.Data)
				} else if c.Type == html.ElementNode && c.Data != "script" && c.Data != "style" {
					cur.WriteString(textOf(c))
				}
			}
			if brs == 0 {
				continue
			}
			lines = append(lines, cur.String())
			var block []kv
			for _, l := range lines {
				l = strings.TrimLeft(strings.Join(strings.Fields(l), " "), "-–—•·*● ")
				if m := lineKV.FindStringSubmatch(l); m != nil {
					k, v := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
					if k != "" && v != "" && len([]rune(k)) <= 40 && len([]rune(v)) <= 80 {
						block = append(block, kv{k, v})
					}
				}
			}
			if len(block) >= 2 {
				out = append(out, block...)
			}
		}
	}
	return out
}

// productName is the page's h1, unless no h1 has anything to do with the page
// title: some shop themes put h1 on their "About us" footer blocks, and then
// the title the shop gives to search engines is the product name.
func productName(root *html.Node) string {
	og := ""
	for _, m := range findAll(root, "meta") {
		if strings.EqualFold(attr(m, "property"), "og:title") && og == "" {
			og = strings.TrimSpace(attr(m, "content"))
		}
	}
	if h1s := findAll(root, "h1"); og != "" && len(h1s) > 1 {
		for _, n := range h1s {
			if t := textOf(n); t != "" && sharesWord(t, og) {
				return t
			}
		}
		for _, sep := range []string{" | ", " – ", " — ", " - "} {
			if i := strings.LastIndex(og, sep); i > 0 {
				return strings.TrimSpace(og[:i]) // drop the shop's name
			}
		}
		return og
	}
	for _, tag := range []string{"h1", "title"} {
		for _, n := range findAll(root, tag) {
			if t := textOf(n); t != "" {
				return t
			}
		}
	}
	for _, m := range findAll(root, "meta") {
		if strings.EqualFold(attr(m, "property"), "og:title") && attr(m, "content") != "" {
			return strings.TrimSpace(attr(m, "content"))
		}
	}
	return ""
}

// sharesWord reports whether two titles have a word of three or more letters
// (or a model number) in common.
func sharesWord(a, b string) bool {
	words := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) {
			if len([]rune(w)) >= 3 {
				m[w] = true
			}
		}
		return m
	}
	wb := words(b)
	if len(wb) == 0 {
		return true
	}
	for w := range words(a) {
		if wb[w] {
			return true
		}
	}
	return false
}

func langOf(root *html.Node, text string) string {
	for _, h := range findAll(root, "html") {
		if l := attr(h, "lang"); l != "" {
			return strings.ToLower(strings.SplitN(l, "-", 2)[0])
		}
	}
	cjk := 0
	for i, r := range text {
		if i > 4000 {
			break
		}
		if r >= 0x4e00 && r <= 0x9fff {
			cjk++
		}
	}
	if cjk > 20 {
		return "zh"
	}
	return "en"
}

func manufacturerFromURL(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(p.Host), "www.")
	if host == "" {
		return ""
	}
	return strings.SplitN(host, ".", 2)[0]
}

// siteManufacturer maps a domain to a clean manufacturer name (one connector
// each). Category is intentionally NOT set here — it is classified from content.
func siteManufacturer(u string) string {
	host := strings.ToLower(hostOf(u))
	if br, ok := brands.ByDomain(host); ok {
		return br.Name
	}
	switch {
	case strings.Contains(host, "tmotor"):
		return "T-Motor"
	case strings.Contains(host, "hobbywing"):
		return "Hobbywing"
	}
	return ""
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return p.Host
}

// Parse builds a Component from decoded HTML text.
func Parse(text, srcURL, fetchedAt, manufacturer, category, encoding string) *model.Component {
	return ParseHinted(text, srcURL, fetchedAt, manufacturer, category, encoding, "")
}

// ParseHinted is Parse with extra category text (e.g. a shop's product_type).
func ParseHinted(text, srcURL, fetchedAt, manufacturer, category, encoding, categoryHint string) *model.Component {
	root, err := html.Parse(strings.NewReader(text))
	if err != nil {
		return &model.Component{Name: "unparsable", SourceURL: srcURL, FetchedAt: fetchedAt,
			Notes: []string{"HTML parse error: " + err.Error()}}
	}
	// Per-site profile: if one matches and finds its spec table, use it (clean
	// labels, right table); otherwise fall back to generic extraction. prof0
	// stays set for the whole domain (manufacturer + category hints) even when
	// extraction falls back.
	prof0 := profiles.For(srcURL)
	prof := prof0
	var pairs []kv
	if prof != nil {
		pairs = extractProfiled(root, prof)
	}
	if len(pairs) == 0 {
		pairs = ExtractPairs(root)
		prof = nil
	}

	// The manufacturer is a per-domain fact; the category must come from the
	// content, or a maker of both motors and ESCs would mislabel every page.
	if manufacturer == "" {
		if prof != nil {
			manufacturer = prof.Manufacturer
		}
		if manufacturer == "" {
			manufacturer = siteManufacturer(srcURL)
		}
	}

	raw := map[string]string{}
	var blobParts []string
	for _, p := range pairs {
		raw[p.K] = p.V
		blobParts = append(blobParts, strings.ToLower(normalize.NormalizeKey(p.K))+"="+p.V)
	}
	sort.Strings(blobParts)
	sum := sha256.Sum256([]byte(strings.Join(blobParts, "\n")))

	var params []model.Parameter
	keys := map[string]bool{}
	for _, p := range pairs {
		forced := ""
		if prof != nil {
			forced = prof.Resolve(p.K)
		}
		par := normalize.MakeParameterForced(p.K, p.V, srcURL, forced)
		params = append(params, par)
		if par.CanonKey != "" {
			keys[par.CanonKey] = true
		}
	}

	comp := &model.Component{
		Name:         orDefault(productName(root), "unnamed"),
		Manufacturer: orDefault(manufacturer, manufacturerFromURL(srcURL)),
		Category:     category,
		SourceURL:    srcURL,
		FetchedAt:    fetchedAt,
		Lang:         langOf(root, text),
		RawEncoding:  encoding,
		RawHash:      hex.EncodeToString(sum[:]),
		Params:       params,
		RawSpecs:     raw,
	}
	for _, p := range params {
		if p.CanonKey == "model" && p.ValueText != "" {
			comp.RevLabel = p.ValueText
			break
		}
	}
	if comp.Category == "" {
		// The product title is the most reliable category signal on real shops
		// ("F722 Flight Controller"); spec-key classification is the fallback.
		if c := categories.FromText(comp.Name, categoryHint); c != "" {
			comp.Category = c
		} else {
			comp.Category = categories.Classify(keys)
		}
	}
	// A profile's distinctive-label hint overrides content classification (e.g.
	// a propeller page whose "thrust" field would otherwise look like a motor).
	// It scans ALL page labels, not just the kept ones, since the distinctive
	// label may be one the profile does not extract as a parameter.
	if prof0 != nil && category == "" {
		if c := prof0.CategoryFromLabels(allLabels(root)); c != "" {
			comp.Category = c
		}
	}
	// Specs encoded in the model name ("MSC 17x5.8", "KV340", "6S 22000mAh"),
	// added only where the page is silent, marked as name-derived.
	extra, implied := enrich.FromName(comp.Name, comp.Category, srcURL, keys)
	comp.Params = append(comp.Params, extra...)
	if comp.Category == "" && implied != "" {
		comp.Category = implied
	}
	if comp.Category != "" {
		comp.Notes = append(comp.Notes, categories.Validate(comp.Category, keys)...)
	}
	if len(params) == 0 {
		comp.Notes = append(comp.Notes, "No spec pairs found — specs may be in an image or JS.")
	}
	return comp
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// FromPairs builds a Component from explicit key/value spec pairs (e.g. imported
// from another dataset), reusing normalization, classification and hashing.
func FromPairs(name, manufacturer, srcURL string, pairs [][2]string) *model.Component {
	raw := map[string]string{}
	var blob []string
	var params []model.Parameter
	keys := map[string]bool{}
	for _, kv := range pairs {
		raw[kv[0]] = kv[1]
		blob = append(blob, strings.ToLower(normalize.NormalizeKey(kv[0]))+"="+kv[1])
		p := normalize.MakeParameter(kv[0], kv[1], srcURL)
		params = append(params, p)
		if p.CanonKey != "" {
			keys[p.CanonKey] = true
		}
	}
	sort.Strings(blob)
	sum := sha256.Sum256([]byte(strings.Join(blob, "\n")))
	comp := &model.Component{
		Name:         orDefault(name, "unnamed"),
		Manufacturer: manufacturer,
		SourceURL:    srcURL,
		FetchedAt:    time.Now().UTC().Format(time.RFC3339),
		RawHash:      hex.EncodeToString(sum[:]),
		Params:       params,
		RawSpecs:     raw,
	}
	comp.Category = categories.Classify(keys)
	if comp.Category != "" {
		comp.Notes = append(comp.Notes, categories.Validate(comp.Category, keys)...)
	}
	return comp
}

// junkKey matches store/shipping/policy labels that are never product specs
// (e.g. a Shopify "Battery Type = International Expedited Shipping" table).
var junkKey = regexp.MustCompile(`(?i)(shipping|delivery|\bpayments?\b|\breturns?\b|refund|warranty|contained in|packed with|stand-alone|no batteries|\bsku\b|availability|in stock|\bquantity\b|\bprice\b|\bvendor\b|^tags?$|\bshare\b|\breviews?\b|\bratings?\b|coupon|\bcart\b|\border\b|\bcustomers?\b|\bled$|\bled \(|status led|e-?mail|\bphone\b|\baddress\b|copyright|运费|快递|付款|售后|退换|客服|价格|库存)`)

func dropJunk(pairs []kv) []kv {
	out := pairs[:0]
	for _, p := range pairs {
		if junkKey.MatchString(p.K) || junkKey.MatchString(p.V) && len([]rune(p.V)) > 25 {
			continue
		}
		out = append(out, p)
	}
	return out
}
