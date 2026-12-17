package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"bas-catalog/internal/htmlparse"
	"bas-catalog/internal/store"
)

func newTestServer(t *testing.T) *httptest.Server {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.Save(htmlparse.FromPairs("Acme M1", "Acme", "http://x/m",
		[][2]string{{"KV", "320"}, {"Max thrust", "5kg"}, {"Maximum current", "40A"}}))
	st.Save(htmlparse.FromPairs("Acme B1", "Acme", "http://x/b",
		[][2]string{{"Capacity", "9000mAh"}, {"Configuration", "6S"}, {"Discharge Rate", "25C"}}))
	srv := httptest.NewServer(New(st).Handler())
	t.Cleanup(srv.Close)
	return srv
}

func TestAPIStatsAndComponents(t *testing.T) {
	srv := newTestServer(t)

	var stats struct {
		Total      int            `json:"total"`
		ByCategory map[string]int `json:"by_category"`
	}
	getJSON(t, srv.URL+"/api/stats", &stats)
	if stats.Total != 2 {
		t.Errorf("total = %d, want 2", stats.Total)
	}
	if stats.ByCategory["motor"] != 1 || stats.ByCategory["battery"] != 1 {
		t.Errorf("category counts wrong: %v", stats.ByCategory)
	}

	var motors []map[string]any
	getJSON(t, srv.URL+"/api/components?category=motor", &motors)
	if len(motors) != 1 {
		t.Fatalf("motor list = %d, want 1", len(motors))
	}

	var q []map[string]any
	getJSON(t, srv.URL+"/api/components?q=9000mah", &q)
	if len(q) != 1 {
		t.Errorf("spec search '9000mah' = %d, want 1", len(q))
	}
}

func TestAPIToolManifestAndViewer(t *testing.T) {
	srv := newTestServer(t)
	var tool struct {
		Name       string `json:"name"`
		Categories []string
	}
	getJSON(t, srv.URL+"/api/tool", &tool)
	if tool.Name != "bas-catalog" {
		t.Errorf("tool name = %q", tool.Name)
	}
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct == "" || resp.StatusCode != 200 {
		t.Errorf("viewer: status %d, content-type %q", resp.StatusCode, ct)
	}
}

func getJSON(t *testing.T, url string, v any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
}
