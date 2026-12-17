package normalize

import "testing"

func TestCanonicalize(t *testing.T) {
	cases := []struct {
		in       string
		wantKey  string
		wantCrit bool
	}{
		{"最大电流(A)", "current", true},
		{"工作电压", "voltage", true},
		{"Continuous Current", "current", true},
		{"KV值", "kv", false},
		{"赠品", "", false},
	}
	for _, c := range cases {
		k, _, crit := Canonicalize(c.in)
		if k != c.wantKey || crit != c.wantCrit {
			t.Errorf("Canonicalize(%q) = (%q, crit=%v), want (%q, crit=%v)",
				c.in, k, crit, c.wantKey, c.wantCrit)
		}
	}
}

func f(p *float64) float64 {
	if p == nil {
		return -999
	}
	return *p
}

func TestParseValue(t *testing.T) {
	n1, n2, unit, _ := ParseValue("6-12S")
	if f(n1) != 6 || f(n2) != 12 || unit != "S" {
		t.Errorf("6-12S => %v %v %q", f(n1), f(n2), unit)
	}
	n1, n2, unit, _ = ParseValue("22.2~44.4V")
	if f(n1) != 22.2 || f(n2) != 44.4 || unit != "V" {
		t.Errorf("22.2~44.4V => %v %v %q", f(n1), f(n2), unit)
	}
	n1, _, _, _ = ParseValue("标准香蕉头")
	if n1 != nil {
		t.Errorf("non-numeric should yield nil, got %v", *n1)
	}
}

func TestCriticalFlagged(t *testing.T) {
	p := MakeParameter("工作电压", "22.2~44.4V", "http://x")
	if p.CanonKey != "voltage" || !p.NeedsReview {
		t.Errorf("voltage must be critical/needs_review, got key=%q review=%v", p.CanonKey, p.NeedsReview)
	}
	if p.ValueCanon == nil || *p.ValueCanon != 22.2 {
		t.Errorf("canon low = %v, want 22.2", p.ValueCanon)
	}
}

func TestCellsInVoltageField(t *testing.T) {
	for in, want := range map[string][2]float64{"6S": {6, 0}, "3S-4S": {3, 4}, "3S - 4S": {3, 4}, "4\u20116S LiPo": {4, 6}, "6S-8S": {6, 8}} {
		p := MakeParameterForced("Voltage", in, "u", "voltage")
		if p.CanonKey != "battery_cells" || p.ValueCanon == nil || *p.ValueCanon != want[0] {
			t.Errorf("%q -> %s %v", in, p.CanonKey, p.ValueCanon)
			continue
		}
		if want[1] != 0 && (p.ValueCanon2 == nil || *p.ValueCanon2 != want[1]) {
			t.Errorf("%q high = %v, want %v", in, p.ValueCanon2, want[1])
		}
	}
	if p := MakeParameterForced("Voltage", "23.6 V", "u", "voltage"); p.CanonKey != "voltage" {
		t.Errorf("real volts remapped: %s", p.CanonKey)
	}
	if p := MakeParameterForced("Voltage", "Current A", "u", "voltage"); p.CanonKey != "" {
		t.Errorf("header row mapped as %s", p.CanonKey)
	}
}

func TestPlausibility(t *testing.T) {
	bad := [][3]string{
		{"KV", "3-4S", "kv"}, {"Power", "6V-25.2V", "power"}, {"Battery", "5.25V", "battery_cells"},
		{"Battery", "Expect more business deals", "battery_cells"},
		{"Connector", "5.2V and 3A max", "connector"},
	}
	for _, c := range bad {
		if p := MakeParameterForced(c[0], c[1], "u", c[2]); p.CanonKey != "" {
			t.Errorf("%s=%q kept as %s", c[0], c[1], p.CanonKey)
		}
	}
	good := [][3]string{
		{"KV", "1750KV", "kv"}, {"KV", "4500KV/5200KV/6000KV", "kv"}, {"Power", "25mW/200mW/600mW", "power"},
		{"Discharge", "45C", "discharge_rate"}, {"Connector", "XT60", "connector"}, {"Weight", "approx. 262 g", "weight"},
		{"Capacity", "1800mAh", "capacity"},
	}
	for _, c := range good {
		if p := MakeParameterForced(c[0], c[1], "u", c[2]); p.CanonKey != c[2] {
			t.Errorf("%s=%q lost (%q)", c[0], c[1], p.CanonKey)
		}
	}
	if p := MakeParameterForced("Battery", "2200mah 3s 35C with Deans", "u", "battery_cells"); p.CanonKey != "battery_cells" || p.ValueCanon == nil || *p.ValueCanon != 3 {
		t.Errorf("cells not extracted: %s %v", p.CanonKey, p.ValueCanon)
	}
}

