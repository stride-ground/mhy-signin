package signin

import (
	"fmt"
	"math/rand"
	"net/url"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
)

type moduleResult struct {
	Failed            bool
	Partial           bool
	Captcha           bool
	CredentialExpired bool
	Tasks             []TaskResult
}

func (r *moduleResult) merge(other moduleResult) {
	r.Failed = r.Failed || other.Failed
	r.Partial = r.Partial || other.Partial
	r.Captcha = r.Captcha || other.Captcha
	r.CredentialExpired = r.CredentialExpired || other.CredentialExpired
	r.Tasks = append(r.Tasks, other.Tasks...)
}

var bbsForums = map[int]map[string]string{
	1: {"id": "1", "forumId": "1", "name": "崩坏3"}, 2: {"id": "2", "forumId": "26", "name": "原神"}, 3: {"id": "3", "forumId": "30", "name": "崩坏2"}, 4: {"id": "4", "forumId": "37", "name": "未定事件簿"}, 5: {"id": "5", "forumId": "34", "name": "大别野"}, 6: {"id": "6", "forumId": "52", "name": "崩坏：星穹铁道"}, 8: {"id": "8", "forumId": "57", "name": "绝区零"}, 9: {"id": "9", "forumId": "948", "name": "崩坏：因缘精灵"}, 10: {"id": "10", "forumId": "950", "name": "星布谷地"},
}

type missionState struct {
	Sign, Read, Like, Share bool
	ReadNum, LikeNum        int
	CanGet, Already, Total  int
}

func parseMissions(j map[string]any) missionState {
	d := dataMap(j)
	m := missionState{ReadNum: 3, LikeNum: 5}
	m.CanGet = int(num(d["can_get_points"]))
	m.Already = int(num(d["already_received_points"]))
	m.Total = int(num(d["total_points"]))
	if m.CanGet == 0 {
		m.Sign = true
		m.Read = true
		m.Like = true
		m.Share = true
		return m
	}
	states, _ := d["states"].([]any)
	for _, item := range states {
		x, _ := item.(map[string]any)
		id := int(num(x["mission_id"]))
		done := boolval(x["is_get_award"])
		switch id {
		case 58:
			m.Sign = done
		case 59:
			m.Read = done
		case 60:
			m.Like = done
		case 61:
			m.Share = done
		}
	}
	return m
}
func num(v any) float64  { f, _ := v.(float64); return f }
func boolval(v any) bool { b, _ := v.(bool); return b }

