package scripts

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests run release-build.sh and make-dmg.sh with fake tools only. The
// fakes stand first on PATH, so no test signs with a real identity, reads the
// keychain, sends anything to Apple's notary service, signs with the Sparkle
// key (R682) or downloads dmgbuild from PyPI (R743: uv is a fake too). Each
// fake appends its name and arguments to one log, so the order of the steps
// can be read back.

// The fake tools. FAKE_NOTARY_STATUS sets the status that the notary service
// answers, FAKE_SIGN_LENGTH the length that sign_update prints, and
// FAKE_UV_NO_PYTHON=1 makes uv find no Python. FAKE_DMGBUILD makes dmgbuild
// fail (fail), leave the app out of the image (noapp, as a failed ditto inside
// dmgbuild does), leave out the link to /Applications (nolink) or leave out
// the .DS_Store (nolayout). FAKE_CODESIGN_COPY=fail makes codesign refuse the
// app in the mounted image, and codesign refuses that app always when the
// verify is not --strict. The fake hdiutil mounts the image that the fake
// dmgbuild stored in $FAKE_ROOT/image, and its detach empties the mount point.
var releaseFakes = map[string]string{
	"hdiutil": `#!/bin/sh
echo "hdiutil $*" >> "$FAKE_LOG"
case "$1" in
attach)
	m=""; prev=""
	for a in "$@"; do
		[ "$prev" = -mountpoint ] && m="$a"
		prev="$a"
	done
	cp -RP "$FAKE_ROOT/image/." "$m/"
	;;
detach)
	m=""
	for a in "$@"; do m="$a"; done
	find "$m" -mindepth 1 -delete
	;;
*) exit 1 ;;
esac
`,
	// The fake uv puts the fake dmgbuild into the venv only at the install, so
	// a script that skips the install, or runs a dmgbuild of PATH, fails.
	"uv": `#!/bin/sh
echo "uv $*" >> "$FAKE_LOG"
case "$1" in
python)
	[ "${FAKE_UV_NO_PYTHON:-}" = 1 ] && exit 1
	exit 0
	;;
venv)
	d=""
	for a in "$@"; do d="$a"; done
	mkdir -p "$d/bin"
	: > "$d/bin/python"
	printf '%s' "$d" > "$FAKE_ROOT/venv"
	;;
pip)
	py=""; prev=""
	for a in "$@"; do
		[ "$prev" = --python ] && py="$a"
		prev="$a"
	done
	cp "$FAKE_ROOT/dmgbuild" "$(dirname "$py")/dmgbuild"
	;;
*) exit 1 ;;
esac
`,
	"codesign": `#!/bin/sh
echo "codesign $*" >> "$FAKE_LOG"
case "$*" in
*--verify*)
	last=""
	for a in "$@"; do last="$a"; done
	case "$last" in
	"$TMPDIR"/*)
		[ "${FAKE_CODESIGN_COPY:-}" = fail ] && exit 1
		case "$*" in *--strict*) ;; *) exit 1 ;; esac
		;;
	esac
	;;
esac
for a in "$@"; do
	case "$a" in
	--extract-certificates=*)
		printf 'leaf certificate' > "${a#--extract-certificates=}0"
		printf 'intermediate' > "${a#--extract-certificates=}1"
		;;
	esac
done
`,
	"xcrun": `#!/bin/sh
echo "xcrun $*" >> "$FAKE_LOG"
case "$1 $2" in
"notarytool submit") printf '{"id":"abc","status":"%s"}\n' "${FAKE_NOTARY_STATUS:-Accepted}" ;;
"stapler staple") printf ' and its ticket' >> "$3" ;;
esac
`,
	"spctl": `#!/bin/sh
echo "spctl $*" >> "$FAKE_LOG"
echo "accepted" >&2
echo "source=Notarized Developer ID" >&2
`,
	"security": `#!/bin/sh
echo "security $*" >> "$FAKE_LOG"
echo '  1) 0123456789ABCDEF0123456789ABCDEF01234567 "Developer ID Application: Test Person (9NH9RD9DM5)"'
echo '     1 valid identities found'
`,
	"sign_update": `#!/bin/sh
f=""
for a in "$@"; do f="$a"; done
echo "sign_update $* sha256=$(shasum -a 256 "$f" | cut -d ' ' -f 1)" >> "$FAKE_LOG"
len="${FAKE_SIGN_LENGTH:-$(wc -c < "$f" | tr -d ' ')}"
printf 'sparkle:edSignature="c2lnbmF0dXJl+/==" length="%s"\n' "$len"
`,
	"build-app": `#!/bin/sh
echo "build $*" >> "$FAKE_LOG"
mkdir -p build/Flare.app/Contents/MacOS
printf 'app' > build/Flare.app/Contents/MacOS/Flare
printf '<plist/>' > build/Flare.app/Contents/Info.plist
`,
	"flare-release": `#!/bin/sh
echo "flare-release $*" >> "$FAKE_LOG"
printf '%s\n' "$@" > "$FAKE_ROOT/prepare.args"
`,
}

