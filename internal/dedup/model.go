package dedup

import (
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"bas-catalog/internal/compat"
)

// Second pass: one brand model sold by many shops.
//
// Shops describe the same part in their own words and language ("T-Motor F55A
// Pro II 55A 3-6S AM32 4-in-1 ESC w/ BEC", "Regulator ESC T-Motor F55A ProII").
// Here a title is reduced to what identifies the model: the brand, the model
// words and codes, and the ratings (KV, capacity, cells, current, plug). Words
// used with many brands are descriptive by definition and are dropped, which
// works in any language. Ratings never merge when they differ.

type signature struct {
	brand string
	ident string              // sorted model words and codes
	parts []string            // the same, as a list
	dims  map[string][]string // rating → values named in the title
}

// commonWord: how many different brands a word must appear with to count as a
// description and not as a model name.
const commonWord = 8

// keepWords distinguish editions even though every brand uses them.
var keepWords = map[string]bool{}

// dropWords are category nouns the variant list would otherwise keep.
var dropWords = map[string]bool{}

func init() {
	for w := range variantSet {
		keepWords[w] = true
	}
	for _, w := range strings.Fields(`hv semi solid smart thin electric pusher slow reverse glow wood wooden beechwood carbon folding folded
sensored brushed helicopter graphene nimh lion liion life lifepo4 thermal starlight night dual diversity stack aio left right case
pwm can dronecan poe usb ethernet base rover kit v1 v2 v3 v4 v5 sub250 wide narrow lucid reinforced nylon glass
vista o3 o4 walksnail hdzero analogue gps elrs crossfire frsky dsmx sbus tbs`) {
		keepWords[w] = true
	}
	for _, w := range strings.Fields(`receiver transmitter module frame only standalone flight race racing mk w whoop toothpick cinematic kit tx rx
std standard power bldc esc bec ubec sbec opto fc vtx vrx speed control regulator regler silnik compass mosfet kombo`) {
		dropWords[w] = true
	}
	for _, w := range strings.Fields(`tamiya deans tplug xt30 xt60 xt60h xt90 xt90s xt150 ec3 ec5 ec8 as150 as150u jst ph2.0 bt2.0 gnb27 xh qs8 a30 trx`) {
		plugWords[w] = true
	}
}

var plugWords = map[string]bool{}

var (
	cellRange  = regexp.MustCompile(`(\d{1,2})s?\s*[-~–to]+\s*(\d{1,2})\s*s\b`)
	decComma   = regexp.MustCompile(`(\d),(\d{1,2})\b`)
	sizeJoin   = regexp.MustCompile(`(\d(?:\.\d+)?)\s*[x×*]\s*(\d)`)
	kvLabel    = regexp.MustCompile(`\bkv\s*[=:]?\s*(\d{2,5})\b`)
	fourInOne  = regexp.MustCompile(`\b4\s*-?\s*in\s*-?\s*1\b|\b4w1\b`)
	gluedPro   = regexp.MustCompile(`\b([a-z]\d{2,3}a)pro(ii|iii|iv|)\b`)
	gluedMark  = regexp.MustCompile(`\b(pro|max|plus)(ii|iii|iv)\b`)
	markWord   = regexp.MustCompile(`\b(?:mk|mark|v|ver|version)\s*\.?\s*(\d)\b`)
	quantity   = regexp.MustCompile(`^\d{1,2}(pcs?|szt|pz|stk|st|pack|pary|pairs?|cw|ccw|uds?|er|buc|ks|piece|pieces|props?)$`)
	tMotorName = regexp.MustCompile(`\b(t[- ]?motor|tiger ?motor|t[- ]?hobby)\b`)
	rating     = regexp.MustCompile(`^(\d+(?:\.\d+)?)(kv|mah|ah|s|a|c|v|w|wh|mw|mhz|ghz|g|kg|mm|cm|in|inch|ch|bit|k|dbi|km|tvl|mp)$`)
	mountSize  = regexp.MustCompile(`^(\d{2}(?:\.\d)?)x(\d{2}(?:\.\d)?)(mm)?$`)
	romanMark  = strings.NewReplacer("Ⅱ", " ii", "Ⅲ", " iii", "Ⅳ", " iv", "ⅱ", " ii", "ⅲ", " iii", "×", "x", "blheli_", "blheli", "blheli-", "blheli", "blheli 32", "blheli32", "high voltage", "hv", "lihv", "hv", "\"", "in ", "”", "in ")
	marks      = map[string]string{"ii": "v2", "iii": "v3", "iv": "v4", "mk2": "v2", "mk3": "v3", "mk4": "v4", "mkii": "v2", "mkiii": "v3"}
)

