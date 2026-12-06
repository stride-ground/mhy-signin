package importer

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

type Credentials struct {
	CNCookie, SToken, OSCookie, UID, STUID, MID, CloudGenshinCN, CloudZZZCN, CloudGenshinOS string
}

type Conversion struct {
	DisplayName string
	Enabled     bool
	Credentials Credentials
	Device      map[string]any
	TaskConfig  map[string]any
	Warnings    []string
}

func Parse(text string) (map[string]any, error) {
	var data map[string]any
	if err := yaml.Unmarshal([]byte(text), &data); err != nil {
		return nil, fmt.Errorf("YAML 解析失败；请检查文件格式")
	}
	if data == nil {
		return nil, fmt.Errorf("legacy 配置不是有效的 YAML 对象")
	}
	return data, nil
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}
func asString(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
func asBool(v any, def bool) bool {
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}
func pick(src map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := src[k]; ok {
			out[k] = v
		}
	}
	return out
}

var gameNames = []string{"genshin", "honkai2", "honkai3rd", "tears_of_themis", "honkai_sr", "zzz", "planet"}

func sanitizeGames(games map[string]any) map[string]any {
	out := map[string]any{}
	for region, scalar := range map[string][]string{"cn": {"enable", "useragent", "retries"}, "os": {"enable", "lang"}} {
		src := asMap(games[region])
		regionCfg := pick(src, scalar...)
		for _, game := range gameNames {
			gc := asMap(src[game])
			if len(gc) > 0 {
				regionCfg[game] = pick(gc, "checkin", "black_list")
			}
		}
		if len(regionCfg) > 0 {
			out[region] = regionCfg
		}
	}
	return out
}
func sanitizeCloud(srcRoot map[string]any) map[string]any {
	out := map[string]any{}
	for region, games := range map[string][]string{"cn": {"genshin", "zzz"}, "os": {"genshin"}} {
		src := asMap(srcRoot[region])
		regionCfg := pick(src, "enable", "lang")
		for _, game := range games {
			gc := asMap(src[game])
			if len(gc) > 0 {
				regionCfg[game] = pick(gc, "enable")
			}
		}
		if len(regionCfg) > 0 {
			out[region] = regionCfg
		}
	}
	return out
}

func normalize(data map[string]any) (map[string]any, error) {
	version := int(0)
	switch v := data["version"].(type) {
	case int:
		version = v
	case int64:
		version = int(v)
	case float64:
		version = int(v)
	}
	if version < 13 || version > 16 {
		return nil, fmt.Errorf("暂不支持转换该版本的 legacy 配置")
	}
	out := data
	if version == 13 {
		version = 14
		device := asMap(out["device"])
		if _, ok := device["fp"]; !ok {
			device["fp"] = ""
		}
		out["device"] = device
	}
	if version == 14 {
		version = 15
		if _, ok := out["web_activity"]; !ok {
			out["web_activity"] = map[string]any{"enable": false, "activities": []any{}}
		}
	}
	if version == 15 {
		version = 16
		games := asMap(out["games"])
		for _, region := range []string{"cn", "os"} {
			rg := asMap(games[region])
			if _, ok := rg["planet"]; !ok {
				rg["planet"] = map[string]any{"checkin": false, "black_list": []any{}}
			}
			games[region] = rg
		}
		out["games"] = games
	}
	out["version"] = 16
	return out, nil
}

func Convert(data map[string]any, displayName string) (Conversion, error) {
	normalized, err := normalize(data)
	if err != nil {
		return Conversion{}, err
	}
	account := asMap(normalized["account"])
	games := asMap(normalized["games"])
	cloud := asMap(normalized["cloud_games"])
	osGames := asMap(games["os"])
	osCookie := strings.TrimRight(asString(osGames["cookie"]), " ")
	delete(osGames, "cookie")
	games["os"] = osGames
	cnCloud := asMap(cloud["cn"])
	osCloud := asMap(cloud["os"])
	cnGenshin := asMap(cnCloud["genshin"])
	cnZZZ := asMap(cnCloud["zzz"])
	osGenshin := asMap(osCloud["genshin"])
	creds := Credentials{CNCookie: strings.TrimRight(asString(account["cookie"]), " "), SToken: asString(account["stoken"]), OSCookie: osCookie, UID: asString(account["stuid"]), STUID: asString(account["stuid"]), MID: asString(account["mid"]), CloudGenshinCN: asString(cnGenshin["token"]), CloudZZZCN: asString(cnZZZ["token"]), CloudGenshinOS: asString(osGenshin["token"])}
	for _, section := range []map[string]any{cnGenshin, cnZZZ, osGenshin} {
		delete(section, "token")
	}
	device := map[string]any{"name": "Xiaomi MI 6", "model": "Mi 6", "id": "", "fp": ""}
	for k, v := range pick(asMap(normalized["device"]), "name", "model", "id", "fp") {
		device[k] = v
	}
	task := map[string]any{"mihoyobbs": pick(asMap(normalized["mihoyobbs"]), "enable", "checkin", "checkin_list", "read", "like", "cancel_like", "share"), "games": sanitizeGames(games), "cloud_games": sanitizeCloud(cloud), "web_activity": pick(asMap(normalized["web_activity"]), "enable", "activities")}
	warnings := []string{}
	if creds.CNCookie == "" {
		warnings = append(warnings, "legacy 配置缺少国服 Cookie")
	}
	if creds.SToken == "" || creds.STUID == "" || creds.MID == "" {
		warnings = append(warnings, "legacy 配置缺少完整 SToken/stuid/mid")
	}
	if normalized["push"] != nil {
		warnings = append(warnings, "legacy push 配置未迁移；社区版通知在 Web 通知设置中配置")
	}
	if asMap(normalized["competition"])["enable"] == true {
		warnings = append(warnings, "legacy competition 配置未迁移；上游该功能已移除")
	}
	if osGames["enable"] == true || asMap(task["cloud_games"])["cn"] != nil || asMap(task["cloud_games"])["os"] != nil || asMap(task["web_activity"])["enable"] == true {
		warnings = append(warnings, "检测到延期模块配置；配置会保留，但当前版本不支持执行")
	}
	return Conversion{DisplayName: strings.TrimSpace(displayName), Enabled: asBool(normalized["enable"], true), Credentials: creds, Device: device, TaskConfig: task, Warnings: warnings}, nil
}
