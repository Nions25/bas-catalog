// Package recommend turns a drone requirement into ranked component options per
// slot, then assembles the top pick and validates it with the compat engine.
//
// This is the user-facing goal: "9 kg locator drone, 6S, quad" -> candidate
// motors / ESCs / batteries / props / FC / RX that meet the constraints AND are
// mutually compatible. The more sites are parsed into the catalog, the more (and
// better-ranked) options appear here — that is what the proxy-fed crawl buys.
package recommend

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"bas-catalog/internal/categories"
	"bas-catalog/internal/compat"
	"bas-catalog/internal/store"
)

type Req struct {
	AUWkg       float64 // all-up weight, kg
	Cells       float64 // battery cells, S
	MotorCount  int
	ThrustRatio float64 // total thrust / weight (default 2.0)
	Protocol    string  // desired ESC protocol, e.g. "dshot600" (optional)
	Connector   string  // desired battery connector (optional)
	Payload     string  // free text, e.g. "locator"
	Top         int     // candidates per slot
}

type Candidate struct {
	Slug, Name, Category string
	Score                float64
	Reasons              []string
	Params               map[string]compat.CanonParam
}

type Slot struct {
	Key, Label string
	Candidates []Candidate
}

type Result struct {
	Req             Req
	ThrustPerMotorG float64
	Slots           []Slot
	Build           []compat.BuildComp
	Findings        []compat.Finding
	Summary         compat.Summary
}

func lo(p compat.CanonParam) (float64, bool) {
	if p.Low == nil {
		return 0, false
	}
	return *p.Low, true
}
func hi(p compat.CanonParam) (float64, bool) {
	if p.High != nil {
		return *p.High, true
	}
	return lo(p)
}

// provenanceScore: fraction of a category's expected fields that are present.
func provenanceScore(cat string, p map[string]compat.CanonParam) float64 {
	c, ok := categories.All[cat]
	if !ok || len(c.Expected) == 0 {
		return 0
	}
	n := 0
	for _, f := range c.Expected {
		if _, ok := p[f]; ok {
			n++
		}
	}
	return float64(n) / float64(len(c.Expected))
}

func allByCat(st *store.Store) (map[string][]compat.BuildComp, error) {
	rows, err := st.ListComponents()
	if err != nil {
		return nil, err
	}
	out := map[string][]compat.BuildComp{}
	for _, r := range rows {
		params, err := st.ComponentCanon(r.Slug)
		if err != nil {
			return nil, err
		}
		out[r.Category] = append(out[r.Category], compat.BuildComp{
			Slug: r.Slug, Name: r.Name, Category: r.Category, Params: params})
	}
	return out, nil
}

func rank(cands []Candidate, top int) []Candidate {
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Score > cands[j].Score })
	if top > 0 && len(cands) > top {
		cands = cands[:top]
	}
	return cands
}

func protocolsText(p map[string]compat.CanonParam, key string) string {
	return strings.ToLower(p[key].Text)
}

