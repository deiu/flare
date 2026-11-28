import Foundation
import Testing

@testable import FlareKit

// What the detail view shows of the fix of a thing, and what its generic
// "Copy prompt" copies (ruling R666).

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

// Only a repo with a plan shows the plan in place of its action block; a repo
// from an older engine keeps its actions, and a plan field on another kind is
// not shown (repo fix plan design, section 4.0).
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
    #expect(showsPlan(thing) == want, "\(name)")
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
    #expect(actionCopyText(action) == want, "\(name)")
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
