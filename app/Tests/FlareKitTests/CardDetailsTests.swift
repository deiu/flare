import Foundation
import Testing

@testable import FlareKit

// The details block of the card (owner, 2026-11-19, ruling R749): the count
// chips and at most two fix lines, then one line that counts the rest. A
// repo plan gives its packages once each, the most urgent first; any other
// thing gives the titles of its other actions, never one that names a flaw
// or holds a link (spec 2); the Docker group gives the details of its main
// entry and counts its other entries.

/// pkg is one package of a plan step as the engine writes it.
private func pkg(
    _ name: String, _ from: String, _ to: String, tier: String = "", dev: Bool = false, malicious: Bool = false
) -> [String: Any] {
    ["name": name, "from": from, "to": to, "tier": tier, "dev": dev, "malicious": malicious]
}

/// planRepo is a repo whose plan is these folders, each a list of steps of
/// a kind and its packages.
private func planRepo(_ folders: [[(kind: String, packages: [[String: Any]])]]) throws -> Thing {
    let plan: [[String: Any]] = folders.enumerated().map { index, steps in
        ["folder": "/r/web/\(index)", "relative": "\(index)", "tool": "npm",
         "steps": steps.map { ["kind": $0.kind, "title": "Step", "commands": ["npm update"], "packages": $0.packages] }]
    }
    return try thing(kind: "repo", title: "Update the dependencies of web", plan: plan)
}

/// thing is a thing of `kind` whose main action has `title` and whose other
/// actions are `others` as (type, title) pairs, with these flaw IDs.
private func thing(
    kind: String, title: String, type: String = "update_app", others: [(String, String)] = [],
    plan: [[String: Any]]? = nil, flawIDs: [String] = []
) throws -> Thing {
    let main: [String: Any] = ["type": type, "title": title, "command": "", "steps": []]
    var fields: [String: Any] = [
        "id": "x", "place": kind == "repo" ? "code" : "mac", "kind": kind, "name": "web", "location": "/r/web",
        "when": "today", "reason": ["code": "critical", "label": "Critical flaw"], "not_sure": false,
        "effort": ["code": "update", "label": "Update"], "action": main,
        "actions": [main] + others.map { ["type": $0.0, "title": $0.1, "command": "", "steps": []] },
        "flaws": 3, "critical": 1,
        "counts": ["exploited": 1, "likely": 0, "critical": 1, "high": 1, "medium": 0, "low": 0, "unknown": 0],
        "flaw_list": flawIDs.map {
            ["id": $0, "title": "A flaw", "level": "high", "exploited": false, "likely": false, "fixed": "",
             "url": "", "attack_url": "", "fixed_in": ""]
        },
    ]
    if let plan { fields["plan"] = plan }
    return try JSONDecoder().decode(Thing.self, from: JSONSerialization.data(withJSONObject: fields))
}

/// CardDetailsRow is one row of a details rule.
struct CardDetailsRow: Sendable, CustomTestStringConvertible {
    let name: String
    let thing: @Sendable () throws -> Thing
    let want: [CardDetail]
    var testDescription: String { name }
}

