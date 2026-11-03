package actions

import (
	"reflect"
	"testing"

	"github.com/deiu/flare/internal/feed"
)

func TestActionsFor(t *testing.T) {
	tests := []struct {
		eco, pkg, id string
		fixed        []string
		want         feed.Action
	}{
		{"npm", "left-pad", "MAL-2026-1", nil, feed.Action{Type: feed.ActionRemovePackage}},
		{"npm", "left-pad", "MAL-2026-1", []string{"1.0"}, feed.Action{Type: feed.ActionRemovePackage}},
		{"npm", "lodash", "GHSA-x", []string{"4.17.21"}, feed.Action{Type: feed.ActionBumpDependency, FixedVersions: []string{"4.17.21"}}},
		{"PyPI", "x", "PYSEC-1", nil, feed.Action{Type: feed.ActionRemoveOrMitigate}},
		{"PyPI", "x", "PYSEC-1", []string{}, feed.Action{Type: feed.ActionRemoveOrMitigate}},
		{"Go", "stdlib", "GO-1", []string{"1.25.2"}, feed.Action{Type: feed.ActionUpdateApp, FixedVersions: []string{"1.25.2"}}},
		{"Go", "toolchain", "GO-1", []string{"1.25.2"}, feed.Action{Type: feed.ActionUpdateApp, FixedVersions: []string{"1.25.2"}}},
		{"Go", "github.com/x/y", "GO-2", []string{"1.2.3"}, feed.Action{Type: feed.ActionBumpDependency, FixedVersions: []string{"1.2.3"}}},
		{"VSCode", "ms-python.python", "GHSA-y", []string{"2026.1.0"}, feed.Action{Type: feed.ActionUpdateApp, FixedVersions: []string{"2026.1.0"}}},
		{"Homebrew", "openssl@3", "BREW-1", []string{"3.6.1"}, feed.Action{Type: feed.ActionBrewUpgrade, FixedVersions: []string{"3.6.1"}}},
		{"Homebrew", "openssl@3", "BREW-1", nil, feed.Action{Type: feed.ActionRemoveOrMitigate}},
		{"Debian:12", "openssl", "DEBIAN-CVE-1", []string{"3.0.17-1~deb12u1"}, feed.Action{Type: feed.ActionRebuildImage, FixedVersions: []string{"3.0.17-1~deb12u1"}}},
		{"Ubuntu:22.04:LTS", "openssl", "UBUNTU-CVE-1", []string{"3.0.2-1"}, feed.Action{Type: feed.ActionRebuildImage, FixedVersions: []string{"3.0.2-1"}}},
		{"Alpine:v3.20", "openssl", "ALPINE-1", []string{"3.3.2-r0"}, feed.Action{Type: feed.ActionRebuildImage, FixedVersions: []string{"3.3.2-r0"}}},
		{"Debian:12", "openssl", "DEBIAN-CVE-1", nil, feed.Action{Type: feed.ActionRemoveOrMitigate}},
		{"Flare:macapp", "chrome", "CVE-1", []string{"142.0.1"}, feed.Action{Type: feed.ActionUpdateApp, FixedVersions: []string{"142.0.1"}}},
		{"Flare:browser-extension", "uBlock", "EXT-1", []string{"1.2.3"}, feed.Action{Type: feed.ActionUpdateApp, FixedVersions: []string{"1.2.3"}}},
		{"Flare:runtime", "node", "NODE-1", []string{"24.1.0"}, feed.Action{Type: feed.ActionUpdateApp, FixedVersions: []string{"24.1.0"}}},
		{"Flare:apple-os", "macOS", "SOFA-macOS-27.2", []string{"27.2"}, feed.Action{Type: feed.ActionUpdateOS, FixedVersions: []string{"27.2"}}},
		{"NuGet", "Newtonsoft.Json", "GHSA-z", []string{"13.0.1"}, feed.Action{Type: feed.ActionBumpDependency, FixedVersions: []string{"13.0.1"}}},
		{"GIT", "github.com/x/y", "OSV-1", nil, feed.Action{Type: feed.ActionRemoveOrMitigate}},
	}
	for _, tt := range tests {
		got := For(tt.eco, tt.pkg, tt.id, tt.fixed)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("For(%q,%q,%q,%v) = %+v, want %+v", tt.eco, tt.pkg, tt.id, tt.fixed, got, tt.want)
		}
	}
}

func TestForCopiesFixed(t *testing.T) {
	in := []string{"1.0"}
	got := For("npm", "a", "GHSA-1", in)
	in[0] = "changed"
	if got.FixedVersions[0] != "1.0" {
		t.Errorf("FixedVersions aliases caller slice: %v", got.FixedVersions)
	}
}
