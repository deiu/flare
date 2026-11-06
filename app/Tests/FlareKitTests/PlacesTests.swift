import Foundation
import Testing

@testable import FlareKit

// The editor list of a repo and the copied lines (repo fix plan design,
// section 4.0). A fake environment and a dictionary store (TestSupport)
// stand in for the Mac and for UserDefaults, so no test reads anything of
// this Mac or writes anything to it.

private func appURL(_ name: String) -> URL { URL(fileURLWithPath: "/Applications/\(name).app") }

/// mac makes a fake Mac whose apps have the bundle ID "id.<name>". `text`
/// is the apps that open plain text; nil means all of `names`. `used` gives
/// the last used dates by app name.
private func mac(_ names: [String], text: [String]? = nil, used: [String: Date] = [:]) -> FakeMac {
    var fake = FakeMac(apps: names.map(appURL), textApps: (text ?? names).map(appURL))
    for name in Set(names + (text ?? [])) {
        fake.ids[appURL(name).path] = "id.\(name)"
    }
    for (name, date) in used {
        fake.used[appURL(name).path] = date
    }
    return fake
}

private func ids(_ chooser: EditorChooser, repo: String? = nil) -> [String] {
    chooser.editors(folder: "/Users/test/dev/web", repo: repo).map(\.id)
}

private func day(_ text: String) -> Date {
    ISO8601DateFormatter().date(from: text + "T12:00:00Z")!
}

/// The apps that macOS listed on the owner's Mac on 2026-11-06 for the
/// flare repo folder and for plain text, and the last used dates that
/// Spotlight gave. VLC opens folders and is the default app of go.mod (".mod"
/// is also a music file), so the old rule put it first. Here it also has the
/// newest date, so the row proves that use alone never makes an app an
/// editor.
private let ownerFolderApps = [
    "Archive Utility", "Books", "ChatGPT", "Claude", "Cursor", "Finder", "Kiro", "QuickTime Player", "VLC",
    "Visual Studio Code", "Zed", "cmux", "iTerm",
]
private let ownerTextApps = [
    "Chromium", "Claude", "Cursor", "Firefox", "Google Chrome", "Instruments", "Kiro", "Microsoft Excel",
    "Microsoft Word", "Notes", "Numbers", "Pages", "Safari", "Script Editor", "TextEdit", "Visual Studio Code",
    "Xcode", "Zed", "Zen", "calibre",
]
private let ownerUsed = [
    "Cursor": day("2026-11-06"), "Claude": day("2026-11-05"), "Zed": day("2026-10-17"), "Kiro": day("2025-09-04"),
    "VLC": day("2026-11-07"),
]
private let ownerOrder = ["id.Cursor", "id.Claude", "id.Zed", "id.Kiro", "id.Visual Studio Code"]

/// EditorCase is one Mac and the picks that the person made on it.
struct EditorCase: Sendable, CustomTestStringConvertible {
    let name: String
    let folderApps: [String]
    var textApps: [String]? = nil
    var used: [String: Date] = [:]
    /// The picks in order, each as (repo, app name). The last pick is also
    /// the last choice overall.
    var picks: [(String, String)] = []
    let want: [String]

    var testDescription: String { name }
}

