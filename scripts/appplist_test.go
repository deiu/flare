package scripts

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These tests run the real scripts against a temporary git repo and a
// temporary copy of app/Info.plist. None of them builds, signs or sends
// anything (R677).

func needTools(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func run(t *testing.T, dir string, env []string, name string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.String(), exit.ExitCode()
	}
	if err != nil {
		t.Fatalf("%s %v: %v", name, args, err)
	}
	return out.String(), 0
}

func tempRepo(t *testing.T, tags ...string) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, code := run(t, dir, nil, "git", args...); code != 0 {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	git("init", "-q")
	commit := func(msg string) {
		git("-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", msg)
	}
	commit("first")
	// Each tag sits on its own commit, because git describe names the nearest
	// tag and two tags on one commit would leave the choice to git.
	for _, tag := range tags {
		git("-c", "tag.gpgsign=false", "tag", tag)
		commit("after " + tag)
	}
	return dir
}

func TestTheVersionOfABuild(t *testing.T) {
	needTools(t, "git")
	script, err := filepath.Abs("app-version.sh")
	if err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		name string
		tags []string
		args []string
		want string
		exit int
	}{
		{"the newest release tag", []string{"v0.1.0", "v0.2.0", "notes-1"}, nil, "0.2.0", 0},
		{"no tag gives 0.0.0", nil, nil, "0.0.0", 0},
		{"a release takes its argument", []string{"v0.2.0"}, []string{"--release", "0.3.0"}, "0.3.0", 0},
		{"a release version with two numbers is refused", []string{"v0.2.0"}, []string{"--release", "1.2"}, "", 1},
		{"a release whose tag exists is refused", []string{"v0.2.0"}, []string{"--release", "0.2.0"}, "", 1},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			dir := tempRepo(t, r.tags...)
			out, code := run(t, dir, nil, "bash", append([]string{script}, r.args...)...)
			if code != r.exit {
				t.Fatalf("exit %d, want %d: %s", code, r.exit, out)
			}
			if r.exit == 0 && strings.TrimSpace(out) != r.want {
				t.Fatalf("version %q, want %q", strings.TrimSpace(out), r.want)
			}
		})
	}
}

const releaseConfig = `{"feed_url": "https://downloads.example.test/appcast.xml", "ed_public_key": "%KEY%"}`

func writeConfig(t *testing.T, key string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	body := strings.Replace(releaseConfig, "%KEY%", key, 1)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func tempPlist(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../app/Info.plist")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Info.plist")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// plistValue returns the raw value of a key, and false when the key is absent.
func plistValue(t *testing.T, plist, key string) (string, bool) {
	t.Helper()
	out, code := run(t, "", nil, "plutil", "-extract", key, "raw", "-o", "-", plist)
	if code != 0 {
		return "", false
	}
	return strings.TrimSpace(out), true
}

func TestOnlyAReleaseBuildGetsTheUpdateKeys(t *testing.T) {
	needTools(t, "plutil")
	script, err := filepath.Abs("app-plist.sh")
	if err != nil {
		t.Fatal(err)
	}
	updateKeys := []string{"SUFeedURL", "SUPublicEDKey", "SUEnableAutomaticChecks",
		"SUAllowsAutomaticUpdates", "SUEnableSystemProfiling", "SUScheduledCheckInterval"}

	t.Run("a local build has no update key", func(t *testing.T) {
		plist := tempPlist(t)
		if out, code := run(t, "", nil, "bash", script, plist, "0.2.0", "57", "abc1234"); code != 0 {
			t.Fatalf("exit %d: %s", code, out)
		}
		for key, want := range map[string]string{"CFBundleShortVersionString": "0.2.0", "CFBundleVersion": "57", "FlareCommit": "abc1234"} {
			if got, ok := plistValue(t, plist, key); !ok || got != want {
				t.Errorf("%s = %q (present %v), want %q", key, got, ok, want)
			}
		}
		for _, key := range updateKeys {
			if _, ok := plistValue(t, plist, key); ok {
				t.Errorf("a local build has %s", key)
			}
		}
	})

	t.Run("a release build has the update keys", func(t *testing.T) {
		plist := tempPlist(t)
		config := writeConfig(t, "PUBLICKEYBASE64=")
		if out, code := run(t, "", nil, "bash", script, plist, "0.2.0", "57", "abc1234", "--release", config); code != 0 {
			t.Fatalf("exit %d: %s", code, out)
		}
		// The two keys of Sparkle's own schedule have their own test below.
		want := map[string]string{
			"SUFeedURL":                "https://downloads.example.test/appcast.xml",
			"SUPublicEDKey":            "PUBLICKEYBASE64=",
			"SUAllowsAutomaticUpdates": "false",
			"SUEnableSystemProfiling":  "false",
		}
		for key, value := range want {
			if got, ok := plistValue(t, plist, key); !ok || got != value {
				t.Errorf("%s = %q (present %v), want %q", key, got, ok, value)
			}
		}
	})

	t.Run("a release with no public key changes nothing", func(t *testing.T) {
		plist := tempPlist(t)
		before, err := os.ReadFile(plist)
		if err != nil {
			t.Fatal(err)
		}
		config := writeConfig(t, "")
		if out, code := run(t, "", nil, "bash", script, plist, "0.2.0", "57", "abc1234", "--release", config); code != 1 {
			t.Fatalf("exit %d, want 1: %s", code, out)
		}
		after, err := os.ReadFile(plist)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Fatal("the plist changed")
		}
	})
}

