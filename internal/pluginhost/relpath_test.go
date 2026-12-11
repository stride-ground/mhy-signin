package pluginhost

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

// 回归：默认配置 MHY_PLUGIN_ROOT=./plus 是相对路径。宿主把插件子进程
// cwd 设为 /tmp 下的临时目录，Go os/exec 会用相对 Dir 解析相对 Path，
// 导致 spawn 瞬间失败。LoadPackage 必须返回绝对 EntryPath。
func TestLoadPackageWithRelativeRootResolvesAbsoluteEntryPath(t *testing.T) {
	base := t.TempDir()
	key := runtime.GOOS + "/" + runtime.GOARCH
	pluginDir := filepath.Join(base, "plus", "bbs", "bbs-mainline", "1.0.2")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	entryName := "plugin"
	if runtime.GOOS == "windows" {
		entryName = "plugin.exe"
	}
	entryPath := filepath.Join(pluginDir, entryName)
	if err := os.WriteFile(entryPath, []byte("fake-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"manifest_version":    1,
		"id":                  "bbs-mainline",
		"kind":                "bbs",
		"name":                "测试",
		"version":             "1.0.2",
		"plugin_api":          pluginapi.APIVersion,
		"entry":               map[string]string{key: entryName},
		"sha256":              map[string]string{key: "0000000000000000000000000000000000000000000000000000000000000000"},
		"credential_schema":   "mhy.appbbs.v2",
		"credential_requires": []string{"cn_cookie"},
		"network_hosts":       []string{"example.com"},
		"capabilities":        []string{"http_json"},
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	// 把进程 cwd 切到 base，用相对 root "plus" 扫描——模拟生产默认形态。
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	if err := os.Chdir(base); err != nil {
		t.Fatal(err)
	}
	pkg, err := FindPackage("plus", "bbs", "bbs-mainline", "1.0.2")
	if err != nil {
		t.Fatalf("FindPackage with relative root failed: %v", err)
	}
	if !filepath.IsAbs(pkg.EntryPath) {
		t.Fatalf("EntryPath must be absolute, got %q", pkg.EntryPath)
	}
	if !filepath.IsAbs(pkg.Dir) {
		t.Fatalf("Dir must be absolute, got %q", pkg.Dir)
	}
	if pkg.EntrySHA256 == "" {
		t.Fatal("EntrySHA256 must be computed")
	}
}
