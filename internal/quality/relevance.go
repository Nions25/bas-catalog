package quality

import (
	"net/url"
	"regexp"
	"strings"
)

// Relevance by title. A B2B portal supplier sells drone motors next to fan
// motors, home batteries and CCTV cameras, and all of them have the same spec
// keys (voltage, current, weight), so the keys alone cannot tell them apart.

var (
	// counterDrone: detectors, jammers and other systems against drones are not
	// aircraft and not parts of one, whoever sells them.
	counterDrone = regexp.MustCompile(`(?i)\b(anti|counter)[ -]?(drones?|uavs?|uas|fpv)\b|\b(jammers?|signal blockers?|spoofers?)\b|\b(drones?|uavs?|fpv|uas)\b[\w\s,/&-]{0,16}\b(detect(ion|ors?|ing)|jamm(er|ing)s?|countermeasures?|defen[cs]e|interception)\b|\b(surveillance|detection) radar\b|\bradar (detect|surveillance|defen)\w*|\b(detect(ion|ors?|ing)|jamming|intercept(ion|ing)|shielding) (of|for|against) (\w+ )?(drones?|uavs?|fpv)\b|反制|反无人机|无人机侦测|无人机探测|干扰器`)

	// offTopic: other industries' goods that share a word with our categories.
	offTopic = regexp.MustCompile(`(?i)\b(asynchronous|induction motors?|(three|single|3|1)[ -]phase|synchronous motors?|ac motors?|geared motors?|gear(ed|ing)? ?(box|motor)\w*|gearbox\w*|worm gear|stepp(er|ing) motors?|vibrat(ion|ing|or)\w*|fan motors?|water pumps?|solar|power ?walls?|energy storage|storage batter(y|ies)|rack mount\w*|lead[ -]acid|golf carts?|forklifts?|e-?bikes?|e-?scooters?|electric (bicycles?|bikes?|scooters?|vehicles?|cars?|motorcycles?|tricycles?)|wheelchairs?|smart ?phones?|mobile phones?|tablets?|laptops?|notebook|power banks?|cctv|dash ?cams?|webcams?|baby monitors?|trail cameras?|security cameras?|body ?(worn)? ?cameras?|doorbells?|sprinklers?|hair (dryers?|clippers?)|massag\w*|vacuum cleaners?|juicers?|blenders?|curtains?|egg incubators?|air conditioners?|refrigerat\w*|washing machines?|vending|laser pointers?|flashlights?|vap(e|ing)|toothbrush\w*|ups battery|inverters?|lawn ?mowers?|dewalt|makita|milwaukee|ryobi|impact wrench(es)?|power tools?|angle grinders?|dc cooling fans?|robot(ic)? arms?|humanoid|endoscopes?|borescopes?|microscopes?|rearview|parking)\b|储能|太阳能|扫地机|电动车`)

	// engine: combustion engines have no category in the catalog.
	engine = regexp.MustCompile(`(?i)\b(gasoline|petrol|[24][ -]?stroke|two[ -]stroke|four[ -]stroke|piston|\d+cc)\b.*\bengines?\b|\b(drones?|uav) (gasoline |petrol )?engines?\b`)

	electric = regexp.MustCompile(`(?i)\b(brushless|bldc|electric motor|equivalent|kit|\d+\s?kv)\b`)

	// softOffTopic: words that drone cameras and gimbals use as well.
	softOffTopic = regexp.MustCompile(`(?i)\b(ip cameras?|ptz|surveillance|digital cameras?)\b`)

	// droneSignal: the title itself ties the product to unmanned aircraft.
	droneSignal = regexp.MustCompile(`(?i)(drone|uav|\buas\b|fpv|quad(copter|rotor|s\b)|multi-?(rotor|copter|axis)|(hexa|octo|tri)copter|fixed[ -]?wing|\bvtol\b|\brc (plane|airplane|aircraft|model|helicopter|jet)|copter|\bwhoop|pixhawk|betaflight|\binav\b|ardupilot|\bpx4\b|blheli|dshot|\belrs\b|expresslrs|crossfire|walksnail|hdzero|\d{3,5}\s?kv\b|flight control|autopilot|\bvtx\b|tattu|gens ?ace|t-?motor\b|hobbywing|caddx|foxeer|runcam|\bsiyi\b|\bcuav\b|holybro|gemfan|hqprop|\bemax\b|iflight|axisflying|sunnysky|\bgnb\b|\bcnhl\b|无人机|航模|穿越机|植保|飞控|多旋翼|固定翼)`)

	// weapon: strike aircraft and munitions do not belong in a parts catalog.
	weapon = regexp.MustCompile(`(?i)\b(strike (drones?|uavs?)|(drones?|uavs?)\b[\w\s,/&-]{0,25}\bstrikes?|kamikaze|munitions?|bomb(s|er|ing)?|warheads?|loitering|missiles?|grenades?|military attack|suicide)\b|自杀式|巡飞弹|察打`)

	// listingTitle: a catalog section that carries a comparison table.
	listingTitle = regexp.MustCompile(`生产厂家|厂家直销|\s[-_]\s?\d{1,3}\s?[-_]\s`)
)

