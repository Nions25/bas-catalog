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

func TestFromTextOtherLanguages(t *testing.T) {
	for name, want := range map[string]string{
		"Brushless Regler 40A BLHeli_S":  "esc",
		"SLS Quantum LiPo Akku 6S 22,2V": "battery",
		"Hélices Gemfan 51466":           "propeller",
		"Moteur T-Motor F60 Pro":         "motor",
		"Eliche HQ Durable 5x4.3x3":      "propeller",
		"FrSky Empfänger R-XSR":          "rx",
		"Śmigła Gemfan Hurricane":        "propeller",
		"Бесколлекторный мотор 2207":     "motor",
		"Аккумулятор Li-Po 6S":           "battery",
		"EMAX ブラシレスモーター RS2205":          "motor",
		"Ladegerät für LiPo Akku":        "",
		"Зарядное устройство для аккумулятора Li-Po": "",
		"Antennen Halterung": "",
		"Batería Lipo 2S 2200mAh 30C CNHL conector T/Dean":          "battery",
		"Gens ace 3500mAh 4S LiFe Akku| XT60 Stecker | TX":          "battery",
		"LiPo Pro 6S Battery":                                       "battery",
		"GEPRC TriPro6 O4 Pro 6-Inch Long Range FPV Drone with GPS": "drone",
		"GEPRC Cinebot35 O4 Pro Quadcopter - Choose Receiver":       "drone",
		"SpeedyBee F405 V4 Stack":                                   "fc",
	} {
		if got := FromText(name); got != want {
			t.Errorf("FromText(%q) = %q, want %q", name, got, want)
		}
	}
	if !GroundOrWater("Huina 2S 7.4V 600mAh Battery") || GroundOrWater("Hobbywing XRotor 40A") {
		t.Error("GroundOrWater")
	}
}

func TestFromTextBrandAndStacks(t *testing.T) {
	for name, want := range map[string]string{
		"T Motor - F55A PRO III 8S AM32 4in1 ESC":                       "esc",
		"T-Motor F60 Pro V 2207.5 1950KV Motor":                         "motor",
		"T-Motor F60 Pro V":                                             "motor",
		"T-Motor F7 & F55A Pro II 3-6S 30x30 Stack/Combo (F7 FC / ESC)": "fc",
		"Axisflying Bando5 SE O4 Wide - 6S ELRS mit GPS":                "drone",
		"55L Payload Rtk GPS Agriculture Insecticide Spray Drone":       "drone",
		"GEPRC GEP-M10 GPS Module":                                      "gps",
		"Low Power Zoom Eo Ai Auto-Tracking Drone Pod":                  "camera",
		"4006 Brushless Gimbal Motor":                                   "motor",
		"T-Motor F40 ProII 6S COMBO - 1750 Kv":                          "motor",
		"T-MOTOR VL1040 KV150 VTOL UAV Motor":                           "motor",
		"Phoenix Edge 160A ESC With Cooling Fan":                        "esc",
		"3B-R Motor Protectors":                                         "",
		"3K Uav Carbon Fiber Panels":                                    "",
	} {
		if got := FromText(name); got != want {
			t.Errorf("FromText(%q) = %q, want %q", name, got, want)
		}
	}
}
