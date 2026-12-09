package signin

import (
	"fmt"
	"net/url"
	"strings"
)

type gameDef struct {
	ID, ConfigKey, Name, ActID, Player, RewardsURL, InfoURL, SignURL, Referer, Signgame string
}

var cnGames = []gameDef{
	{ID: "bh2_cn", ConfigKey: "honkai2", Name: "崩坏学园2", ActID: "e202203291431091", Player: "玩家", RewardsURL: CNGameRewards, InfoURL: CNGameInfo, SignURL: CNGameSign, Referer: "https://webstatic.mihoyo.com/bbs/event/signin/bh2/index.html"},
	{ID: "bh3_cn", ConfigKey: "honkai3rd", Name: "崩坏3", ActID: "e202306201626331", Player: "舰长", RewardsURL: CNGameRewards, InfoURL: CNGameInfo, SignURL: CNGameSign, Referer: "https://webstatic.mihoyo.com/bbs/event/signin/bh3/index.html"},
	{ID: "nxx_cn", ConfigKey: "tears_of_themis", Name: "未定事件簿", ActID: "e202202251749321", Player: "律师", RewardsURL: CNGameRewards, InfoURL: CNGameInfo, SignURL: CNGameSign, Referer: "https://webstatic.mihoyo.com/bbs/event/signin/nxx/index.html"},
	{ID: "hk4e_cn", ConfigKey: "genshin", Name: "原神", ActID: "e202311201442471", Player: "旅行者", RewardsURL: CNGameRewards, InfoURL: CNGameInfo, SignURL: CNGameSign, Referer: "https://act.mihoyo.com", Signgame: "hk4e"},
	{ID: "hkrpg_cn", ConfigKey: "honkai_sr", Name: "崩坏：星穹铁道", ActID: "e202304121516551", Player: "开拓者", RewardsURL: CNGameRewards, InfoURL: CNGameInfo, SignURL: CNGameSign, Referer: "https://act.mihoyo.com"},
	{ID: "nap_cn", ConfigKey: "zzz", Name: "绝区零", ActID: "e202406242138391", Player: "绳匠", RewardsURL: ZZZRewards, InfoURL: ZZZInfo, SignURL: ZZZSign, Referer: "https://act.mihoyo.com", Signgame: "zzz"},
	{ID: "hyg_cn", ConfigKey: "planet", Name: "星布谷地", ActID: "e202611241658231", Player: "种星人", RewardsURL: PlanetRewards, InfoURL: PlanetInfo, SignURL: PlanetSign, Referer: "https://act.mihoyo.com", Signgame: "hyg"},
}

func (c *Client) runGames(ctx Context) moduleResult {
	cn := nested(ctx.TaskConfig, "games", "cn")
	if !boolValue(cn, "enable", true) {
		return moduleResult{}
	}
	res := moduleResult{}
	for _, g := range cnGames {
		gameCfg := nested(ctx.TaskConfig, "games", "cn", g.ConfigKey)
		if !boolValue(gameCfg, "checkin", g.ConfigKey == "genshin") {
			continue
		}
		r := c.runGame(ctx, g)
		res.merge(r)
		if res.CredentialExpired {
			return res
		}
	}
	return res
}

