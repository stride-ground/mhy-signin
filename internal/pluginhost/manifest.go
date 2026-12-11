package pluginhost

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

type Package struct {
	Dir                 string
	Kind                string
	ID                  string
	Version             string
	Manifest            pluginapi.Manifest
	Profile             json.RawMessage
	EntryPath           string
	EntrySHA256         string
	ManifestHashWarning string
}

func platformKey() string { return runtime.GOOS + "/" + runtime.GOARCH }

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

var pluginIDPattern = regexp.MustCompile(`^[a-z0-9._-]+$`)
var semverPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
var credentialNamePattern = regexp.MustCompile(`^(cn_cookie|stoken|os_cookie|mid|device|device_fp)$`)

func validCapabilityName(name string) bool { return credentialNamePattern.MatchString(name) }

func validHost(host string) bool {
	if host == "" || strings.Contains(host, ":") || strings.ContainsAny(host, "/*?#@") || strings.Contains(host, "..") {
		return false
	}
	for _, r := range host {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.' {
			continue
		}
		return false
	}
	return true
}

func validateTasks(tasks *pluginapi.ManifestTasks) error {
	if tasks == nil {
		return nil
	}
	if len(tasks.Groups) == 0 {
		return fmt.Errorf("tasks.groups must not be empty when tasks is present")
	}
	seenGroups := map[string]bool{}
	for _, group := range tasks.Groups {
		if group.Key == "" || group.Name == "" || len(group.Path) == 0 {
			return fmt.Errorf("task group missing key/name/path")
		}
		if seenGroups[group.Key] {
			return fmt.Errorf("duplicate task group %q", group.Key)
		}
		seenGroups[group.Key] = true
		if group.EnableKey == "" {
			return fmt.Errorf("task group %q missing enable_key", group.Key)
		}
		if group.Type != "bool_children" && group.Type != "key_list" {
			return fmt.Errorf("task group %q has unsupported type", group.Key)
		}
		if group.Type == "bool_children" && group.ItemField == "" {
			return fmt.Errorf("task group %q missing item_field", group.Key)
		}
		if group.Type == "key_list" && group.ListKey == "" {
			return fmt.Errorf("task group %q missing list_key", group.Key)
		}
		if len(group.Items) == 0 {
			return fmt.Errorf("task group %q must contain items", group.Key)
		}
		seenItems := map[string]bool{}
		for _, item := range group.Items {
			if item.Key == "" || item.Name == "" {
				return fmt.Errorf("task item missing key/name")
			}
			if seenItems[item.Key] {
				return fmt.Errorf("duplicate task item %q", item.Key)
			}
			seenItems[item.Key] = true
		}
	}
	return nil
}

