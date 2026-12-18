// Package categories is the component taxonomy: expected/critical fields per
// category, a classifier, and a validator.
package categories

import (
	"regexp"
	"strings"
)

type Category struct {
	Key      string
	Label    string
	Identity []string
	Expected []string
	Critical []string
}

var All = map[string]Category{
	"motor": {"motor", "Электромотор",
		[]string{"model", "kv", "stator_size"},
		[]string{"kv", "voltage", "current", "power", "max_thrust", "resistance", "weight", "shaft", "mount_holes", "poles", "prop_size"},
		[]string{"voltage", "current", "resistance"}},
	"esc": {"esc", "Регулятор (ESC)",
		[]string{"model", "current"},
		[]string{"current", "current_peak", "voltage", "battery_cells", "protocol", "firmware", "bec_output", "weight", "connector"},
		[]string{"current", "voltage", "protocol"}},
	"fc": {"fc", "Полётный контроллер",
		[]string{"model", "mcu", "firmware"},
		[]string{"mcu", "imu", "firmware", "uart_count", "pwm_outputs", "voltage_input", "bec_output", "osd", "blackbox", "protocol", "rx_protocol"},
		[]string{"voltage_input", "protocol", "rx_protocol"}},
	"battery": {"battery", "Аккумулятор",
		[]string{"model", "capacity", "battery_cells"},
		[]string{"capacity", "battery_cells", "voltage", "discharge_rate", "connector", "weight", "resistance"},
		[]string{"battery_cells", "voltage", "connector"}},
	"propeller": {"propeller", "Пропеллер",
		[]string{"model", "prop_diameter", "pitch"},
		[]string{"prop_diameter", "pitch", "blades", "material", "mount_shaft", "mount_holes", "weight"},
		[]string{"mount_shaft"}},
	"gps": {"gps", "GPS/компас",
		[]string{"model", "gps_module"},
		[]string{"gps_module", "protocol", "interface", "update_rate", "compass", "voltage_input"},
		[]string{"interface", "voltage_input"}},
	"rx": {"rx", "Приёмник",
		[]string{"model", "rx_protocol"},
		[]string{"rx_protocol", "frequency", "channels", "voltage_input", "weight"},
		[]string{"rx_protocol", "voltage_input"}},
	"power_module": {"power_module", "Модуль питания",
		[]string{"model"},
		[]string{"voltage_input", "bec_output", "current_sense", "connector"},
		[]string{"voltage_input", "bec_output"}},
	"frame": {"frame", "Рама",
		[]string{"model", "wheelbase"},
		[]string{"wheelbase", "material", "weight", "mount_holes"},
		[]string{}},
	"drone": {"drone", "Готовый БПЛА (BNF/RTF)",
		[]string{"model"},
		[]string{"wheelbase", "weight", "battery_cells", "max_thrust", "flight_time", "rx_protocol", "firmware"},
		[]string{}},
	"vtx": {"vtx", "Видеопередатчик (VTX)",
		[]string{"model", "frequency"},
		[]string{"frequency", "power", "channels", "voltage_input", "weight", "mount_holes"},
		[]string{"voltage_input"}},
	"camera": {"camera", "FPV-камера",
		[]string{"model", "image_sensor"},
		[]string{"image_sensor", "resolution", "fov", "voltage_input", "weight", "dimensions"},
		[]string{"voltage_input"}},
}

// classOrder is the deterministic tie-break order when scores are equal.
var classOrder = []string{"motor", "battery", "esc", "fc", "gps", "rx", "propeller", "power_module", "frame", "vtx", "camera", "drone"}

