package units

import "testing"

func p(f float64) *float64 { return &f }

func TestToCanonical(t *testing.T) {
	v, u := ToCanonical(p(1), "kg", "g")
	if *v != 1000 || u != "g" {
		t.Errorf("1 kg => %v %q, want 1000 g", *v, u)
	}
	v, u = ToCanonical(p(340), "KV", "rpm/V")
	if *v != 340 || u != "kv" {
		t.Errorf("340 KV => %v %q, want 340 kv", *v, u)
	}
	v, u = ToCanonical(p(102), "mΩ", "mΩ")
	if *v != 102 || u != "mohm" {
		t.Errorf("102 mΩ => %v %q, want 102 mohm", *v, u)
	}
	// bare number uses the hint unit
	v, u = ToCanonical(p(24), "", "A")
	if *v != 24 || u != "A" {
		t.Errorf("24 (hint A) => %v %q, want 24 A", *v, u)
	}
}