// portals host thousands of unrelated suppliers; a title there must name a
// drone product itself.
var portals = []string{"made-in-china.com", "alibaba.com", "1688.com", "hc360.com", "china.cn", "ecer.com", "tradew.com", "diytrade.com", "indiamart.com"}

// reference sites describe hardware but sell and make none: wikis, blogs,
// directories, firmware documentation.
var reference = []string{"betaflight.com", "oscarliang.com", "uncrewed-systems.com", "fpvwiki.co.uk", "ecalc.ch",
	"ardupilot.org", "px4.io", "github.com", "github.io", "wikipedia.org", "rcgroups.com", "reddit.com", "youtube.com"}

// article: a text about products, filed under a product-like address.
var article = regexp.MustCompile(`(?i)^(comparison of|maximizing|how to|choosing|understanding|everything you|the ultimate guide)\b|\bkey factors\b|\bbuying guide\b`)

func onPortal(rawURL string) bool { return onHost(rawURL, portals) }

func onHost(rawURL string, hosts []string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, p := range hosts {
		if h == p || strings.HasSuffix(h, "."+p) {
			return true
		}
	}
	return false
}

// AssessPage is AssessSite plus the title relevance rules, which depend on
// where the product is sold.
func AssessPage(name, category string, canonCount int, trustedSite bool, rawURL string) Verdict {
	portal := onPortal(rawURL)
	if portal {
		trustedSite = false // a drone supplier there still sells anything
	}
	v := AssessSite(name, category, canonCount, trustedSite)
	if !v.OK {
		return v
	}
	switch {
	case onHost(rawURL, reference) || strings.Contains(rawURL, "://blog."):
		return Verdict{false, "справочный сайт или блог, не карточка товара"}
	case article.MatchString(name):
		return Verdict{false, "статья, не карточка товара"}
	case counterDrone.MatchString(name):
		return Verdict{false, "система против дронов, не компонент БАС"}
	case weapon.MatchString(name):
		return Verdict{false, "военное изделие, не компонент БАС"}
	case engine.MatchString(name) && !electric.MatchString(name):
		return Verdict{false, "двигатель внутреннего сгорания: такой категории в каталоге нет"}
	case listingTitle.MatchString(name):
		return Verdict{false, "раздел каталога (не карточка товара): " + trim(name, 40)}
	case offTopic.MatchString(name) && (portal || !droneSignal.MatchString(name)):
		return Verdict{false, "товар другой отрасли (в названии нет отношения к БАС)"}
	case softOffTopic.MatchString(name) && !droneSignal.MatchString(name):
		return Verdict{false, "товар другой отрасли (в названии нет отношения к БАС)"}
	case portal && !droneSignal.MatchString(name):
		return Verdict{false, "B2B-портал: название не связано с БАС"}
	}
	return v
}
