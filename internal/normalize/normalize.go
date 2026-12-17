// Package normalize turns raw spec pairs into canonical Parameters: it maps the
// key (CN/EN -> canon), parses the value (number/range/unit), converts to a base
// unit, and sets confidence + needs_review (critical fields never auto-approve).
package normalize

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"bas-catalog/internal/model"
	"bas-catalog/internal/terms"
	"bas-catalog/internal/units"
)

var fwReplacer = strings.NewReplacer(
	"：", ":", "，", ",", "（", "(", "）", ")", "　", " ",
	"～", "~", "﹣", "-", "－", "-", "—", "-", "．", ".",
	"\u2011", "-", "\u2010", "-", "\u2013", "-", "\u2212", "-", "\u00a0", " ",
)

var (
	trailParen = regexp.MustCompile(`[\(（][^)）]*[\)）]\s*$`)
	numUnit    = regexp.MustCompile(`(?i)^\s*([-+]?\d+(?:\.\d+)?)\s*(?:(?:~|-|to|至|–)\s*([-+]?\d+(?:\.\d+)?))?\s*(\S.*?)?\s*$`)
	splitUnit  = regexp.MustCompile(`[\s/,，、]`)
)

func fw(s string) string { return fwReplacer.Replace(s) }

// NormalizeKey cleans a raw key: full-width -> ascii, drop trailing ":" and a
// trailing unit hint in parentheses ("最大电流(A)" -> "最大电流").
func NormalizeKey(raw string) string {
	s := strings.TrimSpace(fw(raw))
	s = strings.TrimRight(s, ":：")
	s = strings.TrimSpace(trailParen.ReplaceAllString(s, ""))
	return s
}

// Canonicalize resolves a raw key to (canon, defaultUnit, critical).
func Canonicalize(rawKey string) (string, string, bool) {
	key := strings.ToLower(NormalizeKey(rawKey))
	if info, ok := terms.Alias[key]; ok {
		return info.Canon, info.Unit, info.Critical
	}
	bestLen := 0
	var best terms.AliasInfo
	bestAlias := ""
	for alias, info := range terms.Alias {
		if len([]rune(alias)) < 2 || len(alias) < bestLen || !containsAlias(key, alias) {
			continue
		}
		// longest alias wins; ties break by name so the result never depends on map order
		if len(alias) > bestLen || alias < bestAlias {
			bestLen, best, bestAlias = len(alias), info, alias
		}
	}
	if bestLen > 0 {
		return best.Canon, best.Unit, best.Critical
	}
	return "", "", false
}

