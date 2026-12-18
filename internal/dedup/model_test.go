package dedup

import (
	"fmt"
	"testing"

	"bas-catalog/internal/compat"
)

func shop(id int64, name, brand, cat, url string, specs map[string]compat.CanonParam) Item {
	return Item{ID: id, Name: name, Maker: brand, Brand: brand, Category: cat, URL: url, Specs: specs, Canon: len(specs)}
}

func TestOneModelManyShops(t *testing.T) {
	names := []struct {
		n string
		g int // expected model
	}{
		{"T-Motor F55A Pro II 55A 3-6S AM32 4-in-1 ESC w/ BEC", 1},
		{"T-HOBBY F55APROⅡ 6S 4IN1", 1},
		{"T-Motor F55A Pro II 4-in-1 ESC", 1},
		{"T-Motor F55A Pro III 55A 3-8S AM32 4-in-1 ESC - 30x30", 2},
		{"Регулятор T-Motor F55A ProIII", 2},
		{"T-Hobby F55A Pro III 55A 3-8s 4-in-1 ESC", 2},
		{"T-Motor ULTRA F55A 96K 4IN1 Mini 3-6S ESC 20x20mm", 3},
	}
	var items []Item
	for i, x := range names {
		brand := "T-Motor"
		if x.n[:3] == "T-H" {
			brand = "T-Hobby"
		}
		items = append(items, shop(int64(i+1), x.n, brand, "esc", fmt.Sprintf("https://s%d.com/p", i), nil))
	}
	got := map[int]int{}
	for n, g := range Find(items) {
		for _, m := range g.Members {
			got[m] = n + 1
		}
	}
	for i := range names {
		for j := range names {
			same := got[i] != 0 && got[i] == got[j] || i == j
			if same != (names[i].g == names[j].g) {
				t.Errorf("%q / %q: same=%v", names[i].n, names[j].n, same)
			}
		}
	}
}

func TestRatingsKeepModelsApart(t *testing.T) {
	cases := []struct{ cat, brand, a, b string }{
		{"motor", "Xnova", "Xnova Black Thunder 2207 2100KV Motor", "Xnova Black Thunder 2207 1800KV Racing Motor"},
		{"motor", "T-Motor", "T-Motor Velox V2208 V2 1750KV", "T-Motor Velox V2208 V2 (1750KV/1950KV/2450KV)"},
		{"battery", "Tattu", "Tattu R-Line 1300mAh 6S 95C", "Tattu R-Line 1300mAh 6S 120C"},
		{"battery", "Tattu", "Tattu R-Line V3 1300mAh 6S 120C", "Tattu R-Line V5 1300mAh 6S 120C"},
		{"propeller", "APC Propellers", "APC 15x7E Propeller", "APC 15x8E Propeller"},
		{"propeller", "Gemfan", "Gemfan Hurricane 51466 V2", "Gemfan Hurricane 51477 V2"},
		{"fc", "SpeedyBee", "SpeedyBee F405 V3 Flight Controller", "SpeedyBee F405 V4 Flight Controller"},
	}
	for _, c := range cases {
		gs := Find([]Item{shop(1, c.a, c.brand, c.cat, "https://a.com/x", nil), shop(2, c.b, c.brand, c.cat, "https://b.com/x", nil)})
		if len(gs) != 0 {
			t.Errorf("%q merged with %q", c.a, c.b)
		}
	}
}

func TestLanguageMirror(t *testing.T) {
	sp := map[string]compat.CanonParam{"kv": num(1950), "weight": num(32), "max_current": num(40)}
	a := shop(1, "Silnik bezszczotkowy F60 2207 1950KV", "", "motor", "https://x.pl/pl/silniki/f60", sp)
	b := shop(2, "F60 2207 1950KV brushless motor", "", "motor", "https://x.pl/en/motors/f60", sp)
	if gs := Find([]Item{a, b}); len(gs) != 1 || gs[0].Why != whyMirror {
		t.Fatalf("language mirror not found: %+v", gs)
	}
}