// family folds sister names of one maker: T-Hobby is T-Motor's hobby line.
func family(brand string) string {
	b := strings.ToLower(strings.TrimSpace(brand))
	if tMotorName.MatchString(b) {
		return "t-motor"
	}
	return b
}

func rawWords(name, brand, category string) []string {
	s := romanMark.Replace(strings.ToLower(name))
	s = tMotorName.ReplaceAllString(s, " ")
	s = decComma.ReplaceAllString(s, "$1.$2")
	s = cellRange.ReplaceAllString(s, "${2}s")
	s = sizeJoin.ReplaceAllString(s, "${1}x$2")
	s = sizeJoin.ReplaceAllString(s, "${1}x$2")
	s = fourInOne.ReplaceAllString(s, " ")
	s = gluedPro.ReplaceAllString(s, "$1 pro$2")
	s = gluedMark.ReplaceAllString(s, "$1 $2")
	s = markWord.ReplaceAllString(s, "v$1")
	s = digitDash.ReplaceAllString(s, "$1 $2")
	s = strings.ReplaceAll(s, "-", "")
	s = unitJoin.ReplaceAllString(s, "$1$2")
	s = kvLabel.ReplaceAllString(s, "${1}kv")
	own := map[string]bool{}
	for _, w := range splitRe.Split(strings.ToLower(strings.ReplaceAll(brand, "-", "")), -1) {
		if len([]rune(w)) >= 2 {
			own[w] = true
		}
	}
	squashed := strings.Join(splitRe.Split(strings.ToLower(strings.ReplaceAll(brand, "-", "")), -1), "")
	var out []string
	for _, w := range splitRe.Split(s, -1) {
		w = strings.Trim(w, ".")
		if w == "" || own[w] || w == squashed || quantity.MatchString(w) {
			continue
		}
		if m := marks[w]; m != "" {
			w = m
		}
		out = append(out, w)
	}
	return out
}

// foreign: a word in a script no brand here uses for model names.
func foreign(w string) bool {
	for _, r := range w {
		if unicode.In(r, unicode.Cyrillic, unicode.Greek, unicode.Hangul, unicode.Hiragana, unicode.Katakana, unicode.Arabic, unicode.Hebrew, unicode.Thai) {
			return true
		}
	}
	return false
}

