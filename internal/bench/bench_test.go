package bench

import (
	"path/filepath"
	"strings"
	"testing"

	"bas-catalog/internal/htmlparse"
	"bas-catalog/internal/store"
)

func TestRunAndScore(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c := htmlparse.FromPairs("MN5008 KV340", "T-Motor", "https://store.tmotor.com/p/mn5008",
		[][2]string{{"KV", "340"}, {"Max thrust", "4500g"}, {"Max current", "30A"}})
	c.Category = "motor"
	if _, err := st.Save(c); err != nil {
		t.Fatal(err)
	}
	ms, err := Run(st)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != len(Questions) {
		t.Fatalf("metrics %d, want %d", len(ms), len(Questions))
	}
	if !ms[1].Resolved || ms[1].Sourced == 0 { // q02: T-Motor motors
		t.Errorf("q02 should be grounded: %+v", ms[1])
	}
	ps := Prompts(ms)
	if len(ps) != 2*len(ms) || !strings.Contains(ps[3].User, "ДАННЫЕ КАТАЛОГА") || strings.Contains(ps[2].User, "ДАННЫЕ КАТАЛОГА") {
		t.Error("prompt pairs malformed")
	}

	scores, err := ScoreAnswers(st, []Answer{
		{ID: "q02", Variant: "with", Text: "T-Motor MN5008 KV340: тяга 4500g, ток 30A (https://store.tmotor.com/p/mn5008)"},
		{ID: "q02", Variant: "without", Text: "T-Motor MN9999 KV120 даёт 7000g, см. https://example.com/x"},
	})
	if err != nil {
		t.Fatal(err)
	}
	w, wo := scores[0], scores[1] // sorted: "with" < "without"
	if w.Variant != "with" || w.URLsInCatalog != 1 || w.PartsInCatalog == 0 || w.SpecMatches < 2 {
		t.Errorf("grounded answer scored wrong: %+v", w)
	}
	if wo.URLsInCatalog != 0 || wo.PartsUnverified == 0 || wo.SpecMatches != 0 {
		t.Errorf("hallucinated answer scored wrong: %+v", wo)
	}
}
