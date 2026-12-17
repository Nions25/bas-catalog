// Package compat is the deterministic, explainable compatibility engine. Every
// Finding carries the evidence (with source URLs) it used, so a verdict is always
// traceable to the page it came from.
package compat

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	OK      = "ok"
	WARN    = "warn"
	FAIL    = "fail"
	UNKNOWN = "unknown"
	SKIP    = "skip"
)

type CanonParam struct {
	Low, High   *float64
	Unit, Text  string
	Confidence  float64
	NeedsReview bool
	Source      string
}

type BuildComp struct {
	Slug, Name, Category string
	Params               map[string]CanonParam
}

type Evidence struct {
	Slug, CanonKey, Value, Source string
	NeedsReview                   bool
}

type Finding struct {
	RuleID, Title, Verdict, Message string
	Evidence                        []Evidence
}

func first(b []BuildComp, cat string) *BuildComp {
	for i := range b {
		if b[i].Category == cat {
			return &b[i]
		}
	}
	return nil
}

func get(c *BuildComp, key string) (CanonParam, bool) {
	if c == nil {
		return CanonParam{}, false
	}
	p, ok := c.Params[key]
	return p, ok
}

func lo(c *BuildComp, key string) *float64 {
	if p, ok := get(c, key); ok {
		return p.Low
	}
	return nil
}

func hi(c *BuildComp, key string) *float64 {
	if p, ok := get(c, key); ok {
		if p.High != nil {
			return p.High
		}
		return p.Low
	}
	return nil
}

func ev(c *BuildComp, key string) *Evidence {
	if p, ok := get(c, key); ok {
		return &Evidence{c.Slug, key, p.Text, p.Source, p.NeedsReview}
	}
	return nil
}

func evs(items ...*Evidence) []Evidence {
	var out []Evidence
	for _, e := range items {
		if e != nil {
			out = append(out, *e)
		}
	}
	return out
}

var protoRe = regexp.MustCompile(`(?i)(dshot ?\d{3,4}|proshot ?\d{3,4}|multishot|oneshot ?\d*|pwm|sbus|crsf|elrs|ibus|ppm|ubx|nmea|i2c|uart|dshot)`)

func protocols(c *BuildComp, key string) map[string]bool {
	out := map[string]bool{}
	p, ok := get(c, key)
	if !ok || p.Text == "" {
		return out
	}
	for _, m := range protoRe.FindAllString(p.Text, -1) {
		out[strings.ToLower(strings.ReplaceAll(m, " ", ""))] = true
	}
	return out
}

