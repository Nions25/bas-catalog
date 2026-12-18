package crawl

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"bas-catalog/internal/fetchx"
	"bas-catalog/internal/store"
)

func TestFocusRank(t *testing.T) {
	order := []string{
		"https://dronestore.com/products/emax-eco-2306-motor",
		"https://dronestore.com/akkus/tattu-lipo-6s",
		"https://dronestore.com/products/garden-chair",
		"https://dronestore.com/product-category/stuhl",
		"https://dronestore.com/blog/best-fpv-motor",
	}
	for i, u := range order {
		if got := focusRank(u); got != i {
			t.Errorf("focusRank(%q) = %d, want %d", u, got, i)
		}
	}
	for _, u := range []string{"https://x.com/cart", "https://x.com/motor?orderby=price", "https://x.com/img/motor.jpg"} {
		if focusRank(u) != -1 {
			t.Errorf("%q must be dropped", u)
		}
	}
}

func TestDropTranslations(t *testing.T) {
	got := dropTranslations([]string{"https://x.com/p/a", "https://x.com/de/p/a", "https://x.com/de/p/nur"})
	if len(got) != 2 || got[1] != "https://x.com/de/p/nur" {
		t.Errorf("got %v", got)
	}
}

// A shop whose only sitemap is gzipped and announced in robots.txt, with the
// components listed after many unrelated products.
func TestFocusedSpider(t *testing.T) {
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "User-agent: *\nDisallow: /secret\nSitemap: %s/maps/all.xml.gz\n", srv.URL)
	})
	mux.HandleFunc("/maps/all.xml.gz", func(w http.ResponseWriter, r *http.Request) {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		fmt.Fprint(z, "<urlset>")
		for i := 0; i < 50; i++ {
			fmt.Fprintf(z, "<url><loc>%s/products/garden-%d</loc></url>", srv.URL, i)
		}
		fmt.Fprintf(z, "<url><loc>%s/products/x-motor</loc></url><url><loc>%s/products/known-motor</loc></url></urlset>", srv.URL, srv.URL)
		z.Close()
		w.Header().Set("Content-Type", "application/gzip")
		w.Write(b.Bytes())
	})
	var hits []string
	mux.HandleFunc("/products/", func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		if r.URL.Path == "/products/x-motor" {
			fmt.Fprint(w, product("Motor X 2306", [][2]string{{"KV", "1750KV"}, {"Voltage", "22.2V"}, {"Max current", "24A"}, {"Resistance", "102mΩ"}}))
			return
		}
		fmt.Fprint(w, product("Garden chair", nil))
	})
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s, err := Spider(srv.URL+"/sitemap.xml", Options{
		Store: st, Fetcher: &fetchx.Fetcher{Retries: 1}, MaxPages: 100, MaxDepth: 2, SameHost: true,
		RespectRobots: true, Focus: true, Patience: 5,
		Known: map[string]bool{srv.URL + "/products/known-motor": true},
	})
	if err != nil || s.Components != 1 {
		t.Fatalf("components = %d (err %v), want 1", s.Components, err)
	}
	if s.Fetched > 8 {
		t.Errorf("fetched %d pages, patience should have stopped it", s.Fetched)
	}
	for _, h := range hits {
		if h == "/products/known-motor" {
			t.Error("a known product was read again")
		}
	}
}
