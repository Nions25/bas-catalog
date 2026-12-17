package enrich

import "testing"

func keys(ps []string) map[string]bool {
	m := map[string]bool{}
	for _, k := range ps {
		m[k] = true
	}
	return m
}

func got(name, cat string, have ...string) (map[string]string, string) {
	ps, implied := FromName(name, cat, "https://x/p", keys(have))
	out := map[string]string{}
	for _, p := range ps {
		out[p.CanonKey] = p.ValueText
		if p.Confidence != confidence || p.RawKey[:len(RawKeyPrefix)] != RawKeyPrefix {
			panic("derived param must carry provenance + reduced confidence")
		}
	}
	return out, implied
}

func TestPropeller(t *testing.T) {
	m, _ := got("MSC 17x5.8", "propeller", "weight")
	if m["prop_diameter"] != "17 inch" || m["pitch"] != "5.8 inch" {
		t.Fatalf("prop = %v", m)
	}
	m, _ = got("HQ Prop 5x4.3x3", "")
	if m["blades"] != "3" || m["prop_diameter"] != "5 inch" {
		t.Fatalf("3-blade = %v", m)
	}
	// not a propeller: dimensions on an unrelated product
	if m, implied := got("LED Panel 12x24", ""); len(m) != 0 || implied != "" {
		t.Fatalf("LED panel enriched as prop: %v %q", m, implied)
	}
}

func TestMotor(t *testing.T) {
	m, implied := got("MN5008 KV340", "")
	if m["kv"] != "340 rpm/V" || implied != "motor" || m["stator_size"] != "5008" {
		t.Fatalf("motor = %v implied=%q", m, implied)
	}
	if m, _ := got("XING2 2207 1855KV", "motor", "kv"); m["kv"] != "" || m["stator_size"] != "2207" {
		t.Fatalf("must not override page kv; stator from name: %v", m)
	}
}

func TestBattery(t *testing.T) {
	m, implied := got("Tattu 6S 22000mAh 25C LiPo", "")
	if m["battery_cells"] != "6S" || m["capacity"] != "22000 mAh" || m["discharge_rate"] != "25C" || implied != "battery" {
		t.Fatalf("battery = %v implied=%q", m, implied)
	}
	if _, implied := got("USB cable 5S", ""); implied != "" {
		t.Fatalf("lone '5S' must not imply battery")
	}
}

func TestESC(t *testing.T) {
	m, _ := got("XRotor 60A 6S ESC", "esc")
	if m["current"] != "60 A" || m["battery_cells"] != "6S" {
		t.Fatalf("esc = %v", m)
	}
}

func TestMicroMotorStator(t *testing.T) {
	ps, _ := FromName("CaddxFPV Curve Micro P18 1102 22000KV Brushless Motor", "motor", "u", map[string]bool{})
	got := map[string]bool{}
	for _, p := range ps {
		got[p.CanonKey] = true
	}
	if !got["kv"] || !got["stator_size"] {
		t.Errorf("1102 22000KV: %v", got)
	}
}

func TestPropCodes(t *testing.T) {
	cases := map[string][2]string{
		"Avia 9045 9 Inch FPV Propeller":    {"9", "4.5"},
		"Gemfan 51466 MCK V2 3-blade props": {"5.1", "4.66"},
		"T-Motor 1555 Carbon Prop":          {"15", "5.5"},
		"HQProp 5040 V2 Propeller":          {"5", "4"},
	}
	for in, want := range cases {
		ps, _ := FromName(in, "propeller", "u", map[string]bool{})
		got := map[string]string{}
		for _, p := range ps {
			got[p.CanonKey] = p.ValueText
		}
		if got["prop_diameter"] != want[0]+" inch" || got["pitch"] != want[1]+" inch" {
			t.Errorf("%q -> %v", in, got)
		}
	}
}

func TestKDECodes(t *testing.T) {
	ps, _ := FromName("KDE2315XF-965 Brushless Motor for Electric Multi-Rotor (sUAS) Series", "motor", "u", map[string]bool{})
	got := map[string]string{}
	for _, p := range ps {
		got[p.CanonKey] = p.ValueText
	}
	if got["kv"] != "965 rpm/V" || got["stator_size"] != "2315" {
		t.Errorf("KDE motor: %v", got)
	}
	ps, _ = FromName(`KDE-CF245-DP Propeller Blades, 24.5" x 8.1, Dual-Edition Series (CW/CCW Pair)`, "propeller", "u", map[string]bool{})
	got = map[string]string{}
	for _, p := range ps {
		got[p.CanonKey] = p.ValueText
	}
	if got["prop_diameter"] != "24.5 inch" || got["pitch"] != "8.1 inch" {
		t.Errorf("KDE prop: %v", got)
	}
}

func TestMicroPropCode(t *testing.T) {
	ps, _ := FromName("Gemfan 40MM 1610-2(1.0mm / 1.5mm hole )", "propeller", "u", map[string]bool{})
	got := map[string]string{}
	for _, p := range ps {
		if got[p.CanonKey] == "" {
			got[p.CanonKey] = p.ValueText
		}
	}
	if got["prop_diameter"] != "40 mm" {
		t.Errorf("40MM whoop prop -> %v", got)
	}
	ps, _ = FromName("Gemfan 1610 2-blade", "propeller", "u", map[string]bool{})
	got = map[string]string{}
	for _, p := range ps {
		got[p.CanonKey] = p.ValueText
	}
	if got["prop_diameter"] != "1.6 inch" {
		t.Errorf("1610 -> %v", got)
	}
}

func TestTitleConnector(t *testing.T) {
	ps, _ := FromName("CNHL 20000mAh 22.2V 6S 15C Lipo Battery with XT90 Plug", "battery", "u", map[string]bool{})
	for _, p := range ps {
		if p.CanonKey == "connector" && p.ValueText == "XT90" {
			return
		}
	}
	t.Errorf("XT90 not taken from title")
}
