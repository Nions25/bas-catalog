// Package dedup finds catalog records that describe the same piece of
// hardware: the same model listed by its maker and by shops, under a
// slightly different title or a different "manufacturer" (the shop's name).
//
// Two records are the same model when they are in one category, carry the
// same model codes in their titles (MN501-S, KV300, F405, 1300mAh …) and no
// shared numeric spec contradicts. Across manufacturers the bar is higher:
// one title must name the other's brand, or at least three numeric specs
// must agree.
package dedup

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"bas-catalog/internal/compat"
)

// Item is one live catalog record.
type Item struct {
	ID                int64
	Slug, Name, Maker string
	Brand             string // the real manufacturer, "" when unknown
	Category, URL     string
	Specs             map[string]compat.CanonParam
	Canon, Revs       int
	FromMaker         bool // product page is on the maker's own site
}

// Group is a set of records judged to be one model; Keep is the record to
// keep (index into Members), the rest are duplicates.
type Group struct {
	Members []int // indices into the input
	Keep    int   // index into the input
	Why     string
}

var noise = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`new newest latest original genuine official authentic hot sale sales free shipping
for with and the a an of in on to by from fits fit compatible
rc fpv drone drones quad quadcopter multirotor multicopter uav uas racing racer freestyle cinewhoop whoop toothpick long range lr
pcs pc piece pieces set sets pack packs pair pairs lot 1pcs 2pcs 3pcs 4pcs 5pcs 6pcs 8pcs 10pcs 1pc 2pc 4pc 1x 2x 4x
version edition upgraded upgrade model parts part accessory accessories spare spares replacement diy kit kits
black red blue green orange white grey gray yellow purple pink silver gold golden transparent clear titanium color colour colors colours
cw ccw props
无人机 穿越机 航模 配件 正品 新款 原装 现货 包邮 一个 一对 一套 黑色 红色 蓝色 白色`) {
		noise[w] = true
	}
}

var splitRe = regexp.MustCompile(`[^\p{L}\p{N}.]+`)

// unitJoin glues a number to the unit that follows it: "1750 kv" → "1750kv".
var unitJoin = regexp.MustCompile(`(?i)\b(\d+(?:\.\d+)?)\s+(kv|mah|ah|s|v|a|mm|g|kg|w|mw|inch|in|ghz|mhz|ch|t|x)\b`)

var (
	digitDash = regexp.MustCompile(`(\d)-(\d)`)
	kvFirst   = regexp.MustCompile(`\bkv(\d+)\b`)
)

// tokens returns the significant lower-case words of a title, with the
// record's own brand words removed.
func tokens(name, maker string) []string {
	s := strings.ToLower(name)
	s = digitDash.ReplaceAllString(s, "$1 $2") // 2207-1750kv: two codes
	s = strings.ReplaceAll(s, "-", "")         // mn501-s: one code
	s = unitJoin.ReplaceAllString(s, "$1$2")
	s = kvFirst.ReplaceAllString(s, "${1}kv") // kv300 = 300kv
	brand := map[string]bool{}
	for _, w := range splitRe.Split(strings.ToLower(strings.ReplaceAll(maker, "-", "")), -1) {
		if len([]rune(w)) >= 2 {
			brand[w] = true
		}
	}
	var out []string
	for _, w := range splitRe.Split(s, -1) {
		w = strings.Trim(w, ".")
		if w == "" || noise[w] || brand[w] {
			continue
		}
		out = append(out, w)
	}
	return out
}

// variant words name a different edition of a model: they must match.
var variantSet = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`pro plus max ndaa shorty waterproof helical rover ultralight vtol fixedwing cruise surface marine heli bldc foc dji apc sf mmcx ufl ipex sma rpsma mini micro nano lite light evo mega super ultra hd se ii iii iv mk2 mkii mk3 mkiii mark hall air sport race racing2 x2 xl xs l s2 combo bundle vrx vtx rx tx
bnf pnp rtf arf frame only standalone module receiver transmitter
tamiya deans tplug xt30 xt60 xt90 xt150 ec3 ec5 ec8 as150 as150u jst ph2.0 bt2.0 gnb27 xh
slim saddle long short stick nunchuck hardcase softcase square round
dual single twin quad hex octo analog digital
whoop toothpick cinematic`) {
		variantSet[w] = true
	}
}

func variants(toks []string) string {
	var vs []string
	seen := map[string]bool{}
	for _, t := range toks {
		if variantSet[t] && !seen[t] {
			seen[t] = true
			vs = append(vs, t)
		}
	}
	sort.Strings(vs)
	return strings.Join(vs, " ")
}