func sign(it Item, common map[string]int) signature {
	sg := signature{brand: family(it.Brand), dims: map[string][]string{}}
	add := func(k, v string) {
		for _, x := range sg.dims[k] {
			if x == v {
				return
			}
		}
		sg.dims[k] = append(sg.dims[k], v)
	}
	seen := map[string]bool{}
	for _, w := range rawWords(it.Name, it.Brand, it.Category) {
		if m := rating.FindStringSubmatch(w); m != nil {
			unit, val := m[2], m[1]
			switch {
			case unit == "ah":
				if f, err := strconv.ParseFloat(val, 64); err == nil {
					unit, val = "mah", strconv.FormatFloat(f*1000, 'f', -1, 64)
				}
			case unit == "inch":
				unit = "in"
			case unit == "g" && (val == "2.4" || val == "5.8" || val == "1.2" || val == "1.3" || val == "3.3"):
				unit = "ghz"
			}
			add(unit, val)
			continue
		}
		if m := mountSize.FindStringSubmatch(w); m != nil && it.Category != "propeller" {
			add("mount", m[1][:2])
			continue
		}
		switch {
		case plugWords[w]:
			add("plug", strings.TrimRight(w, "hsu"))
			continue
		case w == "am32" || w == "blheli32" || w == "blhelis" || w == "bluejay":
			add("fw", w)
			continue
		case dropWords[w]:
			continue
		case keepWords[w]:
		case !hasDigit(w) && (noise[w] || softWords[w] || len([]rune(w)) < 2 || foreign(w) || common[w] >= commonWord):
			continue
		}
		if !seen[w] {
			seen[w] = true
			sg.parts = append(sg.parts, w)
		}
	}
	sort.Strings(sg.parts)
	for _, v := range sg.dims {
		sort.Strings(v)
	}
	sg.ident = strings.Join(sg.parts, " ")
	return sg
}

// identifies: the words left really name a model.
func (sg signature) identifies(cat string) bool {
	if cat == "battery" {
		return len(sg.dims["mah"]) == 1 && len(sg.dims["s"]) == 1
	}
	for _, w := range sg.parts {
		if keepWords[w] || genericCode.MatchString(w) && !regexp3.MatchString(w) {
			continue
		}
		if hasDigit(w) || len([]rune(w)) >= 4 {
			return true
		}
	}
	return false
}

// regexp3: a bare size code ("2207", "51433", "5.1x3.5x3") names a motor or a
// propeller once the brand is known.
var regexp3 = regexp.MustCompile(`^\d{4,5}(\.\d)?$|^\d+(\.\d+)?x\d+(\.\d+)?(x\d+(\.\d+)?)?$`)

// specOf reads a rating from the stored specs when the title does not name it.
func specOf(it Item, key string) []string {
	p, ok := it.Specs[key]
	if !ok || p.Low == nil || p.High != nil && *p.High != *p.Low {
		return nil
	}
	return []string{strconv.FormatFloat(*p.Low, 'f', -1, 64)}
}

var must = map[string][][2]string{ // category → ratings that must be known and equal
	"motor":   {{"kv", "kv"}},
	"battery": {{"mah", "capacity"}, {"s", "battery_cells"}, {"c", "discharge_rate"}},
}

func overlap(a, b []string) bool { // equal, or one title lists a subset
	in := map[string]bool{}
	for _, x := range a {
		in[x] = true
	}
	n := 0
	for _, x := range b {
		if in[x] {
			n++
		}
	}
	return n > 0 && (n == len(a) || n == len(b))
}

// sameModel compares two records with equal brand, category and ident.
func sameModel(a, b Item, sa, sb signature) bool {
	strict := map[string]bool{}
	for _, m := range must[a.Category] {
		strict[m[0]] = true
		va, vb := sa.dims[m[0]], sb.dims[m[0]]
		if len(va) == 0 {
			va = specOf(a, m[1])
		}
		if len(vb) == 0 {
			vb = specOf(b, m[1])
		}
		if len(va) == 0 && len(vb) == 0 && m[0] == "c" {
			continue
		}
		if len(va) == 0 || strings.Join(va, " ") != strings.Join(vb, " ") {
			return false
		}
	}
	for u, va := range sa.dims {
		vb, ok := sb.dims[u]
		if !ok || strict[u] {
			continue
		}
		if !overlap(va, vb) {
			return false
		}
	}
	for _, k := range []string{"kv", "capacity", "battery_cells", "prop_diameter", "pitch", "blades"} {
		pa, pb := a.Specs[k], b.Specs[k]
		one := map[string]compat.CanonParam{k: pa}
		if _, c := compare(one, map[string]compat.CanonParam{k: pb}); c > 0 {
			return false
		}
	}
	agree, conflict := compare(a.Specs, b.Specs)
	// shops weigh parts with or without wires and quote burst for continuous:
	// one odd value among several equal ones is no other model
	return conflict == 0 || conflict == 1 && agree >= 3
}

