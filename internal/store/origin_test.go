package store

import (
	"path/filepath"
	"testing"
)

func TestOriginBrandVsSeller(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.UpsertSources([]Source{{Domain: "moodfpv.com"}, {Domain: "allxianfei.com"}, {Domain: "tyi-model.en.made-in-china.com"}, {Domain: "feiyu-tech.com"}})
	st.MarkDrone([]string{"moodfpv.com"}, "shop")
	st.MarkDrone([]string{"allxianfei.com"}, "maker")
	st.MarkDrone([]string{"feiyu-tech.com"}, "maker")
	st.MarkDrone([]string{"tyi-model.en.made-in-china.com"}, "supplier")
	originSites = nil // drop the cache of other tests
	originMemo.Clear()

	cases := []struct{ manu, url, brand, seller string }{
		{"moodfpv", "https://moodfpv.com/p/x", "", "moodfpv.com"},                  // shop name, not a maker
		{"Mood FPV", "https://www.moodfpv.com/p/x", "", "moodfpv.com"},             // same, other spelling
		{"T-Motor", "https://moodfpv.com/p/x", "T-Motor", "moodfpv.com"},           // brand sold by a shop
		{"gemfan", "https://moodfpv.com/p/x", "Gemfan", "moodfpv.com"},             // alias → curated name
		{"allxianfei", "https://allxianfei.com/p", "allxianfei", "allxianfei.com"}, // maker's own site
		{"tyi-model", "https://tyi-model.en.made-in-china.com/p", "", "tyi-model.en.made-in-china.com"},
		{"HDZero (shop)", "https://hd-zero.com/p", "HDZero", "hd-zero.com"},
		{"shop", "https://shop.addictiverc.com/products/x", "", "shop.addictiverc.com"}, // shop subdomain
		{"", "https://moodfpv.com/p", "", "moodfpv.com"},
		{"store", "https://store.feiyu-tech.com/p", "feiyu-tech", "store.feiyu-tech.com"},
		{"tattuworld", "https://www.tattuworld.com/x", "Tattu", "tattuworld.com"},
	}
	for _, c := range cases {
		b, s := st.Origin(c.manu, "", c.url)
		if b != c.brand || s != c.seller {
			t.Errorf("Origin(%q, %q) = %q, %q; want %q, %q", c.manu, c.url, b, s, c.brand, c.seller)
		}
	}
	if b, _ := st.Origin("moodfpv", "Mạch Điều Khiển SpeedyBee F405 AIO 40A", "https://moodfpv.com/p"); b != "SpeedyBee" {
		t.Errorf("brand from title = %q, want SpeedyBee", b)
	}
	if b, _ := st.Origin("yourfpv", "Rekon 4 FR Freestyle Frame Kit", "https://yourfpv.co.uk/p"); b != "Rekon FPV" {
		t.Errorf("first word of brand = %q, want Rekon FPV", b)
	}
	for title, want := range map[string]string{
		"Batería Lipo 6S 1300 mAh CNHL Black Series V2": "CNHL",
		"GAONENG GNB LiHV 6S 1300mAh":                   "Gaoneng",
		"SIYI MK15 Smart Controller":                    "SIYI",
		"Hard drive with dji sticker":                   "", // lower-case short name does not count
		"Professional High Altitude Cleaning Drone":     "",
	} {
		if b, _ := st.Origin("shop", title, "https://shop.addictiverc.com/p"); b != want {
			t.Errorf("InTitle(%q) brand = %q, want %q", title, b, want)
		}
	}
	if b, _ := st.Origin("moodfpv", "MoodFPV 18650 4S1P pack", "https://moodfpv.com/p"); b != "MoodFPV" {
		t.Errorf("house brand = %q, want MoodFPV", b)
	}
	if b, _ := st.Origin("moodfpv", "Jumper wire 10cm", "https://moodfpv.com/p"); b != "" {
		t.Errorf("jumper wire got brand %q", b)
	}
	if b, _ := st.Origin("moodfpv", "XYZ 2207 motor gemfanish", "https://moodfpv.com/p"); b != "" {
		t.Errorf("partial word matched brand %q", b)
	}
}
