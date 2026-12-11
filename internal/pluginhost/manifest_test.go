package pluginhost

import (
	"runtime"
	"strings"
	"testing"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

func TestValidateManifestRejectsPluginAPI1(t *testing.T) {
	key := runtime.GOOS + "/" + runtime.GOARCH
	manifest := pluginapi.Manifest{
		ManifestVersion:  1,
		ID:               "bbs-mainline",
		Kind:             "bbs",
		Name:             "测试",
		Version:          "1.0.0",
		PluginAPI:        1,
		Entry:            map[string]string{key: "plugin"},
		SHA256:           map[string]string{key: strings.Repeat("0", 64)},
		CredentialSchema: "mhy.appbbs.v2",
		CredentialRequires: []string{
			"cn_cookie",
		},
		NetworkHosts: []string{"example.com"},
		Capabilities: []string{"http_json"},
	}
	if err := validateManifest(manifest, "bbs", "bbs-mainline", "1.0.0"); err == nil || !strings.Contains(err.Error(), "unsupported manifest/plugin api") {
		t.Fatalf("plugin_api=1 should fail closed, got %v", err)
	}
	manifest.PluginAPI = pluginapi.APIVersion
	if err := validateManifest(manifest, "bbs", "bbs-mainline", "1.0.0"); err != nil {
		t.Fatalf("current plugin api should pass: %v", err)
	}
}