// A repo plan gives one line per package, from the fields of the plan: the
// most urgent tier first (the order of tierRank in internal/things), then
// the order of the plan, at most two, then "+N more" over the packages that
// are left. A package counts once by its name and installed version, also
// when it is in an update and a major step (R608) or in several folders;
// it is dev only when every place says so. The Go version of a go.mod is
// named "Go" (R651).
@Test(arguments: [
    CardDetailsRow(
        name: "the most urgent tier comes first and the rest is counted",
        thing: {
            try planRepo([[
                ("update", [pkg("a", "1.0.0", "1.0.1", tier: "list"), pkg("b", "2.0.0", "2.0.1", tier: "top")]),
                ("refresh", [pkg("c", "3.0.0", "3.0.2", tier: "notify"), pkg("d", "4.0.0", "4.1.0")]),
            ]])
        },
        want: [.package(name: "c", from: "3.0.0", to: "3.0.2", malicious: false, dev: false),
               .package(name: "b", from: "2.0.0", to: "2.0.1", malicious: false, dev: false),
               .more(2, of: .packages)]),
    CardDetailsRow(
        name: "equal tiers keep the order of the plan",
        thing: {
            try planRepo([[("update", [pkg("z", "1.0.0", "1.0.1", tier: "top"), pkg("a", "1.0.0", "1.0.1", tier: "top")])]])
        },
        want: [.package(name: "z", from: "1.0.0", to: "1.0.1", malicious: false, dev: false),
               .package(name: "a", from: "1.0.0", to: "1.0.1", malicious: false, dev: false)]),
    CardDetailsRow(
        name: "a package in an update and a major step is one line",
        thing: {
            try planRepo([[
                ("update", [pkg("lodash", "4.17.20", "4.17.21", tier: "top")]),
                ("major", [pkg("lodash", "4.17.20", "5.0.1", tier: "top")]),
            ]])
        },
        want: [.package(name: "lodash", from: "4.17.20", to: "4.17.21", malicious: false, dev: false)]),
    CardDetailsRow(
        name: "the step of the more urgent tier gives the line",
        thing: {
            try planRepo([[
                ("update", [pkg("lodash", "4.17.20", "4.17.21", tier: "list")]),
                ("major", [pkg("lodash", "4.17.20", "5.0.1", tier: "notify")]),
            ]])
        },
        want: [.package(name: "lodash", from: "4.17.20", to: "5.0.1", malicious: false, dev: false)]),
    CardDetailsRow(
        name: "a package in two folders is one line, dev only when both say so",
        thing: {
            try planRepo([
                [("update", [pkg("a", "1.0.0", "1.0.1", dev: true), pkg("b", "1.0.0", "1.0.1", dev: true)])],
                [("update", [pkg("a", "1.0.0", "1.0.1", dev: false), pkg("b", "1.0.0", "1.0.1", dev: true)])],
            ])
        },
        want: [.package(name: "a", from: "1.0.0", to: "1.0.1", malicious: false, dev: false),
               .package(name: "b", from: "1.0.0", to: "1.0.1", malicious: false, dev: true)]),
    CardDetailsRow(
        name: "two installed versions of one name are two lines",
        thing: { try planRepo([[("update", [pkg("a", "1.0.0", "1.0.1"), pkg("a", "2.0.0", "2.0.1")])]]) },
        want: [.package(name: "a", from: "1.0.0", to: "1.0.1", malicious: false, dev: false),
               .package(name: "a", from: "2.0.0", to: "2.0.1", malicious: false, dev: false)]),
    CardDetailsRow(
        name: "the Go version of a go.mod is named Go",
        thing: {
            try planRepo([[
                ("update", [pkg("golang.org/x/net", "0.1.0", "0.38.0", tier: "list")]),
                ("other", [pkg("stdlib", "1.25.0", "1.26.11", tier: "notify")]),
            ]])
        },
        want: [.package(name: "Go", from: "1.25.0", to: "1.26.11", malicious: false, dev: false),
               .package(name: "golang.org/x/net", from: "0.1.0", to: "0.38.0", malicious: false, dev: false)]),
    CardDetailsRow(
        name: "a malicious package keeps its mark",
        thing: { try planRepo([[("remove", [pkg("evil-pkg", "1.0.0", "", tier: "notify", malicious: true)])]]) },
        want: [.package(name: "evil-pkg", from: "1.0.0", to: "", malicious: true, dev: false)]),
])
func aRepoCardShowsEachPackageOnce(row: CardDetailsRow) throws {
    #expect(cardDetails(try row.thing()).lines == row.want)
}

