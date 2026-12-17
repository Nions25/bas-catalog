package query

import "testing"

func TestMatchText(t *testing.T) {
	hay := "MSC 21x6.3 hobbywing-msc-21x63 Hobbywing"
	for _, q := range []string{"msc 21x6.3", "MSC 21×6.3", "hobbywing 21x63", "21x6,3"} {
		if !matchText(q, hay) {
			t.Errorf("%q should match", q)
		}
	}
	if matchText("msc 20x6", hay) {
		t.Error("20x6 must not match 21x6.3")
	}
}
