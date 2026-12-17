package coverage

import (
	"path/filepath"
	"testing"

	"bas-catalog/internal/htmlparse"
	"bas-catalog/internal/store"
)

func TestCompute(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c := htmlparse.FromPairs("Tattu 6S 1300mAh", "Tattu", "https://x.com/p/1",
		[][2]string{{"Capacity", "1300mAh"}, {"Cells", "6S"}, {"Discharge rate", "120C"}})
	if _, err := st.Save(c); err != nil {
		t.Fatal(err)
	}
	rep, err := Compute(st)
	if err != nil {
		t.Fatal(err)
	}
	var bat *Category
	for i := range rep.Categories {
		if rep.Categories[i].Key == "battery" {
			bat = &rep.Categories[i]
		}
	}
	if rep.Components != 1 || bat == nil || bat.Components != 1 || bat.Fill <= 0 || bat.FieldFill["capacity"] != 1 {
		t.Fatalf("battery coverage wrong: %+v", bat)
	}
	if rep.Provenance.Values == 0 || rep.Provenance.WithSource != 1 {
		t.Errorf("provenance = %+v", rep.Provenance)
	}
	if len(rep.Gaps) == 0 {
		t.Error("expected gaps for empty categories")
	}
}
