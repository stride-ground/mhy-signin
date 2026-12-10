package pluginhost

import (
	"fmt"
	"sort"

	"github.com/stride-ground/mhy-signin/internal/mhyproto"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

func BuiltinGameCNManifest() pluginapi.Manifest {
	m := pluginapi.Manifest{CredentialSchema: "mhy.appbbs.v2", CredentialRequires: []string{"cn_cookie", "device"}}
	m.Reauth = &pluginapi.ManifestReauth{CompatibleFrom: []string{"mhy.appbbs.v2"}}
	return m
}

func BuiltinBBSTasks() *pluginapi.ManifestTasks {
	profile := mhyproto.DefaultProfile()
	ids := make([]int, 0, len(profile.BBSForums))
	for id := range profile.BBSForums {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	items := []pluginapi.ManifestTaskItem{}
	for _, id := range ids {
		forum := profile.BBSForums[id]
		items = append(items, pluginapi.ManifestTaskItem{Key: fmt.Sprint(id), Name: forum.Name, Default: id == 5})
	}
	return &pluginapi.ManifestTasks{Groups: []pluginapi.ManifestTaskGroup{{
		Key: "mihoyobbs", Name: "米游社社区签到", Path: []string{"mihoyobbs"}, Type: "key_list",
		EnableKey: "enable", DefaultEnabled: true, ListKey: "checkin_list", Items: items,
	}}}
}

func BuiltinGameCNTasks() *pluginapi.ManifestTasks {
	profile := mhyproto.DefaultProfile()
	items := []pluginapi.ManifestTaskItem{}
	for _, game := range profile.CNGames {
		items = append(items, pluginapi.ManifestTaskItem{Key: game.ConfigKey, Name: game.Name + "（国服）", Default: game.ConfigKey == "genshin"})
	}
	return &pluginapi.ManifestTasks{Groups: []pluginapi.ManifestTaskGroup{{
		Key: "games.cn", Name: "国服游戏签到", Path: []string{"games", "cn"}, Type: "bool_children",
		EnableKey: "enable", DefaultEnabled: true, ItemField: "checkin", Items: items,
	}}}
}

func BuiltinTasks(kind string) *pluginapi.ManifestTasks {
	if kind == "game.cn" {
		return BuiltinGameCNTasks()
	}
	return BuiltinBBSTasks()
}
