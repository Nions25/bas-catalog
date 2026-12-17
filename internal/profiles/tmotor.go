// coding: utf-8
package profiles

// T-Motor store (store.tmotor.com / tmotor.com) — motor spec table with Chinese
// labels. The profile keeps only these, dropping the throttle-% bench-test table
// and the recommended-propeller table on the same page.
func init() {
	Register(&Profile{
		Name:         "tmotor",
		Manufacturer: "T-Motor",
		Hosts:        []string{"tmotor.com"},
		MinHits:      4,
		Labels: map[string]string{
			"kv值":    "kv",
			"kv":     "kv",
			"电机外观尺寸": "dimensions",
			"电机轴径":   "shaft",
			"空载电流":   "idle_current",
			"最大电流":   "current",
			"最大持续功率": "power",
			"持续功率":   "power",
			"相间内阻":   "resistance",
			"内阻":     "resistance",
			"定子":     "stator_size",
			"槽级数":    "poles",
			"重量":     "weight",
			"最大拉力":   "max_thrust",
			"适配电池":   "battery_cells",
			"工作电压":   "voltage",
		},
	})
}