func (c *Client) runBBS(ctx Context) (res moduleResult) {
	cfg := nested(ctx.TaskConfig, "mihoyobbs")
	if !boolValue(cfg, "enable", true) {
		return moduleResult{}
	}
	task := TaskResult{Key: "mihoyobbs", Name: "米游社社区签到", Status: "success"}
	defer func() {
		res.Tasks = append(res.Tasks, task)
	}()
	c.push("米游社：")
	taskHeader := bbsHeaders(ctx, true)
	j, _, err := doJSON(c.http(), "GET", BBSTasksURL+"?point_sn=myb", taskHeader, nil)
	if err != nil {
		res.Failed = true
		task.mark("failed", "获取任务列表网络失败")
		c.push("米游社：获取任务列表网络失败")
		return res
	}
	if retcode(j) == -100 {
		res.CredentialExpired = true
		task.mark("credential_expired", "Cookie 已失效")
		c.push("米游社：Cookie 已失效")
		return res
	}
	if retcode(j) != 0 {
		res.Failed = true
		task.mark("failed", fmt.Sprintf("获取任务列表失败 retcode=%d", retcode(j)))
		c.push("米游社：获取任务列表失败 retcode=%d", retcode(j))
		return res
	}
	state := parseMissions(j)
	if state.Sign && state.Read && state.Like && state.Share {
		c.push("今天已经全部完成了！")
		c.push("一共有 %d 米游币", state.Total)
		return res
	}
	forums := []map[string]string{}
	for _, id := range intList(cfg, "checkin_list") {
		if f, ok := bbsForums[id]; ok {
			forums = append(forums, f)
		}
	}
	if len(forums) == 0 {
		forums = []map[string]string{bbsForums[5], bbsForums[2]}
	}
	if boolValue(cfg, "checkin", true) && !state.Sign {
		for _, forum := range forums {
			body := []byte(fmt.Sprintf(`{"gids":%s}`, forum["id"]))
			ts, nonce := nowNonce()
			h := bbsHeaders(ctx, false)
			h["DS"] = mhyproto.DSX6(ts, nonce, "", string(body))
			out, _, err := doJSON(c.http(), "POST", BBSSignURL, h, body)
			if err != nil {
				res.Partial = true
				task.mark("partial", forum["name"]+"签到网络失败")
				c.push("%s：签到网络失败", forum["name"])
				continue
			}
			if retcode(out) == 1034 {
				res.Captcha = true
				task.mark("captcha", "触发验证码，社区签到未完成")
				c.push("社区签到触发验证码")
				continue
			}
			if retcode(out) == -100 {
				res.CredentialExpired = true
				task.mark("credential_expired", "Cookie 已失效")
				c.push("社区签到 Cookie 已失效")
				return res
			}
			if retcode(out) == 0 {
				msg := message(out)
				if msg == "OK" {
					msg = "签到成功"
				}
				c.push("%s%s", forum["name"], msg)
			} else {
				res.Partial = true
				task.mark("partial", fmt.Sprintf("%s签到失败 retcode=%d", forum["name"], retcode(out)))
				c.push("%s签到失败 retcode=%d", forum["name"], retcode(out))
			}
			c.wait()
		}
	}
	// 帖子任务：按默认行为完成阅读/点赞/分享。取消点赞配置在 Go 第一版保留但不主动启用。
	posts := c.getPosts(ctx, forums[0]["forumId"], 5)
	readEnabled := boolValue(cfg, "read", true)
	likeEnabled := boolValue(cfg, "like", true)
	shareEnabled := boolValue(cfg, "share", true)
	readNeed, likeNeed := 3, 5
	for _, post := range posts {
		if readEnabled && !state.Read && readNeed > 0 {
			c.readPost(ctx, post[0])
			readNeed--
			c.wait()
		}
		if likeEnabled && !state.Like && likeNeed > 0 {
			if !c.likePost(ctx, post[0]) {
				res.Partial = true
				task.mark("partial", "点赞任务失败")
			}
			likeNeed--
			c.wait()
		}
		if shareEnabled && !state.Share {
			c.sharePost(ctx, post[0])
			state.Share = true
			c.wait()
		}
		if readNeed <= 0 && likeNeed <= 0 && state.Share {
			break
		}
	}
	j, _, err = doJSON(c.http(), "GET", BBSTasksURL+"?point_sn=myb", taskHeader, nil)
	if err == nil && retcode(j) == 0 {
		state = parseMissions(j)
		c.push("今天已经获得 %d 个米游币", state.Already)
		c.push("还能获得 %d 个米游币", state.CanGet)
		c.push("目前有 %d 个米游币", state.Total)
	}
	return res
}

func (c *Client) getPosts(ctx Context, forumID string, count int) [][2]string {
	q := url.Values{"forum_id": {forumID}, "is_good": {"false"}, "is_hot": {"false"}, "page_size": {"20"}, "sort_type": {"1"}}
	j, _, err := doJSON(c.http(), "GET", BBSPostListURL+"?"+q.Encode(), bbsHeaders(ctx, false), nil)
	if err != nil {
		return nil
	}
	arr, _ := dataMap(j)["list"].([]any)
	out := [][2]string{}
	for _, item := range arr {
		m, _ := item.(map[string]any)
		p, _ := m["post"].(map[string]any)
		id := fmt.Sprint(p["post_id"])
		subject := fmt.Sprint(p["subject"])
		if id != "" && id != "<nil>" {
			out = append(out, [2]string{id, subject})
		}
	}
	if len(out) > count {
		out = out[:count]
	}
	if len(out) > 1 {
		rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	}
	return out
}
func (c *Client) readPost(ctx Context, postID string) {
	doJSON(c.http(), "GET", BBSDetailURL+"?post_id="+url.QueryEscape(postID), bbsHeaders(ctx, false), nil)
}
func (c *Client) likePost(ctx Context, postID string) bool {
	j, _, err := doJSON(c.http(), "POST", BBSLikeURL, bbsHeaders(ctx, false), jsonBody(map[string]any{"post_id": postID, "is_cancel": false}))
	if err != nil {
		return false
	}
	if retcode(j) == 1034 {
		return false
	}
	return message(j) == "OK" || retcode(j) == 0
}
func (c *Client) sharePost(ctx Context, postID string) {
	q := url.Values{"entity_id": {postID}, "entity_type": {"1"}}
	doJSON(c.http(), "GET", BBSShareURL+"?"+q.Encode(), bbsHeaders(ctx, false), nil)
}
