// Package brands is the curated directory of drone-electronics manufacturers:
// the companies whose sites the catalog is built from. Each entry names the
// brand, its official domain, country, market segment and the component
// categories it makes, plus an optional start URL for the spider (a product
// listing or sitemap). The 10k-site import gives breadth; this list gives the
// drone-specific core, and Tag() finds more drone makers inside the import.
package brands

import (
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Brand is one manufacturer.
type Brand struct {
	Name    string
	Domain  string
	Country string   // ISO-ish: CN, US, DE, ...
	Segment string   // fpv | industrial | agri | power | nav | link | payload | rc
	Cats    []string // component categories it makes
	Start   string   // spider start (listing page or sitemap), optional
}

func b(name, domain, country, segment, cats string, start ...string) Brand {
	s := ""
	if len(start) > 0 {
		s = start[0]
	}
	return Brand{name, domain, country, segment, strings.Fields(cats), s}
}

// All is the curated list. Domains are official manufacturer sites.
var All = []Brand{
	// --- propulsion: motors / ESC / props (China) ---
	b("T-Motor", "tmotor.com", "CN", "industrial", "motor esc propeller fc", "https://store.tmotor.com/sitemap.xml"),
	// --- added for store-API import (own shops of manufacturers) ---
	b("NewBeeDrone", "newbeedrone.com", "US", "fpv", "motor fc frame drone"),
	b("Rekon FPV", "rekonfpv.com", "US", "fpv", "frame drone"),
	b("Mepsking", "mepsking.com", "CN", "fpv", "motor esc fc"),
	b("Ovonic", "ovonicshop.com", "CN", "power", "battery"),
	b("Sub250", "sub250.com", "CN", "fpv", "frame drone"),
	b("RCINPOWER", "rcinpower.com", "CN", "fpv", "motor"),
	b("FlyFishRC", "flyfishrc.com", "CN", "fpv", "frame drone"),
	b("DarwinFPV", "darwinfpv.com", "CN", "fpv", "drone frame fc"),
	b("HDZero (shop)", "hd-zero.com", "US", "fpv", "vtx camera"),
	b("EMAX USA", "emax-usa.com", "US", "fpv", "motor esc drone"),
	b("ARK Electronics", "arkelectron.com", "US", "nav", "fc esc gps"),
	b("Emlid", "emlid.com", "LV", "nav", "gps"),
	b("Drotek", "drotek.com", "FR", "nav", "gps fc"),
	b("AtomRC", "atomrc.com", "CN", "fpv", "frame drone"),
	b("HEEWING", "heewing.com", "CN", "fpv", "frame drone"),
	b("Sonicmodell", "sonicmodell.com", "CN", "fpv", "frame"),
	b("Makerfire", "makerfire.com", "CN", "fpv", "drone"),
	b("Eachine", "eachine.com", "CN", "fpv", "drone camera vtx"),
	b("Tarot", "tarotrc.com", "CN", "industrial", "frame motor"),
	b("FETtec", "fettec.net", "DE", "fpv", "esc fc"),
	b("Aocoda-RC", "aocoda-rc.com", "CN", "fpv", "fc esc"),
	b("Hobbywing", "hobbywing.com", "CN", "industrial", "esc motor propeller power_module", "https://www.hobbywing.com/en/sitemap.xml"),
	b("SunnySky", "rcsunnysky.com", "CN", "fpv", "motor"),
	b("BrotherHobby", "brotherhobby.com", "CN", "fpv", "motor"),
	b("MAD Motor", "mad-motor.com", "CN", "industrial", "motor esc propeller"),
	b("Dualsky", "dualsky.com", "CN", "rc", "motor esc battery"),
	b("Flycolor", "flycolor.net", "CN", "fpv", "esc"),
	b("Gemfan", "gemfanhobby.com", "CN", "fpv", "propeller"),
	b("HQProp", "hqprop.com", "CN", "fpv", "propeller"),
	b("DALPROP", "dalprop.com", "CN", "fpv", "propeller"),
	b("Axisflying", "axisflying.com", "CN", "fpv", "motor frame"),
	b("Readytosky", "readytosky.com", "CN", "fpv", "motor esc fc frame"),
	// --- FPV electronics (China) ---
	b("iFlight", "iflight.com", "CN", "fpv", "motor fc esc frame", "https://shop.iflight.com/sitemap.xml"),
	b("Foxeer", "foxeer.com", "CN", "fpv", "fc esc gps rx"),
	b("RunCam", "runcam.com", "CN", "payload", "camera"),
	b("Caddx / Walksnail", "caddxfpv.com", "CN", "payload", "camera vtx"),
	b("BetaFPV", "betafpv.com", "CN", "fpv", "fc esc motor rx frame battery", "https://betafpv.com/sitemap.xml"),
	b("Diatone", "diatone.us", "CN", "fpv", "fc esc frame"),
	b("SpeedyBee", "speedybee.com", "CN", "fpv", "fc esc", "https://www.speedybee.com/sitemap.xml"),
	b("Holybro", "holybro.com", "CN", "industrial", "fc gps power_module esc", "https://holybro.com/sitemap.xml"),
	b("Matek Systems", "mateksys.com", "CN", "fpv", "fc gps power_module rx"),
	b("Flywoo", "flywoo.net", "CN", "fpv", "fc esc motor frame"),
	b("EMAX", "emaxmodel.com", "CN", "fpv", "motor esc fc"),
	b("GEPRC", "geprc.com", "CN", "fpv", "fc esc motor frame", "https://geprc.com/sitemap.xml"),
	b("HGLRC", "hglrc.com", "CN", "fpv", "fc esc motor"),
	b("JHEMCU", "jhemcu.com", "CN", "fpv", "fc esc"),
	b("HAKRC", "hakrc.com", "CN", "fpv", "fc esc"),
	b("SkyStars", "skystars-rc.com", "CN", "fpv", "fc esc"),
	b("Happymodel", "happymodel.cn", "CN", "fpv", "fc rx motor"),
	b("RushFPV", "rushfpv.net", "CN", "fpv", "vtx fc"),
	b("AKK", "akktek.com", "CN", "fpv", "vtx camera"),
	// --- radio links / receivers ---
	b("RadioMaster", "radiomasterrc.com", "CN", "rc", "rx"),
	b("Jumper", "jumper.xyz", "CN", "rc", "rx"),
	b("FrSky", "frsky-rc.com", "CN", "rc", "rx"),
	b("FlySky", "flysky-cn.com", "CN", "rc", "rx"),
	b("RadioLink", "radiolink.com.cn", "CN", "rc", "rx fc"),
	b("Team BlackSheep", "team-blacksheep.com", "HK", "link", "rx vtx"),
	b("ImmersionRC", "immersionrc.com", "IE", "link", "vtx rx"),
	b("SIYI", "siyi.biz", "CN", "link", "rx payload"),
	b("Microhard", "microhardcorp.com", "CA", "link", "link"),
	b("Doodle Labs", "doodlelabs.com", "US", "link", "link"),
	b("Silvus Technologies", "silvustechnologies.com", "US", "link", "link"),
	b("RFDesign", "rfdesign.com.au", "AU", "link", "link"),
	b("Spektrum", "spektrumrc.com", "US", "rc", "rx esc battery"),
	b("Futaba", "futabausa.com", "JP", "rc", "rx"),
	b("Graupner", "graupner.com", "DE", "rc", "rx esc"),
	b("Jeti", "jetimodel.com", "CZ", "rc", "rx"),
	// --- autopilots / navigation ---
	b("CUAV", "cuav.net", "CN", "industrial", "fc gps power_module"),
	b("CubePilot", "cubepilot.org", "AU", "industrial", "fc gps"),
	b("mRobotics", "mrobotics.io", "US", "industrial", "fc gps"),
	b("ModalAI", "modalai.com", "US", "industrial", "fc"),
	b("Auterion", "auterion.com", "CH", "industrial", "fc"),
	b("JIYI", "jiyiuav.com", "CN", "agri", "fc"),
	b("Beitian", "beitian.com", "CN", "nav", "gps"),
	b("u-blox", "u-blox.com", "CH", "nav", "gps"),
	b("Septentrio", "septentrio.com", "BE", "nav", "gps"),
	b("Unicore", "unicorecomm.com", "CN", "nav", "gps"),
	b("ComNav", "comnavtech.com", "CN", "nav", "gps"),
	b("Allystar", "allystar.com", "CN", "nav", "gps"),
	b("Quectel", "quectel.com", "CN", "nav", "gps link"),
	b("VectorNav", "vectornav.com", "US", "nav", "imu"),
	b("SBG Systems", "sbg-systems.com", "FR", "nav", "imu gps"),
	b("Benewake", "benewake.com", "CN", "nav", "rangefinder"),
	b("LightWare", "lightwarelidar.com", "ZA", "nav", "rangefinder"),
	b("Ainstein", "ainstein.ai", "US", "nav", "radar"),
	b("Nanoradar", "nanoradar.cn", "CN", "nav", "radar"),
	b("Livox", "livoxtech.com", "CN", "payload", "lidar"),
	// --- power: batteries / chargers ---
	b("Tattu / Grepow", "grepow.com", "CN", "power", "battery", "https://www.grepow.com/sitemap.xml"),
	b("Tattu", "genstattu.com", "CN", "power", "battery"),
	b("Gens Ace", "gensace.de", "CN", "power", "battery"),
	b("CNHL", "chinahobbyline.com", "CN", "power", "battery"),
	b("Molicel", "molicel.com", "TW", "power", "battery"),
	b("Amprius", "amprius.com", "US", "power", "battery"),
	b("ISDT", "isdt.co", "CN", "power", "charger"),
	b("SkyRC", "skyrc.com", "CN", "power", "charger"),
	b("ToolkitRC", "toolkitrc.com", "CN", "power", "charger"),
	// --- propulsion (rest of world) ---
	b("KDE Direct", "kdedirect.com", "US", "industrial", "motor esc propeller"),
	b("Vertiq", "vertiq.co", "US", "industrial", "motor esc"),
	b("ePropelled", "epropelled.com", "US", "industrial", "motor esc"),
	b("Scorpion", "scorpionsystem.com", "HK", "rc", "motor esc"),
	b("Kontronik", "kontronik.com", "DE", "rc", "esc motor"),
	b("Castle Creations", "castlecreations.com", "US", "rc", "esc motor"),
	b("APC Propellers", "apcprop.com", "US", "rc", "propeller"),
	b("Xoar", "xoarintl.com", "TW", "industrial", "propeller"),
	b("Mejzlik", "mejzlik.eu", "CZ", "industrial", "propeller"),
	b("Neumotors", "neumotors.com", "US", "rc", "motor"),
	b("maxon", "maxongroup.com", "CH", "industrial", "motor"),
	b("Lumenier", "lumenier.com", "US", "fpv", "motor fc frame camera"),
	// --- gimbals / payload ---
	b("Gremsy", "gremsy.com", "VN", "payload", "gimbal"),
	b("Viewpro", "viewprotech.com", "CN", "payload", "gimbal camera"),
	b("Teledyne FLIR", "flir.com", "US", "payload", "camera"),
	b("InfiRay", "infiray.com", "CN", "payload", "camera"),
	b("Foxtech", "foxtechfpv.com", "CN", "industrial", "gimbal frame motor"),
	// --- platforms (reference airframes) ---
	b("DJI", "dji.com", "CN", "industrial", "motor esc propeller fc"),
	b("Autel Robotics", "autelrobotics.com", "CN", "industrial", "platform"),
	b("XAG", "xa.com", "CN", "agri", "platform"),
	b("TopXGun", "topxgun.com", "CN", "agri", "platform fc"),
	b("JOUAV", "jouav.com", "CN", "industrial", "platform"),
	b("MMC UAV", "mmcuav.com", "CN", "industrial", "platform"),
	b("Freefly Systems", "freeflysystems.com", "US", "industrial", "platform gimbal"),
	b("Five33", "five33.com", "US", "fpv", "frame"),
	b("ImpulseRC", "impulserc.com", "US", "fpv", "frame"),
	b("Armattan", "armattanproductions.com", "CA", "fpv", "frame"),
	b("Orqa", "orqafpv.com", "HR", "fpv", "fc esc goggles"),
	b("HDZero", "hdzero.com", "US", "fpv", "vtx camera"),
	// --- added from the Codex comparison (docs/06): makers the model named that
	// the catalog did not cover yet ---
	b("Ligpower", "ligpower.com", "CN", "industrial", "motor propeller"),
	b("T-Hobby", "t-hobby.com", "CN", "fpv", "motor esc propeller"),
	b("AOVOLT", "aovoltbattery.com", "CN", "agri", "battery"),
	b("Fly-Power", "fly-power.com", "CN", "agri", "battery"),
	b("Hilong", "hilongbattery.com", "CN", "power", "battery"),
	b("ZTW", "ztwoem.com", "CN", "industrial", "esc"),
	b("HIFEI", "hifei.com", "CN", "industrial", "esc"),
	b("AAI", "aai.com.tw", "TW", "industrial", "esc"),
	// --- Russia (education / industrial) ---
	b("Геоскан", "geoscan.ru", "RU", "industrial", "platform"),
	b("Коптер Экспресс (COEX)", "coex.tech", "RU", "industrial", "fc platform"),
	b("Supercam", "supercam.aero", "RU", "industrial", "platform"),
}

// droneWords mark a site in the bulk import as drone-related.
var droneWords = regexp.MustCompile(`(?i)(drone|uav|uas|fpv|multirotor|multicopter|quadcopter|copter|lipo|gimbal|propeller|brushless|esc\b|flight.?control|autopilot|无人机|航模|多旋翼|云台|无刷)`)

// Tag reports whether a domain/brand/category text looks drone-related.
func Tag(texts ...string) bool {
	for _, t := range texts {
		if t != "" && droneWords.MatchString(t) {
			return true
		}
	}
	return false
}

// ByDomain returns the curated brand for a host (suffix match), if any.
func ByDomain(host string) (Brand, bool) {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	for _, br := range All {
		if host == br.Domain || strings.HasSuffix(host, "."+br.Domain) {
			return br, true
		}
	}
	return Brand{}, false
}

// ByName finds a curated brand by its name or by a title that starts with it
// ("Gemfan D63 5-Blade Propellers" sold on another brand's shop → Gemfan).
func ByName(s string) (Brand, bool) {
	l := strings.ToLower(strings.TrimSpace(s))
	if l == "" {
		return Brand{}, false
	}
	for _, br := range All {
		n := strings.ToLower(br.Name)
		if i := strings.Index(n, " ("); i > 0 {
			n = n[:i]
		}
		if l == n || strings.HasPrefix(l, n+" ") {
			return br, true
		}
	}
	for alias, name := range nameAliases {
		if l == alias || strings.HasPrefix(l, alias+" ") || strings.HasPrefix(l, alias+"-") {
			for _, br := range All {
				if br.Name == name {
					return br, true
				}
			}
		}
	}
	return Brand{}, false
}

// InTitle finds a brand named anywhere in a product title as a whole word
// ("Mạch Điều Khiển SpeedyBee F405 …" → SpeedyBee). Names of five or more
// letters match in any case; shorter ones ("DJI", "CNHL", "SIYI") only when
// written in capitals, so ordinary words cannot match by accident. The
// earliest mention wins. Besides the curated directory it knows titleBrands:
// makers that are common in shop titles but have no site entry yet.
func InTitle(title string) (Brand, bool) {
	titleOnce.Do(buildTitleNeedles)
	lower := " " + strings.ToLower(title) + " "
	orig := " " + title + " "
	best, at := Brand{}, -1
	for _, nd := range titleNeedles {
		s := lower
		if nd.exact {
			s = orig
		}
		for from := 0; ; {
			i := strings.Index(s[from:], nd.text)
			if i < 0 {
				break
			}
			i += from
			if !wordRune(s, i-1) && !wordRune(s, i+len(nd.text)) {
				if at < 0 || i < at { // needles are longest-first: a tie keeps the longer name
					best, at = nd.brand, i
				}
				break
			}
			from = i + 1
		}
	}
	return best, at >= 0
}

type titleNeedle struct {
	text  string
	exact bool // match case-sensitively (short upper-case names)
	brand Brand
}

var (
	titleOnce    sync.Once
	titleNeedles []titleNeedle
)

// buildTitleNeedles lists brand names and aliases, longest first, once.
func buildTitleNeedles() {
	add := func(n string, br Brand) {
		n = strings.TrimSpace(n)
		low := strings.ToLower(n)
		switch {
		case titleSkip[low]:
		case len([]rune(n)) >= 5:
			titleNeedles = append(titleNeedles, titleNeedle{low, false, br})
		case len([]rune(n)) >= 3 && n != low && strings.ContainsAny(n, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"):
			titleNeedles = append(titleNeedles, titleNeedle{n, true, br})
		}
	}
	byName := map[string]Brand{}
	for _, br := range All {
		byName[br.Name] = br
		n := br.Name
		if i := strings.Index(n, " ("); i > 0 {
			n = n[:i]
		}
		add(n, br)
		if f := strings.Fields(n); len(f) > 1 && f[1] != "/" {
			add(f[0], br) // "Rekon FPV" is usually written "Rekon"
		} else if len(f) > 2 {
			add(f[0], br) // "Tattu / Grepow"
		}
	}
	for alias, name := range nameAliases {
		if br, ok := byName[name]; ok {
			add(alias, br)
		}
	}
	for alias, name := range titleBrands {
		br, ok := byName[name]
		if !ok {
			br = Brand{Name: name}
		}
		add(alias, br)
	}
	sort.SliceStable(titleNeedles, func(i, j int) bool {
		a, b := titleNeedles[i].text, titleNeedles[j].text
		if len(a) != len(b) {
			return len(a) > len(b)
		}
		return a < b
	})
}

// titleSkip are brand names that are also ordinary words in product titles.
var titleSkip = map[string]bool{"jumper": true, "коптер": true, "castle": true, "vector": true}

// titleBrands: makers seen in shop titles that are not in the directory
// (alias as written in titles → brand name). Product lines map to their maker.
var titleBrands = map[string]string{
	"GNB": "Gaoneng", "gaoneng": "Gaoneng", "sequre": "Sequre", "dogcom": "DOGCOM",
	"deepspace": "DeepSpace", "AOS": "AOS RC", "AOS RC": "AOS RC", "t-motorhobby": "T-Motor",
	"micoair": "MicoAir", "e-flite": "E-flite", "eflite": "E-flite", "ethix": "Ethix",
	"voscel": "Voscel", "auline": "Auline", "hypetrain": "Hypetrain", "mamba": "Diatone",
	"vifly": "VIFLY", "oddityrc": "OddityRC", "steadywin": "SteadyWin", "hyperlite": "Hyperlite",
	"corvon": "CORVON", "flyfish": "FlyFishRC", "bayckrc": "BAYCKRC", "aikon": "Aikon",
	"zerodrag": "ZeroDrag", "RDQ": "RaceDayQuads", "flashhobby": "FlashHobby",
	"skydroid": "Skydroid", "HEE WING": "HEEWING", "MAD": "MAD Motor", "DYS": "DYS",
	"FMS": "FMS", "AMAX": "AMAX", "UMT": "UMT", "SMC": "SMC", "EFT": "EFT", "ONBO": "ONBO",
	"BETAFPV": "BetaFPV", "vapcell": "Vapcell", "feetech": "Feetech", "damiao": "DAMIAO",
	"bonka": "Bonka", "boslipo": "BosLipo", "ymzfpv": "YMZFPV", "transtec": "TransTEC",
	"makeflyeasy": "MakeFlyEasy", "inspired flight": "Inspired Flight", "pyrodrone": "Pyrodrone",
	// makers common in European, American and B2B shops (added after the world crawl)
	"TBS": "Team BlackSheep", "Emax": "EMAX", "xnova": "Xnova", "kavan": "KAVAN", "VCI": "VCI",
	"master airscrew": "Master Airscrew", "SLS": "SLS", "aeronaut": "aero-naut", "aero-naut": "aero-naut",
	"cobra": "Cobra Motors", "GWS": "GWS", "turnigy": "Turnigy", "AXI": "AXI Model Motors", "omphobby": "OMPHOBBY",
	"freewing": "Freewing", "arducam": "Arducam", "fiala": "Fiala", "FLIR": "Teledyne FLIR", "Flir": "Teledyne FLIR",
	"camcarbon": "CamCarbon", "maniax": "ManiaX", "DAL": "DALPROP", "ZOHD": "ZOHD", "lemonrc": "LemonRC",
	"multiplex": "Multiplex", "dinogy": "Dinogy", "flitezone": "FliteZone", "align": "Align", "truerc": "TrueRC",
	"yuki model": "YUKI MODEL", "topfuel": "Hacker Motor", "maytech": "Maytech", "robitronic": "Robitronic",
	"amewi": "Amewi", "azure power": "Azure Power", "azurepower": "Azure Power", "skywalker": "Skywalker",
	"spedix": "Spedix", "konect": "Konect", "hawkeye": "Hawkeye", "zippy": "Zippy", "sparkfun": "SparkFun",
	"tiger motor": "T-Motor", "T Motor": "T-Motor", "Tmotor": "T-Motor", "menz": "Menz", "goosky": "Goosky",
	"eachine": "Eachine", "hobbyking": "HobbyKing", "dualsky": "Dualsky", "spektrum": "Spektrum", "graupner": "Graupner",
	"futaba": "Futaba", "bambino": "Bambino", "rakonheli": "Rakonheli", "gaui": "GAUI", "leopard": "Leopard",
	"racerstar": "Racerstar", "readytosky": "Readytosky", "sunnysky": "SunnySky", "surpass": "Surpass Hobby",
	"hacker": "Hacker Motor", "jeti": "Jeti", "SAB": "SAB", "roxxy": "Multiplex", "lumenier": "Lumenier",
	"venom": "Venom", "thunder power": "Thunder Power", "optipower": "OptiPower", "pulse ultra": "Pulse Battery",
	"volantex": "Volantex", "dynam": "Dynam", "seagull": "Seagull Models", "unify pro": "Team BlackSheep",
	"hypetrain motor": "Hypetrain", "flyfishrc": "FlyFishRC", "xinpuguang": "Xinpuguang",
}

// wordRune reports whether the byte at i continues a word (letter or digit).
func wordRune(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return false
	}
	c := s[i]
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

// nameAliases: how brands spell themselves in product titles and shop vendor fields.
var nameAliases = map[string]string{
	"tbs": "Team BlackSheep", "teamblacksheep": "Team BlackSheep",
	"caddx": "Caddx / Walksnail", "caddxfpv": "Caddx / Walksnail", "walksnail": "Caddx / Walksnail",
	"matek": "Matek Systems", "mateksys": "Matek Systems", "tmotor": "T-Motor", "t-motor": "T-Motor",
	"hqprop": "HQProp", "hq prop": "HQProp", "gens ace": "Gens Ace", "gensace": "Gens Ace",
	"cubepilot": "CubePilot", "betafpv": "BetaFPV", "iflight": "iFlight",
	"speedybee": "SpeedyBee", "foxeer": "Foxeer", "runcam": "RunCam", "holybro": "Holybro",
	"geprc": "GEPRC", "flywoo": "Flywoo", "diatone": "Diatone", "radiomaster": "RadioMaster",
	"hglrc": "HGLRC", "happymodel": "Happymodel", "emax": "EMAX", "cnhl": "CNHL", "tattu": "Tattu",
	"axisflying": "Axisflying", "axis flying": "Axisflying", "axis": "Axisflying", "brotherhobby": "BrotherHobby", "rushfpv": "RushFPV", "rush": "RushFPV",
	"jhemcu": "JHEMCU", "hakrc": "HAKRC", "lumenier": "Lumenier", "cuav": "CUAV", "siyi": "SIYI",
	"dji": "DJI", "frsky": "FrSky", "flysky": "FlySky", "skystars": "SkyStars",
	"hq": "HQProp", "gf": "Gemfan", "gemfan": "Gemfan", "apc": "APC Propellers", "dalprop": "DALPROP",
	"xilo": "Lumenier", "triumph": "Lumenier", "ovonic": "Ovonic",
	"rcinpower": "RCINPOWER", "darwinfpv": "DarwinFPV", "darwin": "DarwinFPV", "newbeedrone": "NewBeeDrone", "nbd": "NewBeeDrone", "tattuworld": "Tattu",
}

// SingleCategory returns the only component category a brand makes, if it
// makes exactly one (RunCam: cameras). Used when the title names no category,
// so a camera with a built-in battery is not filed as a battery.
func SingleCategory(manufacturer string) string {
	for _, b := range All {
		if strings.EqualFold(b.Name, manufacturer) && len(b.Cats) == 1 {
			return b.Cats[0]
		}
	}
	return ""
}
