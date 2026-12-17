// Package units canonicalizes values to a base unit per dimension, so the
// compatibility rules can compare numbers. Dimensions that must not be mixed
// (mm vs inch, cells S, motor KV, discharge C) keep their own base.
package units

import (
	"math"
	"strings"
)

type conv struct {
	base   string
	factor float64
}

var table = map[string]conv{}

func add(base string, toks map[string]float64) {
	for t, f := range toks {
		table[t] = conv{base, f}
	}
}

func init() {
	add("g", map[string]float64{"g": 1, "kg": 1000, "mg": 0.001, "克": 1, "千克": 1000})
	add("mm", map[string]float64{"mm": 1, "cm": 10, "m": 1000, "毫米": 1, "厘米": 10})
	add("inch", map[string]float64{"inch": 1, "in": 1, "\"": 1, "寸": 1, "英寸": 1})
	add("V", map[string]float64{"v": 1, "mv": 0.001, "伏": 1})
	add("A", map[string]float64{"a": 1, "ma": 0.001, "安": 1})
	add("W", map[string]float64{"w": 1, "kw": 1000, "mw": 0.001, "瓦": 1})
	add("mohm", map[string]float64{"mω": 1, "mohm": 1, "mo": 1, "ω": 1000, "ohm": 1000, "毫欧": 1, "欧": 1000})
	add("mAh", map[string]float64{"mah": 1, "ah": 1000})
	add("Hz", map[string]float64{"hz": 1, "khz": 1e3, "mhz": 1e6, "ghz": 1e9})
	add("Ctemp", map[string]float64{"℃": 1, "°c": 1, "摄氏度": 1})
	add("S", map[string]float64{"s": 1, "节": 1})
	add("kv", map[string]float64{"kv": 1})
	add("C", map[string]float64{"c": 1})
	add("%", map[string]float64{"%": 1})
	add("deg", map[string]float64{"°": 1, "度": 1})
}

func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

// Known reports whether tok is a recognized unit token (lowercased).
func Known(tok string) bool {
	_, ok := table[strings.ToLower(strings.TrimSpace(tok))]
	return ok
}

// ToCanonical converts value+rawUnit to its base unit. If rawUnit is unknown it
// falls back to hintUnit (the expected unit of the field). Unknown both -> as-is.
func ToCanonical(value *float64, rawUnit, hintUnit string) (*float64, string) {
	if value == nil {
		if rawUnit != "" {
			return nil, rawUnit
		}
		return nil, hintUnit
	}
	if c, ok := table[strings.ToLower(strings.TrimSpace(rawUnit))]; ok {
		v := round6(*value * c.factor)
		return &v, c.base
	}
	if c, ok := table[strings.ToLower(strings.TrimSpace(hintUnit))]; ok {
		v := round6(*value * c.factor)
		return &v, c.base
	}
	if rawUnit != "" {
		return value, rawUnit
	}
	return value, hintUnit
}

// SameDimension reports whether two units reduce to the same base.
func SameDimension(a, b string) bool {
	da, db := a, b
	if c, ok := table[strings.ToLower(strings.TrimSpace(a))]; ok {
		da = c.base
	}
	if c, ok := table[strings.ToLower(strings.TrimSpace(b))]; ok {
		db = c.base
	}
	return da == db
}

// Dim returns the dimension (base unit) of a unit token; "rpm/V" is KV.
func Dim(u string) (string, bool) {
	l := strings.ToLower(strings.TrimSpace(u))
	if l == "rpm/v" {
		return "kv", true
	}
	c, ok := table[l]
	return c.base, ok
}
