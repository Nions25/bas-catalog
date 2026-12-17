// Package enrich derives specs that manufacturers encode in the MODEL NAME
// rather than in a table: "MSC 17x5.8" is a 17" propeller with 5.8" pitch,
// "MN5008 KV340" is a 340 KV motor, "Tattu 6S 22000mAh 25C" is a 6-cell pack.
//
// Derived values are honest about where they came from: raw_key says
// "из названия модели", confidence is lower than a table value (0.7), and a
// value is only added when the page itself did not state that spec.
package enrich

import (
	"regexp"
	"strconv"
	"strings"

	"bas-catalog/internal/model"
	"bas-catalog/internal/normalize"
)

// RawKeyPrefix marks a parameter as derived from the product name.
const RawKeyPrefix = "из названия модели"

const confidence = 0.7

var (
	propDim   = regexp.MustCompile(`(?i)(?:^|[^\d.])(\d{1,2}(?:\.\d{1,2})?)(?:"|”|\s*(?:in|inch))?\s*[x×*]\s*(\d{1,2}(?:\.\d{1,2})?)(?:\s*[x×*]\s*([2-6]))?(?:[^\d.]|$)`)
	propWord  = regexp.MustCompile(`(?i)\b(prop|props|propeller|blade|msc|mfc|mf|cf)\b|桨|螺旋桨`)
	kvRe      = regexp.MustCompile(`(?i)(?:\bkv\s*(\d{2,5})\b|\b(\d{2,5})\s*kv\b)`)
	statorRe  = regexp.MustCompile(`(?i)(?:^|[\s\-_/a-z])((?:[1-9]\d)(?:0[2-9]|[1-9]\d))(?:\s|$|[\-_/])`)
	cellsRe   = regexp.MustCompile(`(?i)(?:^|[^\d.])(\d{1,2})\s*s\b`)
	capRe     = regexp.MustCompile(`(?i)(\d{3,6})\s*mah`)
	cRateRe   = regexp.MustCompile(`(?i)(?:^|[^\d.])(\d{1,3})\s*c\b`)
	ampRe     = regexp.MustCompile(`(?i)(?:^|[^\d.])(\d{1,3})\s*a\b`)
	motorWord = regexp.MustCompile(`(?i)\bmotor\b|电机|马达`)
)

func param(label, value, canon, src string) model.Parameter {
	p := normalize.MakeParameterForced(RawKeyPrefix+": "+label, value, src, canon)
	p.Confidence = confidence
	return p
}