func Recommend(st *store.Store, req Req) (*Result, error) {
	if req.ThrustRatio == 0 {
		req.ThrustRatio = 2.0
	}
	if req.MotorCount == 0 {
		req.MotorCount = 4
	}
	if req.Top == 0 {
		req.Top = 3
	}
	byCat, err := allByCat(st)
	if err != nil {
		return nil, err
	}

	perMotor := req.AUWkg * 1000 * req.ThrustRatio / float64(req.MotorCount)
	// empirical prop sizing: ≈6" at 1 kg max thrust per motor, ≈15" at 4.5 kg, ≈27" at 12.5 kg
	idealProp := 6 * math.Pow(perMotor/1000, 0.6)
	batMax := req.Cells * 4.2
	res := &Result{Req: req, ThrustPerMotorG: perMotor}

	// ---- motors ----
	var motors []Candidate
	for _, m := range byCat["motor"] {
		var reasons []string
		score := provenanceScore("motor", m.Params)
		ok := true
		if v, has := m.Params["voltage"]; has {
			if mv, h := hi(v); h {
				if batMax <= mv+0.3 {
					reasons = append(reasons, fmt.Sprintf("держит %gS (до %.0f В)", req.Cells, mv))
				} else {
					ok = false
					reasons = append(reasons, fmt.Sprintf("предел %.0f В < %.0f В пакета", mv, batMax))
				}
			}
		} else if _, hasCells := m.Params["battery_cells"]; !hasCells {
			reasons = append(reasons, "напряжение не указано — проверить")
		}
		if t, has := m.Params["max_thrust"]; has {
			if tv, h := lo(t); h {
				ratio := tv / perMotor
				if ratio >= 1.0 {
					// best when 1.0–1.6× the need; an oversized motor (an agri
					// motor on a 2 kg quad) is heavy, slow-KV and wrong.
					score += sizeFit(ratio, 1.0, 1.6)
					reasons = append(reasons, fmt.Sprintf("тяга %.0f г ≥ нужных %.0f г (×%.2f)", tv, perMotor, ratio))
					if ratio > 3 {
						reasons = append(reasons, "сильно избыточен по тяге")
					}
				} else {
					ok = false
					reasons = append(reasons, fmt.Sprintf("тяга %.0f г < нужных %.0f г", tv, perMotor))
				}
			}
		} else {
			reasons = append(reasons, "тяга не указана — проверить")
			score -= 1
		}
		// prefer a motor actually rated for the requested cells (a 6S motor beats
		// an over-rated 12S one for a 6S build — same voltage, but right KV band).
		if bc, has := m.Params["battery_cells"]; has {
			bl, _ := lo(bc)
			bh, _ := hi(bc)
			if bl <= req.Cells && req.Cells <= bh {
				score += 2
				reasons = append(reasons, fmt.Sprintf("рассчитан на %gS", req.Cells))
			} else if bl > 0 {
				ok = false
				reasons = append(reasons, fmt.Sprintf("рассчитан на %g–%gS, не %gS", bl, bh, req.Cells))
			}
		}
		if ok {
			motors = append(motors, Candidate{m.Slug, m.Name, "motor", score, reasons, m.Params})
		}
	}
	motors = rank(motors, req.Top)

	var topMotor *compat.BuildComp
	if len(motors) > 0 {
		for i := range byCat["motor"] {
			if byCat["motor"][i].Slug == motors[0].Slug {
				topMotor = &byCat["motor"][i]
				break
			}
		}
	}

	// ---- ESC (depends on top motor current) ----
	var motMax float64
	var motMaxKnown bool
	if topMotor != nil {
		if c, has := topMotor.Params["current"]; has {
			motMax, motMaxKnown = hi(c)
		}
	}
	curEstimated := false
	if !motMaxKnown {
		// rough electrical estimate: full-throttle thrust / (g per W) / pack voltage;
		// bigger props are more efficient (≈2.7 g/W at 5", ≈9 g/W at 30").
		gpw := 1.5 + 0.25*idealProp
		motMax, motMaxKnown, curEstimated = perMotor/gpw/(req.Cells*3.7), true, true
	}
	var escs []Candidate
	for _, e := range byCat["esc"] {
		var reasons []string
		score := provenanceScore("esc", e.Params)
		ok := true
		if bc, has := e.Params["battery_cells"]; has {
			l, _ := lo(bc)
			h, _ := hi(bc)
			if l <= req.Cells && req.Cells <= h {
				reasons = append(reasons, fmt.Sprintf("ячейки %g–%gS включают %gS", l, h, req.Cells))
			} else {
				ok = false
				reasons = append(reasons, fmt.Sprintf("ячейки %g–%gS не включают %gS", l, h, req.Cells))
			}
		}
		if cur, has := e.Params["current"]; has {
			if cv, h := lo(cur); h && motMaxKnown {
				head := cv / motMax
				score += sizeFit(head, 1.2, 2.0)
				est := ""
				if curEstimated {
					est = ", ток мотора оценён"
				}
				if head >= 1.2 {
					reasons = append(reasons, fmt.Sprintf("ток %gА (запас ×%.2f%s)", cv, head, est))
				} else if head >= 1.0 {
					score -= 1 // under the 1.2× headroom the compatibility check warns: rank it below
					reasons = append(reasons, fmt.Sprintf("ток %gА — тесно (×%.2f)", cv, head))
				} else {
					ok = false
					reasons = append(reasons, fmt.Sprintf("ток %gА < %.0fА мотора", cv, motMax))
				}
			}
		}
		if req.Protocol != "" {
			if strings.Contains(protocolsText(e.Params, "protocol"), strings.ToLower(req.Protocol)) {
				reasons = append(reasons, "протокол "+req.Protocol)
			} else {
				ok = false
				reasons = append(reasons, "нет протокола "+req.Protocol)
			}
		}
		if ok {
			escs = append(escs, Candidate{e.Slug, e.Name, "esc", score, reasons, e.Params})
		}
	}
	escs = rank(escs, req.Top)

	// ---- battery ----
	var batts []Candidate
	for _, b := range byCat["battery"] {
		var reasons []string
		score := provenanceScore("battery", b.Params)
		ok := true
		if bc, has := b.Params["battery_cells"]; has {
			if l, h := mustLo(bc); h && l == req.Cells {
				reasons = append(reasons, fmt.Sprintf("%gS — точно", req.Cells))
			} else {
				ok = false
				reasons = append(reasons, "не совпадает число ячеек")
			}
		}
		if massKg, how := batteryMass(b.Params, req.Cells); massKg > 0 {
			frac := massKg / req.AUWkg
			score += sizeFit(frac/0.25, 1.0, 1.6) // best at 25–40 %% of all-up weight
			reasons = append(reasons, fmt.Sprintf("%.2f кг = %.0f%% взлётной массы (%s)", massKg, frac*100, how))
			if frac > 0.6 {
				ok = false
				reasons = append(reasons, "тяжелее 60% взлётной массы")
			}
		}
		if req.Connector != "" {
			if strings.Contains(strings.ToLower(b.Params["connector"].Text), strings.ToLower(req.Connector)) {
				reasons = append(reasons, "разъём "+req.Connector)
			} else {
				reasons = append(reasons, "разъём "+b.Params["connector"].Text+" (не "+req.Connector+")")
			}
		}
		if ok {
			batts = append(batts, Candidate{b.Slug, b.Name, "battery", score, reasons, b.Params})
		}
	}
	batts = rank(batts, req.Top)

	// ---- propeller (depends on motor shaft) ----
	var shaft float64
	var shaftKnown bool
	if topMotor != nil {
		if s, has := topMotor.Params["shaft"]; has {
			shaft, shaftKnown = lo(s)
		}
	}
	propTarget := idealProp
	if topMotor != nil {
		if ps, has := topMotor.Params["prop_size"]; has {
			if v, h := lo(ps); h && v >= 2 && v <= 60 {
				propTarget = v // the motor maker's recommended prop wins
			}
		}
	}
	var props []Candidate
	for _, p := range byCat["propeller"] {
		var reasons []string
		score := provenanceScore("propeller", p.Params)
		ok := true
		if d, has := p.Params["prop_diameter"]; has {
			if dv, h := inches(d); h && dv > 0 {
				r := dv / propTarget
				if r < 0.5 || r > 2 {
					ok = false
				}
				score += sizeFit(r, 0.85, 1.15)
				reasons = append(reasons, fmt.Sprintf("%.0f\" при расчётных ≈%.0f\"", dv, propTarget))
			}
		} else {
			score -= 1
		}
		if ms, has := p.Params["mount_shaft"]; has && shaftKnown {
			if mv, h := lo(ms); h {
				if abs(mv-shaft) <= 0.3 {
					score += 2
					reasons = append(reasons, fmt.Sprintf("отверстие %gмм ≈ вал %gмм", mv, shaft))
				} else {
					reasons = append(reasons, fmt.Sprintf("отверстие %gмм vs вал %gмм — проставка", mv, shaft))
				}
			}
		}
		if ok {
			props = append(props, Candidate{p.Slug, p.Name, "propeller", score, reasons, p.Params})
		}
	}
	props = rank(props, req.Top)

	// ---- FC (supports ESC protocol) ----
	escProto := ""
	if len(escs) > 0 {
		escProto = protocolsText(escs[0].Params, "protocol")
	}
	var fcs []Candidate
	for _, fc := range byCat["fc"] {
		var reasons []string
		score := provenanceScore("fc", fc.Params)
		fp := protocolsText(fc.Params, "protocol")
		if l, h, ok := cellRange(fc.Params, fc.Name); ok && (req.Cells < l || req.Cells > h) {
			continue // the board cannot be powered from this pack
		}
		if strings.Contains(strings.ToLower(fc.Name), "brushed") {
			continue // brushed-motor boards are for tiny whoops only
		}
		// heavy aircraft fly ArduPilot/PX4 autopilots; small FPV quads fly Betaflight.
		fw := strings.ToLower(fc.Params["firmware"].Text + " " + fc.Name)
		auto := strings.Contains(fw, "ardupilot") || strings.Contains(fw, "px4") || strings.Contains(fw, "pixhawk") || strings.Contains(fw, "inav") || strings.Contains(fw, "h743") || strings.Contains(fw, "cube")
		bf := strings.Contains(fw, "betaflight") || strings.Contains(fw, "emuflight")
		switch {
		case req.AUWkg >= 5 && auto:
			score += 3
			if strings.Contains(fw, "h7") || strings.Contains(fw, "pixhawk") || strings.Contains(fw, "cube") {
				score += 1 // H7-class autopilot for heavy lift
			}
			if strings.Contains(fw, "wing") {
				score -= 2 // fixed-wing board
			}
			reasons = append(reasons, "автопилот класса ArduPilot/PX4 — для тяжёлого БАС")
		case req.AUWkg >= 5 && bf && !auto:
			score -= 2
			reasons = append(reasons, "Betaflight-полётник — для тяжёлого БАС не лучший выбор")
		case req.AUWkg < 3 && bf:
			score += 2
			reasons = append(reasons, "Betaflight — стандарт для FPV")
		}
		if escProto != "" && shareToken(fp, escProto) {
			score += 2
			reasons = append(reasons, "поддерживает протокол ESC")
		}
		if _, has := fc.Params["rx_protocol"]; has {
			reasons = append(reasons, "RX: "+fc.Params["rx_protocol"].Text)
		}
		fcs = append(fcs, Candidate{fc.Slug, fc.Name, "fc", score, reasons, fc.Params})
	}
	fcs = rank(fcs, req.Top)

	// ---- RX ----
	var rxs []Candidate
	for _, rx := range byCat["rx"] {
		score := provenanceScore("rx", rx.Params)
		proto := rxProtocol(rx.Params, rx.Name)
		if proto == "" {
			continue // a receiver whose protocol is unknown cannot be matched to anything
		}
		if _, ok := rx.Params["rx_protocol"]; !ok {
			// named in the title ("Crossfire Nano RX" → CRSF): give the compatibility
			// rules the same fact the ranking used, marked as low-confidence
			rx.Params["rx_protocol"] = compat.CanonParam{Text: proto + " (из названия)", Confidence: 0.7}
		}
		score += 1
		reasons := []string{"протокол: " + proto}
		rxs = append(rxs, Candidate{rx.Slug, rx.Name, "rx", score, reasons, rx.Params})
	}
	rxs = rank(rxs, req.Top)

	res.Slots = []Slot{
		{"motor", "Моторы", motors},
		{"esc", "Регуляторы (ESC)", escs},
		{"battery", "Аккумуляторы", batts},
		{"propeller", "Пропеллеры", props},
		{"fc", "Полётные контроллеры", fcs},
		{"rx", "Приёмники", rxs},
	}

	// ---- assemble best-of + validate ----
	pick := func(cs []Candidate) *compat.BuildComp {
		if len(cs) == 0 {
			return nil
		}
		return &compat.BuildComp{Slug: cs[0].Slug, Name: cs[0].Name, Category: cs[0].Category, Params: cs[0].Params}
	}
	for _, cs := range [][]Candidate{motors, batts, escs, fcs, rxs, props} {
		if b := pick(cs); b != nil {
			res.Build = append(res.Build, *b)
		}
	}
	res.Findings = compat.CheckBuild(res.Build, req.MotorCount)
	res.Summary = compat.Summarize(res.Findings)
	return res, nil
}

