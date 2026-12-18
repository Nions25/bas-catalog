// Package discover finds new drone-electronics sites by walking the link
// graph: it reads a site's home page (and its links / partners / dealers
// pages), decides whether the site is Chinese and drone-related, and returns
// the other sites it links to.
package discover

import (
	"net"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// Link is an anchor on a page.
type Link struct {
	URL  string
	Text string
}

// Page is a parsed HTML page.
type Page struct {
	Title, Meta, Text string // Text: visible text, capped
	SiteName          string // og:site_name / application-name
	Links             []Link
	Raw               string // first part of the raw HTML (script hosts, cart markup)
}

const textCap = 60000

// Parse extracts title, meta description/keywords, visible text and anchors.
func Parse(htmlText string, base *url.URL) Page {
	var p Page
	if len(htmlText) > 400000 {
		htmlText = htmlText[:400000]
	}
	if len(htmlText) > 120000 {
		p.Raw = htmlText[:120000]
	} else {
		p.Raw = htmlText
	}
	root, err := html.Parse(strings.NewReader(htmlText))
	if err != nil {
		return p
	}
	var text strings.Builder
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, hidden bool) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "svg", "template":
				hidden = true
			case "title":
				if n.FirstChild != nil && p.Title == "" {
					p.Title = strings.TrimSpace(n.FirstChild.Data)
				}
			case "meta":
				var name, content string
				for _, a := range n.Attr {
					switch strings.ToLower(a.Key) {
					case "name", "property":
						name = strings.ToLower(a.Val)
					case "content":
						content = a.Val
					}
				}
				if name == "description" || name == "keywords" || name == "og:title" || name == "og:site_name" {
					p.Meta += " " + content
				}
				if (name == "og:site_name" || name == "application-name") && p.SiteName == "" {
					p.SiteName = strings.TrimSpace(content)
				}
			case "a":
				for _, a := range n.Attr {
					if a.Key == "href" && a.Val != "" && base != nil {
						if r, err := base.Parse(strings.TrimSpace(a.Val)); err == nil && (r.Scheme == "http" || r.Scheme == "https") {
							r.Fragment = ""
							p.Links = append(p.Links, Link{URL: r.String(), Text: strings.TrimSpace(nodeText(n))})
						}
					}
				}
			}
		}
		if n.Type == html.TextNode && !hidden && text.Len() < textCap {
			if t := strings.TrimSpace(n.Data); t != "" {
				text.WriteString(t)
				text.WriteByte(' ')
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, hidden)
		}
	}
	walk(root, false)
	p.Text = text.String()
	return p
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var f func(*html.Node)
	f = func(n *html.Node) {
		if b.Len() > 200 {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == html.ElementNode && n.Data == "img" {
			for _, a := range n.Attr {
				if a.Key == "alt" || a.Key == "title" {
					b.WriteString(" " + a.Val)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// Verdict is what a page tells about its site.
type Verdict struct {
	China, Drone           bool
	ChinaScore, DroneScore int
	Segment                string // shop | supplier | maker | other
	Name                   string // site name for the directory
	Keys                   []string
}

type kw struct {
	re     *regexp.Regexp
	w      int
	strong bool
	label  string
}

// hardware labels: parts a drone is built from (not services or news)
var hardware = map[string]bool{"fc": true, "fc-eco": true, "esc": true, "motor": true, "lipo": true,
	"prop": true, "link": true, "gnss": true, "rc": true, "frame": true, "gimbal": true, "航模/rc": true}

func k(pattern string, w int, strong bool, label string) kw {
	return kw{regexp.MustCompile(pattern), w, strong, label}
}

// droneKW: weighted signals that a site deals in drone / RC-aircraft hardware.
var droneKW = []kw{
	k(`(?i)\bdrones?\b`, 3, true, "drone"),
	k(`(?i)\buavs?\b|unmanned aerial|无人飞行器`, 3, true, "uav"),
	k(`无人机`, 3, true, "无人机"),
	k(`(?i)\bfpv\b|穿越机`, 3, true, "fpv"),
	k(`航模|模型飞机|(?i)\brc (plane|aircraft|airplane|helicopter|heli)s?\b`, 3, true, "航模/rc"),
	k(`(?i)multi-?rotors?|multi-?copters?|quad-?copters?|hexa-?copters?|多旋翼|四旋翼`, 3, true, "multirotor"),
	k(`植保机|(?i)agricultural (drone|uav)|crop.?spray(ing|er) (drone|uav)`, 3, true, "agri"),
	k(`(?i)flight controllers?|autopilot|飞控|自驾仪`, 3, true, "fc"),
	k(`(?i)\bpixhawk\b|\bardupilot\b|\bpx4\b|\bbetaflight\b|\binav\b|\bexpresslrs\b|\belrs\b|\bcrossfire\b`, 3, true, "fc-eco"),
	k(`(?i)\besc\b|electronic speed controllers?|电调`, 2, false, "esc"),
	k(`(?i)brushless motors?|无刷电机|外转子电机|动力系统|propulsion system`, 2, false, "motor"),
	k(`(?i)\blipo\b|li-?po (battery|batteries)|锂聚合物|航模电池|无人机电池|(?i)smart batter(y|ies)`, 2, false, "lipo"),
	k(`(?i)propellers?|螺旋桨|桨叶|碳纤维桨`, 2, false, "prop"),
	k(`(?i)\bgimbals?\b|云台|吊舱|(?i)\bpods?\b`, 1, false, "gimbal"),
	k(`图传|数传|(?i)video transmitters?|\bvtx\b|data ?link|telemetry radio`, 2, false, "link"),
	k(`(?i)\bgnss\b|\brtk\b|\bgps module|定位模块`, 1, false, "gnss"),
	k(`(?i)\bservos?\b|舵机|(?i)\breceivers?\b|接收机|遥控器`, 1, false, "rc"),
	k(`(?i)carbon fiber frames?|机架|(?i)airframes?`, 1, false, "frame"),
}

var (
	icpRe     = regexp.MustCompile(`[京津沪渝冀豫云辽黑湘皖鲁新苏浙赣鄂桂甘晋蒙陕吉闽贵粤青藏川宁琼]\s*ICP\s*[备证]|ICP\s*备\s*\d|ICP备案`)
	cityRe    = regexp.MustCompile(`(?i)\b(shenzhen|guangzhou|dongguan|guangdong|foshan|huizhou|zhuhai|zhongshan|hangzhou|ningbo|zhejiang|jiangsu|suzhou|wuxi|changzhou|nanjing|shanghai|beijing|tianjin|xiamen|fujian|chengdu|sichuan|xi'?an|shaanxi|wuhan|hubei|changsha|hunan|hefei|anhui|qingdao|shandong|jinan|zhengzhou|henan|chongqing|kunming|nanchang|harbin|shenyang|dalian|hong kong)\b|深圳|广州|东莞|广东|佛山|惠州|珠海|中山|杭州|宁波|浙江|江苏|苏州|无锡|常州|南京|上海|北京|天津|厦门|福建|成都|四川|西安|陕西|武汉|湖北|长沙|湖南|合肥|安徽|青岛|山东|济南|郑州|河南|重庆|昆明|南昌|哈尔滨|沈阳|大连|香港`)
	phone86Re = regexp.MustCompile(`\+\s?86|\b0?86[- ]?(755|20|769|21|10|571|574|512|25|592|28|29|27|731|551|532|531|371|23)\b|\b400[- ]?\d{3}[- ]?\d{4}\b`)
	chinaRe   = regexp.MustCompile(`(?i)\bchina\b|\bP\.?R\.?C\b|中国|中華|有限公司`)
	shopRe    = regexp.MustCompile(`(?i)add to cart|add-to-cart|addtocart|加入购物车|立即购买|购物车|shopping cart|/cart\b|checkout|cdn\.shopify\.com|woocommerce|wc-ajax|shopline|shoplazza|\bbuy now\b|放入购物车`)
	supRe     = regexp.MustCompile(`(?i)wholesale|批发|\bsuppliers?\b|\boem\b|\bodm\b|\bmoq\b|厂家|工厂|源头|factory|manufactur(er|ing) (base|plant)|trading co|贸易|alibaba\.com|made-in-china\.com|request (a )?quot|get (a )?quote|询价`)
	makerRe   = regexp.MustCompile(`(?i)\bmanufacturer\b|\br&d\b|研发|自主研发|生产厂|制造商|高新技术企业|high-tech enterprise|our factory|专业生产`)
)

// Classify scores a site from its home page (plus optional extra pages).
func Classify(host string, pages ...Page) Verdict {
	var v Verdict
	if len(pages) == 0 {
		return v
	}
	home := pages[0]
	head := strings.ToLower(home.Title + " " + home.Meta)
	var body strings.Builder
	for _, p := range pages {
		body.WriteString(p.Title + " " + p.Meta + " " + p.Text + " ")
	}
	all := body.String()
	lowAll := strings.ToLower(all)

	strong := false
	hw := 0
	for _, x := range droneKW {
		inHead := x.re.MatchString(head)
		hits := len(x.re.FindAllStringIndex(lowAll, 20))
		if hits == 0 && !inHead {
			continue
		}
		w := x.w
		if hits >= 3 {
			w++
		}
		if inHead {
			w += x.w // what a site calls itself counts double
		}
		v.DroneScore += w
		if x.strong && (inHead || hits >= 2) {
			strong = true
		}
		v.Keys = append(v.Keys, x.label)
		if hardware[x.label] {
			hw++
		}
	}

	h := strings.ToLower(host)
	hard := false // evidence of a Chinese company, not just a Chinese-language page
	switch {
	case strings.HasSuffix(h, ".cn"):
		v.ChinaScore += 3
		hard = true
	case strings.HasSuffix(h, ".hk"):
		v.ChinaScore += 2
		hard = true
	}
	if portalChina(h) {
		v.ChinaScore += 3
		hard = true
	}
	raw := home.Raw
	if icpRe.MatchString(all) || icpRe.MatchString(raw) {
		v.ChinaScore += 4
		hard = true
	}
	if r := cjkShare(all); r > 0.25 {
		v.ChinaScore += 3
	} else if r > 0.08 {
		v.ChinaScore += 1
	}
	if strings.Contains(strings.ToLower(raw), `lang="zh`) {
		v.ChinaScore++
	}
	if cityRe.MatchString(all) {
		v.ChinaScore += 2
		hard = true
	}
	if phone86Re.MatchString(all) {
		v.ChinaScore += 2
		hard = true
	}
	if chinaRe.MatchString(all) {
		v.ChinaScore++
	}
	v.China = v.ChinaScore >= 4 && hard
	// a drone-hardware site: names drones / RC aircraft and sells their parts;
	// Chinese makers of whole drones list fewer part words than parts shops
	v.Drone = strong && v.DroneScore >= 7 && (hw >= 2 || (v.China && hw >= 1))

	switch {
	case portalSupplier(h):
		v.Segment = "supplier"
	case shopRe.MatchString(raw) || shopRe.MatchString(all):
		v.Segment = "shop"
	case supRe.MatchString(all):
		v.Segment = "supplier"
	case makerRe.MatchString(all):
		v.Segment = "maker"
	default:
		v.Segment = "other"
	}
	v.Name = siteName(home, host)
	sort.Strings(v.Keys)
	return v
}

// cjkShare is the share of Han characters among letters.
func cjkShare(s string) float64 {
	var han, letters int
	for i, r := range s {
		if i > 200000 {
			break
		}
		if unicode.Is(unicode.Han, r) {
			han++
			letters++
		} else if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters < 50 {
		return 0
	}
	return float64(han) / float64(letters)
}

var titleSplit = regexp.MustCompile(`\s*[|｜\-–—_·•:：,，]\s*`)

var genericName = regexp.MustCompile(`(?i)^(home|homepage|home page|index|welcome|首页|主页|网站首页|欢迎.*|official (site|website|store)|online (shop|store)|shop|store|cart|products?|default|untitled|new page)$`)

// siteName picks a short site name: og:site_name, else the part of the
// title that names the site (matches the domain, or the first that is not
// "Home" / "首页"), else the domain.
func siteName(p Page, host string) string {
	clip := func(s string) string {
		if r := []rune(s); len(r) > 60 {
			return string(r[:60])
		}
		return s
	}
	if n := strings.Join(strings.Fields(p.SiteName), " "); n != "" && !genericName.MatchString(n) {
		return clip(n)
	}
	label := strings.ToLower(strings.Split(Key(host)+".", ".")[0])
	label = strings.ReplaceAll(label, "-", "")
	var first string
	for _, s := range titleSplit.Split(strings.Join(strings.Fields(p.Title), " "), -1) {
		s = strings.TrimSpace(s)
		if len([]rune(s)) < 2 || genericName.MatchString(s) {
			continue
		}
		flat := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(s, " ", ""), "-", ""))
		if len(label) >= 3 && (strings.Contains(flat, label) || strings.Contains(label, flat)) {
			return clip(s)
		}
		if first == "" {
			first = s
		}
	}
	if first != "" {
		return clip(first)
	}
	return host
}

// ---- site identity --------------------------------------------------------

// portals keep the sub-domain as the resource: each supplier's mini-site on a
// B2B portal is its own resource, the portal itself is only a hub.
var portals = []string{
	"made-in-china.com", "alibaba.com", "1688.com", "hc360.com", "china.cn",
	"myshopify.com", "shopline.com", "myshopline.com", "shoplazza.com", "myshoplaza.com",
	"ecer.com", "tradew.com", "21food.cn",
}

func portalOf(h string) string {
	for _, p := range portals {
		if h == p || strings.HasSuffix(h, "."+p) {
			return p
		}
	}
	return ""
}

func portalChina(h string) bool {
	switch portalOf(h) {
	case "made-in-china.com", "1688.com", "hc360.com", "china.cn":
		return true
	}
	return false
}

func portalSupplier(h string) bool {
	switch portalOf(h) {
	case "made-in-china.com", "alibaba.com", "1688.com", "hc360.com", "china.cn", "ecer.com", "tradew.com":
		return true
	}
	return false
}

// portalRoots are the portals' own front hosts (hubs, never resources).
var portalRoot = regexp.MustCompile(`^(www|en|cn|m|s|b2b|detail|offer|shop|wholesale|sale|business|china|corp|login|passport|help|service|news|my|buyer|seller|rfq|insights|activity|trade|hz|sourcing|resources|edu|cdn|img|image|static|js|css)\.`)

// Key turns a host into the resource identity used in the directory:
// the registrable domain (www.x.com, shop.x.com → x.com), but on B2B portals
// the supplier's sub-domain (abc.en.made-in-china.com).
func Key(host string) string {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if i := strings.LastIndex(h, ":"); i > 0 && !strings.Contains(h, "]") {
		h = h[:i]
	}
	h = strings.TrimPrefix(h, "www.")
	if h == "" || net.ParseIP(h) != nil || !strings.Contains(h, ".") {
		return ""
	}
	if p := portalOf(h); p != "" {
		if h == p || portalRoot.MatchString(h) && strings.Count(h, ".") <= strings.Count(p, ".")+1 {
			return "" // the portal itself
		}
		// abc.en.made-in-china.com, abc.b2b.hc360.com: keep the supplier label
		return h
	}
	return baseDomain(h)
}

func baseDomain(h string) string {
	parts := strings.Split(h, ".")
	n := 2
	if len(parts) >= 3 {
		switch parts[len(parts)-2] {
		case "com", "co", "net", "org", "ac", "gov", "edu", "gen", "ltd":
			if len(parts[len(parts)-1]) == 2 {
				n = 3
			}
		}
	}
	if len(parts) <= n {
		return h
	}
	return strings.Join(parts[len(parts)-n:], ".")
}

// ignored sites are never resources: social networks, search, big
// marketplaces, CDNs, analytics, standards bodies, government.
var ignoredSet = map[string]bool{}

func init() {
	for _, d := range strings.Fields(`
google.com google.cn googleapis.com gstatic.com googletagmanager.com google-analytics.com doubleclick.net goo.gl g.page youtube.com youtu.be
facebook.com fb.com fb.me instagram.com twitter.com x.com t.co linkedin.com pinterest.com reddit.com tiktok.com tumblr.com vk.com ok.ru
whatsapp.com wa.me t.me telegram.org telegram.me discord.gg discord.com skype.com line.me messenger.com snapchat.com threads.net
baidu.com bdstatic.com bdimg.com qq.com gtimg.com weixin.qq.com wechat.com weibo.com weibo.cn sina.com.cn sohu.com 163.com 126.com 126.net
douyin.com bilibili.com hdslb.com zhihu.com toutiao.com ixigua.com kuaishou.com xiaohongshu.com csdn.net cnblogs.com jianshu.com
taobao.com tmall.com jd.com alicdn.com aliyun.com aliyuncs.com alipay.com aliexpress.com aliexpress.us dhgate.com pinduoduo.com yangkeduo.com
amazon.com amazon.co.uk amazon.de amazon.cn amazonaws.com ebay.com ebay.co.uk etsy.com walmart.com temu.com shein.com wish.com banggood.com
apple.com microsoft.com live.com bing.com yahoo.com yandex.ru mail.ru github.com gitlab.com githubusercontent.com stackoverflow.com
wikipedia.org wikimedia.org w3.org schema.org ogp.me gmpg.org creativecommons.org mozilla.org adobe.com java.com
cloudflare.com cloudflareinsights.com jsdelivr.net unpkg.com bootcdn.cn staticfile.org cdnjs.com jquery.com fontawesome.com fonts.net typekit.net
cnzz.com 51.la umeng.com hotjar.com addthis.com sharethis.com addtoany.com disqus.com gravatar.com trustpilot.com zendesk.com tawk.to livechatinc.com zopim.com
paypal.com stripe.com visa.com mastercard.com
shopify.com wordpress.org wordpress.com wix.com wixsite.com squarespace.com weebly.com godaddy.com secureserver.net
miit.gov.cn beian.gov.cn beian.miit.gov.cn gsxt.gov.cn cnnic.cn 12377.cn 12321.cn cyberpolice.cn
mapbox.com openstreetmap.org bit.ly tinyurl.com
`) {
		ignoredSet[d] = true
	}
}

// Ignored reports a resource key that must never become a directory entry.
func Ignored(key string) bool {
	if key == "" || ignoredSet[key] {
		return true
	}
	for _, suf := range []string{".gov.cn", ".edu.cn", ".gov", ".edu", ".mil", ".gov.hk", ".edu.hk"} {
		if strings.HasSuffix(key, suf) {
			return true
		}
	}
	// a registrable domain that is itself on the list (sub-sites of big platforms)
	if b := baseDomain(key); b != key && ignoredSet[b] && portalOf(key) == "" {
		return true
	}
	return false
}

// ---- which internal pages to read ---------------------------------------

var linkPageRe = regexp.MustCompile(`(?i)友情链接|合作伙伴|合作客户|经销商|代理商|销售网点|授权店|links?\b|friends?|partners?|distributors?|dealers?|resellers?|where.?to.?buy|retailers?|agents?|stockists?|brands?\b|品牌`)

// LinkPages picks internal pages that usually list other sites.
func LinkPages(p Page, host string, max int) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range p.Links {
		u, err := url.Parse(l.URL)
		if err != nil || Key(u.Host) != Key(host) {
			continue
		}
		if !linkPageRe.MatchString(l.Text) && !linkPageRe.MatchString(u.Path) {
			continue
		}
		if strings.Contains(u.Path, "/products/") || strings.Contains(u.Path, "/collections/") {
			continue // "brands" collection pages of shops: products, not links
		}
		s := u.String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
		if len(out) >= max {
			break
		}
	}
	return out
}

// External returns the resource keys a page links to (not itself, not ignored).
func External(p Page, self string) []string {
	seen := map[string]bool{self: true}
	var out []string
	for _, l := range p.Links {
		u, err := url.Parse(l.URL)
		if err != nil {
			continue
		}
		key := Key(u.Host)
		if key == "" || seen[key] || Ignored(key) {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

// HubFollow reports an internal hub link worth following (drone topics or
// pagination of a list).
var hubFollowRe = regexp.MustCompile(`(?i)drone|uav|fpv|multirotor|quadcopter|motor|\besc\b|lipo|batter|propell|gimbal|flight.?control|autopilot|rc.?(plane|model|hobby)|hobby|model|无人机|航模|穿越机|电机|电调|电池|螺旋桨|飞控|云台|图传|植保|company|companies|supplier|manufacturer|exhibitor|member|企业|公司|厂家|名录|会员|展商|page=\d|[?&]p=\d|/page/\d|/p\d+|_\d+\.html|list`)

func HubFollow(l Link) bool {
	return hubFollowRe.MatchString(l.URL) || hubFollowRe.MatchString(l.Text)
}
