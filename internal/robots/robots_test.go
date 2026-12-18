package robots

import "testing"

func TestAllowed(t *testing.T) {
	r := Parse("User-agent: *\nDisallow: /cart\nDisallow: /*?orderby=\nDisallow: /*.pdf$\nAllow: /cart/help\nDisallow:\nCrawl-delay: 10\nSitemap: https://x.com/map.xml\n", "bas-catalog")
	for p, want := range map[string]bool{
		"/": true, "/cart": false, "/cart/1": false, "/cart/help": true,
		"/shop?orderby=price": false, "/shop?page=2": true, "/a/b.pdf": false, "/a/b.pdf?x=1": true,
	} {
		if got := r.Allowed(p); got != want {
			t.Errorf("Allowed(%q) = %v, want %v", p, got, want)
		}
	}
	if r.CrawlDelay != 10 || len(r.Sitemaps) != 1 || r.Sitemaps[0] != "https://x.com/map.xml" {
		t.Errorf("delay %v, sitemaps %v", r.CrawlDelay, r.Sitemaps)
	}
	if all := Parse("User-agent: *\nDisallow: /", "x"); all.Allowed("/anything") {
		t.Error("Disallow: / must block everything")
	}
}
