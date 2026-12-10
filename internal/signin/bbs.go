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

func (c *Client) runBBS(ctx Context, profile mhyproto.Profile) (res moduleResult) {
	cfg := ctx.TaskConfig
	if !boolValue(cfg, "enable", true) {
		return moduleResult{}
	}
	task := TaskResult{Key: "mihoyobbs", Name: "米游社社区签到", Status: "success"}
	defer func() {
		res.Tasks = append(res.Tasks, task)
	}()
	c.push("米游社：")
	taskHeader := bbsHeaders(ctx, profile, true)
	j, _, err := doJSON(c.http(), "GET", profile.BBSTasksURL+"?point_sn=myb", taskHeader, nil)
	if err != nil {
		res.Failed = true
		task.markWithCode("failed", "获取任务列表网络失败", "net_failure")
		c.push("米游社：获取任务列表网络失败")
		return res
	}
	if retcode(j) == -100 {
		res.CredentialExpired = true
		task.markWithCode("credential_expired", "Cookie 已失效", "credential_expired")
		c.push("米游社：Cookie 已失效")
		return res
	}
	if retcode(j) != 0 {
		res.Failed = true
		task.markWithCode("failed", fmt.Sprintf("获取任务列表失败 retcode=%d", retcode(j)), fmt.Sprintf("retcode:%d", retcode(j)))
		c.push("米游社：获取任务列表失败 retcode=%d", retcode(j))
		return res
	}
	state := parseMissions(j)
	if state.Sign && state.Read && state.Like && state.Share {
		c.push("今天已经全部完成了！")
		c.push("一共有 %d 米游币", state.Total)
		return res
	}
	forums := []mhyproto.BBSForum{}
	for _, id := range intList(cfg, "checkin_list") {
		if f, ok := profile.BBSForums[id]; ok {
			forums = append(forums, f)
		}
	}
	if len(forums) == 0 {
		forums = []mhyproto.BBSForum{profile.BBSForums[5]}
	}
	if boolValue(cfg, "checkin", true) && !state.Sign {
		for _, forum := range forums {
			body := []byte(fmt.Sprintf(`{"gids":%s}`, forum.ID))
			ts, nonce := nowNonce()
			h := bbsHeaders(ctx, profile, false)
			h["DS"] = mhyproto.DSX6(ts, nonce, "", string(body), profile.SaltX6)
			out, _, err := doJSON(c.http(), "POST", profile.BBSSignURL, h, body)
			if err != nil {
				res.Partial = true
				task.markWithCode("partial", forum.Name+"签到网络失败", "net_failure")
				c.push("%s：签到网络失败", forum.Name)
				continue
			}
			if retcode(out) == 1034 {
				res.Captcha = true
				task.markWithCode("captcha", "触发验证码，社区签到未完成", "captcha")
				c.push("社区签到触发验证码")
				continue
			}
			if retcode(out) == -100 {
				res.CredentialExpired = true
				task.markWithCode("credential_expired", "Cookie 已失效", "credential_expired")
				c.push("社区签到 Cookie 已失效")
				return res
			}
			if retcode(out) == 0 {
				msg := message(out)
				if msg == "OK" {
					msg = "签到成功"
				}
				c.push("%s%s", forum.Name, msg)
			} else {
				res.Partial = true
				task.markWithCode("partial", fmt.Sprintf("%s签到失败 retcode=%d", forum.Name, retcode(out)), fmt.Sprintf("retcode:%d", retcode(out)))
				c.push("%s签到失败 retcode=%d", forum.Name, retcode(out))
			}
			c.wait()
		}
	}
	// 帖子任务：按默认行为完成阅读/点赞/分享。取消点赞配置在 Go 第一版保留但不主动启用。
	posts := c.getPosts(ctx, profile, forums[0].ForumID, 5)
	readEnabled := boolValue(cfg, "read", true)
	likeEnabled := boolValue(cfg, "like", true)
	shareEnabled := boolValue(cfg, "share", true)
	readNeed, likeNeed := 3, 5
	for _, post := range posts {
		if readEnabled && !state.Read && readNeed > 0 {
			c.readPost(ctx, profile, post[0])
			readNeed--
			c.wait()
		}
		if likeEnabled && !state.Like && likeNeed > 0 {
			if !c.likePost(ctx, profile, post[0]) {
				res.Partial = true
				task.markWithCode("partial", "点赞任务失败", "api_error")
			}
			likeNeed--
			c.wait()
		}
		if shareEnabled && !state.Share {
			c.sharePost(ctx, profile, post[0])
			state.Share = true
			c.wait()
		}
		if readNeed <= 0 && likeNeed <= 0 && state.Share {
			break
		}
	}
	j, _, err = doJSON(c.http(), "GET", profile.BBSTasksURL+"?point_sn=myb", taskHeader, nil)
	if err == nil && retcode(j) == 0 {
		state = parseMissions(j)
		c.push("今天已经获得 %d 个米游币", state.Already)
		c.push("还能获得 %d 个米游币", state.CanGet)
		c.push("目前有 %d 个米游币", state.Total)
	}
	return res
}

func (c *Client) getPosts(ctx Context, profile mhyproto.Profile, forumID string, count int) [][2]string {
	q := url.Values{"forum_id": {forumID}, "is_good": {"false"}, "is_hot": {"false"}, "page_size": {"20"}, "sort_type": {"1"}}
	j, _, err := doJSON(c.http(), "GET", profile.BBSPostListURL+"?"+q.Encode(), bbsHeaders(ctx, profile, false), nil)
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
func (c *Client) readPost(ctx Context, profile mhyproto.Profile, postID string) {
	doJSON(c.http(), "GET", profile.BBSDetailURL+"?post_id="+url.QueryEscape(postID), bbsHeaders(ctx, profile, false), nil)
}
func (c *Client) likePost(ctx Context, profile mhyproto.Profile, postID string) bool {
	j, _, err := doJSON(c.http(), "POST", profile.BBSLikeURL, bbsHeaders(ctx, profile, false), jsonBody(map[string]any{"post_id": postID, "is_cancel": false}))
	if err != nil {
		return false
	}
	if retcode(j) == 1034 {
		return false
	}
	return message(j) == "OK" || retcode(j) == 0
}
func (c *Client) sharePost(ctx Context, profile mhyproto.Profile, postID string) {
	q := url.Values{"entity_id": {postID}, "entity_type": {"1"}}
	doJSON(c.http(), "GET", profile.BBSShareURL+"?"+q.Encode(), bbsHeaders(ctx, profile, false), nil)
}
