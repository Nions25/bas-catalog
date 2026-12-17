package store

import (
	"path/filepath"
	"testing"
)

func TestSourcesUpsertAndList(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	n, err := st.UpsertSources([]Source{
		{Domain: "a.cn", Brand: "Alpha", ProductURL: "https://a.cn/p", Region: "china", China: true, FieldsCount: 5},
		{Domain: "b.com", Brand: "Beta", Region: "united states", FieldsCount: 0},
		{Domain: "a.cn", Brand: "Alpha Updated", China: true, FieldsCount: 9}, // upsert
	})
	if err != nil || n != 3 {
		t.Fatalf("upsert n=%d err=%v", n, err)
	}
	total, china := st.SourceStats()
	if total != 2 || china != 1 {
		t.Errorf("stats total=%d china=%d, want 2/1", total, china)
	}

	// upsert overwrote a.cn
	all, _ := st.ListSources("", "", "", false, 100, 0)
	if len(all) != 2 {
		t.Fatalf("list = %d, want 2", len(all))
	}
	if all[0].Domain != "a.cn" || all[0].Brand != "Alpha Updated" || all[0].FieldsCount != 9 {
		t.Errorf("richest-first/upsert wrong: %+v", all[0])
	}

	cn, _ := st.ListSources("", "", "", true, 100, 0)
	if len(cn) != 1 || cn[0].Domain != "a.cn" {
		t.Errorf("china filter = %+v", cn)
	}
	q, _ := st.ListSources("", "", "beta", false, 100, 0)
	if len(q) != 1 || q[0].Domain != "b.com" {
		t.Errorf("brand search = %+v", q)
	}
}

func TestRegistrableDomain(t *testing.T) {
	cases := map[string]string{
		"store.mad-motor.com": "mad-motor.com",
		"www.iflight.com":     "iflight.com",
		"shop.x.com.cn":       "x.com.cn",
		"radiolink.com.cn":    "radiolink.com.cn",
		"hobbywing.com":       "hobbywing.com",
	}
	for in, want := range cases {
		if got := registrableDomain(in); got != want {
			t.Errorf("registrableDomain(%q) = %q, want %q", in, got, want)
		}
	}
}