func TestRecoveredMappings(t *testing.T) {
	for _, c := range [][3]string{{"Input", "3-8S LiPo Battery", "voltage_input"}, {"Power", "4S, 6S", "power"}, {"Input", "2s - 3 s LiPo; 6 - 8 cell NiMH", "voltage_input"}, {"Input", "3~14S (XT30)", "voltage_input"}} {
		if p := MakeParameterForced(c[0], c[1], "u", c[2]); p.CanonKey != "battery_cells" || p.ValueCanon == nil {
			t.Errorf("%q -> %s %v", c[1], p.CanonKey, p.ValueCanon)
		}
	}
	if p := MakeParameterForced("Discharge", "XT60", "u", "discharge_rate"); p.CanonKey != "connector" {
		t.Errorf("XT60 -> %s", p.CanonKey)
	}
	if p := MakeParameterForced("Input voltage", "12V", "u", "voltage_input"); p.CanonKey != "voltage_input" {
		t.Errorf("12V -> %s", p.CanonKey)
	}
	if p := MakeParameterForced("Shaft", "0.25 in", "u", "mount_shaft"); p.CanonKey != "mount_shaft" {
		t.Errorf("inch shaft dropped")
	}
}

func TestAliasWordStart(t *testing.T) {
	if c, _, _ := Canonicalize("Supported Motor Type"); c == "interface" {
		t.Errorf("'port' matched inside 'Supported'")
	}
	if c, _, _ := Canonicalize("USB Port Type"); c != "interface" {
		t.Errorf("USB Port Type -> %q", c)
	}
	if c, _, _ := Canonicalize("UBEC output"); c != "bec_output" {
		t.Errorf("UBEC output -> %q", c)
	}
	if c, _, _ := Canonicalize("Hub Thickness"); c != "hub_size" {
		t.Errorf("Hub Thickness -> %q", c)
	}
}

func TestEdgeKeeps(t *testing.T) {
	for _, c := range [][3]string{{"Cells", "6", "battery_cells"}, {"Capacity(mAh):", "450", "capacity"}, {"Operating Temperature", "-10° to 40° C", "temp_range"}, {"Operating temperature", "-40~80C", "temp_range"}} {
		if p := MakeParameterForced(c[0], c[1], "u", c[2]); p.CanonKey != c[2] {
			t.Errorf("%s=%q -> %q", c[0], c[1], p.CanonKey)
		}
	}
}

func TestKDEPageFields(t *testing.T) {
	p := MakeParameter("Voltage Range", "11.1 V (3S LiPo) - 17.4 V (4S LiHV)", "u")
	if p.CanonKey != "voltage" || p.ValueCanon2 == nil || *p.ValueCanon2 != 17.4 {
		t.Errorf("voltage range high end lost: %s %v", p.CanonKey, p.ValueCanon2)
	}
	for raw, want := range map[string]string{"Stator Poles": "slots", "Magnetic Poles": "poles", "Shaft Length": "shaft_length", "Io (@10V)": "no_load_current", "Mount Pattern": "mount_holes", "Stator Class": "stator_size"} {
		if c, _, _ := Canonicalize(raw); c != want {
			t.Errorf("%s -> %q, want %s", raw, c, want)
		}
	}
	if p := MakeParameter("Lens", "Diagonal: 155° / Horizontal: 118°", "u"); p.CanonKey != "fov" {
		t.Errorf("lens FOV -> %q", p.CanonKey)
	}
	if p := MakeParameter("Lens", "2.1mm", "u"); p.CanonKey == "fov" {
		t.Errorf("focal length mapped as FOV")
	}
}

func TestBalancePlug(t *testing.T) {
	for _, v := range []string{"JST / XH", "JST-XH", "XH", "JST-XHR"} {
		if p := MakeParameterForced("Connector", v, "u", "connector"); p.CanonKey != "balance_connector" {
			t.Errorf("%q -> %s", v, p.CanonKey)
		}
	}
	for _, v := range []string{"XT90", "XT60 / JST-XH", "AS150U"} {
		if p := MakeParameterForced("Connector", v, "u", "connector"); p.CanonKey != "connector" {
			t.Errorf("%q -> %s", v, p.CanonKey)
		}
	}
}

func TestRCInput(t *testing.T) {
	for _, k := range []string{"RC输入", "RC Input"} {
		if p := MakeParameter(k, "1(PPM/SBUS/DSM等)", "u"); p.CanonKey != "rx_protocol" {
			t.Errorf("%s -> %q", k, p.CanonKey)
		}
	}
}

func TestAxleIsShaft(t *testing.T) {
	if p := MakeParameter("Motor axle diameter", "Φ4mm", "u"); p.CanonKey != "shaft" {
		t.Errorf("axle -> %q", p.CanonKey)
	}
}

func TestPortCounts(t *testing.T) {
	for _, c := range []struct{ k, v, want string }{
		{"Power输入(CAN)", "2(5055670871-5055650801)", ""},
		{"UART4接口", "1", ""},
		{"PWM输出", "16", "pwm_outputs"},
		{"RC输入", "1(PPM/SBUS/DSM等)", "rx_protocol"},
		{"功率", "127.5W", "power"},
	} {
		if p := MakeParameter(c.k, c.v, "u"); p.CanonKey != c.want {
			t.Errorf("%s=%s -> %q, want %q", c.k, c.v, p.CanonKey, c.want)
		}
	}
}