// Classify scores each category from the present canon keys and returns the best.
// Scoring (not first-match) resists noisy single-field mismaps: a lone "imu" no
// longer makes an ESC look like a flight controller.
func Classify(keys map[string]bool) string {
	has := func(k string) bool { return keys[k] }
	s := map[string]int{}

	// motor — KV is the decisive signal
	if has("kv") {
		s["motor"] += 3
	}
	if has("max_thrust") {
		s["motor"] += 2
	}
	if has("stator_size") || has("poles") {
		s["motor"]++
	}
	// battery
	if has("capacity") {
		s["battery"] += 2
	}
	if has("discharge_rate") {
		s["battery"] += 2
	}
	// esc — a throttle protocol, or current+cells without motor/battery traits
	if has("protocol") {
		s["esc"] += 2
	}
	if has("current") && has("battery_cells") && !has("kv") && !has("capacity") {
		s["esc"] += 2
	}
	if has("firmware") && !has("mcu") && !has("kv") {
		s["esc"]++
	}
	// fc — needs real controller traits, not a stray sensor word
	if has("mcu") {
		s["fc"] += 2
	}
	if has("uart_count") {
		s["fc"] += 2
	}
	if has("imu") && (has("uart_count") || has("mcu")) {
		s["fc"]++
	}
	// others
	if has("gps_module") {
		s["gps"] += 3
	}
	if has("rx_protocol") && !has("protocol") {
		s["rx"] += 2
	}
	if has("pitch") || has("prop_diameter") {
		s["propeller"] += 3
	}
	if has("current_sense") {
		s["power_module"] += 2
	}
	if has("wheelbase") {
		s["frame"] += 3
	}
	if has("image_sensor") || has("fov") {
		s["camera"] += 3
	}
	if has("resolution") && !has("mcu") {
		s["camera"]++
	}
	if has("frequency") && has("channels") && has("power") {
		s["vtx"] += 3 // RF output power + channel plan = video transmitter
	}

	best, bestScore := "", 0
	for _, cat := range classOrder {
		if s[cat] > bestScore {
			bestScore, best = s[cat], cat
		}
	}
	return best
}

// Validate returns notes about missing critical/expected fields.
func Validate(cat string, keys map[string]bool) []string {
	c, ok := All[cat]
	if !ok {
		return nil
	}
	var notes []string
	var missCrit, missExp []string
	for _, f := range c.Critical {
		if !keys[f] {
			missCrit = append(missCrit, f)
		}
	}
	for _, f := range c.Expected {
		if !keys[f] {
			missExp = append(missExp, f)
		}
	}
	if len(missCrit) > 0 {
		notes = append(notes, "Нет критичных полей: "+strings.Join(missCrit, ", "))
	}
	if len(missExp) > 0 {
		notes = append(notes, "Нет полей: "+strings.Join(missExp, ", "))
	}
	return notes
}

