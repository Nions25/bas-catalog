// coding: utf-8
package profiles

// Hobbywing (hobbywing.com) — the spec table is a matrix: label in column 0,
// one column per product variant. Labels taken from live motor/ESC pages.
func init() {
	Register(&Profile{
		Name:         "hobbywing",
		Manufacturer: "Hobbywing",
		Hosts:        []string{"hobbywing.com"},
		MinHits:      4,
		CategoryHints: []CatHint{
			{"material of props", "propeller"},
			{"material of blades", "propeller"},
			{"propeller adapter", "propeller"},
			{"single blade weight", "propeller"},
			{"non-folding", "propeller"},
			{"桨叶型号", "propeller"},
			{"ultimate tension", "propeller"},
			{"桨夹", "propeller"},
			{"slot& pole", "motor"},
			{"motor axle diameter", "motor"},
			{"no-load current", "motor"},
			{"throttle signal", "esc"},
			{"continuous current", "esc"},
		},
		Labels: map[string]string{
			// motor
			"kv":                        "kv",
			"motor size":                "diameter",
			"slot& pole":                "poles",
			"motor axle diameter":       "shaft",
			"motor mounting dimensions": "mount_holes",
			"battery":                   "battery_cells",
			"no-load current":           "idle_current",
			"maximum current":           "current",
			"max thrust":                "max_thrust",
			"resistance":                "resistance",
			"weight":                    "weight",
			"rated output power":        "power",
			"protection level":          "ip_rating",
			// esc (same site, different table)
			"continuous current":    "current",
			"peak current":          "current_peak",
			"input voltage":         "battery_cells", // value is "6-14S(18-63V)" — cells first
			"lipo cells":            "battery_cells",
			"throttle signal":       "throttle_signal",
			"firmware":              "firmware",
			"protocol":              "protocol",
			"operating temperature": "temp_range",
			"bec":                   "bec_output",
		},
	})
}
