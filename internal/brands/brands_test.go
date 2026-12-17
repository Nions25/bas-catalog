package brands

import "testing"

func TestDirectoryIsClean(t *testing.T) {
	seen := map[string]bool{}
	for _, br := range All {
		if br.Name == "" || br.Domain == "" || br.Country == "" || br.Segment == "" || len(br.Cats) == 0 {
			t.Errorf("incomplete entry: %+v", br)
		}
		if seen[br.Domain] {
			t.Errorf("duplicate domain %s", br.Domain)
		}
		seen[br.Domain] = true
	}
	if len(All) < 100 {
		t.Errorf("curated list has %d brands, want >= 100", len(All))
	}
}

func TestTagAndLookup(t *testing.T) {
	if !Tag("shenzhen-uav-parts.com") || !Tag("", "深圳无人机配件") || !Tag("FPV Racing Gear") {
		t.Error("drone sites not tagged")
	}
	if Tag("led-lighting.cn", "LED Panel Lights") {
		t.Error("LED site tagged as drone")
	}
	if br, ok := ByDomain("store.tmotor.com"); !ok || br.Name != "T-Motor" {
		t.Errorf("ByDomain(store.tmotor.com) = %+v %v", br, ok)
	}
}

func TestNameAliases(t *testing.T) {
	names := map[string]bool{}
	for _, b := range All {
		names[b.Name] = true
	}
	for a, n := range nameAliases {
		if !names[n] {
			t.Errorf("alias %q -> unknown brand %q", a, n)
		}
	}
	for in, want := range map[string]string{"TBS Lucid 6S 4in1 ESC 60A": "Team BlackSheep", "MATEKSYS PM20S-2 Power Module": "Matek Systems", "Gemfan D63 props": "Gemfan", "CADDXFPV Ratel Pro": "Caddx / Walksnail"} {
		if b, ok := ByName(in); !ok || b.Name != want {
			t.Errorf("ByName(%q) = %q", in, b.Name)
		}
	}
}

func TestSingleCategory(t *testing.T) {
	if c := SingleCategory("RunCam"); c != "camera" {
		t.Errorf("RunCam -> %q", c)
	}
	if c := SingleCategory("T-Motor"); c != "" {
		t.Errorf("multi-category brand got %q", c)
	}
}
