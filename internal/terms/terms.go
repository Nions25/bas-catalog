// Package terms maps the many ways a manufacturer names a spec to one canonical
// key, a default unit, and a critical flag. Add wording to Aliases to teach it.
package terms

import "strings"

type Entry struct {
	Unit     string
	Critical bool
	Aliases  []string
}

// Canon is the editable source of truth: canon_key -> entry.
var Canon = map[string]Entry{
	// identity / shared
	"model":             {"", false, []string{"型号", "产品型号", "货号", "命名", "model", "part number", "p/n", "pn"}},
	"brand":             {"", false, []string{"品牌", "生产厂家", "厂家", "制造商", "brand", "manufacturer"}},
	"motor_type":        {"", false, []string{"电机类型", "类型", "结构", "motor type", "motor structure"}},
	"material":          {"", false, []string{"材质", "外壳材质", "机身材质", "material"}},
	"balance_connector": {"", false, []string{"balance plug", "balance connector", "balance lead", "平衡头", "平衡插头"}},
	"connector":         {"", false, []string{"连接器", "插头", "接头", "线材", "电源插头", "connector", "plug", "xt60", "xt90", "xt30", "as150"}},
	"weight":            {"g", false, []string{"重量", "净重", "产品重量", "单个重量", "整机重量", "weight", "net weight"}},
	"dimensions":        {"", false, []string{"尺寸", "外形尺寸", "产品尺寸", "规格尺寸", "整体尺寸", "dimensions", "dimension", "size"}},
	"diameter":          {"mm", false, []string{"机身直径", "外径", "本体直径", "diameter"}},
	"temp_range":        {"°C", false, []string{"工作温度", "温度范围", "使用温度", "operating temperature", "temperature"}},
	"ip_rating":         {"", false, []string{"防护等级", "防水等级", "防护", "ip rating", "ingress protection"}},
	"firmware":          {"", false, []string{"固件", "固件版本", "支持固件", "飞控固件", "firmware"}},
	"voltage_input":     {"V", true, []string{"输入电压", "供电电压", "电压输入", "工作电压范围", "供电", "input voltage", "supply voltage"}},
	"bec_output":        {"", false, []string{"bec输出", "bec", "内置bec", "稳压输出", "bec output", "5v output"}},

	// motor
	"kv":              {"rpm/V", false, []string{"kv", "kv值", "标称kv", "速度常数"}},
	"voltage":         {"V", true, []string{"电压", "工作电压", "额定电压", "voltage", "operating voltage"}},
	"current":         {"A", true, []string{"电流", "工作电流", "最大电流", "持续电流", "max current", "continuous current", "current"}},
	"current_peak":    {"A", false, []string{"峰值电流", "瞬时电流", "最大瞬时电流", "burst current", "peak current"}},
	"idle_current":    {"A", false, []string{"空载电流", "静态电流", "no-load current", "idle current"}},
	"power":           {"W", false, []string{"功率", "最大功率", "额定功率", "输出功率", "power", "max power"}},
	"resistance":      {"mΩ", true, []string{"内阻", "电机内阻", "相电阻", "resistance", "internal resistance"}},
	"max_thrust":      {"g", false, []string{"最大拉力", "拉力", "最大推力", "推力", "thrust", "max thrust"}},
	"max_rpm":         {"rpm", false, []string{"最高转速", "转速", "max rpm", "rpm"}},
	"efficiency":      {"%", false, []string{"效率", "efficiency"}},
	"shaft":           {"mm", false, []string{"轴径", "电机轴径", "shaft", "shaft diameter", "axle diameter", "motor axle diameter", "motor axle", "output shaft"}},
	"mount_holes":     {"mm", false, []string{"安装孔距", "孔距", "固定孔距", "螺丝孔距", "mounting holes", "mounting hole", "mounting pattern", "mount pattern", "motor mount", "hole spacing"}},
	"stator_size":     {"", false, []string{"定子尺寸", "定子", "stator", "stator size"}},
	"poles":           {"", false, []string{"极数", "磁极", "槽极", "poles", "magnetic poles"}},
	"slots":           {"", false, []string{"槽数", "stator poles", "stator slots", "slots"}},
	"shaft_length":    {"mm", false, []string{"轴长", "shaft length", "shaft extension"}},
	"no_load_current": {"A", false, []string{"空载电流", "io", "no-load current", "no load current", "idle current"}},
	"prop_size":       {"", false, []string{"适配桨", "推荐桨", "配桨", "桨叶", "recommended prop", "recommended propeller", "recommended props", "propeller range", "prop range", "suggested prop", "suggested propeller"}},

	// esc
	"protocol":      {"", true, []string{"协议", "通信协议", "通讯协议", "支持协议", "油门协议", "protocol", "dshot", "proshot"}},
	"battery_cells": {"S", false, []string{"电池", "电池节数", "适配电池", "锂电池", "电芯", "支持电池", "lipo", "battery", "cells"}},

	// flight controller
	"mcu":         {"", false, []string{"主控", "处理器", "芯片", "主控芯片", "mcu", "processor", "chip"}},
	"imu":         {"", false, []string{"陀螺仪", "陀螺", "imu", "gyroscope", "gyro"}},
	"baro":        {"", false, []string{"气压计", "barometer", "baro"}},
	"uart_count":  {"", false, []string{"串口数量", "uart数量", "串口", "可用串口", "uart", "serial ports"}},
	"pwm_outputs": {"", false, []string{"电机输出", "pwm输出", "输出数量", "电调输出", "motor outputs", "pwm outputs"}},
	"osd":         {"", false, []string{"osd", "图传叠加", "字符叠加"}},
	"blackbox":    {"", false, []string{"黑匣子", "黑盒", "数据记录", "blackbox", "flash"}},
	"rx_protocol": {"", true, []string{"接收机协议", "遥控协议", "支持接收机", "遥控输入", "rc输入", "rc 输入", "rc input", "rc in", "receiver input", "receiver port", "rx protocol", "receiver protocol", "sbus", "crsf", "elrs", "ibus", "ppm"}},

	// battery
	"capacity":       {"mAh", false, []string{"容量", "电池容量", "标称容量", "capacity"}},
	"discharge_rate": {"C", false, []string{"放电倍率", "持续放电", "放电", "discharge", "c-rate", "discharge rate"}},
	"charge_rate":    {"C", false, []string{"充电倍率", "充电", "charge rate"}},

	// propeller
	"prop_diameter": {"inch", false, []string{"桨直径", "螺旋桨直径", "桨叶直径", "螺旋桨尺寸", "桨尺寸", "prop diameter", "prop size"}},
	"pitch":         {"inch", false, []string{"螺距", "桨距", "pitch"}},
	"blades":        {"", false, []string{"桨叶数", "叶片数", "几叶", "叶数", "blades"}},
	"mount_shaft":   {"mm", false, []string{"桨孔", "中心孔", "配合轴径", "桨毂孔", "安装轴", "shaft hole", "bore", "hub bore", "hub hole", "center hole", "shaft bore"}},
	"hub_size":      {"mm", false, []string{"hub diameter", "hub thickness", "桨毂直径", "桨毂厚度"}},

	// gps
	"gps_module":  {"", false, []string{"定位模块", "gps模块", "模块型号", "定位芯片", "gps module", "module"}},
	"interface":   {"", true, []string{"接口", "通信接口", "通讯接口", "数据接口", "端口", "interface", "port", "i2c"}},
	"update_rate": {"Hz", false, []string{"刷新率", "更新频率", "定位频率", "update rate", "refresh rate"}},
	"compass":     {"", false, []string{"罗盘", "磁罗盘", "指南针", "电子罗盘", "compass", "magnetometer"}},

	// receiver
	"frequency": {"Hz", false, []string{"频率", "工作频率", "射频频率", "frequency", "band"}},
	"channels":  {"", false, []string{"通道数", "通道", "channels"}},

	// camera / vtx
	"image_sensor": {"", false, []string{"图像传感器", "感光元件", "image sensor", "sensor type"}},
	"resolution":   {"", false, []string{"分辨率", "清晰度", "resolution", "horizontal resolution", "tvl"}},
	"fov":          {"°", false, []string{"视场角", "视角", "fov", "field of view", "lens", "angle of view", "viewing angle"}},

	// power module
	"current_sense": {"", false, []string{"电流检测", "电流计", "分流", "电流传感", "current sensor", "current sense"}},

	// frame
	"wheelbase":   {"mm", false, []string{"轴距", "机架轴距", "对角线轴距", "wheelbase"}},
	"flight_time": {"min", false, []string{"续航时间", "飞行时间", "续航", "flight time", "endurance", "hover time"}},
}

// SpecMarkers mark a spec section in a heading.
var SpecMarkers = []string{
	"参数", "规格", "技术参数", "产品参数", "规格参数", "技术规格", "性能参数", "电气参数",
	"spec", "specs", "specification", "specifications", "parameters", "tech specs",
}

// AliasInfo is the reverse-lookup value.
type AliasInfo struct {
	Canon    string
	Unit     string
	Critical bool
}

// Alias maps a normalized alias to its canonical info.
var Alias = map[string]AliasInfo{}

func init() {
	for canon, e := range Canon {
		all := append([]string{canon}, e.Aliases...)
		for _, a := range all {
			Alias[strings.ToLower(strings.TrimSpace(a))] = AliasInfo{canon, e.Unit, e.Critical}
		}
	}
}