// A thing with no plan gives the titles of its actions that the card title
// does not already say: none for a thing with one action, whose title is the
// card title, and the own title of a repo of an older engine, whose card
// title is its name. A title that names a flaw of the thing or holds a link,
// and the title of an advisory to read, do not show (spec 2), but count in
// the line of the rest, so the card never hides that Details has more.
@Test(arguments: [
    CardDetailsRow(
        name: "one action gives no line", thing: { try thing(kind: "runtime", title: "Update node to 20.11.1") },
        want: []),
    CardDetailsRow(
        name: "another action gives its title",
        thing: {
            try thing(kind: "runtime", title: "Update node to 16.20.2", others: [("update_app", "Update node to 22.9.0")])
        },
        want: [.fix("Update node to 22.9.0")]),
    CardDetailsRow(
        name: "an action with the card title is not repeated",
        thing: {
            try thing(
                kind: "homebrew", title: "Upgrade Homebrew packages",
                others: [("brew_upgrade", "Upgrade Homebrew packages"), ("brew_upgrade", "Upgrade node to 20.12.2")])
        },
        want: [.fix("Upgrade node to 20.12.2")]),
    CardDetailsRow(
        name: "a repo with no plan shows its own title",
        thing: { try thing(kind: "repo", title: "Update lodash to 4.17.21", type: "bump_dependency") },
        want: [.fix("Update lodash to 4.17.21")]),
    CardDetailsRow(
        name: "a flaw ID, a link and an advisory are left out and counted",
        thing: {
            try thing(
                kind: "extension", title: "Update web",
                others: [("update_app", "Fix CVE-2026-0001 in web"), ("update_app", "Read https://example.com/a"),
                         ("check_advisory", "Check the advisory of web"), ("update_app", "Update web to 2.0.0")],
                flawIDs: ["CVE-2026-0001"])
        },
        want: [.fix("Update web to 2.0.0"), .more(3, of: .fixes)]),
    CardDetailsRow(
        name: "more than two titles show two and count the rest",
        thing: {
            try thing(
                kind: "homebrew", title: "Upgrade Homebrew packages",
                others: [("brew_upgrade", "Upgrade a to 1"), ("brew_upgrade", "Upgrade b to 2"), ("brew_upgrade", "Upgrade c to 3")])
        },
        want: [.fix("Upgrade a to 1"), .fix("Upgrade b to 2"), .more(1, of: .fixes)]),
])
func aCardWithNoPlanShowsItsOtherFixes(row: CardDetailsRow) throws {
    #expect(cardDetails(try row.thing()).lines == row.want)
}

// The chips of the card are those of the detail view with the total, so
// the card says how many flaws there are and how bad they are (R696).
@Test func theCardChipsHoldTheTotal() throws {
    let node = try thing(kind: "runtime", title: "Update node to 20.11.1")
    #expect(cardDetails(node).chips == countChips(node, lower: false))
    #expect(cardDetails(node).chips.first?.words.contains("3") == true)
}

// The card of the Docker group says the details of its main entry, as it
// says its words (R571), and counts the other entries that show. When the
// person ignored the main entry, the next one gives the details. An entry
// that a check holds on the card has no group, so it counts no entries.
@MainActor
@Test func theGroupCardShowsItsMainEntry() throws {
    let presenter = Presenter()
    let output = try dockerFixtureOutput()
    presenter.apply(.output(output), now: output.generated.addingTimeInterval(60))
    let group = try #require(presenter.thing("docker"))
    let shown = try #require(presenter.dockerGroup("docker"))
    #expect(shown.entries.count > 1)
    let details = cardDetails(group, group: shown)
    #expect(details.chips == countChips(shown.main, lower: false))
    #expect(details.lines == cardDetails(shown.main).lines + [.otherEntries(shown.entries.count - 1)])

    let first = shown.main
    presenter.setPending([
        PendingIgnore(
            thingID: first.id, name: first.name, when: first.when, kind: first.kind, location: first.location,
            pressedAt: Date(timeIntervalSince1970: 0), findingKeys: first.findingKeys, state: .toWrite)
    ])
    let next = try #require(presenter.dockerGroup("docker"))
    #expect(next.main.id != first.id)
    #expect(cardDetails(group, group: next).chips == countChips(next.main, lower: false))

    #expect(!cardDetails(first).lines.contains { if case .otherEntries = $0 { true } else { false } })
}

// The versions of a package line. A version that the engine left empty
// gives a line with no dangling arrow or dot, and an empty fix of a package
// that is not malicious makes no claim about a fix, because the plan does
// not tell an unknown fix from no fix (R450).
@Test(arguments: [
    ("a fix", "4.17.20", "4.17.21", false, "4.17.20 \u{2192} 4.17.21"),
    ("no fix or an unknown fix", "1.0.0", "", false, "1.0.0"),
    ("malicious", "1.0.1", "", true, "1.0.1 · remove"),
    ("no installed version", "", "2.0.0", false, "\u{2192} 2.0.0"),
    ("no version at all", "", "", false, ""),
    ("malicious with no version", "", "", true, "remove"),
])
func aPackageLineSaysItsVersions(name: String, from: String, to: String, malicious: Bool, want: String) {
    #expect(cardVersionWords(from: from, to: to, malicious: malicious) == want, "\(name)")
}