// FromName returns parameters derivable from the component name that the page
// did not already provide (have = canon keys present). It also returns a
// category implied by the name when the caller has none ("" otherwise).
func FromName(name, category, src string, have map[string]bool) ([]model.Parameter, string) {
	n := strings.TrimSpace(name)
	if n == "" || n == "unnamed" {
		return nil, ""
	}
	var out []model.Parameter
	add := func(canon, label, value string) {
		if !have[canon] {
			out = append(out, param(label, value, canon, src))
			have[canon] = true
		}
	}
	implied := ""

	// propeller: only when we already know it is a prop, or the name says so —
	// "12x24" on an LED panel must not become a propeller.
	if category == "propeller" || (category == "" && propWord.MatchString(n)) {
		if m := propDim.FindStringSubmatch(n); m != nil {
			add("prop_diameter", "диаметр×шаг", m[1]+" inch")
			add("pitch", "диаметр×шаг", m[2]+" inch")
			if m[3] != "" {
				add("blades", "число лопастей", m[3])
			}
			if category == "" {
				implied = "propeller"
			}
		}
		// maker codes: 5040 = 5.0"×4.0", 9045 = 9.0"×4.5", 1555 = 15"×5.5", 51466 = 5.1"×4.66"
		// a millimetre size in the title ("40MM", "31mm") is the diameter itself
		if m := propMM.FindStringSubmatch(n); m != nil && !have["prop_diameter"] {
			add("prop_diameter", "размер в названии", m[1]+" mm")
		}
		if m := propCode.FindStringSubmatch(n); m != nil && !have["prop_diameter"] {
			if d, p, ok := decodePropCode(m[1]); ok {
				add("prop_diameter", "код винта "+m[1], d+" inch")
				add("pitch", "код винта "+m[1], p+" inch")
				if m[2] != "" {
					add("blades", "число лопастей", m[2])
				}
			}
		}
	}

	// motor: KV in the name is decisive; stator size like 2207/5008/6215
	if category == "motor" || category == "" {
		if m := kvRe.FindStringSubmatch(n); m != nil {
			v := m[1]
			if v == "" {
				v = m[2]
			}
			add("kv", "KV", v+" rpm/V")
			if category == "" {
				implied = "motor"
			}
		}
		if category == "motor" || implied == "motor" || motorWord.MatchString(n) {
			if m := statorRe.FindStringSubmatch(n); m != nil {
				add("stator_size", "типоразмер статора", m[1])
			}
			// maker model codes "KDE2315XF-965", "KDE13218XF-105": stator + KV
			if m := modelKV.FindStringSubmatch(n); m != nil && !have["kv"] && kvRe.FindStringSubmatch(n) == nil {
				add("kv", "код модели "+m[1]+"-"+m[2], m[2]+" rpm/V")
				add("stator_size", "код модели "+m[1]+"-"+m[2], m[1])
			}
		}
	}

	// power connector named in the title ("... with XT90 Plug")
	if category == "battery" || category == "esc" || category == "power_module" {
		if m := connRe.FindStringSubmatch(n); m != nil {
			add("connector", "разъём в названии", strings.ToUpper(strings.ReplaceAll(m[1], " ", "")))
		}
	}

	// battery: cells + capacity together are unambiguous
	if category == "battery" || category == "" {
		cells, capm := cellsRe.FindStringSubmatch(n), capRe.FindStringSubmatch(n)
		if category == "battery" || (cells != nil && capm != nil) {
			if cells != nil {
				add("battery_cells", "число банок", cells[1]+"S")
			}
			if capm != nil {
				add("capacity", "ёмкость", capm[1]+" mAh")
			}
			if m := cRateRe.FindStringSubmatch(n); m != nil {
				add("discharge_rate", "токоотдача", m[1]+"C")
			}
			if category == "" && cells != nil && capm != nil {
				implied = "battery"
			}
		}
	}

	// esc: "60A" in an ESC name is its continuous current
	if category == "esc" {
		if m := ampRe.FindStringSubmatch(n); m != nil {
			add("current", "ток", m[1]+" A")
		}
		if m := cellsRe.FindStringSubmatch(n); m != nil {
			add("battery_cells", "число банок", m[1]+"S")
		}
	}
	return out, implied
}

// propCode: a 4–5 digit prop code, optionally with a blade count ("5143-3", "51466 3-blade").
var propCode = regexp.MustCompile(`(?i)(?:^|[^\d.x×])(\d{4,5})(?:\s*[-_/]\s*([2-6])(?:\D|$)|\s+([2-6])-?blade)?`)

func decodePropCode(code string) (diam, pitch string, ok bool) {
	switch len(code) {
	case 4:
		ab, c, d := code[:2], code[2:3], code[3:]
		// 1045 = 10"×4.5" and 1555 = 15"×5.5", but 1610 = 1.6"×1.0" (40 mm whoop prop):
		// a 1x code is read as 10–19" only when that gives a sane pitch/diameter ratio
		big := ab[0] == '1'
		if big {
			bd, _ := strconv.ParseFloat(ab, 64)
			bp, _ := strconv.ParseFloat(c+"."+d, 64)
			if r := bp / bd; r < 0.2 {
				big = false
			}
		}
		if big {
			diam = ab
		} else {
			diam = code[:1] + "." + code[1:2]
		}
		if diam == "0.0" || c == "0" && d == "0" {
			return "", "", false
		}
		return trimZero(diam), trimZero(c + "." + d), true
	case 5: // 51466 = 5.1"×4.66"
		if code[0] == '1' || code[0] == '0' {
			return "", "", false
		}
		return trimZero(code[:1] + "." + code[1:2]), trimZero(code[2:3] + "." + code[3:]), true
	}
	return "", "", false
}

func trimZero(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

// modelKV: stator + KV packed in a model code ("2315XF-965", "13218XF-105").
var modelKV = regexp.MustCompile(`(?i)(\d{4,5})[a-z]{1,3}-(\d{2,4})\b`)

// propMM: a whoop/micro prop sized in millimetres in its title.
var propMM = regexp.MustCompile(`(?i)\b([2-9]\d)\s?mm\b`)

// connRe: a power connector named in a title.
var connRe = regexp.MustCompile(`(?i)\b(XT\s?-?(?:30|60|90|150)(?:-?S|H|E)?|AS150U?|EC[358]|QS8|XT90-?S)\b`)
