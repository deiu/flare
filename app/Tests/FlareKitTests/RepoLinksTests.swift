import Foundation
import Testing

@testable import FlareKit

// What the buttons of a repo and "Open in Claude" on the card act on
// (rulings R732, R750, R760 and R787).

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

// The pane reads the editor list of a place of a repo once while the panel
// shows (Task 8): with the keys up and down a person passes many repos, and
// each read asks Launch Services and Spotlight on the main thread. A pick of
// an editor and an open of the panel read it again, because the pick leads
// every list and an editor can come or go while the panel is closed. The
// count of reads is the rule here.
@Test func theEditorListOfAPlaceIsReadOnceUntilAPick() {
    var lists = EditorLists()
    var reads: [String] = []
    func read(_ folder: String, _ repo: String) -> [EditorApp] {
        reads.append(folder)
        return folder == "/r/web" ? [cursor, zed] : [zed]
    }
    #expect(lists.editors(folder: "/r/web", repo: "/r/web", read: read) == [cursor, zed])
    // The selection moves to another repo and back.
    #expect(lists.editors(folder: "/r/api", repo: "/r/api", read: read) == [zed])
    #expect(lists.editors(folder: "/r/web", repo: "/r/web", read: read) == [cursor, zed])
    #expect(reads == ["/r/web", "/r/api"])
    // Another folder of the same repo is another place.
    _ = lists.editors(folder: "/r/web/docs", repo: "/r/web", read: read)
    #expect(reads.count == 3)
    // A pick, or an open of the panel, clears every list.
    lists.clear()
    _ = lists.editors(folder: "/r/web", repo: "/r/web", read: read)
    _ = lists.editors(folder: "/r/api", repo: "/r/api", read: read)
    #expect(reads == ["/r/web", "/r/api", "/r/web/docs", "/r/web", "/r/api"])
}
