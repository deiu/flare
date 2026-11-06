import Foundation
import Testing

@testable import FlareKit

// The editor list of a repo and the copied lines (repo fix plan design,
// section 4.0). A fake environment and a dictionary store (TestSupport)
// stand in for the Mac and for UserDefaults, so no test reads anything of
// this Mac or writes anything to it.

private func appURL(_ name: String) -> URL { URL(fileURLWithPath: "/Applications/\(name).app") }

/// mac makes a fake Mac whose apps have the bundle ID "id.<name>".
private func mac(_ names: [String], manifestDefault: String? = nil, folderDefault: String? = nil) -> FakeMac {
    var fake = FakeMac(apps: names.map(appURL))
    for name in names {
        fake.ids[appURL(name).path] = "id.\(name)"
    }
    if let manifestDefault {
        fake.defaults["package.json"] = appURL(manifestDefault)
    }
    if let folderDefault {
        fake.defaults["web"] = appURL(folderDefault)
    }
    return fake
}

private func ids(_ chooser: EditorChooser, repo: String? = nil) -> [String] {
    chooser.editors(folder: "/Users/test/dev/web", manifest: "/Users/test/dev/web/package.json", repo: repo).map(\.id)
}

@Test func theRememberedEditorForTheRepoComesFirst() {
    let chooser = EditorChooser(environment: mac(["Alpha", "Beta", "Gamma"], manifestDefault: "Gamma"), store: DictStore())
    chooser.remember(EditorApp(id: "id.Beta", name: "Beta", url: appURL("Beta")), repo: "repo:a")
    chooser.remember(EditorApp(id: "id.Alpha", name: "Alpha", url: appURL("Alpha")), repo: "repo:b")

    // repo:a leads with its own choice, then the last choice overall.
    #expect(ids(chooser, repo: "repo:a") == ["id.Beta", "id.Alpha", "id.Gamma"])
    // A repo with no choice starts with the last choice overall.
    #expect(ids(chooser, repo: "repo:new").first == "id.Alpha")
}

// The default app of the manifest leads, then the default app of the
// folder, but only when macOS lists them for the folder: the button opens
// the folder, and TextEdit, the default app of a requirements file, cannot
// open one.
@Test(arguments: [
    ("both defaults can open the folder", ["Alpha", "Beta", "Gamma", "Delta"], "Gamma", "Delta",
     ["id.Gamma", "id.Delta", "id.Alpha", "id.Beta"]),
    ("a manifest default that cannot open the folder is left out", ["Alpha", "Beta"], "TextEdit", nil,
     ["id.Alpha", "id.Beta"]),
    ("a folder default that cannot open the folder is left out", ["Alpha", "Beta"], "Beta", "Other",
     ["id.Beta", "id.Alpha"]),
] as [(String, [String], String?, String?, [String])])
func theDefaultAppsLeadOnlyWhenTheyOpenTheFolder(
    name: String, apps: [String], manifestDefault: String?, folderDefault: String?, want: [String]
) {
    let chooser = EditorChooser(
        environment: mac(apps, manifestDefault: manifestDefault, folderDefault: folderDefault), store: DictStore())
    #expect(ids(chooser) == want, "\(name)")
}

@Test func finderIsNeverAnEditor() {
    var fake = mac(["Alpha", "Finder", "Other"], folderDefault: "Finder")
    fake.ids[appURL("Other").path] = "com.apple.finder"
    let chooser = EditorChooser(environment: fake, store: DictStore())
    #expect(ids(chooser) == ["id.Alpha"])
}

@Test func aRememberedAppThatIsGoneFallsBack() {
    let store = DictStore()
    EditorChooser(environment: mac(["Alpha", "Beta"]), store: store)
        .remember(EditorApp(id: "id.Gone", name: "Gone", url: appURL("Gone")), repo: "repo:a")
    let chooser = EditorChooser(environment: mac(["Alpha", "Beta"], manifestDefault: "Beta"), store: store)
    #expect(ids(chooser, repo: "repo:a") == ["id.Beta", "id.Alpha"])
}

@Test func oneEntryPerBundleID() {
    var fake = FakeMac(apps: [
        URL(fileURLWithPath: "/Applications/Zed.app"), URL(fileURLWithPath: "/Users/test/Downloads/Zed.app"),
        URL(fileURLWithPath: "/Applications/Nobundle.app"),
    ])
    fake.ids["/Applications/Zed.app"] = "dev.zed"
    fake.ids["/Users/test/Downloads/Zed.app"] = "dev.zed"
    let chooser = EditorChooser(environment: fake, store: DictStore())
    let found = chooser.editors(folder: "/Users/test/dev/web", manifest: nil)
    // The app with no bundle ID is named by its path.
    #expect(found.map(\.id) == ["/Applications/Nobundle.app", "dev.zed"])
    #expect(found.last?.url.path == "/Applications/Zed.app")
}

// Two apps with the same name and different bundle IDs (two copies of one
// editor, or two editors that share a name) keep one order, by path, so the
// menu does not change from one view to the next. macOS gives them in no set
// order; here the later path comes first.
@Test func twoAppsWithOneNameAreOrderedByPath() {
    var fake = FakeMac(apps: [
        URL(fileURLWithPath: "/Users/test/Applications/Code.app"), URL(fileURLWithPath: "/Applications/Code.app"),
    ])
    fake.ids["/Users/test/Applications/Code.app"] = "id.code.user"
    fake.ids["/Applications/Code.app"] = "id.code.system"
    let chooser = EditorChooser(environment: fake, store: DictStore())
    #expect(chooser.editors(folder: "/Users/test/dev/web", manifest: nil).map(\.id) == ["id.code.system", "id.code.user"])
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