// textRules map product-title keywords to a category, most specific first.
// Titles are the most reliable category signal on real shops ("F722 Flight
// Controller", "2207 1750KV Motor", "6S 1300mAh LiPo").
var textRules = []struct {
	cat string
	re  *regexp.Regexp
}{
	{"fc", regexp.MustCompile(`(?i)\b(flight controll?er|fc|autopilot|pixhawk|stack|aio|[fh][47]\d\d|flug(?:steuerung|controller)|contr[oô]leur de vol|controlador(?:a|es)? de v(?:uelo|oo)|kontroler lotu|[řr]ídic[íi] jednotka)\b|飞控|フライトコントローラ|비행\s?컨트롤러|пол[её]тн\S* контроллер`)},
	{"esc", regexp.MustCompile(`(?i)\b(esc|4-?in-?1|speed controller|\w*regler|variador(?:es)?|regolator[ei]|regulator(?:y)? (?:obrotów|otáček))\b|电调|변속기|регулятор\S* (?:оборот|хода|скорост)`)},
	{"vtx", regexp.MustCompile(`(?i)\b(vtx|video transmitter|fpv transmitter|digital vtx|air unit|vtx kit|avatar hd(?: pro| mini| 1s lite)? kit(?: v2)?|o[34] (?:pro )?air unit|5\.8\s?g(hz)?|videosender|transmisor de v[ií]deo)\b|图传|映像送信|영상송신|видеопередатчик`)},
	{"rx", regexp.MustCompile(`(?i)\b(receiver|rx|elrs receiver|empf[äa]e?nger|r[ée]cepteur|receptor|odbiornik|p[řr]ij[íi]ma[čc]|ricevente)\b|接收机|受信機|수신기|при[её]мник`)},
	{"gps", regexp.MustCompile(`(?i)\b(gps|gnss|rtk|compass module)\b|定位模块`)},
	{"camera", regexp.MustCompile(`(?i)\b(fpv camera|camera|cam|gimbals?|eo/?ir|pods?|kamer[ay]|c[áa]mara)\b|摄像头|相机|カメラ|카메라|камера`)},
	{"power_module", regexp.MustCompile(`(?i)\b(pdb|power module|power distribution|bec module)\b|电源模块`)},
	{"propeller", regexp.MustCompile(`(?i)\b(propellers?|props?|h[ée]lices?|elich?[ae]|luftschrauben?|vrtul[eí]\w*|propellere)\b|螺旋桨|桨|プロペラ|프로펠러|śmig[łi]|пропеллер|воздушн\S* винт`)},
	{"battery", regexp.MustCompile(`(?i)\b(lipo|li-?ion|lihv|batter(y|ies)|\d{3,6}\s?mah|\w*akkus?|bater[ií]as?|baterie|batterien?|batteri|accu)\b|电池|バッテリー|배터리|аккумулятор`)},
	{"motor", regexp.MustCompile(`(?i)\b(motors?|brushless|\d{3,5}\s?kv|\w*motoren|moteurs?|motor[ei]|motores|silnik\w*|elmotor)\b|电机|马达|モーター|모터|электродвигател|электромотор|бесколлекторн`)},
	{"frame", regexp.MustCompile(`(?i)\b(frame|airframe|frame kit|rahmen|telaio|r[áa]ma?)\b|机架|フレーム|프레임|карбонов\S* рам|рама `)},
}

// accessory marks items that mention a component but are not one ("battery
// box", "motor screws", "prop guard", complete BNF/RTF drones).
var accessory = regexp.MustCompile(`(?i)\b(box|case|bag|backpack|strap|charger|checker|tester|tool|screw(s|driver)?|sticker|t-?shirt|hat|goggles?|guard|holder|mount(ing)? plate|cable|wire|connector|adapter|lanyard|bundle|combo|gift|voucher|antenna)\b`)

// completeDrone marks a whole aircraft (BNF/RTF quad) rather than a part.
var completeDrone = regexp.MustCompile(`(?i)\b(bnf|rtf|pnp|arf|ready to fly|quadcopter|hexacopter|octocopter|fpv drone|drone|quad|toothpick|cinewhoop|uav|vtol)\b|无人机|整机`)

// partWord: a title naming a part ("quadcopter frame", "drone motor") is the part.
var partWord = regexp.MustCompile(`(?i)\b(frame|propellers?|props?|motors?|batter(y|ies)|lipo|esc|flight controll?er|receiver|camera|vtx|gps|telemetry|radio|modem|datalink|module|gimbals?|pods?|canister|spool|parachute|\w*akkus?|\w*regler|\w*motoren|moteurs?|motor[ei]|motores|silnik\w*|h[ée]lices?|elich?[ae]|bater[ií]as?|baterie|batteri[ae]?n?|empf[äa]nger|kamer[ay]|c[áa]mara|rahmen|telaio)\b|机架|电机|电池|飞控|电调|モーター|バッテリー|プロペラ|フレーム|受信機|カメラ|모터|배터리|프로펠러|변속기|двигател|аккумулятор|пропеллер|регулятор|камера|при[её]мник`)

// motorBrand: "T-Motor F55A ESC" — the word motor belongs to the maker.
var motorBrand = regexp.MustCompile(`(?i)\b(t[- ]?motor|tiger motor|mad motor|hacker motor|hall(?: effect)? gimbals?)\b`)

// fcStack: a flight controller sold together with its ESC.
var fcStack = regexp.MustCompile(`(?i)\b(stack|combo)\b`)
var fcBoard = regexp.MustCompile(`(?i)\b(fc|[fh][47](?:\d\d)?|flight controll?er)\b`)

