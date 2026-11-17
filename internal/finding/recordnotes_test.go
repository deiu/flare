package finding

import (
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

// A record title that names another npm package before a colon says that
// the component holds that package in its own files, which the lock file
// does not list (dry run 4, P9, R726). The note is given only on that
// evidence, and the title and the key never change.
func TestABundledPackageNoteIsGivenOnlyForANameThatTheLockFileDoesNotList(t *testing.T) {
	const lock = "/w/app/package-lock.json"
	npm := func(name, path string) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "npm", Name: name, Version: "1.0.0",
			Location: inventory.Location{Path: path, Repo: "/w/app"},
			Dep:      &inventory.DepInfo{LockFile: "package-lock.json"},
		}
	}
	tests := []struct {
		name    string
		comp    inventory.Component
		summary string
		others  []inventory.Component
		skipped []inventory.NotChecked
		want    string // the bundled name, "" for no note
	}{
		{name: "a name that the lock file does not list gives the note", comp: npm("vite", lock),
			summary: "launch-editor: escapeCmdArgs() omits escaping", want: "launch-editor"},
		{name: "a scoped name gives the note", comp: npm("vite", lock),
			summary: "@babel/runtime: inefficient RegExp", want: "@babel/runtime"},
		{name: "a name that only another lock file lists gives the note", comp: npm("vite", lock),
			summary: "launch-editor: escapeCmdArgs() omits escaping", others: []inventory.Component{npm("launch-editor", "/w/other/package-lock.json")},
			want: "launch-editor"},
		{name: "the component's own name gives none", comp: npm("vite", lock),
			summary: "vite: server.fs.deny is bypassed"},
		{name: "the component's own name in capitals gives none", comp: npm("vite", lock),
			summary: "Vite: server.fs.deny is bypassed"},
		{name: "the scope of the component gives none", comp: npm("@vitest/mocker", lock),
			summary: "vitest: remote code execution"},
		{name: "the unscoped name of the component gives none", comp: npm("@astrojs/node", lock),
			summary: "node: path traversal"},
		{name: "a name that the lock file lists gives none", comp: npm("vite", lock),
			summary: "postcss: line return parsing error", others: []inventory.Component{npm("postcss", lock)}},
		{name: "a name that the lock file lists but Flare did not check gives none", comp: npm("vite", lock),
			summary: "esbuild: dev server accepts any origin",
			skipped: []inventory.NotChecked{{Kind: inventory.KindPackage, Name: "esbuild", Location: lock, Reason: inventory.ReasonNotFromRegistry}}},
		{name: "words that are no npm name give none", comp: npm("lodash", lock),
			summary: "Prototype Pollution: lodash merge"},
		{name: "a word in capitals gives none", comp: npm("express", lock),
			summary: "XSS: res.redirect does not escape"},
		{name: "a title with no colon gives none", comp: npm("vite", lock),
			summary: "launch-editor allows command injection"},
		{name: "a link at the start gives none", comp: npm("vite", lock),
			summary: "https://example.com/advisory describes a flaw"},
		{name: "a colon after more than one word gives none", comp: npm("vite", lock),
			summary: "launch editor: command injection"},
		{name: "a package of another ecosystem gives none", comp: inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "PyPI", Name: "pip", Version: "1.0.0",
			Location: inventory.Location{Path: "/w/app/requirements.txt"}, Dep: &inventory.DepInfo{LockFile: "requirements.txt"},
		}, summary: "urllib3: proxy header leak"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := Finding{Key: "k", Component: tc.comp, Summary: tc.summary}
			fs := []Finding{f}
			ApplyRecordNotes(fs, append([]inventory.Component{tc.comp}, tc.others...), tc.skipped)
			var want []string
			if tc.want != "" {
				want = []string{BundledNote(tc.comp.Name, tc.want)}
			}
			if !slices.Equal(fs[0].Notes, want) {
				t.Errorf("notes = %q, want %q", fs[0].Notes, want)
			}
			if fs[0].Summary != tc.summary || fs[0].Key != "k" {
				t.Errorf("the pass changed the title or the key: %q, %q", fs[0].Summary, fs[0].Key)
			}
		})
	}
}

