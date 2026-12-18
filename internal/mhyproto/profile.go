package mhyproto

type BBSForum struct {
	ID      string
	ForumID string
	Name    string
}

type GameDef struct {
	ID         string
	ConfigKey  string
	Name       string
	ActID      string
	Player     string
	RewardsURL string
	InfoURL    string
	SignURL    string
	Referer    string
	Signgame   string
}

type Profile struct {
	SaltApp         string
	SaltWeb         string
	SaltX6          string
	SaltPassport    string
	AppVersion      string
	PassportVersion string
	AppID           string
	HYPAppID        string
	AppQRVersion    string

	PassportCN          string
	PassportWeb         string
	PassportExchangeURL string

	BBSAPI                   string
	WebAPI                   string
	AccountInfoURL           string
	BBSTasksURL              string
	BBSSignURL               string
	BBSPostListURL           string
	BBSDetailURL             string
	BBSShareURL              string
	BBSLikeURL               string
	BBSCreateVerificationURL string
	BBSVerifyVerificationURL string

	BBSForums map[int]BBSForum
	CNGames   []GameDef
}

func DefaultProfile() Profile {
	bbsAPI := "https://bbs-api.miyoushe.com"
	webAPI := "https://api-takumi.mihoyo.com"
	passportCN := "https://passport-api.mihoyo.com"
	passportWeb := "https://passport-api.miyoushe.com"
	cnGameBase := webAPI + "/event/luna"
	zzzBase := "https://act-nap-api.mihoyo.com/event/luna/zzz"
	cnGameRewards := cnGameBase + "/home?lang=zh-cn"
	cnGameInfo := cnGameBase + "/info?lang=zh-cn"
	cnGameSign := cnGameBase + "/sign"

	return Profile{
		SaltApp:         "9c7b896d7483e9070b27c55f1959c4d5",
		SaltWeb:         "4751cb5557bfad5e249e58462c39fb0a",
		SaltX6:          "t0qEgfub6cvueAPgR5m9aQWWVciEer7v",
		SaltPassport:    "JwYDpKvLj6MrMqqYU6jTKF17KNO2PXoS",
		AppVersion:      "2.117.0",
		PassportVersion: "2.44.0",
		AppID:           "bll8iq97cem8",
		HYPAppID:        "ddxf5dufpuyo",
		AppQRVersion:    "2.97.0",

		PassportCN:          passportCN,
		PassportWeb:         passportWeb,
		PassportExchangeURL: passportCN + "/account/ma-cn-session/app/exchange",

		BBSAPI:                   bbsAPI,
		WebAPI:                   webAPI,
		AccountInfoURL:           webAPI + "/binding/api/getUserGameRolesByCookie",
		BBSTasksURL:              bbsAPI + "/apihub/wapi/getUserMissionsState",
		BBSSignURL:               bbsAPI + "/apihub/app/api/signIn",
		BBSPostListURL:           bbsAPI + "/post/api/getForumPostList",
		BBSDetailURL:             bbsAPI + "/post/api/getPostFull",
		BBSShareURL:              bbsAPI + "/apihub/api/getShareConf",
		BBSLikeURL:               bbsAPI + "/apihub/sapi/upvotePost",
		BBSCreateVerificationURL: bbsAPI + "/misc/api/createVerification",
		BBSVerifyVerificationURL: bbsAPI + "/misc/api/verifyVerification",

		BBSForums: map[int]BBSForum{
			1:  {ID: "1", ForumID: "1", Name: "崩坏3"},
			2:  {ID: "2", ForumID: "26", Name: "原神"},
			3:  {ID: "3", ForumID: "30", Name: "崩坏2"},
			4:  {ID: "4", ForumID: "37", Name: "未定事件簿"},
			5:  {ID: "5", ForumID: "34", Name: "大别野"},
			6:  {ID: "6", ForumID: "52", Name: "崩坏：星穹铁道"},
			8:  {ID: "8", ForumID: "57", Name: "绝区零"},
			9:  {ID: "9", ForumID: "948", Name: "崩坏：因缘精灵"},
			10: {ID: "10", ForumID: "950", Name: "星布谷地"},
		},
		CNGames: []GameDef{
			{ID: "bh2_cn", ConfigKey: "honkai2", Name: "崩坏学园2", ActID: "e202203291431091", Player: "玩家", RewardsURL: cnGameRewards, InfoURL: cnGameInfo, SignURL: cnGameSign, Referer: "https://webstatic.mihoyo.com/bbs/event/signin/bh2/index.html"},
			{ID: "bh3_cn", ConfigKey: "honkai3rd", Name: "崩坏3", ActID: "e202306201626331", Player: "舰长", RewardsURL: cnGameRewards, InfoURL: cnGameInfo, SignURL: cnGameSign, Referer: "https://webstatic.mihoyo.com/bbs/event/signin/bh3/index.html"},
			{ID: "nxx_cn", ConfigKey: "tears_of_themis", Name: "未定事件簿", ActID: "e202202251749321", Player: "律师", RewardsURL: cnGameRewards, InfoURL: cnGameInfo, SignURL: cnGameSign, Referer: "https://webstatic.mihoyo.com/bbs/event/signin/nxx/index.html"},
			{ID: "hk4e_cn", ConfigKey: "genshin", Name: "原神", ActID: "e202311201442471", Player: "旅行者", RewardsURL: cnGameRewards, InfoURL: cnGameInfo, SignURL: cnGameSign, Referer: "https://act.mihoyo.com", Signgame: "hk4e"},
			{ID: "hkrpg_cn", ConfigKey: "honkai_sr", Name: "崩坏：星穹铁道", ActID: "e202304121516551", Player: "开拓者", RewardsURL: cnGameRewards, InfoURL: cnGameInfo, SignURL: cnGameSign, Referer: "https://act.mihoyo.com"},
			{ID: "nap_cn", ConfigKey: "zzz", Name: "绝区零", ActID: "e202406242138391", Player: "绳匠", RewardsURL: zzzBase + "/home?lang=zh-cn", InfoURL: zzzBase + "/info?lang=zh-cn", SignURL: zzzBase + "/sign", Referer: "https://act.mihoyo.com", Signgame: "zzz"},
			{ID: "hyg_cn", ConfigKey: "planet", Name: "星布谷地", ActID: "e202611241658231", Player: "种星人", RewardsURL: cnGameBase + "/hyg/home?lang=zh-cn", InfoURL: cnGameBase + "/hyg/info?lang=zh-cn", SignURL: cnGameBase + "/hyg/sign", Referer: "https://act.mihoyo.com", Signgame: "hyg"},
		},
	}
}