// The app runs its own hourly probe (R791), so Sparkle schedules no check
// of its own: a scheduled check would hold an update open and stop the
// probe until the person acts. The key stays, set to false, because with no
// key Sparkle asks the person for permission to check at the second launch.
// A local build makes no updater and gets neither key (the test above).
func TestAReleaseBuildLeavesTheScheduleToTheApp(t *testing.T) {
	needTools(t, "plutil")
	script, err := filepath.Abs("app-plist.sh")
	if err != nil {
		t.Fatal(err)
	}
	plist := tempPlist(t)
	config := writeConfig(t, "PUBLICKEYBASE64=")
	if out, code := run(t, "", nil, "bash", script, plist, "0.2.0", "57", "abc1234", "--release", config); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if got, ok := plistValue(t, plist, "SUEnableAutomaticChecks"); !ok || got != "false" {
		t.Errorf("SUEnableAutomaticChecks = %q (present %v), want false", got, ok)
	}
	if got, ok := plistValue(t, plist, "SUScheduledCheckInterval"); ok {
		t.Errorf("SUScheduledCheckInterval = %q, want no key", got)
	}
}

// macOS applies this key to a new app, so every build asks for notifications
// that stay on screen, a local build too (R790).
func TestThePlistAsksForPersistentNotifications(t *testing.T) {
	needTools(t, "plutil")
	script, err := filepath.Abs("app-plist.sh")
	if err != nil {
		t.Fatal(err)
	}
	config := writeConfig(t, "PUBLICKEYBASE64=")
	for name, extra := range map[string][]string{"local": nil, "release": {"--release", config}} {
		t.Run(name, func(t *testing.T) {
			plist := tempPlist(t)
			args := append([]string{script, plist, "0.2.0", "57", "abc1234"}, extra...)
			if out, code := run(t, "", nil, "bash", args...); code != 0 {
				t.Fatalf("exit %d: %s", code, out)
			}
			if got, ok := plistValue(t, plist, "NSUserNotificationAlertStyle"); !ok || got != "alert" {
				t.Errorf("NSUserNotificationAlertStyle = %q (present %v), want alert", got, ok)
			}
		})
	}
}

// A fake go, swift and security stand in for the real ones, so the build
// stops after the engine build with no signing, no keychain read and no
// network. The fake go records its arguments; the fake swift fails, which is
// the stop.
func TestEveryBuildStripsTheEngineInOneLdflags(t *testing.T) {
	needTools(t, "plutil", "git")
	script, err := filepath.Abs("build-app.sh")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "go.log")
	fakes := map[string]string{
		"go":       "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$GO_LOG\"\n",
		"swift":    "#!/bin/sh\nexit 1\n",
		"security": "#!/bin/sh\nexit 0\n",
	}
	for name, body := range fakes {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct {
		name string
		env  string
		want string
	}{
		{"with a feed address of the build", "FLARE_FEED_URL=https://feed.example.test/", "-s -w -X github.com/deiu/flare/internal/feedtrust.buildURL=https://feed.example.test/"},
		{"with the address of trust.json", "FLARE_FEED_URL=", "-s -w"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			os.Remove(log)
			env := []string{r.env, "GO_LOG=" + log, "PATH=" + bin + ":" + os.Getenv("PATH")}
			run(t, "..", env, "bash", script)
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatalf("go was not called: %v", err)
			}
			args := strings.Split(strings.TrimSpace(string(data)), "\n")
			if strings.Count(string(data), "-ldflags\n") != 1 {
				t.Fatalf("want one -ldflags, got %q", args)
			}
			for i, a := range args {
				if a == "-ldflags" && args[i+1] != r.want {
					t.Fatalf("ldflags %q, want %q", args[i+1], r.want)
				}
			}
		})
	}
}

