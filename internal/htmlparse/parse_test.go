package htmlparse

import "testing"

const cnMotor = `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8">
<title>MN5008</title></head><body><h1>MN5008 电机</h1>
<h2>技术参数</h2><table>
<tr><th>型号</th><td>MN5008</td></tr>
<tr><th>KV值</th><td>340KV</td></tr>
<tr><th>工作电压</th><td>22.2~44.4V</td></tr>
<tr><th>最大电流(A)</th><td>24A</td></tr>
<tr><th>内阻</th><td>102mΩ</td></tr>
<tr><th>电机轴径</th><td>4mm</td></tr>
</table></body></html>`

func TestJSONLDNestedBattery(t *testing.T) {
	const page = `<html><head><script type="application/ld+json">
	{"@type":"Product","additionalProperty":[[
	  {"name":"Minimum Capacity","value":"9000mAh"},
	  {"name":"Configuration","value":"6S1P / 22.2V / 6 cells"},
	  {"name":"Discharge Rate","value":"25C"},
	  {"name":"Net Weight","value":"1173g"}
	]]}</script></head><body><h1>Tattu 6S 9000mAh</h1></body></html>`
	c := Parse(page, "https://www.grepow.com/uav-battery/x.html", "2026-01-01T00:00:00Z", "", "", "utf-8")
	if c.Category != "battery" {
		t.Errorf("category = %q, want battery", c.Category)
	}
	have := map[string]bool{}
	for _, p := range c.Params {
		have[p.CanonKey] = true
	}
	for _, k := range []string{"capacity", "battery_cells", "discharge_rate", "weight"} {
		if !have[k] {
			t.Errorf("missing battery field %q", k)
		}
	}
}

func TestParseClassifiesMotor(t *testing.T) {
	c := Parse(cnMotor, "https://store.tmotor.com/goods/x", "2026-01-01T00:00:00Z", "", "", "utf-8")
	if c.Manufacturer != "T-Motor" {
		t.Errorf("manufacturer = %q, want T-Motor (adapter)", c.Manufacturer)
	}
	if c.Category != "motor" {
		t.Errorf("category = %q, want motor", c.Category)
	}
	if c.Lang != "zh" {
		t.Errorf("lang = %q, want zh", c.Lang)
	}
	have := map[string]bool{}
	for _, p := range c.Params {
		have[p.CanonKey] = true
	}
	for _, k := range []string{"kv", "voltage", "current", "resistance", "shaft"} {
		if !have[k] {
			t.Errorf("missing canon key %q", k)
		}
	}
}
