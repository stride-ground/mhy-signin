package buildinfo

import (
	"os"
	"strings"
	"testing"
)

func TestVersionMatchesVersionFile(t *testing.T) {
	raw, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatalf("read VERSION: %v", err)
	}
	fileVersion := strings.TrimSpace(string(raw))
	if fileVersion != Version {
		t.Fatalf("buildinfo.Version=%q 与 VERSION 文件 %q 不一致；release 准备时需要同步修改两处", Version, fileVersion)
	}
}