// A whole drone whose title ends with the navigation it carries.
var (
	droneWithGPS = regexp.MustCompile(`(?i)\b(spray\w*|quadcopter|fumigat\w*|pulverizador|agricultur\w+ drones?|axis (?:self|drone)|\d\s?s\s+(?:elrs|crossfire|tbs|analog|dji))\b`)
	gpsPart      = regexp.MustCompile(`(?i)\b(module|modul|receiver|antenna|compass|rover|base|gnss|m8n?|m10|f9p)\b`)
)

// FromText infers a category from a product title (and optional extra text
// such as a shop's product_type). "" if none or if it is an accessory.
func FromText(texts ...string) string {
	for _, t := range texts {
		t = strings.TrimSpace(t)
		t = strings.ReplaceAll(t, "_", " ")
		if t == "" || Accessory(t) {
			continue
		}
		if u := strings.Trim(motorBrand.ReplaceAllString(t, " "), " -–|:"); u != t && u != "" {
			if c := FromText(u); c != "" {
				return c
			}
		}
		if fcStack.MatchString(t) && fcBoard.MatchString(t) && !completeDrone.MatchString(head(t)) {
			return "fc"
		}
		if droneWithGPS.MatchString(t) && !gpsPart.MatchString(t) && strings.Contains(strings.ToLower(t), "gps") {
			return "drone"
		}
		for _, h := range []string{head(t), t} {
			if completeDrone.MatchString(h) && !partWord.MatchString(h) {
				return "drone"
			}
			// the head noun names the product: the category keyword that ends
			// last wins ("Brushless Whoop Frame" is a frame, not a motor).
			best, bestEnd := "", -1
			for _, r := range textRules {
				if e := lastEnd(r.re, h); e > bestEnd {
					best, bestEnd = r.cat, e
				}
			}
			if best != "" {
				return best
			}
		}
	}
	return ""
}

// head drops the trailing qualifier of a title ("... with Antenna", "... for
// GoPro", "(4pcs)"), leaving the part that names the product.
func head(t string) string {
	l := strings.ToLower(t)
	cut := len(l)
	for _, sep := range []string{" with ", " w/ ", " for ", " & ", " and ", " supports ", " support ", ", ", " compatible", " incl", "(", " + ", " | ", "| ", " - ", " – ",
		" avec ", " con ", " mit ", " med ", " pour ", " para ", " für ", " per ", " met ", " с ", " для "} {
		if i := strings.Index(l, sep); i > 0 && i < cut {
			cut = i
		}
	}
	return l[:cut]
}

func lastEnd(re *regexp.Regexp, s string) int {
	m := re.FindAllStringIndex(s, -1)
	if len(m) == 0 {
		return -1
	}
	return m[len(m)-1][1]
}

// Accessory tiers for the quality gate. A shop's full catalog lists chargers,
// cables, apparel and spare screws next to real components; none of them is
// one of the 12 component categories, so they must not enter the catalog.
var (
	// never a component, whatever else the title says ("LiPo Battery Charger").
	alwaysAccessory = regexp.MustCompile(`(?i)\b(chargers?|checkers?|testers?|screwdrivers?|stickers?|decals?|t-?shirts?|hoodies?|hats?|caps? (?:and|&) |backpacks?|lanyards?|gift ?cards?|vouchers?|soldering|goggles?|headsets?|power supply|landing gears?|led strips?|simulators?|controller (?:case|bag)|wristbands?|keychains?|posters?|mouse ?pads?|bags?|straps?|guards?|propeller guards?|accessor(?:y|ies)|capacitors?|harness(?:es)?|endbells?|end ?caps?|helicopter parts|pinions?|stiffeners?|swash ?plates?|battery trays?|dissipator\w*|connection boards?|motor protect(?:ors?|ion)|propeller (?:washers?|nuts?|adapters?)|carbon fib(?:er|re) (?:panels?|boards?|plates?|sheets?|tubes?|rods?)|car wheels?|cnc hall gimbals?|(?:digital|analog|micro|metal gear|coreless|steering|bus) servos?|\d+g servos?|replacement kits?|fan covers?|heat ?sinks?|\w*ladeger[äa]te?|cargador(?:es)?|chargeurs?|caricabatterie?|[łl]adowark\w*|nab[íi]je[čc]k\w*|rucksack|mochila|tasche)\b|充电器|充電器|충전기|зарядн|рюкзак|наклейк`)
	// an accessory unless the title names a real part ("GPS module with antenna").
	partAccessory = regexp.MustCompile(`(?i)\b(tools?|cables?|pigtails?|antennas?|cases?|adapters?|connectors?|plugs?|screws?|nuts|standoffs?|grommets?|dampers?|spare parts?|replacement parts?|parts|mounts?|holders?|lens(?:es)?|covers?|canopy|canopies|canisters?|spools?|\w*kabel|stecker|halterung(?:en)?|schrauben|antennen?|antenas?|conector(?:es)?|connecteurs?|connettor[ei]|soportes?|supporto|c[âa]bles?|cav[oi]|z[łl][ąa]cz\w*|konektor\w*|dr[žz][áa]k\w*)\b|ケーブル|アンテナ|コネクタ|케이블|안테나|кабел|антенн|разъ[её]м|креплени|запчаст`)
)

