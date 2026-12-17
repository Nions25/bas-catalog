package compat

import "testing"

func p(f float64) *float64 { return &f }

func num(low float64, high *float64, unit string) CanonParam {
	return CanonParam{Low: p(low), High: high, Unit: unit, Text: "x"}
}
func txt(s string) CanonParam { return CanonParam{Text: s} }

func verdictOf(fs []Finding, ruleID string) string {
	for _, f := range fs {
		if f.RuleID == ruleID {
			return f.Verdict
		}
	}
	return "missing"
}

func goodBuild() []BuildComp {
	return []BuildComp{
		{Slug: "bat", Category: "battery", Params: map[string]CanonParam{
			"battery_cells": num(6, nil, "S"), "capacity": num(5200, nil, "mAh"),
			"discharge_rate": num(25, nil, "C"), "connector": txt("XT90")}},
		{Slug: "mot", Category: "motor", Params: map[string]CanonParam{
			"voltage": num(22.2, p(44.4), "V"), "current": num(24, nil, "A"),
			"shaft": num(4, nil, "mm")}},
		{Slug: "esc", Category: "esc", Params: map[string]CanonParam{
			"current": num(40, nil, "A"), "battery_cells": num(3, p(6), "S"),
			"protocol": txt("DShot600/Multishot/PWM"), "connector": txt("XT90")}},
		{Slug: "fc", Category: "fc", Params: map[string]CanonParam{
			"protocol": txt("DShot600/Multishot/PWM"), "rx_protocol": txt("SBUS/CRSF/ELRS")}},
		{Slug: "rx", Category: "rx", Params: map[string]CanonParam{
			"rx_protocol": txt("CRSF/ELRS")}},
		{Slug: "prop", Category: "propeller", Params: map[string]CanonParam{
			"mount_shaft": num(4, nil, "mm")}},
	}
}

func TestGoodBuildAllOK(t *testing.T) {
	fs := CheckBuild(goodBuild(), 4)
	for _, f := range fs {
		if f.Verdict != OK {
			t.Errorf("%s: want ok, got %s (%s)", f.RuleID, f.Verdict, f.Message)
		}
	}
	if s := Summarize(fs); s.Overall != OK {
		t.Errorf("overall = %s, want ok", s.Overall)
	}
}

func TestFailWhenEscCellsTooLow(t *testing.T) {
	b := []BuildComp{
		{Slug: "bat", Category: "battery", Params: map[string]CanonParam{
			"battery_cells": num(6, nil, "S")}},
		{Slug: "esc", Category: "esc", Params: map[string]CanonParam{
			"battery_cells": num(2, p(4), "S")}},
	}
	fs := CheckBuild(b, 4)
	if v := verdictOf(fs, "cells_esc_battery"); v != FAIL {
		t.Errorf("cells_esc_battery = %s, want fail", v)
	}
	if Summarize(fs).Overall != FAIL {
		t.Errorf("overall should be fail")
	}
}

func TestCurrentHeadroomWarn(t *testing.T) {
	b := []BuildComp{
		{Slug: "esc", Category: "esc", Params: map[string]CanonParam{"current": num(25, nil, "A")}},
		{Slug: "mot", Category: "motor", Params: map[string]CanonParam{"current": num(24, nil, "A")}},
	}
	if v := verdictOf(CheckBuild(b, 4), "current_esc_motor"); v != WARN {
		t.Errorf("tight headroom should warn, got %s", v)
	}
}

func TestConnectorTokens(t *testing.T) {
	cases := []struct{ bat, esc, want string }{
		{"XT90", "XT90-S anti-spark", OK},
		{"XT90", "XT60", WARN},
		{"XT90", "Input Wires Red-12AWG-100mm Input Connectors No Output 3.5mm Gold Connectors", WARN},
		{"AS150 + XT150", "AS150U", OK},
		{"JST / XH", "XT60", UNKNOWN},
	}
	for _, c := range cases {
		b := []BuildComp{
			{Slug: "b", Name: "bat", Category: "battery", Params: map[string]CanonParam{"connector": {Text: c.bat}}},
			{Slug: "e", Name: "esc", Category: "esc", Params: map[string]CanonParam{"connector": {Text: c.esc}}},
		}
		if f := rConnectorBatteryEsc(b); f.Verdict != c.want {
			t.Errorf("%q vs %q: %s (%s)", c.bat, c.esc, f.Verdict, f.Message)
		}
	}
}