func (c *Client) runGame(ctx Context, g gameDef) (res moduleResult) {
	task := TaskResult{Key: "games.cn." + g.ConfigKey, Name: g.Name + "游戏签到", Status: "success"}
	defer func() {
		res.Tasks = append(res.Tasks, task)
	}()
	c.push("%s：", g.Name)
	h := gameHeaders(ctx)
	h["Referer"] = g.Referer
	if strings.HasPrefix(g.Referer, "https://act.mihoyo.com") {
		h["Origin"] = "https://act.mihoyo.com"
	}
	if g.Signgame != "" {
		h["x-rpc-signgame"] = g.Signgame
	}
	roles, rolesRetcode, rolesErr := c.getGameRolesDetailed(h, g.ID)
	if rolesErr != nil {
		res.Partial = true
		task.mark("partial", "获取游戏角色列表网络失败")
		c.push("%s：获取游戏角色列表网络失败", g.Name)
		return res
	}
	if rolesRetcode == -100 {
		res.CredentialExpired = true
		task.mark("credential_expired", "Cookie 已失效")
		c.push("%s：Cookie 已失效", g.Name)
		return res
	}
	if rolesRetcode != 0 {
		res.Partial = true
		task.mark("partial", fmt.Sprintf("获取游戏角色列表失败 retcode=%d", rolesRetcode))
		c.push("%s：获取游戏角色列表失败 retcode=%d", g.Name, rolesRetcode)
		return res
	}
	if len(roles) == 0 {
		task.Status = "skipped"
		task.addReason("未绑定游戏角色")
		c.push("%s：并没有绑定任何%s账号", g.Name, g.Name)
		return res
	}
	rewards := c.getRewards(h, g)
	for _, role := range roles {
		c.wait()
		infoURL := g.InfoURL + separator(g.InfoURL) + "act_id=" + url.QueryEscape(g.ActID) + "&region=" + url.QueryEscape(role[2]) + "&uid=" + url.QueryEscape(role[1])
		info, _, err := doJSON(c.http(), "GET", infoURL, h, nil)
		if err != nil {
			res.Partial = true
			task.mark("partial", "获取签到信息网络失败")
			c.push("%s「%s」：签到信息网络失败", g.Player, role[0])
			continue
		}
		if retcode(info) == -100 {
			res.CredentialExpired = true
			task.mark("credential_expired", "Cookie 已失效")
			c.push("%s：Cookie 已失效", g.Name)
			return res
		}
		if retcode(info) != 0 {
			res.Partial = true
			task.mark("partial", fmt.Sprintf("获取签到信息失败 retcode=%d", retcode(info)))
			c.push("%s「%s」：获取签到信息失败 retcode=%d", g.Player, role[0], retcode(info))
			continue
		}
		d := dataMap(info)
		if boolval(d["first_bind"]) {
			c.push("%s「%s」是第一次绑定米游社，请先手动签到一次", g.Player, role[0])
			continue
		}
		signDays := int(num(d["total_sign_day"])) - 1
		if boolval(d["is_sign"]) {
			signDays++
			c.push("%s「%s」今天已经签到过了~", g.Player, role[0])
		} else {
			c.wait()
			body := jsonBody(map[string]string{"act_id": g.ActID, "region": role[2], "uid": role[1]})
			out, code, err := doJSON(c.http(), "POST", g.SignURL, h, body)
			if err != nil || code == 429 {
				res.Partial = true
				task.mark("partial", "签到请求失败或触发频率限制")
				c.push("%s：本次签到失败", role[0])
				continue
			}
			if retcode(out) == 0 {
				success := int(num(dataMap(out)["success"]))
				if success == 0 {
					signDays += 2
					c.push("%s「%s」签到成功~", g.Player, role[0])
				} else {
					res.Captcha = true
					task.mark("captcha", "触发验证码，游戏签到未完成")
					c.push("%s：触发验证码，本次签到失败", role[0])
					continue
				}
			} else if retcode(out) == -5003 {
				c.push("%s%s今天已经签到过了~", g.Player, role[0])
			} else if retcode(out) == -100 {
				res.CredentialExpired = true
				task.mark("credential_expired", "Cookie 已失效")
				c.push("%s：Cookie 已失效", g.Name)
				return res
			} else {
				res.Partial = true
				task.mark("partial", fmt.Sprintf("签到失败 retcode=%d", retcode(out)))
				c.push("%s：签到失败 retcode=%d", role[0], retcode(out))
				continue
			}
		}
		c.push("%s已连续签到%d天", role[0], signDays)
		if signDays-1 >= 0 && signDays-1 < len(rewards) {
			c.push("今天获得的奖励是%s", rewards[signDays-1])
		}
	}
	return res
}

func separator(u string) string {
	if strings.Contains(u, "?") {
		return "&"
	}
	return "?"
}

func (c *Client) getGameRolesDetailed(h map[string]string, gameID string) ([][3]string, int, error) {
	q := url.Values{"game_biz": {gameID}}
	j, _, err := doJSON(c.http(), "GET", AccountInfoURL+"?"+q.Encode(), h, nil)
	if err != nil {
		return nil, 0, err
	}
	code := retcode(j)
	if code != 0 {
		return nil, code, nil
	}
	arr, _ := dataMap(j)["list"].([]any)
	out := [][3]string{}
	for _, item := range arr {
		m, _ := item.(map[string]any)
		out = append(out, [3]string{fmt.Sprint(m["nickname"]), fmt.Sprint(m["game_uid"]), fmt.Sprint(m["region"])})
	}
	return out, 0, nil
}

func (c *Client) getGameRoles(h map[string]string, gameID string) [][3]string {
	out, _, _ := c.getGameRolesDetailed(h, gameID)
	return out
}

func (c *Client) getRewards(h map[string]string, g gameDef) []string {
	q := url.Values{"act_id": {g.ActID}}
	j, _, err := doJSON(c.http(), "GET", g.RewardsURL+separator(g.RewardsURL)+q.Encode(), h, nil)
	if err != nil || retcode(j) != 0 {
		return nil
	}
	arr, _ := dataMap(j)["awards"].([]any)
	out := []string{}
	for _, item := range arr {
		m, _ := item.(map[string]any)
		name := fmt.Sprint(m["name"])
		cnt := fmt.Sprint(m["cnt"])
		if cnt != "1" && cnt != "<nil>" {
			name += "×" + cnt
		}
		out = append(out, name)
	}
	return out
}