// fakeDmgbuild stands outside the fake bin folder; the fake uv copies it into
// the venv. It writes the image as a folder in $FAKE_ROOT/image, the volume
// name and the paths it got in $FAKE_ROOT/dmgbuild.args, and "new dmg" as the
// output. Like the real one, it fails when a layout file is missing.
const fakeDmgbuild = `#!/bin/sh
echo "dmgbuild $*" >> "$FAKE_LOG"
settings=""; app=""; volicon=""; background=""; volume=""; out=""; prev=""
for a in "$@"; do
	case "$prev" in
	-s) settings="$a" ;;
	-D)
		case "$a" in
		app=*) app="${a#app=}" ;;
		volicon=*) volicon="${a#volicon=}" ;;
		background=*) background="${a#background=}" ;;
		esac
		;;
	esac
	prev="$a"
	volume="$out"; out="$a"
done
printf '%s\n' "$settings" "$app" "$volicon" "$background" "$volume" > "$FAKE_ROOT/dmgbuild.args"
[ -f "$settings" ] && [ -f "$volicon" ] && [ -f "$background" ] || exit 1
printf 'partial' > "$out"
[ "${FAKE_DMGBUILD:-}" = fail ] && exit 1
rm -rf "$FAKE_ROOT/image"
mkdir -p "$FAKE_ROOT/image"
[ "${FAKE_DMGBUILD:-}" = noapp ] || ditto "$app" "$FAKE_ROOT/image/$(basename "$app")"
[ "${FAKE_DMGBUILD:-}" = nolink ] || ln -s /Applications "$FAKE_ROOT/image/Applications"
cp "$background" "$FAKE_ROOT/image/.background.png"
[ "${FAKE_DMGBUILD:-}" = nolayout ] || printf 'layout' > "$FAKE_ROOT/image/.DS_Store"
printf 'new dmg' > "$out"
`

// dmgFiles are the files of the repo that make-dmg.sh reads; newReleaseEnv
// copies them into the temp repo.
var dmgFiles = []string{
	"app/Resources/dmg/settings.py",
	"app/Resources/dmg/background.png",
	"app/Resources/dmg/requirements.txt",
	"app/Resources/AppIcon.icns",
}

type releaseEnv struct {
	t    *testing.T
	root string // the fakes, the log and the copies that the fakes make
	repo string // a git repo with the release scripts, committed
	tmp  string // TMPDIR of the scripts
}

