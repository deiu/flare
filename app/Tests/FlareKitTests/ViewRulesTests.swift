import Foundation
import Testing

@testable import FlareKit

// The small decisions inside the views: which glyph a thing gets, what its
// row says, how the header says the age of the last scan, and what the main
// view says before the first result. The look itself is checked in the
// render tests.

private func thing(kind: String = "app", name: String, title: String, location: String = "") throws -> Thing {
    let json = """
        {"id": "x", "place": "mac", "kind": "\(kind)", "name": "\(name)", "location": "\(location)", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update"}, "action": {"type": "update_app", "title": "\(title)"},
         "flaws": 1, "critical": 1}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

// A kind that a newer engine adds must still show, with the app window glyph
// (Review Focus 5). Every app has the kind "app", so a browser is told apart
// by its name only.
@Test(arguments: [
    ("macos", "macOS", Glyph.laptop),
    ("safari", "Safari", .compass),
    ("app", "Google Chrome", .globe),
    ("app", "Firefox Developer Edition", .globe),
    ("app", "Notes", .appWindow),
    ("homebrew", "Homebrew", .terminal),
    ("runtime", "node 16", .terminal),
    ("extension", "Prettier", .puzzle),
    ("image", "postgres:16", .box),
    ("docker", "Docker images", .box),
    ("docker_entry", "web:1", .box),
    ("repo", "web", .folder),
    ("widget", "Something new", .appWindow),
])
func eachKindGetsItsGlyph(kind: String, name: String, want: Glyph) {
    #expect(Glyph.of(kind: kind, name: name) == want)
}

// The row says what to do. The name leads only when the action title does not
// already hold it ("python 3.9 · Update python to 3.12.6 (a new major version)"). A repo with
// a name is the exception: the owner asked for the repo name as the title,
// with no action words (ruling R172), and a repo with no name keeps the
// action title.
@Test(arguments: [
    ("a runtime", "runtime", "python 3.9", "Update python to 3.12.6 (a new major version)", "python 3.9",
     "Update python to 3.12.6 (a new major version)"),
    ("a title that holds the name", "homebrew", "Homebrew", "Upgrade Homebrew packages", nil, "Upgrade Homebrew packages"),
    ("an app whose title holds the name", "app", "app", "Update the dependencies of App", nil,
     "Update the dependencies of App"),
    ("a name that is part of a word only", "app", "web", "Update website", "web", "Update website"),
    ("a repo", "repo", "flare", "Update the dependencies of flare", nil, "flare"),
    ("a repo whose title does not hold the name", "repo", "code-malicious", "Remove evil-pkg", nil, "code-malicious"),
    ("a repo with no name", "repo", "", "Update the dependencies of web", nil, "Update the dependencies of web"),
] as [(String, String, String, String, String?, String)])
func theRowNamesTheThingOnlyWhenTheTitleDoesNot(
    row: String, kind: String, name: String, title: String, lead: String?, wantTitle: String
) throws {
    let parts = rowTitle(try thing(kind: kind, name: name, title: title))
    #expect(parts.lead == lead, "\(row)")
    #expect(parts.title == wantTitle, "\(row)")
}

// The line under the title of the detail view never says the name twice: a
// repo with its name as the title gives its path only (ruling R172), and
// any other thing gives its name and its place.
@Test(arguments: [
    ("a repo", "repo", "flare", "/Users/me/dev/flare", "/Users/me/dev/flare" as String?),
    ("a repo with no path", "repo", "flare", "", nil),
    ("a repo with no name", "repo", "", "/Users/me/dev/flare", "/Users/me/dev/flare"),
    ("an app", "app", "Zed", "/Applications/Zed.app", "Zed · /Applications/Zed.app"),
    ("macOS", "macos", "macOS", "", "macOS"),
])
func theDetailSubtitleSaysTheNameOnce(row: String, kind: String, name: String, location: String, want: String?) throws {
    let thing = try thing(kind: kind, name: name, title: "Update", location: location)
    #expect(detailSubtitle(thing) == want, "\(row)")
}

private let scan = Date(timeIntervalSince1970: 1_793_000_000)

@Test(arguments: [
    (30.0, "just now"),
    (60, "1 min ago"),
    (59 * 60, "59 min ago"),
    (3_600, "1 hour ago"),
    (23 * 3_600, "23 hours ago"),
    (24 * 3_600, "yesterday"),
    (3 * 86_400, "3 days ago"),
    (-120, "just now"),
] as [(TimeInterval, String)])
func theHeaderSaysTheAgeOfTheLastScan(age: TimeInterval, want: String) {
    #expect(checkedAgo(scan, now: scan.addingTimeInterval(age)) == want)
}

// Before the first result, the main view says that a scan runs. It says
// "for the first time" only when `flare-engine last` said that no scan has
// finished; when `last` failed or has not answered, Flare does not know.
// Once that scan failed or met the lock, "checking" is no longer true, so it
// says the scan could not finish (ruling R135). The sentences are the
// contract here.
@MainActor
@Test(arguments: [
    ("no saved scan", nil, "Flare is checking your Mac for the first time.", nil),
    ("last failed", nil, "Flare is checking your Mac.", nil),
    ("last has not answered", nil, "Flare is checking your Mac.", nil),
    ("no saved scan", "boom", "Flare could not finish its first scan.", "Click the arrow at the top, or Flare tries again later."),
    ("last failed", "boom", "Flare could not finish its scan.", "Click the arrow at the top, or Flare tries again later."),
    ("last has not answered", "boom", "Flare could not finish its scan.", "Click the arrow at the top, or Flare tries again later."),
] as [(String, String?, String, String?)])
func theFirstScanMessageSaysOnlyWhatFlareKnows(last: String, error: String?, title: String, line: String?) {
    let presenter = Presenter()
    switch last {
    case "no saved scan": presenter.applySaved(.noSavedScan, now: scan)
    case "last failed": presenter.applySaved(.failed, now: scan)
    default: break
    }
    if let error { presenter.apply(.failed(error), now: scan) }
    let message = firstScanMessage(presenter.screen)
    #expect(message.title == title, "\(last)")
    #expect(message.line == line, "\(last)")
}

// The ring in the tile of the first-scan block turns only while a scan runs
// and has not failed: after a failed scan the words say that Flare could not
// finish, so nothing turns, also while a retry runs. With Reduce motion the
// tile keeps the still magnifying glass (R784).
@MainActor
@Test(arguments: [
    ("scanning", true, false, false, true),
    ("scanning with Reduce motion", true, false, true, false),
    ("scanning after a failed scan", true, true, false, false),
    ("not scanning", false, false, false, false),
] as [(String, Bool, Bool, Bool, Bool)])
func theFirstScanTileTurnsOnlyWhileTheScanRuns(
    name: String, scanning: Bool, failed: Bool, reduceMotion: Bool, turns: Bool
) {
    let presenter = Presenter()
    if failed { presenter.apply(.failed("boom"), now: scan) }
    if scanning { presenter.scanStarted() }
    #expect(firstScanTileTurns(presenter.screen, reduceMotion: reduceMotion) == turns, "\(name)")
}

// A monorepo with 24 lock folders opens only its most urgent folder, which
// heads the plan; every other folder is one folded row with its count of
// steps, in plan order, and a folded folder opens on click (repo fix plan
// design, section 3; mockup 4.1, controller ruling on Task 6). Only one
// folder is open at a time, so the plan of a big monorepo never shows two
// folders of steps.
@Test(arguments: [
    ("one folder", 1, nil, 0, []),
    ("two folders", 2, nil, 0, [1]),
    ("24 folders", 24, nil, 0, Array(1..<24)),
    ("a folded folder opens on click", 24, 5, 5, [0, 1, 2, 3, 4] + Array(6..<24)),
    ("an open folder that a new scan removed", 3, 7, 0, [1, 2]),
] as [(String, Int, Int?, Int, [Int])])
func aRepoWithManyFoldersOpensOnlyTheFirst(name: String, count: Int, click: Int?, open: Int, rows: [Int]) throws {
    let plan = try (0..<count).map { index in
        try JSONDecoder().decode(
            PlanFolder.self, from: Data(#"{"folder": "/r/web/p\#(index)", "steps": [{"kind": "update"}]}"#.utf8))
    }
    var folding = PlanFolding()
    if let click { folding.select(click) }
    #expect(folding.openIndex(plan) == open, "\(name)")
    #expect(folding.folded(plan) == rows, "\(name)")
}

// Only a repo with a plan shows the plan in place of its action block; a repo
// from an older engine keeps its actions, and a plan field on another kind is
// not shown (repo fix plan design, section 4.0). The test runs on the main
// actor because showsPlan is a member of a view, and Swift 6.1 does not let
// a nonisolated test call it.
@MainActor
@Test(arguments: [
    ("a repo with a plan", "repo", true, true),
    ("a repo with no plan", "repo", false, false),
    ("an app with a plan field", "app", true, false),
])
func onlyARepoWithAPlanShowsThePlan(name: String, kind: String, hasPlan: Bool, want: Bool) throws {
    let plan = hasPlan ? #", "plan": [{"folder": "/x", "steps": []}]"# : ""
    let json = """
        {"id": "x", "place": "code", "kind": "\(kind)", "name": "web", "location": "/x", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update"}, "action": {"type": "x", "title": "Fix web"},
         "flaws": 1, "critical": 1\(plan)}
        """
    let thing = try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
    #expect(DetailView.showsPlan(thing) == want, "\(name)")
}

// The engine joins every package of a step into one command, so a refresh of
// 85 packages is one line of about 1,200 characters. A long command or
// snippet shows four lines and a button; a short one shows in full. The
// test runs on the main actor because isLong is a member of a view.
@MainActor
@Test(arguments: [
    ("a short command", "npm install 'lodash@4.17.21'", false),
    ("a command of 85 packages", "npm update " + (1...85).map { "'pkg-\($0)'" }.joined(separator: " "), true),
    ("a snippet of four lines", "\"overrides\": {\n  \"ws\": \"8.17.1\"\n}\n", false),
    ("a snippet of five lines", "\"overrides\": {\n  \"a\": \"1\",\n  \"b\": \"2\",\n  \"c\": \"3\"\n}", true),
])
func aLongCommandShowsFourLines(name: String, text: String, want: Bool) {
    #expect(CodeBlock.isLong(text) == want, "\(name)")
}

/// repoThing is a repo for the button rules. With a plan, the first folder
/// is the repo root with a direct package in a remove step that has no
/// command and an update step with one command, and the second folder holds
/// Dockerfiles, with one step that has no command and no manifest.
private func repoThing(
    kind: String = "repo", plan: Bool = true, dependabot: Bool = true, id: String = "repo|/r/web",
    location: String = "/r/web"
) throws -> Thing {
    let folders = """
        [{"folder": "/r/web", "relative": "", "tool": "npm", "steps": [
           {"kind": "remove", "title": "Remove the malicious packages", "commands": [],
            "packages": [{"name": "evil-pkg", "from": "1.0.1", "to": "", "malicious": true,
                          "manifest": "/r/web/package.json", "line": 14}]},
           {"kind": "update", "title": "Update the direct packages", "commands": ["npm install 'lodash@4.17.21'"],
            "packages": [{"name": "lodash", "from": "4.17.20", "to": "4.17.21",
                          "manifest": "/r/web/package.json", "line": 9}]}]},
         {"folder": "/r/web/deploy", "relative": "deploy", "tool": "docker", "steps": [
           {"kind": "other", "title": "Move the base image to node:22", "commands": [],
            "packages": [{"name": "node", "from": "18", "to": "22"}]}]}]
        """
    let link = dependabot ? #", "dependabot_url": "https://github.com/example/web/security/dependabot""# : ""
    let json = """
        {"id": "\(id)", "place": "code", "kind": "\(kind)", "name": "web", "location": "\(location)",
         "when": "today", "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "code_change", "label": "Code change"}, "action": {"type": "x", "title": "Fix web"},
         "flaws": 2, "critical": 1\(plan ? #", "plan": \#(folders)"# : "")\(link)}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

private let cursor = EditorApp(id: "com.todesktop.cursor", name: "Cursor", url: URL(fileURLWithPath: "/Applications/Cursor.app"))
private let zed = EditorApp(id: "dev.zed.Zed", name: "Zed", url: URL(fileURLWithPath: "/Applications/Zed.app"))
private let dependabotPage = URL(string: "https://github.com/example/web/security/dependabot")

// The buttons under the title of a repo (repo fix plan design, section 4.0):
// "Open in <Editor>" opens the folder that is open in the plan, or the repo
// with no plan; the first editor is the main button and the others are the
// menu; no editor hides the button. "Copy prompt" needs a plan to hold, and
// a repo path with a control character, which a terminal takes as a key,
// gives no prompt (ruling R291). Only a repo gets the buttons.
@Test(arguments: [
    "a repo with a plan", "the second folder is open", "a repo with no plan", "no editor",
    "an open folder that a new scan removed", "a repo path with a control character", "an app",
])
func theRepoButtonsActOnTheOpenFolder(name: String) throws {
    let planned = try repoThing()
    let thing: Thing
    var editors = [cursor, zed]
    var open = 0
    let want: RepoActions?
    switch name {
    case "a repo with a plan":
        thing = planned
        want = RepoActions(
            folder: "/r/web", editor: cursor, otherEditors: [zed], copiesPrompt: true, dependabot: dependabotPage)
    case "the second folder is open":
        thing = planned
        open = 1
        want = RepoActions(
            folder: "/r/web/deploy", editor: cursor, otherEditors: [zed], copiesPrompt: true, dependabot: dependabotPage)
    case "a repo with no plan":
        thing = try repoThing(plan: false, dependabot: false)
        want = RepoActions(folder: "/r/web", editor: cursor, otherEditors: [zed], copiesPrompt: false, dependabot: nil)
    case "no editor":
        thing = planned
        editors = []
        want = RepoActions(folder: "/r/web", editor: nil, otherEditors: [], copiesPrompt: true, dependabot: dependabotPage)
    case "an open folder that a new scan removed":
        thing = planned
        open = 5
        want = RepoActions(
            folder: "/r/web", editor: cursor, otherEditors: [zed], copiesPrompt: true, dependabot: dependabotPage)
    case "a repo path with a control character":
        thing = try repoThing(id: #"repo|/r/w\u001b[201~eb"#)
        want = RepoActions(
            folder: "/r/web", editor: cursor, otherEditors: [zed], copiesPrompt: false, dependabot: dependabotPage)
    default:
        thing = try repoThing(kind: "app")
        want = nil
    }
    #expect(repoActions(for: thing, editors: editors, open: open) == want, "\(name)")
}

private let claude = EditorApp(
    id: "com.anthropic.claudefordesktop", name: "Claude", url: URL(fileURLWithPath: "/Applications/Claude.app"))

/// bigPlanThing is a repo whose plan has one update step with `count`
/// packages, so its full prompt grows with `count` (ruling R750).
private func bigPlanThing(count: Int) throws -> Thing {
    let packages = (0..<count).map {
        #"{"name": "package-number-\#($0)", "from": "1.0.0", "to": "1.0.1"}"#
    }
    let json = """
        {"id": "repo|/r/web", "place": "code", "kind": "repo", "name": "web", "location": "/r/web",
         "when": "today", "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Several updates"}, "action": {"type": "x", "title": "Fix web"},
         "flaws": 2, "critical": 1,
         "plan": [{"folder": "/r/web", "relative": "", "tool": "npm", "steps": [
           {"kind": "update", "title": "Update the direct packages", "commands": ["npm update"],
            "packages": [\(packages.joined(separator: ","))]}]}]}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

// One decision opens Claude Desktop for the editor button and for "Open in
// Claude" on the card (ruling R750): the link that opens its Code tab in the
// repo with the full prompt of "Copy prompt" (the plan prompt, or the generic
// prompt of a repo with no plan), with no agent access check; the short
// prompt when the full one is too long for the link; else the folder of the
// press. The link opens in the repo, and the open plan folder is the
// fallback. Another editor opens the folder, as before; so does an ID or a
// repo path that the short prompt cannot name, because a control character
// or a line separator would act as a key or a line end (ruling R291), a
// path that is not absolute, and a thing that is not a repo: the detail view
// of every other kind has no editor button, and only its card opens Claude
// Code, in the agent folder of Flare (rulings R760 and R787). The repo path
// holds every character that a query can misread: a space, `&`, `=`, `+`,
// `#` and `%`.
@Test(arguments: [
    ("a repo with a plan", "claude", "repo", "repo|/r/a b&c=d+e#f%g", "/r/a b&c=d+e#f%g", 0, "full"),
    ("the second plan folder is open", "claude", "repo", "repo|/r/web", "/r/web", 1, "full"),
    ("a repo with no plan", "claude", "repo with no plan", "repo|/r/web", "/r/web", 0, "full"),
    ("a plan too long for the link", "claude", "big plan", "repo|/r/web", "/r/web", 0, "short"),
    ("another editor", "cursor", "repo", "repo|/r/web", "/r/web", 0, "folder"),
    ("an ID with a control character", "claude", "repo", #"repo|/r/w\u001b[201~eb"#, "/r/web", 0, "folder"),
    ("a repo path with a control character", "claude", "repo", "repo|/r/web", #"/r/w\u001beb"#, 0, "folder"),
    ("a repo path with a line separator", "claude", "repo", "repo|/r/web", #"/r/w\u2028eb"#, 0, "folder"),
    ("a repo path that is not absolute", "claude", "repo", "repo|r/web", "r/web", 0, "folder"),
    ("a thing that is not a repo", "claude", "homebrew", "homebrew", "/r/web", 0, "folder"),
    ("a runtime", "claude", "runtime", "runtime|nvm|node|22", "/r/web", 0, "folder"),
])
func claudeDesktopGetsTheFullPromptWhenItFits(
    name: String, editor: String, which: String, id: String, location: String, open: Int, want: String
) throws {
    let thing: Thing
    switch which {
    case "big plan": thing = try bigPlanThing(count: 400)
    case "repo with no plan": thing = try repoThing(plan: false, id: id, location: location)
    case "homebrew", "runtime": thing = try repoThing(kind: which, plan: false, id: id, location: location)
    default: thing = try repoThing(id: id, location: location)
    }
    let app = editor == "claude" ? claude : cursor
    let folder = repoPlace(for: thing, open: open)?.folder ?? location
    let got = editorOpen(for: thing, folder: folder, editor: app)
    // The card asks the same check in place of the decision, so the two
    // never disagree on whether a link comes.
    #expect(takesClaudeLink(thing) == (want != "folder" || editor != "claude"), "\(name)")
    guard want != "folder" else {
        #expect(got == .folder(folder), "\(name)")
        return
    }
    guard case .claudeCode(let link, let fallback) = got else {
        Issue.record("\(name): want a Claude link, got \(got)")
        return
    }
    #expect(fallback == folder, "\(name)")
    let parts = try #require(URLComponents(url: link, resolvingAgainstBaseURL: false))
    #expect(parts.scheme == "claude" && parts.host == "code" && parts.path == "/new", "\(name)")
    // Each value is encoded in full, so the query has exactly two pairs and
    // nothing that a receiver can read as a separator, a space or the end.
    let raw = try #require(parts.percentEncodedQuery)
    #expect(raw.split(separator: "&").map { $0.split(separator: "=").first.map(String.init) } == ["q", "folder"])
    #expect(!raw.contains("+") && !raw.contains(" ") && !raw.contains("#"), "\(name)")
    let items = Dictionary(uniqueKeysWithValues: (parts.queryItems ?? []).map { ($0.name, $0.value ?? "") })
    #expect(items["folder"] == thing.location, "\(name)")
    // The link holds a whole prompt, never a cut one: the one of "Copy
    // prompt", or the whole short prompt.
    let prompt = try #require(items["q"])
    let full = try #require(cardPrompt(for: thing))
    if want == "full" {
        #expect(prompt == full, "\(name)")
    } else {
        #expect(prompt == Copied.claudeCodePrompt(thingID: thing.id, folder: thing.location), "\(name)")
        #expect(ClaudeLink.code(prompt: full, folder: thing.location) == nil, "\(name)")
    }
}

// The link keeps a prompt of at most ClaudeLink.maxEncodedPrompt encoded
// characters, below the cut of about 14,000 of Claude Desktop (ruling R750),
// and gives no link for a longer one, so the caller takes the short prompt
// and no prompt is ever cut. The count is of the encoded text: a space
// takes three characters there.
@Test(arguments: [
    ("letters at the limit", String(repeating: "a", count: ClaudeLink.maxEncodedPrompt), true),
    ("one letter over the limit", String(repeating: "a", count: ClaudeLink.maxEncodedPrompt + 1), false),
    ("spaces that pass the limit only when encoded", String(repeating: " ", count: 4_001), false),
])
func theLinkHoldsNoPromptLongerThanTheLimit(name: String, prompt: String, wantLink: Bool) {
    #expect((ClaudeLink.code(prompt: prompt, folder: "/r/web") != nil) == wantLink, "\(name)")
}

/// homeThing is a thing of `kind` whose location is no folder to start in,
/// with `steps` fix steps, so its full prompt grows with them (rulings R760
/// and R787). By default it has the name and the `brew upgrade` action of
/// Homebrew; a caller passes the name and the action (type, title and
/// command) that the engine gives another kind.
private func homeThing(
    kind: String, id: String, location: String, steps: Int = 1, name: String = "Example Brew",
    action: (type: String, title: String, command: String) = ("brew_upgrade", "Update Example Brew", "brew upgrade")
) throws -> Thing {
    let fields: [String: Any] = [
        "id": id, "place": "mac", "kind": kind, "name": name, "location": location,
        "when": "today", "reason": ["code": "critical", "label": "Critical flaw"], "not_sure": false,
        "effort": ["code": "one_command", "label": "One command"],
        "action": [
            "type": action.type, "title": action.title, "command": action.command,
            "steps": (0..<steps).map { "Update the formula number \($0) to its fixed version." },
        ],
        "flaws": 1, "critical": 1,
    ]
    return try JSONDecoder().decode(Thing.self, from: JSONSerialization.data(withJSONObject: fields))
}

private let home = "/Users/example"

/// agentFolder is the agent folder of Flare under `home`, written out, so a
/// test fails when the code names another folder (ruling R760).
private let agentFolder = "/Users/example/Library/Application Support/Flare/agent"

// "Open in Claude" on the card of a Homebrew tool or a runtime (ruling R760),
// an extension, an image or a Docker entry (ruling R787) opens Claude Code in
// the empty agent folder of Flare under the home folder that the caller
// passes, never in the home folder itself, whose files Claude Code would read
// without a question, and never in the location of the thing (empty for
// Homebrew and an image, a word for a runtime, and for an extension the
// folder of third-party code that holds the extensions of its editor). The
// agent folder is also the fallback when macOS cannot open the link. The
// link holds the full prompt of "Copy prompt" when it fits, else the short
// update prompt, which names the update ID and no name of the feed, and asks
// Claude to show each command first. A home folder whose agent folder a link
// may not open (not absolute, ClaudeLink.takes, or with a control character,
// ruling R291) gives no link, and the card keeps "Copy prompt". The
// extension and the image have the action that the engine gives them, with
// no step.
@Test(arguments: [
    ("Homebrew", "homebrew", "homebrew", "", home, 1, "full"),
    ("a runtime", "runtime", "runtime|nvm|node|22", "apple", home, 1, "full"),
    ("an extension", "extension", "extension|/Users/example/.vscode/extensions|example.ext",
     "/Users/example/.vscode/extensions", home, 0, "full"),
    ("an image", "image", "image|web:1", "", home, 0, "full"),
    // dockerEntryThing builds the Docker entry, so its ID, location and steps
    // are unused.
    ("a Docker entry", "docker_entry", "", "", home, 0, "full"),
    ("Homebrew whose full prompt is too long for the link", "homebrew", "homebrew", "", home, 400, "short"),
    ("a home folder that is not absolute", "homebrew", "homebrew", "", "Users/example", 1, "none"),
    ("a home folder with a control character", "runtime", "runtime|nvm|node|22", "apple", "/Users/ex\u{1B}ample", 1, "none"),
])
func cardsThatAreNotReposOpenClaudeCodeInTheAgentFolder(
    name: String, kind: String, id: String, location: String, home: String, steps: Int, want: String
) throws {
    let thing: Thing
    switch kind {
    case "docker_entry":
        thing = try dockerEntryThing(steps: [], commands: [("/r/web", "docker compose -f 'compose.yaml' up -d 'web'")])
    case "extension":
        thing = try homeThing(
            kind: kind, id: id, location: location, steps: steps, name: "example.ext",
            action: ("update_app", "Update example.ext to 1.2.3", ""))
    case "image":
        thing = try homeThing(
            kind: kind, id: id, location: location, steps: steps, name: "web:1",
            action: ("rebuild_image", "Rebuild web:1 on a newer tag", ""))
    default:
        thing = try homeThing(kind: kind, id: id, location: location, steps: steps)
    }
    let button = cardEndButton(for: thing, prompt: thing, exists: { _ in false }, claude: claude, home: home)
    let got = claudeCodeOpen(for: thing, home: home)
    guard want != "none" else {
        #expect(button == .copyPrompt, "\(name)")
        if case .claudeCode = got {
            Issue.record("\(name): want no Claude link, got \(got)")
        }
        return
    }
    #expect(button == .openInClaude(claude, .agentFolder), "\(name)")
    guard case .claudeCode(let link, let fallback) = got else {
        Issue.record("\(name): want a Claude link, got \(got)")
        return
    }
    #expect(fallback == agentFolder, "\(name)")
    let parts = try #require(URLComponents(url: link, resolvingAgainstBaseURL: false))
    let items = Dictionary(uniqueKeysWithValues: (parts.queryItems ?? []).map { ($0.name, $0.value ?? "") })
    #expect(items["folder"] == agentFolder, "\(name)")
    let prompt = try #require(items["q"])
    let full = try #require(cardPrompt(for: thing))
    if want == "full" {
        #expect(prompt == full, "\(name)")
        return
    }
    #expect(ClaudeLink.code(prompt: full, folder: agentFolder) == nil, "\(name)")
    #expect(prompt.contains(thing.id) && prompt.contains(Copied.agreeLine), "\(name)")
    #expect(!prompt.contains(thing.name), "\(name)")
    #expect(prompt == Copied.claudeCodeUpdatePrompt(thingID: thing.id, folder: agentFolder), "\(name)")
}

/// FakeFolders records each folder that a press asks to make, and fails each
/// make when `fails` is true, so the press touches no disk.
private final class FakeFolders: FolderMaking {
    struct Refused: Error {}
    let fails: Bool
    private(set) var made: [String] = []

    init(fails: Bool) {
        self.fails = fails
    }

    func makeFolder(_ path: String) throws {
        made.append(path)
        if fails {
            throw Refused()
        }
    }
}

// A press of "Open in Claude" on a card whose link opens the agent folder (a
// Homebrew tool, a runtime, an extension, an image or a Docker entry) makes
// the agent folder first, because Claude Code needs its start folder (rulings
// R760 and R787), and then opens the link in it, with the agent folder as the
// fallback. When the folder cannot be made, the press copies the full prompt
// and opens nothing, so the person still has the prompt. A repo makes no
// folder, since its link opens the repo. A home folder whose agent folder a
// link may not open makes no folder and gives nothing, because the card shows
// "Copy prompt" then. The list of the makes is the rule here: Flare writes to
// the disk only for the agent folder.
@Test(arguments: [
    ("the folder is made", "homebrew", home, false, [agentFolder], "link in the agent folder"),
    ("the folder cannot be made", "runtime", home, true, [agentFolder], "copy"),
    ("an extension", "extension", home, false, [agentFolder], "link in the agent folder"),
    ("a Docker entry", "docker_entry", home, false, [agentFolder], "link in the agent folder"),
    ("a Docker entry whose folder cannot be made", "docker_entry", home, true, [agentFolder], "copy"),
    ("a repo", "repo", home, true, [], "link in the repo"),
    ("a home folder that is not absolute", "homebrew", "Users/example", false, [], "nothing"),
] as [(String, String, String, Bool, [String], String)])
func aPressMakesTheAgentFolderOrCopiesThePrompt(
    name: String, kind: String, home: String, fails: Bool, made: [String], want: String
) throws {
    let thing: Thing
    switch kind {
    case "repo": thing = try repoThing()
    case "docker_entry": thing = try dockerEntryThing(steps: [], commands: [("", "docker pull 'web:1'")])
    default: thing = try homeThing(kind: kind, id: kind == "runtime" ? "runtime|nvm|node|22" : kind, location: "")
    }
    let folders = FakeFolders(fails: fails)
    let got = claudeCardPress(for: thing, home: home, folders: folders)
    #expect(folders.made == made, "\(name)")
    switch want {
    case "copy":
        #expect(got == .copy(try #require(cardPrompt(for: thing))), "\(name)")
    case "nothing":
        #expect(got == .nothing, "\(name)")
    default:
        let folder = want == "link in the repo" ? "/r/web" : agentFolder
        guard case .open(.claudeCode(let link, let fallback)) = got else {
            Issue.record("\(name): want a Claude link, got \(got)")
            return
        }
        #expect(fallback == folder, "\(name)")
        let items = URLComponents(url: link, resolvingAgainstBaseURL: false)?.queryItems ?? []
        #expect(items.first { $0.name == "folder" }?.value == folder, "\(name)")
    }
}

// The editor button opens the folder that is open in the plan, or the repo
// with no plan. An index past the end, after a new scan, gives the first
// folder. Any thing that is not a repo has no place.
@Test(arguments: [
    ("the first folder", "repo", true, 0, RepoPlace(folder: "/r/web") as RepoPlace?),
    ("a folder of Dockerfiles", "repo", true, 1, RepoPlace(folder: "/r/web/deploy")),
    ("a repo with no plan", "repo", false, 0, RepoPlace(folder: "/r/web")),
    ("an open folder that a new scan removed", "repo", true, 5, RepoPlace(folder: "/r/web")),
    ("an app", "app", true, 0, nil),
])
func theEditorPlaceIsTheOpenFolder(name: String, kind: String, plan: Bool, open: Int, want: RepoPlace?) throws {
    #expect(repoPlace(for: try repoThing(kind: kind, plan: plan), open: open) == want, "\(name)")
}

// Each Copy of a command or a check gives the cd line of the folder of its
// step, never of the repo root, and a step with no command gives none. A
// check is never copied as a command (ruling R176).
@Test func eachCopyGivesTheCdLineOfItsFolder() throws {
    let plan = try repoThing().plan
    #expect(planCopyLines(plan[0]) == [[], ["cd '/r/web' && npm install 'lodash@4.17.21'"]])
    #expect(planCopyLines(plan[1]) == [[]])
    let pip = try JSONDecoder().decode(PlanFolder.self, from: Data(#"""
        {"folder": "/r/web/api", "tool": "pip", "steps": [{"kind": "update", "commands": [],
         "checks": ["pip install -r 'requirements.txt'"]}]}
        """#.utf8))
    #expect(planCopyLines(pip, of: \.checks) == [["cd '/r/web/api' && pip install -r 'requirements.txt'"]])
    #expect(planCopyLines(pip) == [[]])
}

// The command of an action has a Copy button that gives exactly that
// command, with no cd line (an action has no folder). A command with a
// control character gets none, because a terminal takes a pasted control
// character as a key (rulings R247 and R291); an action with no command has
// no block at all (owner decision, 2026-11-10).
@Test(arguments: [
    ("a plain command", "npm install 'lodash@4.17.21'", "npm install 'lodash@4.17.21'" as String?),
    ("an escape character", "npm install \u{1B}[201~ 'x'", nil),
    ("a line feed", "echo a\necho b", nil),
    ("no command", "", nil),
])
func copyGivesExactlyTheCommandOfTheAction(name: String, command: String, want: String?) throws {
    let json = try JSONSerialization.data(withJSONObject: ["type": "bump_dependency", "title": "Update", "command": command])
    let action = try JSONDecoder().decode(Action.self, from: json)
    #expect(ActionBlock.copyText(action) == want, "\(name)")
}

// Two apps with the same name show the folder that holds each in the menu,
// the main button too, so the person can tell them apart; an app with a name
// of its own shows the name alone.
@Test func twoEditorsWithOneNameShowTheirFolders() {
    let system = EditorApp(id: "id.code.system", name: "Code", url: URL(fileURLWithPath: "/Applications/Code.app"))
    let user = EditorApp(id: "id.code.user", name: "Code", url: URL(fileURLWithPath: "/Opt/Apps/Code.app"))
    let all = [system, zed, user]
    #expect(editorMenuName(user, among: all) == "Code (/Opt/Apps)")
    #expect(editorMenuName(system, among: all) == "Code (/Applications)")
    #expect(editorMenuName(zed, among: all) == "Zed")
}

/// cardThing is an app for the card rules, with these action steps and
/// command.
private func cardThing(steps: [String] = [], command: String = "") throws -> Thing {
    let fields: [String: Any] = [
        "id": "x", "place": "mac", "kind": "app", "name": "web",
        "location": "/r/web", "when": "today", "reason": ["code": "critical", "label": "Critical flaw"],
        "not_sure": false, "effort": ["code": "update", "label": "Update"],
        "action": ["type": "x", "title": "Fix web", "steps": steps, "command": command],
        "flaws": 1, "critical": 1,
    ]
    return try JSONDecoder().decode(Thing.self, from: JSONSerialization.data(withJSONObject: fields))
}

// Ruling R549: the link of an empty tab names the next less urgent tab with
// things, else the nearest more urgent one with things (the build's reading
// of R549: the nearest, as the less urgent side is), and none when no tab
// has a thing.
@Test(arguments: [
    ("an empty Urgent tab links to High", UrgencyTab.urgent, ["urgent": 0, "high": 2, "low": 1], UrgencyTab.high as UrgencyTab?),
    ("an empty Urgent tab and High links to Low", .urgent, ["urgent": 0, "high": 0, "low": 1], .low),
    ("an empty High tab links to Low first", .high, ["urgent": 3, "high": 0, "low": 1], .low),
    ("an empty High tab with no Low links to Urgent", .high, ["urgent": 3, "high": 0, "low": 0], .urgent),
    ("an empty Low tab links to the nearest, High", .low, ["urgent": 3, "high": 2, "low": 0], .high),
    ("an empty Low tab with no High links to Urgent", .low, ["urgent": 3, "high": 0, "low": 0], .urgent),
    ("no thing anywhere gives no link", .urgent, ["urgent": 0, "high": 0, "low": 0], nil),
] as [(String, UrgencyTab, [String: Int], UrgencyTab?)])
func anEmptyTabLinksToTheNearestTabWithThings(name: String, shown: UrgencyTab, counts: [String: Int], want: UrgencyTab?) {
    var tabs: [UrgencyTab: [Thing.ID]] = [:]
    for (tab, count) in counts {
        tabs[UrgencyTab(rawValue: tab)!] = (0..<count).map { "\(tab)-\($0)" }
    }
    #expect(emptyTabLink(from: shown, tabs: tabs) == want, "\(name)")
}

// Spec 3.4: the label is "Do this first" only for the first thing of the
// Urgent tab; a stepped card or another tab says the tab's name.
@Test(arguments: [
    ("the first Urgent thing", UrgencyTab.urgent, 0, "Do this first"),
    ("a stepped Urgent card", .urgent, 1, "Urgent"),
    ("the first High thing", .high, 0, "High"),
    ("a stepped Low card", .low, 3, "Low"),
] as [(String, UrgencyTab, Int, String)])
func theCardSaysDoThisFirstOnlyOnTheFirstUrgentThing(name: String, tab: UrgencyTab, index: Int, want: String) {
    #expect(cardLabel(tab: tab, index: index) == want, "\(name)")
}

// Ruling R543: the link under "Then" counts the things after its rows, and
// with none it still opens the whole list, so the list and the ignored
// things stay in reach. The words are the contract (spec 3.5).
@Test(arguments: [(0, "See the whole list ›"), (1, "1 more after these ›"), (5, "5 more after these ›")])
func theLinkUnderThenCountsTheThingsAfterItsRows(moreAfter: Int, want: String) {
    #expect(thenLinkWords(moreAfter: moreAfter) == want)
}

private func listThing(_ id: String, code: String, label: String, notSure: Bool = false) throws -> Thing {
    let json = """
        {"id": "\(id)", "place": "mac", "kind": "app", "name": "\(id)", "location": "", "when": "today",
         "reason": {"code": "\(code)", "label": "\(label)"}, "not_sure": \(notSure),
         "effort": {"code": "update", "label": "Update"}, "action": {"type": "update_app", "title": "Update"},
         "flaws": 1, "critical": 1}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

// Ruling R552: the whole list groups the things of a tab by the sign of their
// reason, in the order in which each group first appears. A thing in doubt
// goes to the "Not sure" group, whatever its reason code, and a code that
// this app does not know makes a group of its own, titled with the engine's
// words, so a newer engine still reads.
@Test func wholeListGroupsFollowR552() throws {
    let things = [
        try listThing("a", code: "critical", label: "Critical flaw"),
        try listThing("b", code: "exploited", label: "Used in real attacks"),
        try listThing("c", code: "critical", label: "Critical flaw", notSure: true),
        try listThing("d", code: "critical", label: "Critical flaw"),
        try listThing("e", code: "brand_new", label: "A new reason"),
        try listThing("f", code: "may_be_behind", label: "May be behind", notSure: true),
        try listThing("g", code: "exploited", label: "Used in real attacks"),
    ]
    let groups = wholeListGroups(things)
    #expect(groups.map(\.ids) == [["a", "d"], ["b", "g"], ["c", "f"], ["e"]])
    #expect(groups.map(\.title) == ["Critical flaw", "Used in real attacks", "Not sure", "A new reason"])
    #expect(groups[3].sign.code == "brand_new")
}

private func ignoredThing(_ id: String, when: String, byAgent: Bool = false) throws -> IgnoredThing {
    let json = """
        {"id": "\(id)", "place": "mac", "kind": "app", "name": "\(id)", "location": "/Applications/\(id).app",
         "when": "\(when)", "ignored_at": "2026-11-05T14:00:00Z", "by_agent": \(byAgent)}
        """
    let decoder = JSONDecoder()
    decoder.dateDecodingStrategy = .iso8601
    return try decoder.decode(IgnoredThing.self, from: Data(json.utf8))
}

private func pendingIgnore(_ id: String, when: String, _ state: PendingIgnore.State) -> PendingIgnore {
    PendingIgnore(
        thingID: id, name: id, when: when, kind: "app", location: "/Applications/\(id).app",
        pressedAt: Date(timeIntervalSince1970: 0), findingKeys: [], state: state)
}

// The ignored rows of a tab are the output's rows of that `when` and the
// pending entries that hide their thing; an entry that asks a thing back
// leaves it out, also when the output still lists it. With no tab the rows
// of every tab come most urgent tab first (ruling R549).
@Test func ignoredRowsOfATab() throws {
    let output = [
        try ignoredThing("low1", when: "later"), try ignoredThing("urgent1", when: "today", byAgent: true),
        try ignoredThing("high1", when: "this_week"), try ignoredThing("urgent2", when: "today"),
    ]
    let pending = [
        pendingIgnore("urgent3", when: "today", .toWrite), pendingIgnore("high2", when: "this_week", .written(at: Date())),
        pendingIgnore("urgent2", when: "today", .toRemove), pendingIgnore("gone", when: "today", .removed(at: Date())),
    ]
    let urgent = ignoredRows(output: output, pending: pending, tab: .urgent)
    #expect(urgent.map(\.id) == ["urgent1", "urgent3"])
    #expect(urgent.map(\.pending) == [false, true])
    #expect(urgent.map(\.byAgent) == [true, false])
    #expect(ignoredRows(output: output, pending: pending, tab: .low).map(\.id) == ["low1"])
    #expect(ignoredRows(output: output, pending: pending, tab: nil).map(\.id) == ["urgent1", "urgent3", "high1", "high2", "low1"])
}


// MARK: The Docker group

/// dockerFixture gives a presenter that shows the app's Docker fixture.
@MainActor
private func dockerFixture() throws -> Presenter {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    let presenter = Presenter()
    let output = try decodeScanOutput(Data(contentsOf: url))
    presenter.apply(.output(output), now: output.generated.addingTimeInterval(60))
    return presenter
}

/// dockerEntryJSON is the JSON of one Docker entry: its entry kind, its
/// commands as (folder, command) pairs, its steps and its effort code.
private func dockerEntryJSON(
    id: String, entry: String = "containers", commands: [(String, String)] = [], steps: [String] = [],
    effort: String = "pull", actionCommand: String? = nil, images: [String] = [], type: String = "rebuild_image"
) -> [String: Any] {
    [
        "id": id, "place": "mac", "kind": "docker_entry", "name": id, "location": "", "when": "today",
        "reason": ["code": "critical", "label": "Critical flaw"], "not_sure": false,
        "effort": ["code": effort, "label": effort],
        "action": [
            "type": type, "title": "Fix \(id)", "steps": steps,
            "command": actionCommand ?? commands.first?.1 ?? "",
        ],
        "flaws": 1, "critical": 1,
        "docker_entry": [
            "entry": entry, "images": images, "commands": commands.map { ["folder": $0.0, "command": $0.1] },
        ],
    ]
}

/// shownGroup gives the group that `sections` (the JSON keys of a Docker
/// group) makes, as the main view shows it with nothing pending.
private func shownGroup(_ sections: [String: Any]) throws -> ShownDockerGroup {
    let group = try JSONDecoder().decode(DockerGroup.self, from: JSONSerialization.data(withJSONObject: sections))
    return try #require(shownDockerGroup(group, hidden: [], now: Date()))
}

// The group view opens with the entry of its card open, the group's main
// entry (controller ruling on Task 5), also when that entry is not the first
// of the view's order, so "Details" on the card opens the entry it named;
// when a pending ignore hides the main entry, the next main entry opens.
@MainActor
@Test func theGroupOpensTheEntryOfItsCard() throws {
    let presenter = try dockerFixture()
    let shown = try #require(presenter.dockerGroup("docker"))
    #expect(shown.entries.first?.id != "docker|containers|web:1")
    #expect(DockerGroupView.shownOpen(.main, in: shown) == "docker|containers|web:1")
    let unused = try shownGroup(["unused": [dockerEntryJSON(id: "docker|unused", entry: "unused")]])
    #expect(DockerGroupView.shownOpen(.main, in: unused) == "docker|unused")
    let main = shown.main
    presenter.setPending([
        PendingIgnore(
            thingID: main.id, name: main.name, when: main.when, kind: main.kind, location: main.location,
            pressedAt: Date(timeIntervalSince1970: 0), findingKeys: main.findingKeys, state: .toWrite)
    ])
    let pending = try #require(presenter.dockerGroup("docker"))
    #expect(pending.main.id != main.id)
    #expect(DockerGroupView.shownOpen(.main, in: pending) == pending.main.id)
}

// One entry is open at a time. An entry that the person opened stays open,
// one that they closed stays closed, and an open entry that leaves the group
// (ignored or fixed) gives its place to the main entry.
@MainActor
@Test func anOpenEntryThatLeavesOpensTheMainEntry() throws {
    let shown = try #require(try dockerFixture().dockerGroup("docker"))
    let unused = "docker|unused"
    #expect(DockerGroupView.shownOpen(.entry(unused), in: shown) == unused)
    #expect(DockerGroupView.shownOpen(.none, in: shown) == nil)
    #expect(DockerGroupView.shownOpen(.entry("docker|containers|gone:1"), in: shown) == shown.main.id)
}


// A check from the group view whose entry is fixed or left the list takes
// its row away; its result shows at the top of the view, so the press is
// never answered by nothing. A result of an entry that still shows stays
// under that entry, and a check that still runs shows in its button.
@MainActor
@Test func aCheckWhoseEntryLeftShowsItsResultAtTheTop() throws {
    let shown = try #require(try dockerFixture().dockerGroup("docker"))
    let web = try #require(shown.entries.first { $0.id == "docker|containers|web:1" })
    let gone = try JSONDecoder().decode(
        Thing.self, from: JSONSerialization.data(withJSONObject: dockerEntryJSON(id: "docker|containers|gone:1")))
    let fixed = CheckState.done(.fixed, name: "gone:1", imagesLeft: nil)
    let left = CheckState.done(.leftList, name: "gone:1", imagesLeft: nil)
    #expect(DockerGroupView.lostResult(checked: gone, in: shown, state: fixed) == fixed)
    #expect(DockerGroupView.lostResult(checked: gone, in: shown, state: left) == left)
    #expect(DockerGroupView.lostResult(checked: gone, in: shown, state: .checking(name: "gone:1")) == nil)
    #expect(DockerGroupView.lostResult(checked: web, in: shown, state: fixed) == nil)
    #expect(DockerGroupView.lostResult(checked: nil, in: shown, state: fixed) == nil)
}

// A row says where its entry is on its second line (R697): a FROM line by
// its ref and Dockerfile, a container by its state, a package with no fix by
// its images, unused images by their names. A row never hides how much it
// holds: a long list of images names three and counts the rest.
@MainActor
@Test func eachRowSaysWhereItsEntryIs() throws {
    let shown = try #require(try dockerFixture().dockerGroup("docker"))
    let context = { (id: String) in dockerRowContext(of: id, in: shown) }
    #expect(context("docker|from|/tmp/flare-fixture/002/app/Dockerfile|1|worker|pull") == ["FROM worker:1", "Dockerfile"])
    #expect(
        context("docker|from|/tmp/flare-fixture/002/app/Dockerfile|build|node|tag")
            == ["FROM node:16-alpine", "Dockerfile", "Build stage, not shipped"])
    #expect(context("docker|containers|web:1") == ["api running, api-old stopped"])
    #expect(context("docker|compose|db:1") == ["Not running now"])
    #expect(context("docker|no_fix|Debian|glibc") == ["in db:1"])
    #expect(context("docker|unused") == ["old:1, spare:1"])
    let many = try shownGroup([
        "unused": [dockerEntryJSON(id: "docker|unused", entry: "unused", images: ["a:1", "b:1", "c:1", "d:1", "e:1"])]
    ])
    let line = try #require(dockerRowContext(of: "docker|unused", in: many).first)
    #expect(["a:1", "b:1", "c:1", "2"].allSatisfy(line.contains))
    #expect(!line.contains("d:1") && !line.contains("e:1"))
}

// The images that Flare cannot check are one row that counts them (R697;
// the words of one image are those of mockup 5.1). A FROM line of one image
// in two Dockerfiles is one image.
@Test func theNotCheckedRowCountsTheImages() throws {
    func group(_ lines: [(String, String)]) throws -> DockerGroup {
        let json = lines.map { ["dockerfile": $0.0, "ref": $0.1, "repo": "/r", "command": ""] }
        return try JSONDecoder().decode(
            DockerGroup.self, from: JSONSerialization.data(withJSONObject: ["not_checked": json]))
    }
    let one = try group([("/r/a/Dockerfile", "node:22"), ("/r/b/Dockerfile", "node:22")])
    #expect(notCheckedRowWords(one.notChecked) == "1 image that Flare cannot check")
    let two = try group([("/r/a/Dockerfile", "node:22"), ("/r/a/Dockerfile", "redis:7")])
    let words = notCheckedRowWords(two.notChecked)
    #expect(words.hasPrefix("2 ") && words != notCheckedRowWords(one.notChecked))
}

// The label of the card (spec 3.4): "Do this first" for the first Urgent
// thing, else the tab's name. The card of the Docker group says "Docker
// images" in place of the tab's name, after "Do this first" when it is the
// first Urgent thing (R697), because its title names one entry. The held
// card of a check from the group shows an entry and says the same.
@Test(arguments: [
    ("the first Urgent thing", UrgencyTab.urgent, 0, "app", "Do this first"),
    ("the second Urgent thing", .urgent, 1, "app", "Urgent"),
    ("the first High thing", .high, 0, "app", "High"),
    ("the Docker group in the High tab", .high, 0, "docker", "Docker images"),
    ("a stepped Urgent group", .urgent, 2, "docker", "Docker images"),
    ("the Docker group as the first Urgent thing", .urgent, 0, "docker", "Do this first · Docker images"),
    ("a held entry of the group", .urgent, 0, "docker_entry", "Do this first · Docker images"),
] as [(String, UrgencyTab, Int, String, String)])
func theCardLabelNamesTheDockerGroup(name: String, tab: UrgencyTab, index: Int, kind: String, want: String) throws {
    let card = try thing(kind: kind, name: "x", title: "y")
    #expect(cardLabel(tab: tab, index: index, isGroup: isDockerCard(card)) == want, "\(name)")
}

// The group is one row that opens the group view, and its Ignore would
// hide every entry at once; the engine refuses it (exit 64). So the card of
// the group has no Ignore button, and an entry or any other thing has one.
@Test(arguments: [("docker", false), ("docker_entry", true), ("app", true), ("repo", true)])
func theGroupCardHasNoIgnore(kind: String, want: Bool) throws {
    #expect(showsIgnore(try thing(kind: kind, name: "x", title: "y")) == want)
}

private func dockerCommand(folder: String, command: String) throws -> DockerCommand {
    let json = try JSONSerialization.data(withJSONObject: ["folder": folder, "command": command])
    return try JSONDecoder().decode(DockerCommand.self, from: json)
}

// A Compose command names bare file names, so it runs only in its folder
// (R562): Copy gives the cd line, and a command with no folder copies as it
// is. A control character in either part gives no Copy, because a terminal
// takes a pasted control character as a key (R291).
@Test(arguments: [
    ("/r/app", "docker compose up -d", "cd '/r/app' && docker compose up -d"),
    ("", "docker pull 'web:1'", "docker pull 'web:1'"),
    ("/r/it's", "docker compose up -d", "cd '/r/it'\\''s' && docker compose up -d"),
    ("/r/a\u{1B}pp", "docker compose up -d", nil),
    ("", "docker pull\u{1B}[201~", nil),
])
func aDockerCommandCopiesWithItsFolder(folder: String, command: String, want: String?) throws {
    #expect(dockerCopyText(try dockerCommand(folder: folder, command: command)) == want)
}

// The engine gives a FROM line whose image is not pulled once for each
// stage that names it; the view shows no stage, so "Flare cannot check
// these" lists the line once, as the Health page does.
@Test func aFromLineOfTwoStagesIsListedOnceInTheGroup() throws {
    let line = ["dockerfile": "/r/app/Dockerfile", "ref": "node:22", "repo": "/r/app", "command": "docker pull 'node:22'"]
    let other = ["dockerfile": "/r/app/Dockerfile", "ref": "redis:7", "repo": "/r/app", "command": "docker pull 'redis:7'"]
    let json = try JSONSerialization.data(withJSONObject: ["not_checked": [line, line, other]])
    let group = try JSONDecoder().decode(DockerGroup.self, from: json)
    #expect(group.keeping { _ in true }.notChecked.map(\.ref) == ["node:22", "redis:7"])
}

// R569: the sections of the group view, in order, each only when it has an
// entry; the line of Docker not running comes in place of the list of lines
// that Flare cannot check.
@MainActor
@Test func theGroupViewListsItsSectionsInTheOrderOfTheView() throws {
    let presenter = try dockerFixture()
    let shown = try #require(presenter.dockerGroup("docker"))
    #expect(
        dockerSections(shown.sections).map(\.title) == [
            "Dockerfiles", "Containers", "No fix yet", "Unused images", "Flare cannot check these",
        ])
    let off = try dockerFixtureOutput(dockerOff: true)
    let offGroup = try #require(off.things[0].docker)
    #expect(dockerSections(offGroup).last == .dockerOff)
    #expect(dockerSections(offGroup).last?.title == "Docker is not running")
    #expect(dockerSections(offGroup).contains(.notChecked) == false)
}

// The notes under an entry: a build stage, a Compose line that no container
// runs, its containers, and the other entries that use its images, named by
// their words and not by their IDs.
@MainActor
@Test func anEntryNamesWhatElseUsesItsImage() throws {
    let presenter = try dockerFixture()
    let shown = try #require(presenter.dockerGroup("docker"))
    let byID = Dictionary(uniqueKeysWithValues: shown.entries.map { ($0.id, $0) })
    let notes = { (id: String) in dockerEntryNotes(byID[id]!, among: shown.entries) }
    #expect(notes("docker|no_fix|Debian|glibc") == ["Also used by db:1"])
    #expect(notes("docker|compose|db:1") == ["Not running now"])
    #expect(notes("docker|containers|web:1") == ["api running, api-old stopped"])
    // With Docker off the states are those of the last scan that saw them.
    #expect(
        dockerEntryNotes(byID["docker|containers|web:1"]!, among: shown.entries, dockerOff: true)
            == ["api was running, api-old was stopped"])
    #expect(notes("docker|from|/tmp/flare-fixture/002/app/Dockerfile|build|node|tag") == ["Build stage, not shipped"])
}

/// dockerEntry is an entry thing with these steps and commands, each command
/// a (folder, command) pair.
private func dockerEntryThing(
    steps: [String], commands: [(String, String)], flawIDs: [String] = [], type: String = "rebuild_image"
) throws -> Thing {
    let fields: [String: Any] = [
        "id": "docker|containers|web:1", "place": "mac", "kind": "docker_entry", "name": "web:1",
        "location": "", "when": "today", "reason": ["code": "critical", "label": "Critical flaw"],
        "not_sure": false, "effort": ["code": "pull", "label": "Pull a new copy"],
        "action": ["type": type, "title": "Pull web:1", "steps": steps, "command": commands.first?.1 ?? ""],
        "flaws": 1, "critical": 1,
        "flaw_list": flawIDs.map {
            ["id": $0, "title": "A flaw", "level": "high", "exploited": false, "likely": false, "fixed": "",
             "url": "", "attack_url": "", "fixed_in": ""]
        },
        "docker_entry": ["entry": "containers", "commands": commands.map { ["folder": $0.0, "command": $0.1] }],
    ]
    return try JSONDecoder().decode(Thing.self, from: JSONSerialization.data(withJSONObject: fields))
}

// The group view draws the steps of an entry (the unused note, the advice
// of a package with no fix), but never a step that names a flaw or links.
// An advisory to read (`check_advisory`) has no visible step at all, because
// the engine's step names the advisory by its ID or its link, and the entry
// gets the one plain step dockerAdvisoryStep in its place (R544, spec 2).
@MainActor
@Test func theGroupViewDrawsTheStepsOfEachEntry() throws {
    let presenter = try dockerFixture()
    let shown = try #require(presenter.dockerGroup("docker"))
    let byID = Dictionary(uniqueKeysWithValues: shown.entries.map { ($0.id, $0) })
    #expect(visibleSteps(byID["docker|unused"]!) == ["If you still need one, pull a new copy: docker pull <ref>"])
    #expect(
        visibleSteps(byID["docker|no_fix|Debian|glibc"]!) == [
            "In db:1.", "Wait for a fix, or move these images to another base image.",
        ])
    let flawed = try dockerEntryThing(
        steps: ["Fix CVE-2026-1 now.", "Read https://example.com/a.", "Start it again."], commands: [],
        flawIDs: ["CVE-2026-1"])
    #expect(visibleSteps(flawed) == ["Start it again."])
    #expect(dockerEntrySteps(flawed) == ["Start it again."])
    let advisory = try dockerEntryThing(
        steps: ["Read the advisory GHSA-x2m4-9fq7-w3hv: it says which version fixes the flaw."], commands: [],
        type: "check_advisory")
    #expect(visibleSteps(advisory) == [])
    #expect(dockerEntrySteps(advisory) == [dockerAdvisoryStep])
}

// An entry that does not show is left out of "Also used by": its ID ends in
// "pull" or "tag" and is no name.
@MainActor
@Test func anEntryThatDoesNotShowIsLeftOutOfAlsoUsedBy() throws {
    let presenter = try dockerFixture()
    let shown = try #require(presenter.dockerGroup("docker"))
    let glibc = try #require(shown.entries.first { $0.id == "docker|no_fix|Debian|glibc" })
    #expect(dockerEntryNotes(glibc, among: shown.entries.filter { $0.id != "docker|compose|db:1" }) == [])
}

// Every detail view with no repo fix plan shows the generic "Copy prompt"
// under its fix, a repo from an older engine too (ruling R666). A repo with a
// plan has its own prompt under the title, and the Docker group has its own
// view, so neither gets a second one. An app, macOS and Safari get none,
// because the person does their update in the app or in Software Update, with
// no step for an agent (R736). An ID with a control character gives no
// button, and the prompt is nil exactly when the button does not show.
@Test(arguments: [
    ("an app", "app", false),
    ("macOS", "macos", false),
    ("Safari", "safari", false),
    ("Homebrew", "homebrew", true),
    ("a runtime", "runtime", true),
    ("an extension", "extension", true),
    ("an image", "image", true),
    ("a repo with no plan", "repo with no plan", true),
    ("a Docker entry", "docker_entry", true),
    ("a repo with a plan", "repo", false),
    ("the Docker group", "docker", false),
    ("a repo path with a control character", "bad repo", false),
])
func everyThingButAPlanTheGroupAndAnUpdateInAnAppCopiesTheFixPrompt(
    name: String, which: String, want: Bool
) throws {
    let thing: Thing
    switch which {
    case "app": thing = try cardThing(steps: ["Open web."], command: "brew upgrade --cask 'web'")
    case "macos", "safari", "homebrew", "runtime", "extension", "image": thing = try openThing(kind: which)
    case "repo with no plan": thing = try repoThing(plan: false)
    case "docker_entry": thing = try dockerEntryThing(steps: [], commands: [("", "docker pull 'web:1'")])
    case "repo": thing = try repoThing()
    case "docker": thing = try repoThing(kind: "docker", plan: false)
    default: thing = try repoThing(plan: false, id: #"repo|/r/w\u001b[201~eb"#)
    }
    #expect(copiesFixPrompt(thing) == want, "\(name)")
    #expect((fixPrompt(for: thing) != nil) == want, "\(name)")
}

/// fixPromptRepo is a repo with no plan, from an older engine, whose main
/// action has a command with an escape character and whose other action has
/// a plain command.
private func fixPromptRepo() throws -> Thing {
    func action(_ title: String, _ command: String) -> [String: Any] {
        ["type": "bump_dependency", "title": title, "steps": ["Run the tests."], "command": command]
    }
    let main = action("Update the dependencies of web", "npm install \u{1B}[201~'x'")
    let fields: [String: Any] = [
        "id": "repo|/r/web", "place": "code", "kind": "repo", "name": "web", "location": "/r/web", "when": "today",
        "reason": ["code": "critical", "label": "Critical flaw"], "not_sure": false,
        "effort": ["code": "code_change", "label": "Code change"], "action": main,
        "actions": [main, action("Update lodash", "npm install 'lodash@4.17.21'")], "flaws": 1, "critical": 1,
    ]
    return try JSONDecoder().decode(Thing.self, from: JSONSerialization.data(withJSONObject: fields))
}

// The prompt holds the actions that the view shows, with the text of each
// Copy button: a repo with no plan gives its other actions too, a command
// with no Copy button (R291) gives no line but keeps its steps, and a Docker
// entry gives the copy line of each command, with its folder, before its
// steps (R562), and not the command of its action a second time.
@Test func theFixPromptHoldsTheActionsThatTheViewShows() throws {
    #expect(
        fixPromptActions(of: try fixPromptRepo()) == [
            FixPromptAction(title: "Update the dependencies of web", steps: ["Run the tests."], runs: []),
            FixPromptAction(title: "Update lodash", steps: ["Run the tests."], runs: ["npm install 'lodash@4.17.21'"]),
        ])
    let entry = try dockerEntryThing(
        steps: ["Start it again."], commands: [("", "docker pull 'web:1'"), ("/r/app", "docker compose up -d")])
    #expect(
        fixPromptActions(of: entry) == [
            FixPromptAction(
                title: "Pull web:1", steps: ["Start it again."],
                runs: ["docker pull 'web:1'", "cd '/r/app' && docker compose up -d"], runsFirst: true),
        ])
    // An app gives only its main action, whatever else the engine lists.
    let app = try cardThing(steps: ["Open web."], command: "brew upgrade --cask 'web'")
    #expect(
        fixPromptActions(of: app) == [
            FixPromptAction(title: "Fix web", steps: ["Open web."], runs: ["brew upgrade --cask 'web'"]),
        ])
}