// langPath finds a language segment in a product URL ("/en/", "/pl/").
var langPath = regexp.MustCompile(`^/(en|eng|pl|de|fr|es|it|cz|cs|sk|ua|uk|ru|nl|pt|jp|ja|cn|gr|el|hu|ro|lt|se|sv|no|dk|da|fi)/`)

func hostLang(raw string) (host, lang string) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", ""
	}
	if m := langPath.FindStringSubmatch(u.Path); m != nil {
		lang = m[1]
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), lang
}

// mirror: one shop's card in two languages — same site, different language
// segment, the same codes in the title and the same values in the table.
func mirror(a, b Item) bool {
	ha, la := hostLang(a.URL)
	hb, lb := hostLang(b.URL)
	if ha == "" || ha != hb || la == lb {
		return false
	}
	agree, conflict := compare(a.Specs, b.Specs)
	return conflict == 0 && agree >= 2
}

const (
	whyModel  = "одна модель бренда в разных магазинах"
	whyMirror = "одна карточка магазина на разных языках"
)

// findModels groups the survivors of the first pass (indices into items).
func findModels(items []Item, live []int) []Group {
	brandsOf := map[string]map[string]bool{}
	for _, i := range live {
		fam := family(items[i].Brand)
		if fam == "" {
			continue
		}
		for _, w := range rawWords(items[i].Name, items[i].Brand, items[i].Category) {
			if hasDigit(w) {
				continue
			}
			if brandsOf[w] == nil {
				brandsOf[w] = map[string]bool{}
			}
			brandsOf[w][fam] = true
		}
	}
	common := map[string]int{}
	for w, m := range brandsOf {
		common[w] = len(m)
	}
	sigs := map[int]signature{}
	buckets := map[string][]int{}
	put := func(k string, i int) { buckets[k] = append(buckets[k], i) }
	for _, i := range live {
		it := items[i]
		if it.Category == "" {
			continue
		}
		sg := sign(it, common)
		sigs[i] = sg
		if sg.brand != "" && sg.identifies(it.Category) {
			put("m|"+it.Category+"|"+sg.brand+"|"+sg.ident, i)
		}
		if cs := codes(tokens(it.Name, it.Maker)); len(cs) > 0 {
			h, _ := hostLang(it.URL)
			put("l|"+it.Category+"|"+h+"|"+strings.Join(cs, " "), i)
		}
	}
	keys := make([]string, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Strings(keys) // "l|" first: mirrors go before models
	gone := map[int]bool{}
	merged := map[int]*Group{}
	for _, k := range keys {
		var b []int
		for _, i := range buckets[k] {
			if !gone[i] {
				b = append(b, i)
			}
		}
		sort.SliceStable(b, func(x, y int) bool { return best(items, []int{b[x], b[y]}) == b[x] })
		var reps []int
		for _, i := range b {
			hit := -1
			for _, r := range reps {
				if k[0] == 'l' && mirror(items[r], items[i]) || k[0] == 'm' && sameModel(items[r], items[i], sigs[r], sigs[i]) {
					hit = r
					break
				}
			}
			if hit < 0 {
				reps = append(reps, i)
				continue
			}
			g := merged[hit]
			if g == nil {
				g = &Group{Members: []int{hit}, Keep: hit, Why: whyModel}
				if k[0] == 'l' {
					g.Why = whyMirror
				}
				merged[hit] = g
			}
			g.Members = append(g.Members, i)
			if h := merged[i]; h != nil { // i already stood for others
				g.Members = append(g.Members, h.Members[1:]...)
				delete(merged, i)
			}
			gone[i] = true
		}
	}
	var out []Group
	for _, g := range merged {
		out = append(out, *g)
	}
	return out
}