// Accessory reports whether a product title names an accessory rather than a
// catalog component.
func Accessory(name string) bool {
	if alwaysAccessory.MatchString(name) {
		return true
	}
	if packCapacity.MatchString(name) {
		return false // a pack's plug ("… 2200mAh conector XT60") is a spec, not the product
	}
	h := head(name)
	acc := lastEnd(partAccessory, h)
	if acc < 0 {
		return false
	}
	// accessory when the accessory word is the head noun: "Camera Coaxial
	// Cable", "Motor Screws Pack" — but not "GPS Module with Antenna".
	part := max(lastEnd(partWord, h), lastEnd(strongPart, h))
	for _, r := range textRules {
		part = max(part, lastEnd(r.re, h))
	}
	return acc > part
}

var packCapacity = regexp.MustCompile(`(?i)\b\d{3,6}\s?mah\b`)

// strongPart: component words partWord does not cover (stacks, AIO boards, GNSS).
var strongPart = regexp.MustCompile(`(?i)\b(stack|aio|f[4-7]\d{0,3}|h7\d{0,2}|gnss|m10|m8n|elrs|crsf|transmitter|module)\b`)

// groundOrWater marks RC car/boat products sold by the same ESC/motor makers.
var groundOrWater = regexp.MustCompile(`(?i)\b1\s?[:/]\s?\d{1,2}(?:st|nd|rd|th)?\s*scale\b|\b1/(?:5|6|7|8|10|12|16|18|24)(?:th)?\b|\b(crawlers?|rc cars?|trucks?|buggy|buggies|boats?|sct|short course|on-?road|off-?road|drift(?:ing)?|rock racer|excavators?|bulldozers?|huina|seaking|ezrun|quicrun|ruddog|corally|rc car|xerun|traxxas|tamiya|arrma|submarines?)\b`)

// GroundOrWater reports an RC car/boat product (not an unmanned aircraft part).
func GroundOrWater(name string) bool { return groundOrWater.MatchString(name) }

// DroneWord: the title names an aircraft at all (used to confirm "drone" rows).
func DroneWord(name string) bool {
	return (completeDrone.MatchString(name) || aircraftHint.MatchString(name)) && !partWord.MatchString(name) && !Accessory(name)
}

// aircraftHint: weaker aircraft signals, only used to confirm a "drone" row
// ("Kopis2 6S V2 5\"", "Meteor75 Pro FPV Kit", "X500 V2 Kits", "PX4 Vision").
var aircraftHint = regexp.MustCompile(`(?i)\b(fpv kit|whoop kit|kits?|copter|cine\w*|platform|vision|x[468]|wing)\b|\d(?:\.\d)?"|\d(?:\.\d)?\s?inch|\b\d\s?s\s+(?:\w+\s+)?hd\b`)