// The card gives the prompt that the detail view of its thing gives (owner,
// 2026-11-12): the repo plan prompt for a repo with a plan, the generic one
// for every other thing, and none for the Docker group or an app (R736). The
// button shows exactly when there is a prompt to copy.
@Test(arguments: [
    ("an app", "app", nil),
    ("a Docker entry", "docker_entry", "flare_update"),
    ("a repo with a plan", "repo", "flare_repo_plan"),
    ("a repo with no plan", "repo with no plan", "flare_update"),
    ("the Docker group", "docker", nil),
    ("a repo path with a control character", "bad repo", nil),
] as [(String, String, String?)])
func theCardCopiesThePromptOfItsDetailView(name: String, which: String, tool: String?) throws {
    let thing: Thing
    switch which {
    case "app": thing = try cardThing(steps: ["Open web."], command: "brew upgrade --cask 'web'")
    case "docker_entry": thing = try dockerEntryThing(steps: [], commands: [("", "docker pull 'web:1'")])
    case "repo": thing = try repoThing()
    case "repo with no plan": thing = try repoThing(plan: false)
    case "docker": thing = try repoThing(kind: "docker", plan: false)
    default: thing = try repoThing(id: #"repo|/r/w\u001b[201~eb"#)
    }
    let prompt = cardPrompt(for: thing)
    #expect(cardCopiesPrompt(thing) == (tool != nil), "\(name)")
    #expect((prompt != nil) == (tool != nil), "\(name)")
    if let tool {
        #expect(prompt?.contains(tool) == true, "\(name)")
    }
}

/// openThing is a thing of `kind` at `location` with the effort `effort`,
/// for the rule of the card's open button. The app path is one that no Mac
/// has; the tests give `exists`.
private func openThing(kind: String, location: String = "", effort: String = "update") throws -> Thing {
    let fields: [String: Any] = [
        "id": "\(kind)|x", "place": "mac", "kind": kind, "name": "Example Thing", "location": location,
        "when": "today", "reason": ["code": "critical", "label": "Critical flaw"], "not_sure": false,
        "effort": ["code": effort, "label": "words"], "action": ["type": "x", "title": "Fix it", "steps": ["Do it."]],
        "flaws": 1, "critical": 1,
    ]
    return try JSONDecoder().decode(Thing.self, from: JSONSerialization.data(withJSONObject: fields))
}

// The card of an app, macOS and Safari opens the place of the update in
// place of "Copy prompt", because the person does that update in the app or
// in Software Update (R736). Its words never name the app, and its tooltip
// does. An app from the App Store opens the App Store, where its update is
// (R737). An app whose bundle is gone has no button at that end. A repo
// with a prompt gets "Open in Claude" when Claude Desktop is installed
// (R750), and only a repo whose path a link can open; a Homebrew tool, a
// runtime (R760), an extension, an image and a Docker entry (R787) get it
// too, in the agent folder of Flare, and so does the Docker group, through
// the main entry whose prompt it copies (R787). With no Claude Desktop each
// keeps "Copy prompt". The Docker group with no main entry has no prompt,
// so it has no button, with Claude Desktop too.
@Test(arguments: [
    ("an app", "app", true, CardEndButton.open(.openApp, .app(
        label: "Open Example Thing", url: URL(fileURLWithPath: "/Applications/Example Thing.app", isDirectory: true)))),
    ("an app that waits for a relaunch", "relaunch", true, .open(.switchToApp, .app(
        label: "Switch to Example Thing",
        url: URL(fileURLWithPath: "/Applications/Example Thing.app", isDirectory: true)))),
    ("an app from the App Store", "app_store", true, .open(.openAppStore, .appStore(
        label: "Open Example Thing in the App Store", path: "/Applications/Example Thing.app"))),
    ("an app whose bundle is gone", "app", false, CardEndButton.none),
    ("macOS", "macos", false, .open(.openSettings, .softwareUpdate)),
    ("Safari", "safari", false, .open(.openSettings, .softwareUpdate)),
    ("Homebrew", "homebrew", true, .copyPrompt),
    ("a runtime", "runtime", true, .copyPrompt),
    ("an extension", "extension", true, .copyPrompt),
    ("an image", "image", true, .copyPrompt),
    ("a Docker entry", "docker_entry", true, .copyPrompt),
    ("a repo with no plan", "repo with no plan", true, .copyPrompt),
    ("a repo with a plan", "repo", true, .copyPrompt),
    ("the Docker group", "docker", true, .copyPrompt),
    ("a repo with a plan and Claude Desktop", "repo+claude", true, .openInClaude(claude, .repo)),
    ("a repo with no plan and Claude Desktop", "repo with no plan+claude", true, .openInClaude(claude, .repo)),
    ("a repo path that is not absolute and Claude Desktop", "relative repo+claude", true, .copyPrompt),
    ("Homebrew and Claude Desktop", "homebrew+claude", true, .openInClaude(claude, .agentFolder)),
    ("a runtime and Claude Desktop", "runtime+claude", true, .openInClaude(claude, .agentFolder)),
    ("an extension and Claude Desktop", "extension+claude", true, .openInClaude(claude, .agentFolder)),
    ("an image and Claude Desktop", "image+claude", true, .openInClaude(claude, .agentFolder)),
    ("a Docker entry and Claude Desktop", "docker_entry+claude", true, .openInClaude(claude, .agentFolder)),
    ("the Docker group and Claude Desktop", "docker+claude", true, .openInClaude(claude, .agentFolder)),
    ("the Docker group with no main entry and Claude Desktop", "lone docker+claude", true, CardEndButton.none),
    ("an app and Claude Desktop", "app+claude", true, .open(.openApp, .app(
        label: "Open Example Thing", url: URL(fileURLWithPath: "/Applications/Example Thing.app", isDirectory: true)))),
    ("macOS and Claude Desktop", "macos+claude", false, .open(.openSettings, .softwareUpdate)),
] as [(String, String, Bool, CardEndButton)])
func theCardOpensTheAppInPlaceOfThePrompt(name: String, row: String, exists: Bool, want: CardEndButton) throws {
    let withClaude = row.hasSuffix("+claude")
    let which = withClaude ? String(row.dropLast("+claude".count)) : row
    let app = "/Applications/Example Thing.app"
    let thing: Thing
    var main: Thing?
    switch which {
    case "app": thing = try openThing(kind: "app", location: app)
    case "relaunch": thing = try openThing(kind: "app", location: app, effort: "relaunch")
    case "app_store": thing = try openThing(kind: "app", location: app, effort: "app_store")
    case "repo": thing = try repoThing()
    case "repo with no plan": thing = try repoThing(plan: false)
    case "relative repo": thing = try repoThing(id: "repo|r/web", location: "r/web")
    case "docker_entry": thing = try dockerEntryThing(steps: [], commands: [("", "docker pull 'web:1'")])
    case "docker":
        thing = try repoThing(kind: "docker", plan: false)
        main = try repoThing(kind: "docker_entry", plan: false, id: "docker|image|web")
    case "lone docker": thing = try repoThing(kind: "docker", plan: false)
    default: thing = try openThing(kind: which, location: which == "safari" ? "/Applications/Safari.app" : "")
    }
    let button = cardEndButton(
        for: thing, prompt: cardPromptThing(thing, groupMain: main), exists: { _ in exists },
        claude: withClaude ? claude : nil, home: home)
    #expect(button == want, "\(name)")
    // The words of the button are the same for every app, so the tooltip
    // and the VoiceOver label name what the press opens.
    switch button {
    case .open(_, .app):
        #expect(button.help?.contains("Example Thing") == true, "\(name)")
        #expect(button.spokenLabel?.contains("Example Thing") == true, "\(name)")
    case .open(_, .appStore(let label, _)):
        // The tooltip and VoiceOver say the label of the detail view's
        // button, never the one of Software Update.
        #expect(button.help == label, "\(name)")
        #expect(button.spokenLabel == label, "\(name)")
    case .open(_, .softwareUpdate):
        #expect(button.spokenLabel?.contains("Software Update") == true, "\(name)")
    case .openInClaude(_, let place):
        // "Claude" alone does not say that Claude Code opens. The tooltip
        // says where: the repo, or the empty Flare folder of every other
        // kind, which has no project folder to start in (R760, R787).
        #expect(button.spokenLabel?.contains("Claude Code") == true, "\(name)")
        #expect(button.help?.contains(place == .repo ? "repo" : "Flare folder") == true, "\(name)")
        #expect(button.spokenLabel?.contains("repo") == (place == .repo), "\(name)")
    default:
        #expect(button.spokenLabel == nil, "\(name)")
    }
}

// The card of the Docker group says the words of its main entry, so its
// "Copy prompt" copies the prompt of that entry (owner, 2026-11-17); with no
// main entry the group has no prompt. Every other card keeps its own thing.
@Test func theDockerGroupCardCopiesThePromptOfItsMainEntry() throws {
    let group = try repoThing(kind: "docker", plan: false)
    let entry = try repoThing(kind: "docker_entry", plan: false, id: "docker|image|web")
    let app = try cardThing(steps: ["Open web."], command: "brew upgrade --cask 'web'")
    #expect(cardPromptThing(group, groupMain: entry).id == entry.id)
    #expect(cardPrompt(for: cardPromptThing(group, groupMain: entry))?.contains(entry.id) == true)
    #expect(cardPromptThing(group, groupMain: nil).id == group.id)
    #expect(cardPrompt(for: cardPromptThing(group, groupMain: nil)) == nil)
    #expect(cardPromptThing(app, groupMain: entry).id == app.id)
}

// A disabled button is dimmed, except one that shows progress (the turning
// arrow of "Scan now" or "Check again"): it is disabled for the pointer and
// VoiceOver but stays fully readable (R691).
@MainActor
@Test func aDisabledButtonDimsUnlessItShowsProgress() {
    let dimmed = FlareButtonStyle.opacity(isEnabled: false, isPressed: false, dimsWhenDisabled: true)
    let progress = FlareButtonStyle.opacity(isEnabled: false, isPressed: false, dimsWhenDisabled: false)
    let normal = FlareButtonStyle.opacity(isEnabled: true, isPressed: false, dimsWhenDisabled: true)
    let pressed = FlareButtonStyle.opacity(isEnabled: true, isPressed: true, dimsWhenDisabled: true)
    #expect(dimmed < normal)
    #expect(progress == normal)
    #expect(pressed < normal)
}

// Every look of button shows a fill of its own under the pointer and while
// it is pressed, and a disabled button keeps its fill at rest, so the pointer
// never offers a click that does nothing (R733).
@Test(arguments: [HoverLook.main, .neutral, .plain, .row])
func aButtonLightsUnderThePointerOnlyWhenEnabled(look: HoverLook) {
    let rest = ButtonFill.of(look, hovered: false, pressed: false, enabled: true)
    #expect(ButtonFill.of(look, hovered: true, pressed: false, enabled: true) != rest, "hovered")
    #expect(ButtonFill.of(look, hovered: false, pressed: true, enabled: true) != rest, "pressed")
    #expect(ButtonFill.of(look, hovered: true, pressed: false, enabled: false) == rest, "disabled and hovered")
    #expect(ButtonFill.of(look, hovered: true, pressed: true, enabled: false) == rest, "disabled and pressed")
}

// The progress line of the Urgent tab shows only with news: a thing fixed or
// ignored today. "0 of 2 fixed" with nothing ignored says nothing new
// (proposal 5.2).
@Test(arguments: [
    ("0 fixed and 0 ignored", 0, 0, false),
    ("1 fixed", 1, 0, true),
    ("1 ignored today", 0, 1, true),
])
func theProgressLineShowsOnlyWithNews(row: String, fixed: Int, ignored: Int, want: Bool) {
    let progress = UrgentProgress(fixed: fixed, total: 2 + fixed, ignoredToday: ignored)
    #expect(showsProgress(progress) == want, "\(row)")
}

// The quiet row "Flare checks no code yet." shows only where the main view
// lists results, and only after a read of the settings that worked found no
// folder (welcome design, section 8). Before a read the list is unknown, so
// the row must not say that Flare checks no code.
@Test(arguments: [
    (Screen.State.allClear, true, [String](), true),
    (.things, true, [], true),
    (.things, true, ["/dev"], false),
    (.things, false, [], false),
    (.firstScan, true, [], false),
    (.needsUpdate, true, [], false),
])
func theNoCodeRowShowsOnlyAfterAReadFoundNoFolder(state: Screen.State, read: Bool, folders: [String], want: Bool) {
    #expect(showsNoCodeRow(state: state, hasRead: read, folders: folders) == want)
}

// The all clear block says "up to date" for code only while Flare checks
// code: with no code folder the quiet row under it says that Flare checks
// no code, so the block speaks of the Mac only (welcome design, section 8,
// R746). With ignored things it never says "up to date" (R549). The
// sentences are the block's contract, as spec 8 words them.
@Test(arguments: [
    ("folders, nothing ignored", 0, false, "Nothing to do",
     "Your Mac and code are up to date as far as Flare can see." as String?),
    ("no folder, nothing ignored", 0, true, "Nothing to do on your Mac",
     "Your Mac is up to date as far as Flare can see."),
    ("folders, some ignored", 2, false, "Nothing to fix", nil),
    ("no folder, some ignored", 2, true, "Nothing to fix", nil),
] as [(String, Int, Bool, String, String?)])
func theAllClearWordsSpeakOfCodeOnlyWhileFlareChecksCode(
    row: String, ignored: Int, noCodeFolders: Bool, title: String, line: String?
) {
    let words = allClearWords(ignoredCount: ignored, noCodeFolders: noCodeFolders)
    #expect(words.title == title, "\(row)")
    #expect(words.line == line, "\(row)")
}
