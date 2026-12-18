package discover

import (
	"net/url"
	"testing"
)

func TestKey(t *testing.T) {
	cases := map[string]string{
		"www.tmotor.com":             "tmotor.com",
		"shop.hobbywing.com":         "hobbywing.com",
		"www.cuav.net":               "cuav.net",
		"store.abc.com.cn":           "abc.com.cn",
		"szabc.en.made-in-china.com": "szabc.en.made-in-china.com",
		"www.made-in-china.com":      "",
		"en.made-in-china.com":       "",
		"shop1234.1688.com":          "shop1234.1688.com",
		"detail.1688.com":            "",
		"fpvparts.myshopify.com":     "fpvparts.myshopify.com",
		"127.0.0.1":                  "",
	}
	for in, want := range cases {
		if got := Key(in); got != want {
			t.Errorf("Key(%q) = %q, want %q", in, got, want)
		}
	}
	for _, k := range []string{"facebook.com", "beian.miit.gov.cn", "item.taobao.com", "abc.edu.cn"} {
		if !Ignored(Key(k)) && !Ignored(k) {
			t.Errorf("%s should be ignored", k)
		}
	}
}

const cnDrone = `<html lang="zh-CN"><head><title>深圳市飞翼科技有限公司 - 无人机动力系统 | 无刷电机 电调 螺旋桨</title>
<meta name="description" content="专业研发生产无人机无刷电机、电调、螺旋桨，植保机动力系统"></head>
<body><a href="/cart">购物车</a><p>无人机 无人机 无人机 穿越机 FPV 飞控</p>
<a href="https://www.partner-uav.cn/">合作伙伴</a><a href="/links.html">友情链接</a>
<a href="https://www.facebook.com/x">fb</a><a href="https://beian.miit.gov.cn/">粤ICP备12345678号</a>
<p>地址：广东省深圳市宝安区 电话：+86 755 1234 5678</p></body></html>`

func TestClassifyChineseDroneShop(t *testing.T) {
	u, _ := url.Parse("https://www.feiyi-uav.com/")
	p := Parse(cnDrone, u)
	v := Classify("www.feiyi-uav.com", p)
	if !v.China || !v.Drone {
		t.Fatalf("want China+Drone, got %+v", v)
	}
	if v.Segment != "shop" {
		t.Errorf("segment = %q, want shop", v.Segment)
	}
	ext := External(p, "feiyi-uav.com")
	if len(ext) != 1 || ext[0] != "partner-uav.cn" {
		t.Errorf("external = %v", ext)
	}
	lp := LinkPages(p, "www.feiyi-uav.com", 3)
	if len(lp) != 1 || lp[0] != "https://www.feiyi-uav.com/links.html" {
		t.Errorf("link pages = %v", lp)
	}
}

func TestClassifyUnrelated(t *testing.T) {
	u, _ := url.Parse("https://www.bakery.example/")
	p := Parse(`<html><head><title>Best Bakery in Town</title></head><body>Bread, cakes and coffee. Order online.</body></html>`, u)
	v := Classify("www.bakery.example", p)
	if v.Drone || v.China {
		t.Fatalf("unrelated site classified %+v", v)
	}
}

func TestSiteName(t *testing.T) {
	cases := []struct{ title, og, host, want string }{
		{"Home | KiwiQuads", "", "www.kiwiquads.co.nz", "KiwiQuads"},
		{"Cart - Drone Shop Turkey", "", "drone.net.tr", "Drone Shop Turkey"},
		{"首页 - 翼飞教育", "", "iflight-edu.com", "翼飞教育"},
		{"anything", "Next FPV", "nextfpv.com.au", "Next FPV"},
		{"Home", "", "www.example.com", "www.example.com"},
	}
	for _, c := range cases {
		if got := siteName(Page{Title: c.title, SiteName: c.og}, c.host); got != c.want {
			t.Errorf("siteName(%q,%q) = %q, want %q", c.title, c.og, got, c.want)
		}
	}
}