func keysOf(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func inter(a, b map[string]bool) []string {
	var out []string
	for k := range a {
		if b[k] {
			out = append(out, k)
		}
	}
	return out
}

func g(f float64) string { return fmt.Sprintf("%g", f) }

// ---------- rules ----------

func rVoltageMotorBattery(b []BuildComp) Finding {
	bat, mot := first(b, "battery"), first(b, "motor")
	if bat == nil || mot == nil {
		return Finding{"voltage_motor_battery", "Напряжение: АКБ ↔ мотор", SKIP, "нет АКБ или мотора", nil}
	}
	cells, motMax := lo(bat, "battery_cells"), hi(mot, "voltage")
	e := evs(ev(bat, "battery_cells"), ev(mot, "voltage"))
	// Many motor pages state rated LiPo cells, not a voltage range — derive the
	// motor's voltage ceiling from its rated cells (cells × 4.2 V) in that case.
	if motMax == nil {
		if mc := hi(mot, "battery_cells"); mc != nil {
			v := *mc * 4.2
			motMax = &v
			e = evs(ev(bat, "battery_cells"), ev(mot, "battery_cells"))
		}
	}
	if cells == nil || motMax == nil {
		return Finding{"voltage_motor_battery", "Напряжение: АКБ ↔ мотор", UNKNOWN, "не хватает данных (ячейки АКБ или предел мотора)", e}
	}
	batMax := *cells * 4.2
	if batMax <= *motMax+0.3 {
		return Finding{"voltage_motor_battery", "Напряжение: АКБ ↔ мотор", OK,
			fmt.Sprintf("АКБ %sS даёт до %.1f В, мотор держит до %.1f В", g(*cells), batMax, *motMax), e}
	}
	return Finding{"voltage_motor_battery", "Напряжение: АКБ ↔ мотор", FAIL,
		fmt.Sprintf("АКБ %sS (до %.1f В) превышает предел мотора %.1f В", g(*cells), batMax, *motMax), e}
}

func rCellsEscBattery(b []BuildComp) Finding {
	bat, esc := first(b, "battery"), first(b, "esc")
	if bat == nil || esc == nil {
		return Finding{"cells_esc_battery", "Ячейки: АКБ ↔ ESC", SKIP, "нет АКБ или ESC", nil}
	}
	cells, escHi := lo(bat, "battery_cells"), hi(esc, "battery_cells")
	escLo := lo(esc, "battery_cells")
	e := evs(ev(bat, "battery_cells"), ev(esc, "battery_cells"))
	if cells == nil || escHi == nil {
		return Finding{"cells_esc_battery", "Ячейки: АКБ ↔ ESC", UNKNOWN, "нет данных о поддерживаемых ячейках ESC", e}
	}
	low := 1.0
	if escLo != nil {
		low = *escLo
	}
	if low <= *cells && *cells <= *escHi {
		return Finding{"cells_esc_battery", "Ячейки: АКБ ↔ ESC", OK,
			fmt.Sprintf("АКБ %sS в диапазоне ESC %s–%sS", g(*cells), g(low), g(*escHi)), e}
	}
	return Finding{"cells_esc_battery", "Ячейки: АКБ ↔ ESC", FAIL,
		fmt.Sprintf("АКБ %sS вне диапазона ESC %s–%sS", g(*cells), g(low), g(*escHi)), e}
}

func rCurrentEscMotor(b []BuildComp) Finding {
	esc, mot := first(b, "esc"), first(b, "motor")
	if esc == nil || mot == nil {
		return Finding{"current_esc_motor", "Ток: ESC ↔ мотор", SKIP, "нет ESC или мотора", nil}
	}
	escCont, motMax := lo(esc, "current"), hi(mot, "current")
	e := evs(ev(esc, "current"), ev(mot, "current"))
	if escCont == nil || motMax == nil || *motMax == 0 {
		return Finding{"current_esc_motor", "Ток: ESC ↔ мотор", UNKNOWN, "нет данных о токе ESC или мотора", e}
	}
	head := *escCont / *motMax
	switch {
	case head >= 1.2:
		return Finding{"current_esc_motor", "Ток: ESC ↔ мотор", OK,
			fmt.Sprintf("ESC %s А ≥ ток мотора %s А (запас ×%.2f)", g(*escCont), g(*motMax), head), e}
	case head >= 1.0:
		return Finding{"current_esc_motor", "Ток: ESC ↔ мотор", WARN,
			fmt.Sprintf("ESC %s А почти без запаса к %s А (×%.2f, нужен ≥ ×1.2)", g(*escCont), g(*motMax), head), e}
	default:
		return Finding{"current_esc_motor", "Ток: ESC ↔ мотор", FAIL,
			fmt.Sprintf("ESC %s А меньше тока мотора %s А", g(*escCont), g(*motMax)), e}
	}
}

func rProtocolFcEsc(b []BuildComp) Finding {
	fc, esc := first(b, "fc"), first(b, "esc")
	if fc == nil || esc == nil {
		return Finding{"protocol_fc_esc", "Протокол: полётник ↔ ESC", SKIP, "нет полётника или ESC", nil}
	}
	fcp, escp := protocols(fc, "protocol"), protocols(esc, "protocol")
	e := evs(ev(fc, "protocol"), ev(esc, "protocol"))
	if len(fcp) == 0 || len(escp) == 0 {
		return Finding{"protocol_fc_esc", "Протокол: полётник ↔ ESC", UNKNOWN, "протокол не распознан у одной из сторон", e}
	}
	if common := inter(fcp, escp); len(common) > 0 {
		return Finding{"protocol_fc_esc", "Протокол: полётник ↔ ESC", OK, "общий протокол: " + strings.Join(common, ", "), e}
	}
	return Finding{"protocol_fc_esc", "Протокол: полётник ↔ ESC", WARN,
		fmt.Sprintf("нет общего протокола (полётник %v, ESC %v) — проверьте настройку", keysOf(fcp), keysOf(escp)), e}
}

func rRxProtocolFc(b []BuildComp) Finding {
	fc, rx := first(b, "fc"), first(b, "rx")
	if fc == nil || rx == nil {
		return Finding{"rx_protocol_fc", "Приёмник: протокол ↔ полётник", SKIP, "нет полётника или приёмника", nil}
	}
	fcp, rxp := protocols(fc, "rx_protocol"), protocols(rx, "rx_protocol")
	e := evs(ev(fc, "rx_protocol"), ev(rx, "rx_protocol"))
	if len(rxp) == 0 {
		return Finding{"rx_protocol_fc", "Приёмник: протокол ↔ полётник", UNKNOWN, "протокол приёмника не распознан", e}
	}
	if len(fcp) == 0 {
		return Finding{"rx_protocol_fc", "Приёмник: протокол ↔ полётник", UNKNOWN,
			fmt.Sprintf("приёмник %v; у полётника протоколы приёмника не указаны — проверьте по документации", keysOf(rxp)), e}
	}
	if common := inter(rxp, fcp); len(common) > 0 {
		return Finding{"rx_protocol_fc", "Приёмник: протокол ↔ полётник", OK, "полётник поддерживает " + strings.Join(common, ", "), e}
	}
	return Finding{"rx_protocol_fc", "Приёмник: протокол ↔ полётник", WARN,
		fmt.Sprintf("протокол приёмника %v не заявлен у полётника %v", keysOf(rxp), keysOf(fcp)), e}
}

func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func rConnectorBatteryEsc(b []BuildComp) Finding {
	bat := first(b, "battery")
	sink := first(b, "esc")
	if sink == nil {
		sink = first(b, "power_module")
	}
	if bat == nil || sink == nil {
		return Finding{"connector_battery_esc", "Разъём: АКБ ↔ питание", SKIP, "нет АКБ или потребителя", nil}
	}
	bc, bok := get(bat, "connector")
	sc, sok := get(sink, "connector")
	e := evs(ev(bat, "connector"), ev(sink, "connector"))
	if !bok || !sok {
		return Finding{"connector_battery_esc", "Разъём: АКБ ↔ питание", UNKNOWN, "разъём не указан", e}
	}
	bt, stk := connTokens(bc.Text), connTokens(sc.Text)
	switch {
	case len(bt) == 0:
		return Finding{"connector_battery_esc", "Разъём: АКБ ↔ питание", UNKNOWN,
			"силовой разъём АКБ не распознан: " + clip(bc.Text, 40), e}
	case len(stk) == 0 && bareWires.MatchString(sc.Text):
		return Finding{"connector_battery_esc", "Разъём: АКБ ↔ питание", WARN,
			fmt.Sprintf("на входе %s провода без разъёма — напаять %s", sink.Name, strings.Join(bt, "/")), e}
	case len(stk) == 0:
		return Finding{"connector_battery_esc", "Разъём: АКБ ↔ питание", UNKNOWN,
			"силовой разъём потребителя не распознан: " + clip(sc.Text, 40), e}
	}
	if common := interList(bt, stk); len(common) > 0 {
		return Finding{"connector_battery_esc", "Разъём: АКБ ↔ питание", OK, "совпадает: " + strings.Join(common, ", "), e}
	}
	return Finding{"connector_battery_esc", "Разъём: АКБ ↔ питание", WARN,
		fmt.Sprintf("разные разъёмы: АКБ %s, потребитель %s — нужен переходник", strings.Join(bt, "/"), strings.Join(stk, "/")), e}
}

func rPropMotorMount(b []BuildComp) Finding {
	prop, mot := first(b, "propeller"), first(b, "motor")
	if prop == nil || mot == nil {
		return Finding{"prop_motor_mount", "Крепление: пропеллер ↔ мотор", SKIP, "нет пропеллера или мотора", nil}
	}
	hole, shaft := lo(prop, "mount_shaft"), lo(mot, "shaft")
	e := evs(ev(prop, "mount_shaft"), ev(mot, "shaft"))
	if hole == nil || shaft == nil {
		return Finding{"prop_motor_mount", "Крепление: пропеллер ↔ мотор", UNKNOWN, "нет диаметра вала/отверстия", e}
	}
	switch {
	case abs(*hole-*shaft) <= 0.3:
		return Finding{"prop_motor_mount", "Крепление: пропеллер ↔ мотор", OK,
			fmt.Sprintf("вал %s мм ≈ отверстие %s мм", g(*shaft), g(*hole)), e}
	case *hole > *shaft:
		return Finding{"prop_motor_mount", "Крепление: пропеллер ↔ мотор", WARN,
			fmt.Sprintf("отверстие %s мм больше вала %s мм — нужна проставка", g(*hole), g(*shaft)), e}
	default:
		return Finding{"prop_motor_mount", "Крепление: пропеллер ↔ мотор", FAIL,
			fmt.Sprintf("отверстие %s мм меньше вала %s мм — не встанет", g(*hole), g(*shaft)), e}
	}
}

func rPowerBudget(b []BuildComp, motorCount int) Finding {
	bat, mot := first(b, "battery"), first(b, "motor")
	if bat == nil || mot == nil {
		return Finding{"power_budget", "Токовый бюджет АКБ", SKIP, "нет АКБ или мотора", nil}
	}
	cap, crate, motMax := lo(bat, "capacity"), lo(bat, "discharge_rate"), hi(mot, "current")
	e := evs(ev(bat, "capacity"), ev(bat, "discharge_rate"), ev(mot, "current"))
	if cap == nil || crate == nil || motMax == nil {
		return Finding{"power_budget", "Токовый бюджет АКБ", UNKNOWN, "нет ёмкости/C-рейтинга/тока мотора", e}
	}
	batCont := *cap / 1000.0 * *crate
	total := *motMax * float64(motorCount)
	switch {
	case batCont >= total*1.1:
		return Finding{"power_budget", "Токовый бюджет АКБ", OK,
			fmt.Sprintf("АКБ отдаёт ~%.0f А ≥ пик %.0f А (%d×%s)", batCont, total, motorCount, g(*motMax)), e}
	case batCont >= total:
		return Finding{"power_budget", "Токовый бюджет АКБ", WARN,
			fmt.Sprintf("АКБ ~%.0f А едва покрывает пик %.0f А — без запаса", batCont, total), e}
	default:
		return Finding{"power_budget", "Токовый бюджет АКБ", FAIL,
			fmt.Sprintf("АКБ ~%.0f А меньше пикового потребления %.0f А", batCont, total), e}
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// CheckBuild runs every rule over the build.
func CheckBuild(b []BuildComp, motorCount int) []Finding {
	return []Finding{
		rVoltageMotorBattery(b),
		rCellsEscBattery(b),
		rCurrentEscMotor(b),
		rProtocolFcEsc(b),
		rRxProtocolFc(b),
		rConnectorBatteryEsc(b),
		rPropMotorMount(b),
		rPowerBudget(b, motorCount),
	}
}

// Summary aggregates verdicts.
type Summary struct {
	Overall string
	Counts  map[string]int
}

func Summarize(fs []Finding) Summary {
	c := map[string]int{OK: 0, WARN: 0, FAIL: 0, UNKNOWN: 0, SKIP: 0}
	for _, f := range fs {
		c[f.Verdict]++
	}
	overall := UNKNOWN
	switch {
	case c[FAIL] > 0:
		overall = FAIL
	case c[WARN] > 0:
		overall = WARN
	case c[OK] > 0:
		overall = OK
	}
	return Summary{overall, c}
}

// connRe: battery power connectors. Bullets ("3.5mm gold") are motor-side
// and balance leads (JST-XH) are not power connectors, so neither counts.
var (
	connRe    = regexp.MustCompile(`(?i)\b(xt\s?-?(?:30|60|90|150)|as\s?-?150|ec\s?-?[358]|qs\s?-?8|ic\s?-?5|t-?plug|deans)`)
	bareWires = regexp.MustCompile(`(?i)\bawg\b|\bwires?\b|connectors?\s*:?\s*no\b|\bno\s+connector|без разъ`)
)

func connTokens(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range connRe.FindAllString(s, -1) {
		k := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(m))
		if k == "TPLUG" || k == "DEANS" {
			k = "T-PLUG"
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

func interList(a, b []string) []string {
	var out []string
	for _, x := range a {
		for _, y := range b {
			if x == y {
				out = append(out, x)
			}
		}
	}
	return out
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
