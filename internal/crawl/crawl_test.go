package crawl

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"bas-catalog/internal/fetchx"
	"bas-catalog/internal/store"
)

func product(title string, rows [][2]string) string {
	s := "<html><head><title>" + title + "</title></head><body><h1>" + title +
		"</h1><table>"
	for _, r := range rows {
		s += fmt.Sprintf("<tr><th>%s</th><td>%s</td></tr>", r[0], r[1])
	}
	return s + "</table></body></html>"
}

func testServer() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "User-agent: *\nDisallow: /private\n")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `<html><body><h1>Shop</h1>
<a href="/p/motor">motor</a> <a href="/p/esc">esc</a>
<a href="/listing">more</a> <a href="/private/secret">secret</a></body></html>`)
	})
	mux.HandleFunc("/listing", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><a href="/p/prop">prop</a></body></html>`)
	})
	mux.HandleFunc("/p/motor", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, product("Motor X", [][2]string{{"KV值", "340KV"}, {"工作电压", "22.2~44.4V"}, {"最大电流", "24A"}, {"内阻", "102mΩ"}}))
	})
	mux.HandleFunc("/p/esc", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, product("ESC Y", [][2]string{{"持续电流", "40A"}, {"适配电池", "3-6S"}, {"支持协议", "DShot600"}, {"固件", "BLHeli_32"}}))
	})
	mux.HandleFunc("/p/prop", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, product("Prop Z", [][2]string{{"桨直径", "18寸"}, {"螺距", "5.5寸"}, {"桨叶数", "2"}, {"桨孔", "4mm"}}))
	})
	mux.HandleFunc("/private/secret", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, product("Secret", [][2]string{{"KV值", "900KV"}, {"工作电压", "14.8V"}, {"最大电流", "30A"}, {"内阻", "50mΩ"}}))
	})
	return httptest.NewServer(mux)
}

func TestSpiderFollowsLinksAndHonorsRobots(t *testing.T) {
	srv := testServer()
	defer srv.Close()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	stats, err := Spider(srv.URL+"/", Options{
		Store: st, Fetcher: &fetchx.Fetcher{}, MaxPages: 20, MaxDepth: 2,
		SameHost: true, MinSpecs: 4, RespectRobots: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Components != 3 {
		t.Errorf("components = %d, want 3 (motor, esc, prop)", stats.Components)
	}
	if stats.SkippedRobots < 1 {
		t.Errorf("robots skip = %d, want >=1 (/private)", stats.SkippedRobots)
	}
	rows, _ := st.ListComponents()
	if len(rows) != 3 {
		t.Errorf("stored %d components, want 3", len(rows))
	}
}

func TestSpiderFromSitemap(t *testing.T) {
	srv := testServer()
	defer srv.Close()
	// add a sitemap that lists two products and a disallowed one
	mux := srv.Config.Handler.(*http.ServeMux)
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprintf(w, `<?xml version="1.0"?><urlset>
<url><loc>%s/p/motor</loc></url>
<url><loc>%s/p/esc</loc></url>
<url><loc>%s/private/secret</loc></url>
</urlset>`, srv.URL, srv.URL, srv.URL)
	})
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	stats, err := Spider(srv.URL+"/sitemap.xml", Options{
		Store: st, Fetcher: &fetchx.Fetcher{}, MaxPages: 20, MaxDepth: 1,
		SameHost: true, MinSpecs: 4, RespectRobots: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Components != 2 {
		t.Errorf("components = %d, want 2 (private skipped by robots)", stats.Components)
	}
}

func TestSameSiteAndProductFirst(t *testing.T) {
	if !SameSite("store.tmotor.com", "www.tmotor.com") || !SameSite("a.x.com.cn", "x.com.cn") || SameSite("x.com", "y.com") {
		t.Error("SameSite wrong")
	}
	u := []string{"https://x.com/blog/news", "https://x.com/products/xrotor-x8", "https://x.com/about"}
	sortProductFirst(u)
	if u[0] != "https://x.com/products/xrotor-x8" {
		t.Errorf("product not first: %v", u)
	}
}

func TestProductCardBeatsListing(t *testing.T) {
	u := []string{
		"http://www.readytosky.com/e_products/Brushless-Motor-1-104.html",
		"http://www.readytosky.com/e_productshow/?267-Readytosky-1104-4000KV-Mini-Brushless-Motor-267.html",
		"https://x.cn/blog/how-to-choose",
		"https://x.cn/goods_detail.php?id=12",
	}
	sortProductFirst(u)
	if !strings.Contains(u[0], "productshow") && !strings.Contains(u[0], "goods_detail") {
		t.Fatalf("product card not first: %v", u)
	}
	if !strings.Contains(u[1], "productshow") && !strings.Contains(u[1], "goods_detail") {
		t.Fatalf("second product card not before listing: %v", u)
	}
	if !strings.Contains(u[3], "/blog/") {
		t.Fatalf("blog not last: %v", u)
	}
}
