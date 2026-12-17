// coding: utf-8
package profiles

// Matek (mateksys.com) — flight-controller spec table. Only the real spec labels
// are mapped; the large pin-resource table (S1->PB7, UART/I2C pads) is ignored
// because its labels are not in this profile.
func init() {
	Register(&Profile{
		Name:         "matek",
		Manufacturer: "Matek",
		Hosts:        []string{"mateksys.com"},
		MinHits:      3,
		Labels: map[string]string{
			// flight controller
			"mcu":           "mcu",
			"imu":           "imu",
			"osd":           "osd",
			"blackbox":      "blackbox",
			"pwm outputs":   "pwm_outputs",
			"max.voltage":   "voltage_input",
			"max voltage":   "voltage_input",
			"battery input": "voltage_input",
			"current sense": "current_sense",
			"bec":           "bec_output",
			"firmware":      "firmware",
			// receiver (Matek also makes ELRS receivers on this domain)
			"receiver protocol": "rx_protocol",
			"rc protocol":       "rx_protocol",
			"rf frequency":      "frequency",
			"frequency":         "frequency",
			"channels":          "channels",
			"antenna connector": "connector",
			"input voltage":     "voltage_input",
			"pcb size":          "dimensions",
			"weight":            "weight",
		},
		CategoryHints: []CatHint{
			{"receiver protocol", "rx"}, // distinctive — check before FC hints
			{"rf frequency", "rx"},
			{"mcu", "fc"},
			{"osd", "fc"},
		},
	})
}