// An editor is an app that macOS lists both for the folder and for plain
// text (ruling R173): the button opens the folder, and an editor edits
// text. The order is the choice for the repo, the last choice overall, the
// newest last used date, then the name. The question is always for
// "repo:a".
@Test(arguments: [
    EditorCase(name: "the owner's Mac gives Cursor first and no VLC", folderApps: ownerFolderApps,
               textApps: ownerTextApps, used: ownerUsed, want: ownerOrder),
    EditorCase(name: "an app with no last used date goes after the apps with one",
               folderApps: ["Alpha", "Beta", "Gamma", "Delta"], used: ["Gamma": day("2026-11-01"), "Delta": day("2026-01-01")],
               want: ["id.Gamma", "id.Delta", "id.Alpha", "id.Beta"]),
    EditorCase(name: "the choice for the repo, then the last choice, lead", folderApps: ownerFolderApps,
               textApps: ownerTextApps, used: ownerUsed, picks: [("repo:a", "Kiro"), ("repo:b", "Zed")],
               want: ["id.Kiro", "id.Zed", "id.Cursor", "id.Claude", "id.Visual Studio Code"]),
    EditorCase(name: "a repo with no choice starts with the last choice", folderApps: ownerFolderApps,
               textApps: ownerTextApps, used: ownerUsed, picks: [("repo:b", "Visual Studio Code")],
               want: ["id.Visual Studio Code", "id.Cursor", "id.Claude", "id.Zed", "id.Kiro"]),
    EditorCase(name: "a remembered app that is gone falls back", folderApps: ownerFolderApps,
               textApps: ownerTextApps, used: ownerUsed, picks: [("repo:a", "Gone")], want: ownerOrder),
    EditorCase(name: "a remembered app that cannot open the folder is left out", folderApps: ownerFolderApps,
               textApps: ownerTextApps, used: ownerUsed, picks: [("repo:a", "TextEdit")], want: ownerOrder),
])
func theEditorsOpenTheFolderAndTextByLastUse(_ test: EditorCase) {
    let fake = mac(test.folderApps, text: test.textApps, used: test.used)
    let chooser = EditorChooser(environment: fake, store: DictStore())
    for (repo, name) in test.picks {
        chooser.remember(EditorApp(id: "id.\(name)", name: name, url: appURL(name)), repo: repo)
    }
    #expect(ids(chooser, repo: "repo:a") == test.want)
}

// Finder opens folders, and an older macOS can list it for text too, so it
// is left out by its bundle ID or its name.
@Test func finderIsNeverAnEditor() {
    var fake = mac(["Alpha", "Finder", "Other"])
    fake.ids[appURL("Other").path] = "com.apple.finder"
    let chooser = EditorChooser(environment: fake, store: DictStore())
    #expect(ids(chooser) == ["id.Alpha"])
}

@Test func oneEntryPerBundleID() {
    let apps = [
        URL(fileURLWithPath: "/Applications/Zed.app"), URL(fileURLWithPath: "/Users/test/Downloads/Zed.app"),
        URL(fileURLWithPath: "/Applications/Nobundle.app"),
    ]
    var fake = FakeMac(apps: apps, textApps: apps)
    fake.ids["/Applications/Zed.app"] = "dev.zed"
    fake.ids["/Users/test/Downloads/Zed.app"] = "dev.zed"
    let chooser = EditorChooser(environment: fake, store: DictStore())
    let found = chooser.editors(folder: "/Users/test/dev/web")
    // The app with no bundle ID is named by its path.
    #expect(found.map(\.id) == ["/Applications/Nobundle.app", "dev.zed"])
    #expect(found.last?.url.path == "/Applications/Zed.app")
}

// Two apps with the same name and different bundle IDs (two copies of one
// editor, or two editors that share a name) keep one order, by path, so the
// menu does not change from one view to the next. macOS gives them in no set
// order; here the later path comes first.
@Test func twoAppsWithOneNameAreOrderedByPath() {
    let apps = [
        URL(fileURLWithPath: "/Users/test/Applications/Code.app"), URL(fileURLWithPath: "/Applications/Code.app"),
    ]
    // macOS gives each list in its own order, so the text list is reversed.
    var fake = FakeMac(apps: apps, textApps: apps.reversed())
    fake.ids["/Users/test/Applications/Code.app"] = "id.code.user"
    fake.ids["/Applications/Code.app"] = "id.code.system"
    let chooser = EditorChooser(environment: fake, store: DictStore())
    #expect(chooser.editors(folder: "/Users/test/dev/web").map(\.id) == ["id.code.system", "id.code.user"])
}

// The copied line must reach the shell as the folder the person has, whatever
// the folder holds: a space, a single quote, `$` and a backtick. A real
// shell reads it with `pwd` as the command, so the test proves what the
// shell does and not what the quoting looks like.
@Test(arguments: ["/bin/sh", "/bin/zsh"])
func theCommandLineQuotesTheFolder(shell: String) throws {
    let root = FileManager.default.temporaryDirectory.appendingPathComponent("flare-places-\(UUID().uuidString)")
    defer { try? FileManager.default.removeItem(at: root) }
    let folder = root.appendingPathComponent("bob's $HOME `id` app").path
    try FileManager.default.createDirectory(atPath: folder, withIntermediateDirectories: true)
    let line = Copied.commandLine(folder: folder, command: "printf '%s' \"$PWD\"")
    #expect(line.hasPrefix("cd '") && line.contains(" && printf"))

    let process = Process()
    process.executableURL = URL(fileURLWithPath: shell)
    // -f keeps zsh from reading the person's rc files.
    process.arguments = shell.hasSuffix("zsh") ? ["-f", "-c", line] : ["-c", line]
    let out = Pipe()
    process.standardOutput = out
    try process.run()
    let data = out.fileHandleForReading.readDataToEndOfFile()
    process.waitUntilExit()
    let printed = String(decoding: data, as: UTF8.self)
    #expect(URL(fileURLWithPath: printed).resolvingSymlinksInPath().path
        == URL(fileURLWithPath: folder).resolvingSymlinksInPath().path)
}

