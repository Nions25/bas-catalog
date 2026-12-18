package brands

import "testing"

func TestTitlePrefixAliases(t *testing.T) {
	for title, want := range map[string]string{
		"HQ Durable Prop T3.1X3X4 Black":          "HQProp",
		"GF 1940 Hulkie Durable 3 Blade":          "Gemfan",
		"APC B10x7E 2-Blade Propeller (CCW)":      "APC Propellers",
		"XILO Stax V3 F4 Flight Controller":       "Lumenier",
		"Triumph Lucid 90A 3-12S AM32 ESC - NDAA": "Lumenier",
	} {
		if br, ok := ByName(title); !ok || br.Name != want {
			t.Errorf("ByName(%q) = %q, want %q", title, br.Name, want)
		}
	}
}