func mustLo(p compat.CanonParam) (float64, bool) { return lo(p) }

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// shareToken reports whether two protocol strings share a recognizable token.
func shareToken(a, b string) bool {
	for _, t := range []string{"dshot600", "dshot300", "dshot150", "multishot", "oneshot", "proshot", "pwm"} {
		if strings.Contains(a, t) && strings.Contains(b, t) {
			return true
		}
	}
	return false
}

// sizeFit scores how well a ratio sits in the ideal band [lo, hi]: +3 inside,
// falling off logarithmically on either side (2× outside the band ≈ +1,
// 4× ≈ −1, 50× ≈ −8), so "bigger is better" can never win by itself.
func sizeFit(r, lo, hi float64) float64 {
	if r <= 0 {
		return -10
	}
	var off float64
	switch {
	case r < lo:
		off = math.Log2(lo / r)
	case r > hi:
		off = math.Log2(r / hi)
	}
	s := 3 - 2*off
	if s < -10 {
		s = -10
	}
	return s
}

// batteryMass returns the pack mass in kg: the stated weight, or an estimate
// from energy (cells × 3.7 V × Ah at ≈160 Wh/kg for LiPo).
func batteryMass(p map[string]compat.CanonParam, cells float64) (float64, string) {
	if w, ok := p["weight"]; ok {
		if v, h := lo(w); h && v > 0 {
			return v / 1000, "вес по данным производителя"
		}
	}
	if c, ok := p["capacity"]; ok {
		if mah, h := lo(c); h && mah > 0 {
			return cells * 3.7 * mah / 1000 / 160, "оценка по энергии"
		}
	}
	return 0, ""
}

