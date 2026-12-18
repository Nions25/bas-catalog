package quality

import "testing"

func TestAssessPage(t *testing.T) {
	const mic, shop = "https://x.en.made-in-china.com/product/a", "https://fpvshop.example/p/a"
	cases := []struct {
		name, cat, url string
		trusted, ok    bool
	}{
		{"Rcinpower Smoox 2306 Plus 2280kv 5 Inch Fpv Racing Brushless Motor", "motor", mic, false, true},
		{"5010 360kv Brushless Motor for RC Multirotor Drone", "motor", mic, false, true},
		{"Powermax PRO AC Motor with ISO 9001 Certification", "motor", mic, false, false},
		{"Customized Micro Motor", "motor", mic, false, false},
		{"51.2V 280ah Lithium Ion Battery Home Solar Energy Storage System", "battery", mic, false, false},
		{"China Factory Al Alloy Shell IP Camera for Port", "camera", mic, false, false},
		{"Portable Suitcase Drone Detection System for Rapid Field Deployment", "drone", mic, false, false},
		{"Vehicle-Mounted Anti-Drone Jammer", "drone", shop, true, false},
		{"Gens Ace 5300mAh 6S LiPo Battery", "battery", shop, false, true},
		{"T-Motor F60 Pro V 2207 Motor", "motor", shop, false, true},
		{"高倍率无人机电池-无人机高倍率电池生产厂家 - 7 - Tattu", "battery", shop, true, false},
		{"HDZero Eco 720p 60fps HD FPV Digital Camera", "camera", shop, false, true},
		{"EFT X6120 Hexacopter Frame for Surveillance Drones", "frame", shop, false, true},
		{"ZOHD MKIII Series FPV Wing Alpha Strike RC Airplane", "drone", shop, true, true},
		{"ZOHD Delta Strike 40A ESC w/ 5V 3A BEC", "esc", shop, false, true},
		{"C-RID Drone Unique Product Identification Code Broadcast Module", "gps", shop, true, true},
		{"High Speed Drone for Strike Ai Target Tracking", "drone", mic, false, false},
		{"36V Water Bottle E-Bike Lithium Battery Pack", "battery", shop, false, false},
		{"L40 Smart Eo/IR Gimbal 18.8km Detection Distance 5MP Drone Camera", "camera", mic, false, true},
		{"Caddx 384/640 Thermal Camera for Uav Surveillance", "camera", mic, false, true},
		{"800m PTZ Camera Airport Surveillance", "camera", mic, true, false},
	}
	for _, c := range cases {
		if v := AssessPage(c.name, c.cat, 6, c.trusted, c.url); v.OK != c.ok {
			t.Errorf("%q: ok=%v (%s), want %v", c.name, v.OK, v.Reason, c.ok)
		}
	}
}