// A release with no version must stop at the usage check, before the team
// check, the version check and any tool: an empty value once ran a notarized
// build with no version and no update keys. Fakes stand first on PATH, so
// even a script that got past the check signs nothing and sends nothing.
func TestBuildAppRefusesAReleaseWithNoVersion(t *testing.T) {
	script, err := filepath.Abs("build-app.sh")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "tools.log")
	for _, name := range []string{"go", "swift", "security", "codesign", "xcrun", "plutil", "git", "ditto", "spctl", "zip"} {
		body := "#!/bin/sh\necho \"" + name + " $*\" >> \"$TOOLS_LOG\"\nexit 1\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct {
		name string
		args []string
	}{
		{"an empty version", []string{"--release", ""}},
		{"no version", []string{"--release"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			os.Remove(log)
			env := []string{"TOOLS_LOG=" + log, "PATH=" + bin + ":" + os.Getenv("PATH")}
			out, code := run(t, "..", env, "bash", append([]string{script}, r.args...)...)
			if code != 2 {
				t.Errorf("exit %d, want the usage exit 2: %s", code, out)
			}
			if b, _ := os.ReadFile(log); len(b) != 0 {
				t.Errorf("a tool ran before the refusal:\n%s", b)
			}
		})
	}
}

// Finder can cache a generic icon if the final path exposes a partial app.
// Use a disposable repo and fake signing tools, including the filter's
// entitlement files, which network-bundle.py writes beside the staged app.
func TestBuildKeepsThePreviousAppUntilTheNewBundleIsReady(t *testing.T) {
	e := newReleaseEnv(t)
	for _, name := range []string{"build-app.sh", "app-plist.sh"} {
		if err := os.WriteFile(e.path("scripts/"+name), []byte(e.read(name)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"LICENSE", "app/Resources/THIRD_PARTY_NOTICES.txt", "bin/flare-engine", "bin/Flare", "bin/Sparkle.framework/stub"} {
		e.write(name, "fixture")
	}
	e.write("app/Info.plist", e.read("../app/Info.plist"))
	e.write("build/Flare.app/previous", "old")
	for name, body := range map[string]string{
		"go":      `exit 0`,
		"swift":   `echo "$PWD/bin"`,
		"otool":   `echo 'path @executable_path/../Frameworks '`,
		"python3": `touch "$(dirname "$3")/Flare.entitlements" "$(dirname "$3")/FlareFilter.entitlements"`,
		"codesign": `
if [ "$1" = -dvv ]; then
	echo "TeamIdentifier=9NH9RD9DM5"
	echo "Authority=Developer ID Application: Test"
fi
while [ "$#" -gt 0 ]; do
	if [ "$1" = --entitlements ] && [ "$2" != - ]; then test -f "$2"; fi
	shift
done`,
		"xcrun": `
case "$1 $2" in
"notarytool submit") echo '{"id":"abc","status":"Accepted"}' ;;
"stapler staple") touch "$3/Contents/ticket" ;;
"stapler validate") exit "$VALIDATION" ;;
esac`,
		"mv": `
if [ "$FAIL_MOVE" = yes ] && [ -f "$1/Contents/ticket" ]; then exit 43; fi
exec /bin/mv "$@"`,
	} {
		if err := os.WriteFile(filepath.Join(e.root, "bin", name), []byte("#!/bin/sh\nset -e\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(e.path("scripts/build-mcpb.sh"), []byte("#!/bin/sh\ntouch build/Flare.mcpb\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	build := func(validation, failMove string) (string, int) {
		env := e.env("FLARE_FEED_URL=https://example.test/", "FLARE_APP_PROFILE=LICENSE", "FLARE_FILTER_PROFILE=LICENSE",
			"VALIDATION="+validation, "FAIL_MOVE="+failMove)
		return run(t, e.repo, env, "bash", "scripts/build-app.sh", "--notarize")
	}
	if out, code := build("42", "no"); code != 42 || e.read(e.path("build/Flare.app/previous")) != "old" {
		t.Fatalf("failed validation must leave the previous app intact (exit %d): %s", code, out)
	}
	if out, code := build("0", "yes"); code != 43 || e.read(e.path("build/Flare.app/previous")) != "old" {
		t.Fatalf("failed replacement must restore the previous app (exit %d): %s", code, out)
	}
	if out, code := build("0", "no"); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	archive, err := zip.OpenReader(e.path("build/Flare.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	for _, file := range []string{"Flare.app/Contents/Resources/AppIcon.icns", "Flare.app/Contents/ticket"} {
		if _, err := os.Stat(e.path("build/" + file)); err != nil {
			t.Error(err)
		}
		if _, err := fs.Stat(archive, file); err != nil {
			t.Errorf("missing %s in archive: %v", file, err)
		}
	}
}

// Only a local build compiles the empty state preview of the app, which
// hides things on a launch argument; a notarized or released binary must not
// hold it. The script runs in the repo with fakes first on PATH: go and swift
// record their arguments, security gives a Developer ID identity for the
// notarized rows, and the fake swift fails at --show-bin-path, so the script
// stops before it removes or signs anything.
func TestOnlyALocalBuildGetsTheEmptyStatePreview(t *testing.T) {
	needTools(t, "plutil", "git")
	script, err := filepath.Abs("build-app.sh")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "swift.log")
	fakes := map[string]string{
		"go": "#!/bin/sh\nexit 0\n",
		"swift": `#!/bin/sh
echo "$*" >> "$SWIFT_LOG"
case "$*" in *--show-bin-path*) exit 1 ;; esac
exit 0
`,
		"security": `#!/bin/sh
if [ "$FAKE_IDENTITY" = 1 ]; then
	echo '  1) 0123456789ABCDEF0123456789ABCDEF01234567 "Developer ID Application: Test Person (9NH9RD9DM5)"'
fi
`,
	}
	for name, body := range fakes {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct {
		name        string
		args        []string
		wantPreview bool
	}{
		{"a local build", nil, true},
		{"a notarized build", []string{"--notarize"}, false},
		{"a release build", []string{"--release", "99.0.0"}, false},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			os.Remove(log)
			// A local build with no identity signs ad hoc; a notarized one
			// needs the Developer ID identity to reach the build.
			identity := "FAKE_IDENTITY=1"
			if r.wantPreview {
				identity = "FAKE_IDENTITY=0"
			}
			env := []string{
				"FLARE_FEED_URL=https://feed.example.test/", "SWIFT_LOG=" + log, identity,
				// The team of release/config.json, so a team in the owner's
				// shell cannot stop the notarized rows before the build.
				"FLARE_TEAM_ID=9NH9RD9DM5",
				"PATH=" + bin + ":" + os.Getenv("PATH"),
			}
			out, code := run(t, "..", env, "bash", append([]string{script}, r.args...)...)
			// The fake swift fails at --show-bin-path, so the script must
			// stop there, before it removes or signs build/Flare.app.
			if code == 0 {
				t.Fatalf("build-app.sh went on after the fake swift failed\n%s", out)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatalf("swift was not called: %v\n%s", err, out)
			}
			calls := strings.Split(strings.TrimSpace(string(data)), "\n")
			// The build and the --show-bin-path call, so a flag on only one
			// of them would show.
			if len(calls) != 2 {
				t.Fatalf("want 2 swift calls, got %q", calls)
			}
			for _, call := range calls {
				has := strings.Contains(" "+call+" ", " -Xswiftc -DFLARE_PREVIEW ")
				if has != r.wantPreview {
					t.Errorf("swift %q: preview flag %v, want %v", call, has, r.wantPreview)
				}
			}
		})
	}
}
