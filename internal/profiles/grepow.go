// coding: utf-8
package profiles

// Grepow / Tattu (grepow.com) — UAV LiPo batteries. Specs live in a JSON-LD
// additionalProperty block (not a table), so extraction uses the JSON-LD path;
// the profile keeps only the real battery fields.
func init() {
	Register(&Profile{
		Name:         "grepow",
		Manufacturer: "Tattu / Grepow",
		Hosts:        []string{"grepow.com"},
		MinHits:      3,
		Labels: map[string]string{
			"minimum capacity":   "capacity",
			"capacity":           "capacity",
			"configuration":      "battery_cells",
			"discharge rate":     "discharge_rate", // continuous C-rate (not burst)
			"charge rate":        "charge_rate",
			"net weight":         "weight",
			"weight":             "weight",
			"dimension":          "dimensions",
			"connector":          "connector",
			"balancer connector": "connector",
			"nominal voltage":    "voltage",
		},
		CategoryHints: []CatHint{
			{"configuration", "battery"},
			{"discharge rate", "battery"},
			{"minimum capacity", "battery"},
		},
	})
}