func validateManifest(m pluginapi.Manifest, kind, id, version string) error {
	if m.ManifestVersion != 1 || m.PluginAPI != pluginapi.APIVersion {
		return fmt.Errorf("unsupported manifest/plugin api")
	}
	if m.ID != id || m.Kind != kind || m.Version != version {
		return fmt.Errorf("manifest id/kind/version does not match directory")
	}
	if !pluginIDPattern.MatchString(id) || !semverPattern.MatchString(version) {
		return fmt.Errorf("invalid plugin id or semantic version")
	}
	if m.Kind != "bbs" && m.Kind != "game.cn" {
		return fmt.Errorf("unsupported kind")
	}
	if m.Name == "" || m.CredentialSchema == "" {
		return fmt.Errorf("missing name or credential schema")
	}
	seen := map[string]bool{}
	for _, item := range m.CredentialRequires {
		if !validCapabilityName(item) {
			return fmt.Errorf("unknown credential capability %q", item)
		}
		if seen[item] {
			return fmt.Errorf("duplicate credential requirement")
		}
		seen[item] = true
	}
	for _, item := range m.CredentialOptional {
		if !validCapabilityName(item) {
			return fmt.Errorf("unknown credential capability %q", item)
		}
		if seen[item] {
			return fmt.Errorf("credential requires/optional overlap")
		}
	}
	hasHTTP := false
	for _, capability := range m.Capabilities {
		if capability == "direct_network" {
			return fmt.Errorf("direct_network is reserved and unsupported")
		}
		if capability != "http_json" {
			return fmt.Errorf("unknown capability %q", capability)
		}
		hasHTTP = true
	}
	if hasHTTP && len(m.NetworkHosts) == 0 {
		return fmt.Errorf("http_json requires network_hosts")
	}
	for _, host := range m.NetworkHosts {
		if !validHost(host) {
			return fmt.Errorf("invalid network host %q", host)
		}
	}
	if err := validateTasks(m.Tasks); err != nil {
		return err
	}
	key := platformKey()
	entry := m.Entry[key]
	if entry == "" || filepath.IsAbs(entry) || strings.Contains(entry, "..") || strings.ContainsAny(entry, `/\`) {
		return fmt.Errorf("missing or unsafe entry for %s", key)
	}
	if len(m.SHA256) != len(m.Entry) {
		return fmt.Errorf("entry/sha256 platform keys differ")
	}
	for platform := range m.Entry {
		if m.SHA256[platform] == "" {
			return fmt.Errorf("missing sha256 for %s", platform)
		}
	}
	return nil
}

func LoadPackage(dir, kind, id, version string) (*Package, error) {
	// dir 可能是相对路径（例如默认 MHY_PLUGIN_ROOT=./plus）。os/exec 会用
	// 子进程 cwd（cmd.Dir，宿主把它设为临时目录）解析相对可执行路径，
	// 因此 EntryPath 必须在这里就绝对化，否则扫描正常但 spawn 必败。
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	dir = absDir
	data, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		return nil, err
	}
	var manifest pluginapi.Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	if err := validateManifest(manifest, kind, id, version); err != nil {
		return nil, err
	}
	key := platformKey()
	entryPath := filepath.Join(dir, filepath.FromSlash(manifest.Entry[key]))
	info, err := os.Lstat(entryPath)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("entry is not a regular file")
	}
	if runtime.GOOS == "linux" && info.Mode().Perm()&0o111 == 0 {
		return nil, fmt.Errorf("entry is not executable")
	}
	actual, err := sha256File(entryPath)
	if err != nil {
		return nil, err
	}
	profile, err := os.ReadFile(filepath.Join(dir, "profile.json"))
	if os.IsNotExist(err) {
		profile = nil
	} else if err != nil {
		return nil, err
	} else if !json.Valid(profile) {
		return nil, fmt.Errorf("profile.json is invalid json")
	}
	pkg := &Package{Dir: dir, Kind: kind, ID: id, Version: version, Manifest: manifest, Profile: profile, EntryPath: entryPath, EntrySHA256: actual}
	if want := manifest.SHA256[key]; want != actual {
		pkg.ManifestHashWarning = fmt.Sprintf("manifest sha256 mismatch: manifest=%s actual=%s", want, actual)
	}
	return pkg, nil
}

func isSymlinkOrNonDir(path string) bool {
	info, err := os.Lstat(path)
	return err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0
}

func kindDirName(kind string) string {
	if kind == "game.cn" {
		return "games"
	}
	return kind
}

func Scan(root string) ([]*Package, []string) {
	pkgs := []*Package{}
	problems := []string{}
	for _, kind := range []string{"bbs", "game.cn"} {
		kindRoot := filepath.Join(root, kindDirName(kind))
		ids, err := os.ReadDir(kindRoot)
		if err != nil {
			continue
		}
		for _, idEnt := range ids {
			if !idEnt.IsDir() || isSymlinkOrNonDir(filepath.Join(kindRoot, idEnt.Name())) {
				continue
			}
			versions, err := os.ReadDir(filepath.Join(kindRoot, idEnt.Name()))
			if err != nil {
				continue
			}
			for _, verEnt := range versions {
				if !verEnt.IsDir() || isSymlinkOrNonDir(filepath.Join(kindRoot, idEnt.Name(), verEnt.Name())) {
					continue
				}
				dir := filepath.Join(kindRoot, idEnt.Name(), verEnt.Name())
				pkg, err := LoadPackage(dir, kind, idEnt.Name(), verEnt.Name())
				if err != nil {
					problems = append(problems, dir+": "+err.Error())
					continue
				}
				pkgs = append(pkgs, pkg)
			}
		}
	}
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].Dir < pkgs[j].Dir })
	return pkgs, problems
}

func FindPackage(root, kind, id, version string) (*Package, error) {
	dir := filepath.Join(root, kindDirName(kind), id, version)
	return LoadPackage(dir, kind, id, version)
}
