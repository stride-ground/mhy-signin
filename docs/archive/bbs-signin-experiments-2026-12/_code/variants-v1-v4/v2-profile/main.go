package main

import (
	"github.com/stride-ground/mhy-signin/pluginapi"
	"github.com/stride-ground/mhy-signin/plugins/bbsvariantscore"
)

func main() {
	pluginapi.Main(func(run pluginapi.RunMessage, client *pluginapi.Client) pluginapi.ResultMessage {
		return bbsvariantscore.Run(run, client, bbsvariantscore.Options{Precheck: false, ChallengeObserve: false})
	})
}
