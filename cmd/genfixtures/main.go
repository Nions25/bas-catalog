// Command genfixtures writes the test HTML fixtures. Chinese pages are encoded
// to real GB18030 bytes (declared as gb2312) — the mislabeled case CN sites hit.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/text/encoding/simplifiedchinese"
)

type kv struct{ K, V string }

func tablePage(lang, title string, rows []kv) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<!DOCTYPE html>\n<html lang=\"%s\">\n<head>\n", lang)
	if lang == "zh-CN" {
		b.WriteString("<meta http-equiv=\"Content-Type\" content=\"text/html; charset=gb2312\">\n")
	} else {
		b.WriteString("<meta charset=\"utf-8\">\n")
	}
	fmt.Fprintf(&b, "<title>%s</title>\n</head>\n<body>\n<h1>%s</h1>\n", title, title)
	b.WriteString("<h2>技术参数</h2>\n<table class=\"spec\">\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "<tr><th>%s</th><td>%s</td></tr>\n", r.K, r.V)
	}
	b.WriteString("</table>\n</body>\n</html>\n")
	return b.String()
}

func dlPage(title string, rows []kv) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<!DOCTYPE html>\n<html lang=\"en\">\n<head><meta charset=\"utf-8\"><title>%s</title></head>\n<body>\n<h1>%s</h1>\n<dl class=\"specs\">\n", title, title)
	for _, r := range rows {
		fmt.Fprintf(&b, "<dt>%s</dt><dd>%s</dd>\n", r.K, r.V)
	}
	b.WriteString("</dl>\n</body>\n</html>\n")
	return b.String()
}

func writeGB(path, html string) {
	enc, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(html))
	must(err)
	must(os.WriteFile(path, enc, 0o644))
	fmt.Println("wrote", path, "(gb18030)")
}

func writeUTF(path, html string) {
	must(os.WriteFile(path, []byte(html), 0o644))
	fmt.Println("wrote", path, "(utf-8)")
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	dir := "testdata"
	must(os.MkdirAll(dir, 0o755))
	p := func(n string) string { return filepath.Join(dir, n) }

	writeGB(p("motor.gb18030.html"), tablePage("zh-CN", "MN5008 KV340 多旋翼无刷电机", []kv{
		{"型号", "MN5008"}, {"品牌", "某无人机电机厂"}, {"KV值", "340KV"},
		{"定子尺寸", "50×08"}, {"适配电池", "6-12S 锂电池"}, {"工作电压", "22.2~44.4V"},
		{"最大电流(A)", "24A"}, {"最大功率", "960W"}, {"最大拉力", "5200g"},
		{"内阻", "102mΩ"}, {"电机重量", "198g"}, {"电机轴径", "4mm"},
		{"安装孔距", "25mm"}, {"推荐桨", "18~22 寸"}, {"工作温度", "-20~60℃"},
	}))

	writeGB(p("battery.gb18030.html"), tablePage("zh-CN", "格氏 6S 5200mAh 航模电池", []kv{
		{"型号", "GA-6S5200"}, {"品牌", "格氏"}, {"容量", "5200mAh"},
		{"电池节数", "6S"}, {"额定电压", "22.2V"}, {"放电倍率", "25C"},
		{"充电倍率", "5C"}, {"电源插头", "XT90"}, {"重量", "760g"}, {"内阻", "3.2mΩ"},
	}))

	writeGB(p("esc40.gb18030.html"), tablePage("zh-CN", "好盈 XRotor 40A 无刷电调", []kv{
		{"型号", "XRotor-40A"}, {"品牌", "好盈"}, {"持续电流", "40A"},
		{"峰值电流", "50A"}, {"适配电池", "3-6S"}, {"支持协议", "DShot600/Multishot/PWM"},
		{"固件", "BLHeli_32"}, {"电源插头", "XT90"}, {"重量", "28g"},
	}))

	writeGB(p("esc4s.gb18030.html"), tablePage("zh-CN", "Mini 30A 无刷电调", []kv{
		{"型号", "Mini-30A"}, {"持续电流", "30A"}, {"适配电池", "2-4S"},
		{"支持协议", "DShot600"}, {"电源插头", "XT60"}, {"重量", "9g"},
	}))

	writeGB(p("prop.gb18030.html"), tablePage("zh-CN", "1855 碳纤维螺旋桨", []kv{
		{"型号", "1855"}, {"桨直径", "18寸"}, {"螺距", "5.5寸"}, {"桨叶数", "2"},
		{"材质", "碳纤维"}, {"桨孔", "4mm"}, {"重量", "22g"},
	}))

	writeGB(p("gps.gb18030.html"), tablePage("zh-CN", "M10 GPS 定位模块", []kv{
		{"型号", "M10-5883"}, {"定位模块", "M10"}, {"通信接口", "UART"},
		{"协议", "UBX/NMEA"}, {"刷新率", "10Hz"}, {"罗盘", "QMC5883"}, {"输入电压", "5V"},
	}))

	writeUTF(p("fc.html"), dlPage("SpeedyBee F405 V4 Flight Controller", []kv{
		{"Model", "F405V4"}, {"MCU", "STM32F405"}, {"IMU", "ICM42688"},
		{"Firmware", "Betaflight/INAV"}, {"UART count", "6"}, {"Motor outputs", "9"},
		{"Protocol", "DShot600/Multishot/PWM"}, {"RX Protocol", "SBUS/CRSF/ELRS"},
		{"Input Voltage", "2-6S"}, {"BEC Output", "5V 2A"}, {"OSD", "yes"}, {"Blackbox", "8MB"},
	}))

	writeUTF(p("rx.html"), dlPage("RadioMaster RP3 ELRS Receiver", []kv{
		{"Model", "RP3"}, {"RX Protocol", "CRSF/ELRS"}, {"Frequency", "915MHz"},
		{"Channels", "16"}, {"Input Voltage", "5V"}, {"Weight", "1.2g"},
	}))
}