func allLetters(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// ParseValue extracts (low, high, unit, cleanedText). Non-numeric -> nil nums.
func ParseValue(text string) (*float64, *float64, string, string) {
	cleaned := strings.TrimSpace(fw(text))
	m := numUnit.FindStringSubmatch(cleaned)
	if m == nil {
		return nil, nil, "", cleaned
	}
	n1, _ := strconv.ParseFloat(m[1], 64)
	var p2 *float64
	if m[2] != "" {
		if n2, err := strconv.ParseFloat(m[2], 64); err == nil {
			p2 = &n2
		}
	}
	// "11.1 V (3S LiPo) - 17.4 V (4S LiHV)": a range whose ends both carry the
	// unit, with notes in between — the plain pattern only sees the low end.
	if p2 == nil {
		if r := unitRange.FindStringSubmatch(cleaned); r != nil && strings.EqualFold(r[2], r[4]) {
			if hiV, err := strconv.ParseFloat(r[3], 64); err == nil {
				if loV, err := strconv.ParseFloat(r[1], 64); err == nil && loV == n1 && hiV > loV {
					p2 = &hiV
				}
			}
		}
	}
	unit := strings.TrimSpace(m[3])
	if unit != "" {
		head := splitUnit.Split(unit, 2)[0]
		if units.Known(head) || (len([]rune(head)) <= 4 && allLetters(head)) {
			unit = head
		} else {
			unit = ""
		}
	}
	return &n1, p2, unit, cleaned
}

// sanity bounds per canon key in its canonical base unit; a parsed value outside
// the range is kept but flagged needs_review (catches gross mis-parses like a
// motor "thrust" of 80 kg that is really a propeller figure).
var sanity = map[string][2]float64{
	"kv":            {1, 20000},
	"voltage":       {0.5, 200},
	"voltage_input": {0.5, 200},
	"current":       {0.01, 3000},
	"idle_current":  {0.001, 300},
	"resistance":    {0.01, 10000},
	"max_thrust":    {0.5, 60000},
	"weight":        {0.01, 300000},
	"power":         {0.01, 500000},
	"capacity":      {1, 400000},
	"battery_cells": {1, 30},
	"kv_poles":      {1, 60},
}

// MakeParameter builds a canonical Parameter from a raw key/value.
func MakeParameter(rawKey, rawValue, sourceURL string) model.Parameter {
	return MakeParameterForced(rawKey, rawValue, sourceURL, "")
}

// MakeParameterForced is MakeParameter with an optional pre-resolved canon key
// (from a per-site profile); "" means resolve the key the normal way.
func MakeParameterForced(rawKey, rawValue, sourceURL, forced string) model.Parameter {
	var canon, unitHint string
	var critical bool
	if forced != "" {
		canon = forced
		if e, ok := terms.Canon[forced]; ok {
			unitHint, critical = e.Unit, e.Critical
		}
	} else {
		canon, unitHint, critical = Canonicalize(rawKey)
	}
	// A cell count in a voltage field ("6S", "3S-4S", "4-6S LiPo") is battery_cells,
	// not volts — otherwise the voltage<->cells compatibility rule silently breaks.
	if (canon == "voltage" || canon == "voltage_input" || canon == "power") && startsWithCells(fw(rawValue)) {
		canon, unitHint, critical = "battery_cells", "S", false
		if !cellsOnly.MatchString(fw(rawValue)) {
			rawValue = cellsAny.FindString(fw(rawValue))
		}
		rawValue = cellsRange.ReplaceAllString(fw(rawValue), "${1}-${2}S")
	}
	// "JST-XH" alone is the balance lead, not the power connector
	if canon == "connector" && balanceOnly.MatchString(rawValue) {
		canon, unitHint, critical = "balance_connector", "", false
	}
	// "Discharge = XT60" names the discharge plug, i.e. the connector
	if canon == "discharge_rate" && !signature["discharge_rate"].MatchString(rawValue) && signature["connector"].MatchString(rawValue) {
		canon, unitHint, critical = "connector", "", false
	}
	// a cell count buried in a longer battery string ("2200mah 3s 35C") is the value
	if canon == "battery_cells" && !cellsOnly.MatchString(fw(rawValue)) {
		if m := cellsAny.FindString(fw(rawValue)); m != "" {
			rawValue = cellsRange.ReplaceAllString(m, "${1}-${2}S")
		}
	}
	n1, n2, unit, cleaned := ParseValue(rawValue)
	rawUnit := unit
	if unit == "" {
		unit = unitHint
	}
	cval, cunit := units.ToCanonical(n1, unit, unitHint)
	cval2, _ := units.ToCanonical(n2, unit, unitHint)

	conf := 0.3
	if canon != "" {
		conf = 0.9
	}
	if n1 != nil {
		conf += 0.05
		if conf > 0.95 {
			conf = 0.95
		}
	}
	if cleaned == "" && conf > 0.2 {
		conf = 0.2
	}
	conf = float64(int(conf*100+0.5)) / 100

	// a unit-bearing spec whose value has no digits is a captured header row
	// ("Voltage = Current A"): keep the raw pair but do not map it.
	if canon != "" && !hasDigit.MatchString(cleaned) {
		if e, ok := terms.Canon[canon]; ok && e.Unit != "" {
			canon, conf = "", 0.3
		}
	}
	// plausibility: a value whose unit belongs to another dimension ("kv = 3-4S",
	// "power = 6V-25.2V") or that lacks the key's signature ("discharge = XT60
	// Plug") is a mis-mapped table row: keep the raw pair, drop the mapping.
	if canon != "" && !plausible(canon, cleaned, rawUnit, unitHint) {
		canon, conf = "", 0.3
	}
	// "Power输入(CAN) = 2(…)", "UART4接口 = 1": a port count, not watts/volts/an interface type
	if portCountKeys[canon] && portKey.MatchString(rawKey) && portCount.MatchString(cleaned) {
		canon, conf = "", 0.3
	}
	nr := critical || conf < 0.6
	if canon != "" && cval != nil {
		if b, ok := sanity[canon]; ok && (*cval < b[0] || *cval > b[1]) {
			nr = true // value out of plausible range — flag for review
		}
	}

	return model.Parameter{
		RawKey:      strings.TrimSpace(rawKey),
		CanonKey:    canon,
		ValueText:   cleaned,
		ValueNum:    n1,
		ValueNum2:   n2,
		Unit:        unit,
		ValueCanon:  cval,
		ValueCanon2: cval2,
		UnitCanon:   cunit,
		Confidence:  conf,
		NeedsReview: nr,
		SourceURL:   sourceURL,
	}
}

var (
	// cellsOnly: the value is a cell count/range, not volts ("6S", "3S-4S", "4-6S LiPo").
	cellsOnly  = regexp.MustCompile(`(?i)^\s*\d{1,2}\s*s?\s*(?:(?:-|~|to)\s*\d{1,2}\s*)?s\b(?:\s*(?:lipo|lihv|li-?ion|battery))?\s*$`)
	cellsRange = regexp.MustCompile(`(?i)(\d{1,2})\s*s?\s*(?:-|~|to)\s*(\d{1,2})\s*s`)
	hasDigit   = regexp.MustCompile(`\d`)
	portKey    = regexp.MustCompile(`(?i)接口|输入|输出|\bports?\b|\binputs?\b`)
	portCount  = regexp.MustCompile(`^\s*\d{1,2}\s*(?:\(.*\))?\s*$`)
)

var (
	balanceOnly = regexp.MustCompile(`(?i)^\s*(jst)?\s*[-/]?\s*(xh|xhr)?\s*$|^\s*jst[- ]?xhr?\s*(balance)?\s*(plug|connector)?\s*$`)
	unitRange   = regexp.MustCompile(`^\s*([\d.]+)\s*([a-zA-Z]+)\b[^~–-]{0,30}?[~–-]\s*([\d.]+)\s*([a-zA-Z]+)\b`)
	firstUnit   = regexp.MustCompile(`^\s*[-+]?\d+(?:\.\d+)?\s*([a-zA-Z°℃"Ω]+)`)
	unitHead    = regexp.MustCompile(`^(?i)(?:[a-zμ°℃"Ω]+)`)
	cellsAny    = regexp.MustCompile(`(?i)\b\d{1,2}\s*s?\s*(?:(?:-|~|to)\s*\d{1,2}\s*)?s(?:\d{1,2}p)?\b`)
	signature   = map[string]*regexp.Regexp{
		"discharge_rate": regexp.MustCompile(`(?i)\d\s*c\b`),
		"fov":            regexp.MustCompile(`°|(?i)\bdeg|度|^\s*\d{2,3}\s*$`),
		"capacity":       regexp.MustCompile(`(?i)\d\s*m?ah\b|^\s*\d{2,6}\s*$`),
		"battery_cells":  regexp.MustCompile(`(?i)\d\s*s\b|\d\s*(cells?|节)|^\s*\d{1,2}\s*$`),
		"kv":             regexp.MustCompile(`(?i)\d{2,6}\s*(kv|rpm)|^\s*\d{2,6}(\s*[/,]\s*\d{2,6})*\s*$`),
		"connector":      regexp.MustCompile(`(?i)xt\s?\d{2,3}|ec\s?\d|jst|bullet|banana|deans|t-?plug|as\s?\d{2,3}|amass|mr\s?\d{2}|gh\s?1|sh\s?1|ph\s?[12]|molex|ipex|u\.?fl|mmcx|sma|bt\s?[23]\.?0|xh|mt\s?\d{2}|usb|pigtail|solder|pads?\b|plug|socket|connector|tamiya|futaba|\bjr\b|dupont|插头|接口`),
	}
)

func plausible(canon, value, rawUnit, hintUnit string) bool {
	if re, ok := signature[canon]; ok && !re.MatchString(value) {
		return false
	}
	if rawUnit == "" {
		// "6V-25.2V": the parser keeps no unit for odd ranges; read the
		// letters right after the first number instead
		if m := firstUnit.FindStringSubmatch(value); m != nil {
			rawUnit = m[1]
		}
	}
	if rawUnit == "" || hintUnit == "" {
		return true
	}
	dr, okr := units.Dim(unitHead.FindString(rawUnit))
	dh, okh := units.Dim(hintUnit)
	if dr == "inch" {
		dr = "mm" // both are lengths; the unit converter keeps them apart on purpose, plausibility need not
	}
	if dh == "inch" {
		dh = "mm"
	}
	if dh == "Ctemp" && (dr == "deg" || dr == "C") {
		dr = "Ctemp" // "-10° to 40° C", "-40~80C"
	}
	return !(okr && okh && dr != dh)
}

// startsWithCells: the value leads with a cell count ("3-8S LiPo", "2s - 3 s",
// "4S, 6S", "3~14S (XT30)") rather than volts or watts.
func startsWithCells(v string) bool {
	if cellsOnly.MatchString(v) {
		return true
	}
	loc := cellsAny.FindStringIndex(v)
	return loc != nil && loc[0] <= 1 && !regexp.MustCompile(`^\s*[\d.]+\s*(v|w|mw)\b`).MatchString(strings.ToLower(v))
}

// containsAlias matches an alias inside a key. Latin aliases must start a word
// ("port" must not fire inside "Supported", "type" not inside "prototype");
// "ubec" still counts as BEC. Chinese aliases match anywhere (no word breaks).
func containsAlias(key, alias string) bool {
	if alias[0] >= 0x80 { // CJK and other non-Latin: substring
		return strings.Contains(key, alias)
	}
	for i := 0; ; {
		j := strings.Index(key[i:], alias)
		if j < 0 {
			return false
		}
		at := i + j
		if at == 0 {
			return true
		}
		prev := key[at-1]
		isWord := (prev >= 'a' && prev <= 'z') || (prev >= '0' && prev <= '9')
		if !isWord || (alias == "bec" && prev == 'u') {
			return true
		}
		i = at + 1
	}
}

// portCountKeys: canonical keys a bare port count must not land in.
var portCountKeys = map[string]bool{"power": true, "voltage": true, "voltage_input": true, "current": true, "interface": true}