// inches reads a length spec as inches whatever unit the maker used ("31mm" whoop props).
func inches(p compat.CanonParam) (float64, bool) {
	v, ok := lo(p)
	if !ok {
		return 0, false
	}
	if strings.EqualFold(p.Unit, "mm") {
		return v / 25.4, true
	}
	return v, true
}

var nameCells = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:s\s*)?[-~]\s*(\d{1,2})\s*s\b`)

// cellRange: supported cells from the spec, else from the title ("1-2S", "3-6S").
func cellRange(p map[string]compat.CanonParam, name string) (float64, float64, bool) {
	if bc, ok := p["battery_cells"]; ok {
		l, okl := lo(bc)
		h, _ := hi(bc)
		if okl {
			return l, h, true
		}
	}
	if m := nameCells.FindStringSubmatch(name); m != nil {
		l, _ := strconv.ParseFloat(m[1], 64)
		h, _ := strconv.ParseFloat(m[2], 64)
		return l, h, true
	}
	return 0, 0, false
}

var rxProtoName = regexp.MustCompile(`(?i)\b(elrs|expresslrs|crossfire|crsf|tracer|ghost|frsky|accst|access|sbus|afhds\s?\d?|dsmx?|ibus|mlrs)\b`)

// rxProtocol: stated protocol, else the one the title names (crossfire → CRSF).
func rxProtocol(p map[string]compat.CanonParam, name string) string {
	if t := strings.TrimSpace(p["rx_protocol"].Text); t != "" && !strings.EqualFold(t, "n/a") {
		return t
	}
	if m := rxProtoName.FindString(name); m != "" {
		switch strings.ToLower(m) {
		case "crossfire", "tracer":
			return "CRSF"
		case "expresslrs":
			return "ELRS"
		}
		return strings.ToUpper(m)
	}
	return ""
}
