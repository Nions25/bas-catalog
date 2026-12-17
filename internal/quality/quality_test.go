package quality

import "testing"

func TestGenericName(t *testing.T) {
	for _, n := range []string{"", "Products", "-Products", "Our Products", "产品中心",
		"Products | Acme Ltd", "输电线路监测 - 输电线路在线监测|输电在线检测摄像机|输电线路远程适配监控装置|输电线路三跨图像检测装置|输电线路三跨视频检测装置|输电线路防山火在线检测装置 - 深圳市"} {
		if !GenericName(n) {
			t.Errorf("GenericName(%q) = false, want true", n)
		}
	}
	for _, n := range []string{"XRotor X8 Plus", "MN5008 KV340", "Tattu 6S 22000mAh", "H743-WING V3"} {
		if GenericName(n) {
			t.Errorf("GenericName(%q) = true, want false", n)
		}
	}
}

func TestAssess(t *testing.T) {
	if v := Assess("XRotor X8", "motor", 5); !v.OK {
		t.Fatalf("real motor rejected: %s", v.Reason)
	}
	cases := []struct {
		name, cat string
		n         int
	}{
		{"", "motor", 5},          // no name
		{"Products", "motor", 5},  // nav page
		{"LED Panel", "", 5},      // not a drone category
		{"XRotor X8", "motor", 1}, // too few specs
	}
	for _, c := range cases {
		if v := Assess(c.name, c.cat, c.n); v.OK {
			t.Errorf("Assess(%q,%q,%d) passed, want rejected", c.name, c.cat, c.n)
		}
	}
}

func TestArticleTitle(t *testing.T) {
	for _, n := range []string{
		"Why Choose the GEMFAN 5129 YUKI 5 Inch Tri-blade FPV Propeller for Racing Drones?",
		"How to Choose an 11-Inch Heavy Lift Drone Propeller for Professional FPV Cinematic Filming",
		"Choosing the Right Cinelifter Propeller: Why the GEMFAN 1308-3 Deserves Attention",
		"GEMFAN 2928-3 vs 3018-3: which to pick",
	} {
		if !ArticleTitle(n) {
			t.Errorf("article not caught: %q", n)
		}
	}
	for _, n := range []string{"GEMFAN Hurricane 51466 V2 3-Blade Propeller", "T-Motor MN5008 KV340", "Best-Tech F405 FC"} {
		if ArticleTitle(n) {
			t.Errorf("product flagged as article: %q", n)
		}
	}
}

func TestAssessSite(t *testing.T) {
	// CCTV encoder on an unknown site, classified "gps" from a stray key
	if v := AssessSite("H.265 HDMI Video Encoder", "gps", 3, false); v.OK {
		t.Error("untrusted site with non-drone title accepted")
	}
	if v := AssessSite("H.265 HDMI Video Encoder", "gps", 3, true); !v.OK {
		t.Error("trusted drone-brand site rejected")
	}
	if v := AssessSite("M10 GPS Module", "gps", 3, false); !v.OK {
		t.Error("drone title on untrusted site rejected")
	}
}

func TestAccessoryRejected(t *testing.T) {
	for _, n := range []string{"ISDT 608AC LiPo Battery Charger", "XT60 Pigtail Cable 12AWG", "BetaFPV T-Shirt", "Prop Guard for Meteor65", "Battery Strap 20x250mm", "Lipo Safe Bag"} {
		if v := Assess(n, "battery", 5); v.OK {
			t.Errorf("%q accepted", n)
		}
	}
	for _, n := range []string{"M10 GPS Module with Ceramic Antenna", "F405 Stack with Mount Screws", "ELRS 2.4G Receiver with T Antenna", "2207 Motor with Replacement Screws"} {
		if v := Assess(n, "gps", 5); !v.OK {
			t.Errorf("%q rejected: %s", n, v.Reason)
		}
	}
}

func TestGroundAndCastleAccessories(t *testing.T) {
	for _, n := range []string{"SENSORLESS MOTOR: 1:18th SCALE MOTOR, INRUNNER, 0808-5300KV", "MAMBA X 1/10 Scale Sensored ESC", "ACCESSORIES: END CAP REPLACEMENT KIT PHOENIX EDGE 75", "Crawler ESC 2S", "ACCESSORIES: SENSOR HARNESS, X-SERIES"} {
		if v := Assess(n, "esc", 5); v.OK {
			t.Errorf("%q accepted", n)
		}
	}
	if v := Assess("PHOENIX EDGE HV 120 ESC", "esc", 5); !v.OK {
		t.Errorf("aircraft ESC rejected: %s", v.Reason)
	}
}
