package profiles

import "testing"

func TestHobbywingProfile(t *testing.T) {
	p := For("https://www.hobbywing.com/en/products/hm5208hp")
	if p == nil || p.Manufacturer != "Hobbywing" {
		t.Fatalf("expected Hobbywing profile, got %v", p)
	}
	cases := map[string]string{
		"KV":                              "kv",
		"No-load current":                 "idle_current",
		"Maximum current (≤ 25℃)":         "current",
		"Max thrust":                      "max_thrust",
		"Resistance":                      "resistance",
		"Weight（With wire）":               "weight",
		"Motor axle diameter":             "shaft",
		"Something we do not know at all": "",
	}
	for label, want := range cases {
		if got := p.Resolve(label); got != want {
			t.Errorf("Resolve(%q) = %q, want %q", label, got, want)
		}
	}
}

func TestCategoryHints(t *testing.T) {
	p := For("https://hobbywing.com/en/products/x")
	if c := p.CategoryFromLabels([]string{"Material of blades", "Max thrust"}); c != "propeller" {
		t.Errorf("prop page => %q, want propeller", c)
	}
	if c := p.CategoryFromLabels([]string{"Slot& Pole", "KV"}); c != "motor" {
		t.Errorf("motor page => %q, want motor", c)
	}
	if c := p.CategoryFromLabels([]string{"Weight", "Size"}); c != "" {
		t.Errorf("no distinctive label => %q, want empty", c)
	}
}

func TestNoProfileForUnknownHost(t *testing.T) {
	if p := For("https://example.com/x"); p != nil {
		t.Errorf("unknown host should have no profile, got %v", p)
	}
}

func TestTMotorAndMatekProfiles(t *testing.T) {
	tm := For("https://store.tmotor.com/goods.php?id=999")
	if tm == nil || tm.Manufacturer != "T-Motor" || tm.Resolve("最大电流") != "current" {
		t.Errorf("T-Motor profile wrong: %v", tm)
	}
	mk := For("http://www.mateksys.com/?p=7335")
	if mk == nil || mk.Manufacturer != "Matek" || mk.Resolve("MCU") != "mcu" ||
		mk.Resolve("Max.Voltage") != "voltage_input" {
		t.Errorf("Matek profile wrong: %v", mk)
	}
	if c := mk.CategoryFromLabels([]string{"MCU", "OSD"}); c != "fc" {
		t.Errorf("Matek category = %q, want fc", c)
	}
	gp := For("https://www.grepow.com/uav-battery/x.html")
	if gp == nil || gp.Resolve("Minimum Capacity") != "capacity" ||
		gp.Resolve("Configuration") != "battery_cells" {
		t.Errorf("Grepow profile wrong: %v", gp)
	}
	if c := gp.CategoryFromLabels([]string{"Configuration", "Discharge Rate"}); c != "battery" {
		t.Errorf("Grepow category = %q, want battery", c)
	}
}