private struct TestPackage: PromptPlanPackage {
    let name: String
    let from: String
    let to: String
    var malicious = false
}

private struct TestStep: PromptPlanStep {
    let title: String
    let commands: [String]
    var notes: [String] = []
    var override = ""
    let packages: [TestPackage]
}

private struct TestFolder: PromptPlanFolder {
    let folder: String
    let tool: String
    let steps: [TestStep]
}

// The prompt must hold the whole plan for an agent without the Flare tools.
// For a pip pin, a malicious package and a package that a refresh leaves
// old, the note or the override is the fix itself, so the prompt holds the
// notes and the override snippet of each step. The opening names the repo
// only, because the plan has more than one folder.
@Test func thePromptWorksWithAndWithoutFlare() throws {
    let override = "\"overrides\": {\n  \"ws\": \"8.17.1\"\n}"
    let plan = [
        TestFolder(folder: "/Users/test/dev/web/apps/site", tool: "npm", steps: [
            TestStep(title: "Remove the malicious packages, and remove or limit the packages with no fix", commands: [],
                     notes: ["Rotate the secrets on this Mac, because install scripts can already have run."],
                     packages: [TestPackage(name: "evil-pkg", from: "1.0.1", to: "", malicious: true),
                                TestPackage(name: "event-stream", from: "3.3.6", to: "")]),
            TestStep(title: "Update the direct packages", commands: ["npm install 'next@14.2.30'"],
                     packages: [TestPackage(name: "next", from: "14.2.3", to: "14.2.30")]),
            TestStep(title: "Refresh the indirect packages", commands: ["npm update 'ws'"],
                     notes: ["If package-lock.json still has an older version of a package, update socket.io."],
                     override: override, packages: [TestPackage(name: "ws", from: "8.11.0", to: "8.17.1")]),
        ]),
        TestFolder(folder: "/Users/test/dev/web/apps/api", tool: "pip", steps: [
            TestStep(title: "Update the packages in their major version", commands: ["pip install 'jinja2>=3.1.6'"],
                     notes: ["Change the pin of jinja2 in requirements.txt to jinja2==3.1.6."],
                     packages: [TestPackage(name: "jinja2", from: "3.1.2", to: "3.1.6")]),
        ]),
    ]
    let prompt = Copied.agentPrompt(thingID: "repo:9f2", repoName: "web", plan: plan)
    #expect(prompt.hasPrefix("Fix the vulnerable packages that Flare found in web. If you have the Flare tools"))
    #expect(prompt.contains("flare_repo_plan for the thing repo:9f2"))
    #expect(prompt.hasSuffix("Do the same-major updates first and the new majors last. Run the tests after each step. Do not commit."))
    for part in [
        "If not, here is the plan:", "In /Users/test/dev/web/apps/site:", "Update the direct packages",
        "cd '/Users/test/dev/web/apps/site' && npm install 'next@14.2.30'",
        "cd '/Users/test/dev/web/apps/api' && pip install 'jinja2>=3.1.6'", "next 14.2.3 \u{2192} 14.2.30",
        "evil-pkg 1.0.1 (malicious: remove it)", "event-stream 3.3.6 (no fix)", "jinja2 3.1.2 \u{2192} 3.1.6",
        "Note: Rotate the secrets on this Mac",
        "Note: Change the pin of jinja2 in requirements.txt to jinja2==3.1.6.",
        "Override (package.json):\n      \"overrides\": {\n        \"ws\": \"8.17.1\"\n      }",
    ] {
        #expect(prompt.contains(part), "\(part)")
    }
    let site = try #require(prompt.range(of: "apps/site:"))
    let api = try #require(prompt.range(of: "apps/api:"))
    #expect(site.lowerBound < api.lowerBound)
}
