package shopify

import "testing"

func TestJSONURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://betafpv.com/products/f405-fc":                  "https://betafpv.com/products/f405-fc.json",
		"https://shop.x.com/collections/motors/products/m2207/": "https://shop.x.com/products/m2207.json",
		"https://x.com/en/products/abc?variant=1":               "https://x.com/products/abc.json",
	} {
		if got, ok := JSONURL(in); !ok || got != want {
			t.Errorf("JSONURL(%s) = %s %v, want %s", in, got, ok, want)
		}
	}
	for _, in := range []string{"https://x.com/blogs/news/a", "https://x.com/products", "https://x.com/products/a/reviews"} {
		if _, ok := JSONURL(in); ok {
			t.Errorf("JSONURL(%s) should not match", in)
		}
	}
}

func TestDecode(t *testing.T) {
	body := []byte(`{"product":{"title":"F405 2-3S AIO Brushless Flight Controller 20A","product_type":"Flight Controller",
	 "body_html":"<p>Specifications</p><ul><li>MCU: STM32F405</li><li>Gyro: ICM42688P</li><li>Input voltage: 2-3S LiPo</li><li>Firmware: Betaflight</li><li>Weight: 4.6g</li></ul><table><tr><td>Shipping</td><td>Free over $99</td></tr></table>"}}`)
	c, err := Decode(body, "https://betafpv.com/products/f405", "2026-12-17T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if c.Category != "fc" {
		t.Errorf("category = %q, want fc", c.Category)
	}
	got := map[string]string{}
	for _, p := range c.Params {
		got[p.CanonKey] = p.ValueText
		if p.RawKey == "Shipping" {
			t.Error("shipping row leaked into specs")
		}
	}
	for _, k := range []string{"mcu", "imu", "firmware", "weight"} {
		if got[k] == "" {
			t.Errorf("missing %s in %v", k, got)
		}
	}
	if _, err := Decode([]byte(`<html>`), "u", "t"); err == nil {
		t.Error("non-json accepted")
	}
}