// newReleaseEnv makes a git repo with a space in its path, the release
// scripts and release/config.json committed in it, and /build/ ignored, as
// in the real repo; the notes that the skill writes are in place.
func newReleaseEnv(t *testing.T) *releaseEnv {
	t.Helper()
	needTools(t, "git", "plutil", "ditto", "shasum", "mtree")
	e := &releaseEnv{t: t, root: t.TempDir(), tmp: t.TempDir()}
	e.repo = filepath.Join(t.TempDir(), "flare repo")
	bin := filepath.Join(e.root, "bin")
	for _, dir := range []string{bin, filepath.Join(e.repo, "scripts"), filepath.Join(e.repo, "release")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range releaseFakes {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"release-build.sh", "make-dmg.sh", "app-version.sh"} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(e.repo, "scripts", name), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(e.root, "dmgbuild"), []byte(fakeDmgbuild), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range dmgFiles {
		b, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		e.write(rel, string(b))
	}
	e.write("release/config.json", `{"team_id": "9NH9RD9DM5", "ed_account": "flare-2", "ed_public_key": "PUBLICKEYBASE64="}`)
	e.write(".gitignore", "/build/\n")
	e.git("init", "-q")
	e.git("add", ".")
	e.git("-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "first")
	e.write("build/release/1.2.3/notes.txt", "Flare finds the known flaws on your Mac.\n")
	return e
}

func (e *releaseEnv) git(args ...string) {
	e.t.Helper()
	if out, code := run(e.t, e.repo, nil, "git", args...); code != 0 {
		e.t.Fatalf("git %v: %s", args, out)
	}
}

func (e *releaseEnv) path(rel string) string { return filepath.Join(e.repo, filepath.FromSlash(rel)) }

func (e *releaseEnv) write(rel, body string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(e.path(rel)), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(e.path(rel), []byte(body), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *releaseEnv) read(path string) string {
	e.t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		e.t.Fatal(err)
	}
	return string(b)
}

func (e *releaseEnv) env(extra ...string) []string {
	bin := filepath.Join(e.root, "bin")
	return append([]string{
		"PATH=" + bin + ":" + os.Getenv("PATH"),
		"FAKE_LOG=" + filepath.Join(e.root, "log"),
		"FAKE_ROOT=" + e.root,
		"TMPDIR=" + e.tmp,
		"BUILD_APP=" + filepath.Join(bin, "build-app"),
		"FLARE_RELEASE=" + filepath.Join(bin, "flare-release"),
		"SIGN_UPDATE=" + filepath.Join(bin, "sign_update"),
		"FLARE_TEAM_ID=", "FLARE_NOTARY_PROFILE=",
	}, extra...)
}

// releaseBuild runs release-build.sh of the temp repo.
func (e *releaseEnv) releaseBuild(version string, extra ...string) (string, int) {
	e.t.Helper()
	return run(e.t, e.repo, e.env(extra...), "bash", e.path("scripts/release-build.sh"), version)
}

func (e *releaseEnv) log() []string {
	text := strings.TrimSpace(e.read(filepath.Join(e.root, "log")))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// has says whether a line of the log starts with prefix.
func (e *releaseEnv) has(prefix string) bool {
	for _, line := range e.log() {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestReleaseBuildRunsItsStepsInOrder(t *testing.T) {
	e := newReleaseEnv(t)
	if out, code := e.releaseBuild("1.2.3"); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	// The script runs from the repo root and names the files of the release
	// by their paths in it.
	const dmg = "build/release/1.2.3/Flare-1.2.3.dmg"
	// Each step is a test on a log line; the .dmg signing is told apart from
	// the certificate extraction by its --sign.
	steps := []struct {
		name string
		is   func(string) bool
	}{
		{"the build", func(l string) bool { return l == "build --release 1.2.3" }},
		{"dmgbuild", func(l string) bool { return strings.HasPrefix(l, "dmgbuild") }},
		{"hdiutil attach", func(l string) bool { return strings.HasPrefix(l, "hdiutil attach") }},
		{"codesign of the .dmg", func(l string) bool {
			return strings.HasPrefix(l, "codesign") && strings.Contains(l, "--sign") && strings.HasSuffix(l, dmg)
		}},
		{"notarytool submit", func(l string) bool { return strings.HasPrefix(l, "xcrun notarytool submit "+dmg) }},
		{"stapler staple", func(l string) bool { return l == "xcrun stapler staple "+dmg }},
		{"stapler validate", func(l string) bool { return l == "xcrun stapler validate "+dmg }},
		{"spctl", func(l string) bool { return strings.HasPrefix(l, "spctl") && strings.HasSuffix(l, dmg) }},
		{"sign_update", func(l string) bool { return strings.HasPrefix(l, "sign_update") }},
		{"flare-release prepare", func(l string) bool { return strings.HasPrefix(l, "flare-release prepare") }},
	}
	log := e.log()
	next := 0
	var signed string
	for _, line := range log {
		if strings.HasPrefix(line, "sign_update") {
			signed = line[strings.LastIndex(line, "sha256=")+len("sha256="):]
		}
		if next < len(steps) && steps[next].is(line) {
			next++
		}
	}
	if next < len(steps) {
		t.Fatalf("step %q is missing or out of order; log:\n%s", steps[next].name, strings.Join(log, "\n"))
	}

	final, err := os.ReadFile(e.path(dmg))
	if err != nil {
		t.Fatal(err)
	}
	// After a key rotation the account is not Sparkle's default, so the
	// signature must come from the account of the config.
	for _, line := range log {
		if strings.HasPrefix(line, "sign_update") && !strings.Contains(line, "--account flare-2 ") {
			t.Errorf("sign_update was not given the account of release/config.json: %q", line)
		}
	}
	if signed != sha256Hex(final) {
		t.Errorf("sign_update signed %s, the final .dmg is %s", signed, sha256Hex(final))
	}
	// prepare gets the signature that sign_update printed, the stapled .dmg,
	// the leaf certificate and the notes of the skill.
	args := strings.Split(strings.TrimSpace(e.read(filepath.Join(e.root, "prepare.args"))), "\n")
	got := map[string]string{}
	for i := 1; i+1 < len(args); i += 2 {
		got[args[i]] = args[i+1]
	}
	want := map[string]string{
		"--version":   "1.2.3",
		"--app":       "build/Flare.app",
		"--dmg":       "build/release/1.2.3/Flare-1.2.3.dmg",
		"--signature": "c2lnbmF0dXJl+/==",
		"--notes":     "build/release/1.2.3/notes.txt",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("prepare %s = %q, want %q (args %q)", k, got[k], v, args)
		}
	}
	if cert := e.read(e.path(got["--cert"])); cert != "leaf certificate" {
		t.Errorf("--cert %q holds %q, want the leaf certificate", got["--cert"], cert)
	}
	if !strings.HasPrefix(got["--cert"], "build/release/1.2.3/") {
		t.Errorf("the certificate %q is not in the folder of the release", got["--cert"])
	}
}

func TestReleaseBuildStops(t *testing.T) {
	rows := []struct {
		name    string
		version string
		setup   func(e *releaseEnv)
		env     []string
		noUV    bool
		check   func(t *testing.T, e *releaseEnv)
	}{
		{
			name: "a notarization that is not Accepted", version: "1.2.3",
			env: []string{"FAKE_NOTARY_STATUS=Invalid"},
			check: func(t *testing.T, e *releaseEnv) {
				for _, step := range []string{"xcrun stapler", "sign_update", "flare-release"} {
					if e.has(step) {
						t.Errorf("%s ran after a notarization that is not Accepted", step)
					}
				}
			},
		},
		{
			name: "a prepared release is refused before any build", version: "1.2.3",
			setup: func(e *releaseEnv) { e.write("build/release/1.2.3/appcast.xml", "<rss/>") },
			check: logIsEmpty,
		},
		{
			name: "a folder with no appcast is built again", version: "1.2.3",
			setup: func(e *releaseEnv) {
				e.write("build/release/1.2.3/Flare-1.2.3.dmg", "old dmg")
			},
			check: func(t *testing.T, e *releaseEnv) {
				if !e.has("build --release 1.2.3") {
					t.Error("the build did not run")
				}
				if got := e.read(e.path("build/release/1.2.3/Flare-1.2.3.dmg")); got != "new dmg and its ticket" {
					t.Errorf("the .dmg holds %q, want the new stapled one", got)
				}
				if got := e.read(e.path("build/release/1.2.3/notes.txt")); got != "Flare finds the known flaws on your Mac.\n" {
					t.Errorf("notes.txt holds %q, want the notes of the skill", got)
				}
			},
		},
		{
			name: "a tree with changes", version: "1.2.3",
			setup: func(e *releaseEnv) { e.write("release/config.json", "{}") },
			check: logIsEmpty,
		},
		{
			// The refusal comes before the notarization, which costs an upload
			// to Apple; a number is no account either.
			name: "a config with no ed_account", version: "1.2.3",
			setup: func(e *releaseEnv) {
				e.write("release/config.json", `{"team_id": "9NH9RD9DM5", "ed_public_key": "PUBLICKEYBASE64="}`)
				e.git("add", "-A")
				e.git("commit", "-q", "-m", "config without an account")
			},
			check: logIsEmpty,
		},
		{
			name: "an ed_account that is a number", version: "1.2.3",
			setup: func(e *releaseEnv) {
				e.write("release/config.json", `{"team_id": "9NH9RD9DM5", "ed_account": 7, "ed_public_key": "PUBLICKEYBASE64="}`)
				e.git("add", "-A")
				e.git("commit", "-q", "-m", "config with a number as the account")
			},
			check: logIsEmpty,
		},
		{
			name: "a version with two numbers", version: "1.2",
			check: logIsEmpty,
		},
		{
			// 1.10.0 is higher than 1.2.3 by number, not by text; the refusal
			// comes before any tool, because prepare would refuse it only
			// after two notarizations.
			name: "a version that is not higher than the last release", version: "1.2.3",
			setup: func(e *releaseEnv) {
				e.write("release/releases.json", `[{"version": "1.9.0"}, {"version": "1.10.0"}]`)
				e.git("add", "-A")
				e.git("commit", "-q", "-m", "a record with 1.10.0")
			},
			check: logIsEmpty,
		},
		{
			name: "a release with no notes", version: "1.2.3",
			setup: func(e *releaseEnv) { os.Remove(e.path("build/release/1.2.3/notes.txt")) },
			check: logIsEmpty,
		},
		{
			// make-dmg.sh needs uv, so its absence stops the release before
			// the build and the notarization of the app.
			name: "a Mac with no uv", version: "1.2.3", noUV: true,
			check: logIsEmpty,
		},
		{
			// make-dmg.sh never downloads a Python, so a Mac without one stops
			// before the build too; the uv check itself is the one tool run.
			name: "a Mac with no Python 3.10", version: "1.2.3",
			env: []string{"FAKE_UV_NO_PYTHON=1"},
			check: func(t *testing.T, e *releaseEnv) {
				log := e.log()
				if len(log) == 0 {
					t.Fatal("uv python find did not run")
				}
				for _, line := range log {
					if !strings.HasPrefix(line, "uv python find") {
						t.Errorf("%q ran after uv found no Python", line)
					}
				}
			},
		},
		{
			name: "a length that is not the size of the file", version: "1.2.3",
			env: []string{"FAKE_SIGN_LENGTH=1"},
			check: func(t *testing.T, e *releaseEnv) {
				if !e.has("sign_update") {
					t.Fatal("sign_update did not run")
				}
				if e.has("flare-release") {
					t.Error("prepare ran with a length that is not the size of the file")
				}
			},
		},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			e := newReleaseEnv(t)
			if r.setup != nil {
				r.setup(e)
			}
			env := r.env
			if r.noUV {
				// The fakes without uv, then the system folders, where no real
				// uv is; the fake security stays first, so a uv check after
				// the identity check shows in the log.
				bin := filepath.Join(e.root, "bin")
				if err := os.Remove(filepath.Join(bin, "uv")); err != nil {
					t.Fatal(err)
				}
				env = append(env, "PATH="+bin+":/usr/bin:/bin")
			}
			out, code := e.releaseBuild(r.version, env...)
			if r.name == "a folder with no appcast is built again" {
				if code != 0 {
					t.Fatalf("exit %d: %s", code, out)
				}
			} else if code == 0 {
				t.Fatalf("exit 0, want a stop: %s", out)
			}
			r.check(t, e)
		})
	}
}

func logIsEmpty(t *testing.T, e *releaseEnv) {
	t.Helper()
	if log := e.log(); len(log) != 0 {
		t.Errorf("a tool ran before the refusal:\n%s", strings.Join(log, "\n"))
	}
}

func TestTheDmgHoldsTheAppAndALinkToApplications(t *testing.T) {
	// gone is the check of every row that fails after dmgbuild started: the
	// caller must never sign a partial image.
	gone := func(t *testing.T, e *releaseEnv, out string) {
		if _, err := os.Stat(out); err == nil {
			t.Error("a failed run left a .dmg")
		}
	}
	rows := []struct {
		name     string
		existing bool
		env      []string
		check    func(t *testing.T, e *releaseEnv, out string)
	}{
		{
			name: "a new .dmg",
			check: func(t *testing.T, e *releaseEnv, out string) {
				image := filepath.Join(e.root, "image")
				if fi, err := os.Stat(filepath.Join(image, "Flare.app", "Contents", "Info.plist")); err != nil || !fi.Mode().IsRegular() {
					t.Errorf("the .dmg does not hold Flare.app: %v", err)
				}
				if target, err := os.Readlink(filepath.Join(image, "Applications")); err != nil || target != "/Applications" {
					t.Errorf("Applications is %q (%v), want a link to /Applications", target, err)
				}
				if got := e.read(out); got != "new dmg" {
					t.Errorf("the .dmg holds %q", got)
				}
				// dmgbuild gets the layout of the repo and the volume name.
				args := strings.Split(strings.TrimSpace(e.read(filepath.Join(e.root, "dmgbuild.args"))), "\n")
				want := []string{
					e.path("app/Resources/dmg/settings.py"),
					e.path("build/Flare.app"),
					e.path("app/Resources/AppIcon.icns"),
					e.path("app/Resources/dmg/background.png"),
					"Flare",
				}
				if strings.Join(args, "\n") != strings.Join(want, "\n") {
					t.Errorf("dmgbuild got %q, want %q", args, want)
				}
				// The packages run on the Mac of the signing keys, so only the
				// pinned files of requirements.txt install, with no build code.
				install, venv := "", ""
				for _, line := range e.log() {
					switch {
					case strings.HasPrefix(line, "uv pip install"):
						install = line
					case strings.HasPrefix(line, "uv venv"):
						venv = line
					}
				}
				// A Python is never downloaded in the middle of a release.
				if !strings.Contains(venv, "--no-python-downloads") {
					t.Errorf("the venv %q may download a Python", venv)
				}
				for _, flag := range []string{"--require-hashes", "--no-build", "-r " + e.path("app/Resources/dmg/requirements.txt")} {
					if !strings.Contains(install, flag) {
						t.Errorf("the install %q lacks %q", install, flag)
					}
				}
				if venv := e.read(filepath.Join(e.root, "venv")); !strings.HasPrefix(venv, e.path("build")+string(filepath.Separator)) {
					t.Errorf("the venv %q is not under build/", venv)
				}
			},
		},
		{
			name: "an existing output is refused", existing: true,
			check: func(t *testing.T, e *releaseEnv, out string) {
				logIsEmpty(t, e)
				if got := e.read(out); got != "old dmg" {
					t.Errorf("the existing .dmg holds %q, want it unchanged", got)
				}
			},
		},
		{name: "a failed dmgbuild", env: []string{"FAKE_DMGBUILD=fail"}, check: gone},
		{name: "an image without the app", env: []string{"FAKE_DMGBUILD=noapp"}, check: gone},
		{name: "a copy whose signature does not verify", env: []string{"FAKE_CODESIGN_COPY=fail"}, check: gone},
		{name: "an image with no link to Applications", env: []string{"FAKE_DMGBUILD=nolink"}, check: gone},
		{name: "an image with no window layout", env: []string{"FAKE_DMGBUILD=nolayout"}, check: gone},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			e := newReleaseEnv(t)
			e.write("build/Flare.app/Contents/Info.plist", "<plist/>")
			out := e.path("build/Flare-1.2.3.dmg")
			if r.existing {
				e.write("build/Flare-1.2.3.dmg", "old dmg")
			}
			text, code := run(t, e.repo, e.env(r.env...), "bash", e.path("scripts/make-dmg.sh"), e.path("build/Flare.app"), out)
			if wantOK := !r.existing && r.env == nil; wantOK != (code == 0) {
				t.Fatalf("exit %d: %s", code, text)
			}
			r.check(t, e, out)
			// The mount point and the mtree spec go on every exit, also after a
			// failure; the mount point is empty only after a detach.
			if left, err := os.ReadDir(e.tmp); err != nil || len(left) != 0 {
				t.Errorf("temporary files stayed in TMPDIR: %v %v", left, err)
			}
			if _, err := os.Stat(e.path("build/dmgbuild")); err == nil {
				t.Error("the venv stayed in build/")
			}
		})
	}
}
