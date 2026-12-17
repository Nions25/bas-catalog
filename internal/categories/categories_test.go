package categories

import "testing"

func TestFromText(t *testing.T) {
	cases := map[string]string{
		"F722 Flight Controller":                    "fc",
		"F405 AIO FC with 20A 4in1 ESC":             "fc",
		"XRotor F55A Pro II 4in1 ESC":               "esc",
		"2207 1750KV Brushless Motor":               "motor",
		"Gemfan 5136 Props for 2207 motors":         "propeller",
		"Tattu 6S 1300mAh 120C LiPo Battery":        "battery",
		"Z01 AIO Camera 5.8G 25mW VTX":              "vtx",
		"ELRS 2.4G Nano Receiver":                   "rx",
		"M10 GPS Module with Compass":               "gps",
		"Beta65 BNF Micro Whoop Quadcopter":         "drone",
		"Mark4 7inch Quadcopter Frame Kit":          "frame",
		"Whoop LiPo Battery Voltage Checker":        "",
		"1S LiPo Charger Board":                     "",
		"LED Panel Light 600x600":                   "",
		"Air65 Champion Brushless Whoop Frame":      "frame",
		"HX115 115mm HD Toothpick Quad":             "drone",
		"Dolphin Toothpick Drone 4inch":             "drone",
		"Air HD Camera Coaxial Cable":               "",
		"Crown TPU Camera Mount for GoPro9":         "",
		"Taker F405 BLS 80A 8S Stack":               "fc",
		"Taker S80 8S BLS 80A ESC":                  "esc",
		"M10 GPS Module with Ceramic Antenna":       "gps",
		"5.8G VTX Antenna Packet":                   "",
		"GEP-CL35 Performance Frame Parts":          "",
		"F4 1S 12A AIO Brushless Flight Controller": "fc",
		"Racer FPV Racing Drone":                    "drone",
		"Drone Motor 2306":                          "motor",
	}
	for in, want := range cases {
		if got := FromText(in); got != want {
			t.Errorf("FromText(%q) = %q, want %q", in, got, want)
		}
	}
}
