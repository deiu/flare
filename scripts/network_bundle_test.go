package scripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A profile for the wrong target can make the entire app fail to launch.
// Only the decoder is a fake. Read the actual staged plists, without signing.
func TestNetworkBundleRequiresMatchingProfilesForBothTargets(t *testing.T) {
	needTools(t, "python3", "plutil")
	const team = "ABC1234567"
	const id = "dev.deiu.flare"
	const extension = id + ".filter"
	const certificate = "a9993e364706816aba3e25717850c26c9cd0d89d"
	const capability = "com.apple.developer.networking.networkextension"
	for _, row := range []struct {
		name, signing, value, filterID string
		success                        bool
	}{
		{"development", "0", "content-filter-provider", extension, true},
		{"Developer ID", "1", "content-filter-provider-systemextension", extension, true},
		{"wrong distribution", "1", "content-filter-provider", extension, false},
		{"host profile used twice", "0", "content-filter-provider", id, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			dir := t.TempDir()
			app := filepath.Join(dir, "Flare.app")
			contents := filepath.Join(app, "Contents")
			if err := os.MkdirAll(contents, 0o755); err != nil {
				t.Fatal(err)
			}
			write := func(name, data string) string {
				path := filepath.Join(dir, name)
				if err := os.WriteFile(path, []byte(data), 0o755); err != nil {
					t.Fatal(err)
				}
				return path
			}
			write("security", "#!/bin/sh\ncat \"$4\"\n")
			write("FlareFilter", "test binary")
			data, err := os.ReadFile("../app/Info.plist")
			if err != nil {
				t.Fatal(err)
			}
			host := write("Flare.app/Contents/Info.plist", string(data))
			profile := func(bundle string) string {
				return `<plist version="1.0"><dict>
<key>ExpirationDate</key><date>2099-01-01T00:00:00Z</date>
<key>DeveloperCertificates</key><array><data>YWJj</data></array>
<key>Entitlements</key><dict>
<key>com.apple.application-identifier</key><string>` + team + `.` + bundle + `</string>
<key>com.apple.developer.team-identifier</key><string>` + team + `</string>
<key>com.apple.developer.system-extension.install</key><true/>
<key>` + capability + `</key><array><string>` + row.value + `</string></array>
</dict></dict></plist>`
			}
			env := []string{
				"PATH=" + dir + ":" + os.Getenv("PATH"),
				"FLARE_APP_PROFILE=" + write("app.profile", profile(id)),
				"FLARE_FILTER_PROFILE=" + write("filter.profile", profile(row.filterID)),
			}
			out, code := run(t, ".", env, "python3", "-I", "network-bundle.py", app, dir, team, certificate, row.signing)
			if (code == 0) != row.success {
				t.Fatalf("exit %d: %s", code, out)
			}
			filter := filepath.Join(contents, "Library/SystemExtensions", extension+".systemextension/Contents")
			if !row.success {
				if _, err := os.Stat(filter); !os.IsNotExist(err) {
					t.Fatal("an invalid filter was staged")
				}
				return
			}
			if got, _ := plistValue(t, host, "FlareTeamID"); got != team {
				t.Fatal("the host cannot identify its filter")
			}
			info := filepath.Join(filter, "Info.plist")
			if got, _ := plistValue(t, info, "NetworkExtension.NEMachServiceName"); got != team+"."+extension {
				t.Fatal("the app cannot reach the extension")
			}
			for _, path := range []string{contents, filter} {
				if _, err := os.Stat(filepath.Join(path, "embedded.provisionprofile")); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range []string{"Flare", "FlareFilter"} {
				ent, err := os.ReadFile(filepath.Join(dir, name+".entitlements"))
				if err != nil || !strings.Contains(string(ent), "<string>"+row.value+"</string>") ||
					strings.Contains(string(ent), "system-extension.install") != (name == "Flare") {
					t.Fatalf("wrong capabilities for %s: %v", name, err)
				}
			}
		})
	}
}