// A summary that names only another system gives a note that asks the
// person to check whether the flaw affects where the component runs (dry run
// 4, P9, R727): macOS for a component of this Mac, the systems where the code
// runs for a package of a lock file. It is a note and nothing else: the
// words of a summary are not evidence.
func TestAnOtherOSNoteIsGivenWhenTheSummaryNamesOnlyAnotherOS(t *testing.T) {
	pkg := inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "npm", Name: "launch-editor", Version: "2.6.0",
		Location: inventory.Location{Path: "/w/app/package-lock.json"}, Dep: &inventory.DepInfo{LockFile: "package-lock.json"},
	}
	image := inventory.Component{
		Kind: inventory.KindImagePackage, Ecosystem: "Debian:12", Name: "libc6", Version: "2.36-9",
		Location: inventory.Location{ImageRef: "debian:12"},
	}
	base := inventory.Component{Kind: inventory.KindBaseImage, Name: "amazonlinux", Location: inventory.Location{Path: "/w/app/Dockerfile"}}
	node := inventory.Component{Kind: inventory.KindRuntime, Ecosystem: "Flare:runtime", Name: "node", Version: "20.11.0"}
	app := inventory.Component{Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: "chrome", Version: "120.0.0"}
	formula := inventory.Component{Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: "curl", Version: "8.4.0"}
	tests := []struct {
		name    string
		comp    inventory.Component
		kind    string
		summary string
		want    []string // the systems that the note names, none for no note
	}{
		{name: "Windows only", comp: pkg, summary: "escapeCmdArgs() omits % escaping on Windows", want: []string{"Windows"}},
		{name: "Windows only, before a period", comp: pkg, summary: "Command injection on Windows.", want: []string{"Windows"}},
		{name: "Windows in capitals", comp: pkg, summary: "PATH HIJACK ON WINDOWS", want: []string{"Windows"}},
		{name: "a Windows-only flaw", comp: pkg, summary: "A Windows-only path traversal", want: []string{"Windows"}},
		{name: "win32", comp: pkg, summary: "Path traversal when process.platform is win32", want: []string{"Windows"}},
		{name: "Linux only", comp: pkg, summary: "Symlink race on Linux", want: []string{"Linux"}},
		{name: "Windows and Linux", comp: pkg, summary: "Path confusion on Windows and Linux", want: []string{"Windows", "Linux"}},
		{name: "three systems", comp: pkg, summary: "Intent spoofing on Android, iOS and Linux", want: []string{"Linux", "Android", "iOS"}},
		{name: "Chrome OS", comp: pkg, summary: "Sandbox escape on Chrome OS", want: []string{"ChromeOS"}},
		// The two Mac rows are records that the feed carries as they are:
		// the Node.js releases do not go through the cvelist filter, and a
		// CVE description that names Windows in another phrasing passes it.
		{name: "a runtime of this Mac", comp: node, summary: "Command injection via args parameter of child_process.spawn without shell option enabled on Windows", want: []string{"Windows"}},
		{name: "an app of this Mac", comp: app, summary: "Google Chrome prior to 120.0.6099.62 allowed a remote attacker to run code via a crafted Windows shortcut file", want: []string{"Windows"}},
		{name: "a Homebrew package of this Mac", comp: formula, summary: "Heap overflow in the Linux socket code", want: []string{"Linux"}},
		{name: "macOS also named", comp: pkg, summary: "Command injection on Windows and macOS"},
		{name: "OS X also named", comp: pkg, summary: "Command injection on Windows and OS X"},
		{name: "darwin also named", comp: pkg, summary: "Unsafe path on win32 and darwin"},
		{name: "Unix also named", comp: pkg, summary: "Socket path on Windows and Unix"},
		{name: "Apple also named", comp: pkg, summary: "Code signing bypass on Windows and Apple platforms"},
		{name: "a Mac word inside a joined name", comp: pkg, summary: "Bad build for x86_64-apple-darwin and Linux"},
		{name: "non-Windows systems", comp: pkg, summary: "Path traversal on non-Windows systems"},
		{name: "non Windows systems", comp: pkg, summary: "Path traversal on non Windows systems"},
		{name: "the package util-linux", comp: pkg, summary: "util-linux wall escapes no sequences"},
		{name: "the package @esbuild/linux-x64", comp: pkg, summary: "@esbuild/linux-x64 binary is replaced"},
		{name: "the code page Windows-1252", comp: pkg, summary: "Decoding of Windows-1252 text overflows"},
		{name: "windows of a user interface", comp: pkg, summary: "XSS when the app opens new windows"},
		{name: "a word inside another word", comp: pkg, summary: "Winston logs leak the Windowsill and linuxbrew tokens"},
		{name: "no system named", comp: pkg, summary: "Prototype pollution in merge"},
		{name: "an image package, which runs Linux", comp: image, summary: "Buffer overflow in glibc on Linux"},
		{name: "an end of life, which has no advisory", comp: base, kind: KindEOL, summary: "linux 6.1 is out of support"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := Finding{Key: "k", Component: tc.comp, Kind: tc.kind, Summary: tc.summary, Confidence: "certain", Tier: Notify}
			fs := []Finding{f}
			ApplyRecordNotes(fs, []inventory.Component{tc.comp}, nil)
			var want []string
			if len(tc.want) > 0 {
				want = []string{OtherOSNote(tc.want, tc.comp.Kind == inventory.KindPackage)}
			}
			if !slices.Equal(fs[0].Notes, want) {
				t.Errorf("notes = %q, want %q", fs[0].Notes, want)
			}
			if fs[0].Confidence != "certain" || fs[0].Tier != Notify || fs[0].Summary != tc.summary {
				t.Errorf("the pass changed the confidence, the tier or the title: %q, %q, %q", fs[0].Confidence, fs[0].Tier, fs[0].Summary)
			}
		})
	}
}

// The note of a package of a lock file asks about the systems where the code
// runs, and the note of a component of this Mac asks about macOS (R727): a
// dependency may run on a Linux server, so "check macOS" would be the wrong
// question there.
func TestTheOtherOSNoteAsksAboutWhereTheComponentRuns(t *testing.T) {
	code := OtherOSNote([]string{"Linux"}, true)
	mac := OtherOSNote([]string{"Linux"}, false)
	if code == mac || !strings.Contains(code, "where this code runs") || strings.Contains(code, "macOS") || !strings.Contains(mac, "macOS") {
		t.Errorf("code note %q, Mac note %q; want the code note to ask where the code runs and the Mac note to ask about macOS", code, mac)
	}
}
