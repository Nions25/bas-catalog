package store

import (
	"net/url"
	"strings"
	"sync"
	"time"

	"bas-catalog/internal/brands"
)

// Brand vs seller.
//
// The manufacturer column is what the parser could find: the vendor field of a
// shop, a brand at the start of the title, or — when neither names a brand —
// the shop's own name taken from its domain ("moodfpv" for moodfpv.com). That
// last case is not a manufacturer at all, it is where the product is sold.
// Origin splits the two so the catalog never calls a shop a manufacturer:
//
//	brand  — the real manufacturer, or "" when the source did not name one;
//	seller — the site the card was taken from (its domain).

type siteInfo struct {
	segment string
	drone   bool
}

var (
	originMu    sync.Mutex
	originSites map[string]siteInfo
	originAt    time.Time
	originMemo  sync.Map // manufacturer\x00name\x00url → [2]string, reset with originSites
)

// sites returns domain → directory info, cached for five minutes.
func (s *Store) sites() map[string]siteInfo {
	originMu.Lock()
	defer originMu.Unlock()
	if originSites != nil && time.Since(originAt) < 5*time.Minute {
		return originSites
	}
	m := map[string]siteInfo{}
	rows, err := s.db.Query("SELECT domain, COALESCE(segment,''), drone FROM sources")
	if err == nil {
		for rows.Next() {
			var d, seg string
			var dr int
			if rows.Scan(&d, &seg, &dr) == nil {
				m[strings.ToLower(d)] = siteInfo{seg, dr != 0}
			}
		}
		rows.Close()
	}
	originSites, originAt = m, time.Now()
	originMemo.Clear()
	return m
}

// SellerOf is the host of a product URL without "www.".
func SellerOf(productURL string) string {
	u, err := url.Parse(productURL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func squash(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// siteFor finds the directory entry of a host or of one of its parent domains.
func siteFor(host string, m map[string]siteInfo) (siteInfo, bool) {
	for h := host; h != ""; {
		if si, ok := m[h]; ok {
			return si, true
		}
		i := strings.IndexByte(h, '.')
		if i < 0 || !strings.Contains(h[i+1:], ".") {
			break
		}
		h = h[i+1:]
	}
	return siteInfo{}, false
}

// shopSegments are directory site types that sell other companies' products.
var shopSegments = map[string]bool{"shop": true, "supplier": true, "other": true, "": true}

// Origin returns the real brand (or "") and the seller of one component.
func (s *Store) Origin(manufacturer, name, productURL string) (brand, seller string) {
	key := manufacturer + "\x00" + name + "\x00" + productURL
	if v, ok := originMemo.Load(key); ok {
		bs := v.([2]string)
		return bs[0], bs[1]
	}
	defer func() { originMemo.Store(key, [2]string{brand, seller}) }()
	brand, seller = s.origin(manufacturer, productURL)
	if brand == "" {
		// the shop's own house brand: "KiwiQuads 18650 4S1P …" on kiwiquads.co.nz
		// (only in front of the title: "… battery - Avifly" is the shop's signature)
		if hb := wordIn(name, strings.TrimSpace(manufacturer)); hb != "" && !genericLabel[squash(hb)] &&
			strings.HasPrefix(strings.TrimSpace(name), hb) {
			return canonBrand(hb, name), seller
		}
		// the shop named no brand, but the title may ("… SpeedyBee F405 …")
		if br, ok := brands.InTitle(name); ok {
			brand = displayBrand(br.Name)
		}
	}
	return canonBrand(brand, name), seller
}

// brandSpelling gives one spelling to a brand that sources write differently.
var brandSpelling = map[string]string{
	"autelrobotics": "Autel Robotics", "cobramotorsusa": "Cobra Motors", "gaoneng": "Gaoneng", "emaxusa": "EMAX",
	"makeflyeasy": "MakeFlyEasy", "jumperrc": "Jumper", "arkai": "Arkai", "copterlab": "CopterLab", "botlink": "Botlink",
	"droneit": "DroneIT", "nordfpv": "NordFPV", "flymod": "Flymod", "pyrodrone": "Pyrodrone", "uavnavigation": "UAV Navigation",
	"locosystech": "LOCOSYS", "utmtek": "UTMTEK", "feiyutech": "FeiyuTech",
}

// canonBrand applies brandSpelling and separates the two lines of one maker:
// a Grepow page that sells a Tattu pack is a Tattu pack.
func canonBrand(brand, name string) string {
	if c, ok := brandSpelling[squash(brand)]; ok {
		return c
	}
	if brand == "Tattu / Grepow" {
		if strings.Contains(strings.ToLower(name), "tattu") {
			return "Tattu"
		}
		return "Grepow"
	}
	return brand
}

func (s *Store) origin(manufacturer, productURL string) (brand, seller string) {
	seller = SellerOf(productURL)
	m := strings.TrimSpace(manufacturer)
	if m == "" {
		return "", seller
	}
	if br, ok := brands.ByName(m); ok {
		return displayBrand(br.Name), seller
	}
	if seller == "" {
		return m, seller
	}
	// is the value just a label of the seller's domain?
	sm, fromSite := squash(m), false
	for _, lab := range strings.Split(seller, ".") {
		if sm == squash(lab) {
			fromSite = true
			break
		}
	}
	if !fromSite {
		return m, seller // vendor field or title named the brand
	}
	// the site's own name: a manufacturer only on its own site
	if br, ok := brands.ByDomain(seller); ok {
		return displayBrand(br.Name), seller
	}
	if si, ok := siteFor(seller, s.sites()); ok && !shopSegments[si.segment] {
		if genericLabel[sm] { // store.feiyu-tech.com → feiyu-tech
			return siteLabel(seller), seller
		}
		return m, seller
	}
	return "", seller
}

// genericLabel are host labels that name a storefront, not a company.
var genericLabel = map[string]bool{"store": true, "shop": true, "www": true, "en": true, "m": true,
	"global": true, "mall": true, "buy": true, "online": true, "drones": true, "drone": true, "fpv": true, "blog": true}

// siteLabel is the first host label that names the company.
func siteLabel(host string) string {
	labs := strings.Split(host, ".")
	for i, l := range labs {
		if i < len(labs)-1 && !genericLabel[squash(l)] {
			return l
		}
	}
	return host
}

// displayBrand drops technical suffixes such as "HDZero (shop)".
func displayBrand(name string) string {
	if i := strings.Index(name, " ("); i > 0 {
		return name[:i]
	}
	return name
}

// wordIn returns w as spelled in title when title contains it as a whole word
// (case ignored), else "".
func wordIn(title, w string) string {
	if len(w) < 4 {
		return ""
	}
	lt, lw := strings.ToLower(title), strings.ToLower(w)
	if len(lt) != len(title) {
		return "" // lower-casing changed byte offsets; skip rather than mis-slice
	}
	for from := 0; ; {
		i := strings.Index(lt[from:], lw)
		if i < 0 {
			return ""
		}
		i += from
		j := i + len(lw)
		if (i == 0 || !isWordByte(lt[i-1])) && (j == len(lt) || !isWordByte(lt[j])) {
			return title[i:j]
		}
		from = i + 1
	}
}

func isWordByte(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c >= 0x80 }