func hasDigit(s string) bool {
	for _, r := range s {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// codes are the tokens that carry a model number.
func codes(toks []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range toks {
		if hasDigit(t) && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// distinctive: at least one code that is a real model number, not just a
// size or cell count shared by many products ("6s", "5inch", "30x30").
var genericCode = regexp.MustCompile(`^(\d{1,2}s\d?p?|\d+(\.\d+)?(inch|in|mm|cm|m|g|kg|v|a|w|mw|ch|t|ghz|mhz|mah|ah|wh|c|kv|dbi|km|l)|\d+(\.\d+)?x\d+(\.\d+)?(x\d+)?|v\d+(\.\d+)?|\d|mk\d|\d+(\.\d+)?|\d+cw|\d+ccw|[fhg]\d{3}|at32f\d+|stm32\w*|esp32\w*)$`) // MCU names are shared by many boards

func distinctive(cs []string) bool {
	for _, c := range cs {
		if !genericCode.MatchString(c) && !variantSet[c] { // a plug (xt60) is no model number
			return true
		}
	}
	return false
}

func jaccard(a, b []string) float64 {
	sa := map[string]bool{}
	for _, x := range a {
		sa[x] = true
	}
	sb := map[string]bool{}
	for _, x := range b {
		sb[x] = true
	}
	inter := 0
	for x := range sa {
		if sb[x] {
			inter++
		}
	}
	union := len(sa) + len(sb) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func near(a, b float64) bool {
	if a == b {
		return true
	}
	d := math.Abs(a - b)
	m := math.Max(math.Abs(a), math.Abs(b))
	return d <= 0.06*m || d < 1e-9
}

// compare counts numeric specs that agree and that contradict.
func compare(a, b map[string]compat.CanonParam) (agree, conflict int) {
	for k, pa := range a {
		pb, ok := b[k]
		if !ok || pa.Low == nil || pb.Low == nil {
			continue
		}
		ha, hb := *pa.Low, *pb.Low
		if pa.High != nil {
			ha = *pa.High
		}
		if pb.High != nil {
			hb = *pb.High
		}
		if near(*pa.Low, *pb.Low) && near(ha, hb) {
			agree++
			continue
		}
		// a range on one side that contains the other's single value is no conflict
		if (pa.High != nil && *pb.Low >= *pa.Low && hb <= ha) || (pb.High != nil && *pa.Low >= *pb.Low && ha <= hb) {
			continue
		}
		conflict++
	}
	return
}

func mentions(name, maker string) bool {
	m := strings.ToLower(strings.TrimSpace(maker))
	if len([]rune(m)) < 3 {
		return false
	}
	n := strings.ToLower(name)
	if strings.Contains(n, m) {
		return true
	}
	return strings.Contains(strings.ReplaceAll(n, "-", ""), strings.ReplaceAll(strings.ReplaceAll(m, "-", ""), " ", ""))
}

func sameMaker(a, b string) bool {
	norm := func(s string) string {
		return strings.ToLower(strings.Join(strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), ""))
	}
	return norm(a) == norm(b)
}

// Same reports whether two records are one model, and why.
func Same(a, b Item) (bool, string) {
	if a.Category != b.Category || a.Category == "" {
		return false, ""
	}
	ta, tb := tokens(a.Name, a.Maker), tokens(b.Name, b.Maker)
	if sameMaker(a.Maker, b.Maker) {
		// strip the other brand's words too (resold titles carry both)
	} else {
		ta, tb = tokens(a.Name, a.Maker+" "+b.Maker), tokens(b.Name, b.Maker+" "+a.Maker)
	}
	ca, cb := codes(ta), codes(tb)
	if len(ca) == 0 || strings.Join(ca, " ") != strings.Join(cb, " ") {
		return false, ""
	}
	if variants(ta) != variants(tb) {
		return false, "" // Nano vs Micro, Deans vs XT60, Slim vs Saddle
	}
	agree, conflict := compare(a.Specs, b.Specs)
	if conflict > 0 {
		return false, ""
	}
	sim := jaccard(ta, tb)
	soft := softDiff(ta, tb, a.Maker+" "+b.Maker)
	if sameMaker(a.Maker, b.Maker) {
		switch {
		case sim >= 0.999:
			return true, "одинаковое название у одного производителя"
		case soft && (distinctive(ca) || agree >= 1):
			return true, "названия отличаются только цветом, комплектом или словами магазина"
		}
		return false, ""
	}
	// different "manufacturers": usually a shop reselling a brand
	if !distinctive(ca) {
		// only sizes and ratings in common ("2200mAh 4S 30C"): two brands make
		// such packs, so the titles themselves must be the same
		if sim >= 0.999 && agree >= 1 {
			return true, "то же название у магазина и бренда"
		}
		return false, ""
	}
	if soft {
		if mentions(a.Name, b.Maker) || mentions(b.Name, a.Maker) {
			return true, "магазин перепродаёт модель бренда"
		}
		return true, "тот же модельный код и то же название у разных продавцов"
	}
	return false, ""
}

// softWords may differ between two listings of one model: colours (already
// dropped as noise), sale labels, generic product nouns, materials, packaging.
var softWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`blowout flash sale clearance deal discount promo special limited standard version edition series
brushless motor motors battery batteries lipo lihv liion li ion polymer prop propeller propellers blade blades
camera cam module controller radio frame kit airplane plane wing flying set plug pack packs warehouse uk us eu de
pick your choose option options w without antenna antennas poly carbonate pc durable crashalot
receiver gps unit system board agricultural agri industrial cinema motion`) {
		softWords[w] = true
	}
}

// softDiff: every word that only one title has is a soft word, or a brand
// word glued to something ("caddxfpv", "betafpv").
func softDiff(ta, tb []string, makers string) bool {
	in := func(xs []string) map[string]bool {
		m := map[string]bool{}
		for _, x := range xs {
			m[x] = true
		}
		return m
	}
	sa, sb := in(ta), in(tb)
	var brands []string
	for _, w := range splitRe.Split(strings.ToLower(strings.ReplaceAll(makers, "-", "")), -1) {
		if len([]rune(w)) >= 3 {
			brands = append(brands, w)
		}
	}
	ok := func(w string) bool {
		if softWords[w] {
			return true
		}
		for _, b := range brands {
			if strings.Contains(w, b) {
				return true
			}
		}
		return false
	}
	for w := range sa {
		if !sb[w] && !ok(w) {
			return false
		}
	}
	for w := range sb {
		if !sa[w] && !ok(w) {
			return false
		}
	}
	return true
}

// Find groups duplicates in two passes: nearly identical titles first, then
// one brand model described differently by different shops (model.go).
func Find(items []Item) []Group {
	first := findTitles(items)
	dropped := map[int]bool{}
	byKeep := map[int]int{}
	for n, g := range first {
		byKeep[g.Keep] = n
		for _, i := range g.Members {
			if i != g.Keep {
				dropped[i] = true
			}
		}
	}
	var live []int
	for i := range items {
		if !dropped[i] {
			live = append(live, i)
		}
	}
	absorbed := map[int]bool{}
	var out []Group
	for _, g := range findModels(items, live) {
		for _, i := range append([]int(nil), g.Members...) {
			if n, ok := byKeep[i]; ok { // a first-pass group joins as a whole
				absorbed[n] = true
				for _, m := range first[n].Members {
					if m != i {
						g.Members = append(g.Members, m)
					}
				}
			}
		}
		out = append(out, g)
	}
	for n, g := range first {
		if !absorbed[n] {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return items[out[i].Keep].ID < items[out[j].Keep].ID })
	return out
}

// findTitles is the first pass. Candidates are bucketed by category and model codes
// (with every brand's words removed), then confirmed pairwise with Same.
func findTitles(items []Item) []Group {
	buckets := map[string][]int{}
	for i, it := range items {
		if it.Category == "" {
			continue
		}
		cs := codes(tokens(it.Name, it.Maker))
		if len(cs) == 0 {
			continue
		}
		key := it.Category + "|" + strings.Join(cs, " ")
		buckets[key] = append(buckets[key], i)
	}
	// union-find over confirmed pairs
	parent := make([]int, len(items))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	why := map[int]string{}
	keys := make([]string, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b := buckets[k]
		if len(b) < 2 || len(b) > 60 {
			continue // a huge bucket is a generic code, not one model
		}
		for x := 0; x < len(b); x++ {
			for y := x + 1; y < len(b); y++ {
				i, j := b[x], b[y]
				if ok, w := Same(items[i], items[j]); ok {
					ri, rj := find(i), find(j)
					if ri != rj {
						parent[rj] = ri
						if why[ri] == "" {
							why[ri] = w
						}
					}
				}
			}
		}
	}
	members := map[int][]int{}
	for i := range items {
		r := find(i)
		members[r] = append(members[r], i)
	}
	var out []Group
	for r, ms := range members {
		if len(ms) < 2 {
			continue
		}
		// members of a group must not contradict each other pairwise either
		if !consistent(items, ms) {
			continue
		}
		g := Group{Members: ms, Keep: best(items, ms), Why: why[r]}
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return items[out[i].Keep].ID < items[out[j].Keep].ID })
	return out
}

func consistent(items []Item, ms []int) bool {
	for x := 0; x < len(ms); x++ {
		for y := x + 1; y < len(ms); y++ {
			if _, c := compare(items[ms[x]].Specs, items[ms[y]].Specs); c > 0 {
				return false
			}
		}
	}
	return true
}

// best: the maker's own page first, then the richest record, then the oldest.
func best(items []Item, ms []int) int {
	b := ms[0]
	for _, i := range ms[1:] {
		x, y := items[i], items[b]
		switch {
		case x.FromMaker != y.FromMaker:
			if x.FromMaker {
				b = i
			}
		case x.Canon != y.Canon:
			if x.Canon > y.Canon {
				b = i
			}
		case x.Revs != y.Revs:
			if x.Revs > y.Revs {
				b = i
			}
		case x.ID < y.ID:
			b = i
		}
	}
	return b
}
