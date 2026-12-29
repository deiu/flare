import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// Render tests for the Advisories UX in both dark and light schemes at the
// panel size, covering:
// 1. The grouped Advisories list and neutral detail pane without action prompts.
// 2. All clear with advisories remaining ("Nothing to fix right now", count,
//    "View advisories", flare instead of shield art, quiet Advisories link).
// 3. Updates list with quiet Advisories & Ignored links and a mixed repo pane
//    linking quietly to its advisories.
// 4. Search open inside the Advisories list.

private func renderAdvisoryOutput(
    things: [[String: Any]], advisories: [[String: Any]], ignored: [[String: Any]] = []
) throws -> ScanOutput {
    let body: [String: Any] = [
        "schema": 4,
        "generated": "2026-11-28T09:39:00Z",
        "area_scans": [
            "mac": "2026-11-28T09:39:00Z",
            "code": "2026-11-28T09:39:00Z",
            "docker": "2026-11-28T09:39:00Z",
        ],
        "things": things,
        "advisories": advisories,
        "ignored": ignored,
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

/// advisoryFlaw builds one flaw of an advisory item, with its engine reason.
private func advisoryFlaw(
    id: String, title: String, level: String, url: String, reason: String, confirmed: Bool? = nil
) -> [String: Any] {
    var item: [String: Any] = [
        "flaw": ["id": id, "title": title, "level": level, "url": url],
        "reason": reason,
    ]
    if let confirmed { item["confirmed"] = confirmed }
    return item
}

func sampleAdvisories() -> [[String: Any]] {
    [
        [
            // One item for the repo, with each flaw of its packages.
            "key": "repo|/Users/example/dev/atlas-web",
            "thing_id": "repo|/Users/example/dev/atlas-web",
            "area": "code",
            "name": "atlas-web",
            "version": "",
            "location": "/Users/example/dev/atlas-web",
            "context": "",
            "flaws": [
                advisoryFlaw(
                    id: "CVE-2026-4102", title: "Improper path normalisation in path-router middleware",
                    level: "high", url: "https://example.com/advisories/CVE-2026-4102",
                    reason: "The advisory doesn’t say which versions are affected."),
                advisoryFlaw(
                    id: "GHSA-9911-2233", title: "Unbounded alias expansion when parsing untrusted YAML",
                    level: "medium", url: "https://example.com/advisories/GHSA-9911-2233",
                    reason: "The advisory gives conflicting version ranges."),
            ],
        ],
        [
            "key": "adv|maple-cli|CVE-2026-5020",
            "thing_id": "homebrew|maple-cli",
            "area": "mac",
            "name": "maple-cli",
            "version": "3.1-custom",
            "location": "/opt/homebrew/Cellar/maple-cli/3.1-custom",
            "context": "Maple CLI",
            "flaws": [
                advisoryFlaw(
                    id: "CVE-2026-5020", title: "Command argument injection in maple-cli archive helper",
                    level: "high", url: "https://example.com/advisories/CVE-2026-5020",
                    reason: "Flare can’t compare this version with the versions in the advisory."),
            ],
        ],
        [
            "key": "adv|libssl|CVE-2026-6110",
            "thing_id": "docker|api:latest",
            "area": "docker",
            "name": "libssl",
            "version": "3.0.13-0ubuntu3",
            "location": "api:latest",
            "context": "api:latest",
            "flaws": [
                advisoryFlaw(
                    id: "CVE-2026-6110", title: "Memory corruption during TLS session resumption",
                    level: "medium", url: "https://example.com/advisories/CVE-2026-6110",
                    reason: "The available version information doesn’t show whether this copy is affected."),
            ],
        ],
    ]
}

private func mixedRepoThing() -> [String: Any] {
    [
        "id": "repo|/Users/example/dev/atlas-web",
        "place": "code",
        "kind": "repo",
        "name": "atlas-web",
        "location": "/Users/example/dev/atlas-web",
        "when": "today",
        "reason": ["code": "critical", "label": "Critical flaw"],
        "not_sure": false,
        "effort": ["code": "code_change", "label": "Code change"],
        "action": [
            "type": "update_repo",
            "title": "Update dependencies in atlas-web",
            "command": "npm update http-proxy",
            "steps": ["Run your tests after updating."],
        ],
        "flaws": 1,
        "critical": 1,
        "finding_keys": ["k|repo|atlas-web"],
        "flaw_list": [
            [
                "id": "CVE-2026-3001",
                "title": "Request smuggling in http-proxy",
                "level": "critical",
                "fixed": "2.1.4",
                "url": "https://example.com/advisories/CVE-2026-3001",
            ]
        ],
    ]
}

@MainActor
private func makeRenderPanel(_ output: ScanOutput, model: PanelModel) -> (PanelView, Presenter) {
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    settlePanel(model, presenter: presenter)
    var view = PanelView(
        presenter: presenter, model: model, now: now, scanNow: {}, noCodeFolders: false, codeFolders: 2)
    view.exists = { _ in true }
    return (view, presenter)
}

@MainActor
@Test func advisoriesListAndNeutralPaneRenderInDarkAndLight() async throws {
    let output = try renderAdvisoryOutput(things: [mixedRepoThing()], advisories: sampleAdvisories())
    let model = PanelModel()
    let (view, _) = makeRenderPanel(output, model: model)
    model.showAdvisories(selecting: "repo|/Users/example/dev/atlas-web")
    try await renderPanel(view, name: "advisories-list")
}

@MainActor
@Test func allClearWithAdvisoriesRemainingRendersInDarkAndLight() async throws {
    let output = try renderAdvisoryOutput(things: [], advisories: sampleAdvisories())
    let model = PanelModel()
    let (view, _) = makeRenderPanel(output, model: model)
    try await renderPanel(view, name: "advisories-all-clear")
}

@MainActor
@Test func mixedUpdateWithAdvisoriesLinkRendersInDarkAndLight() async throws {
    let ignored: [[String: Any]] = [
        [
            "id": "app|/Applications/Old.app", "place": "mac", "kind": "app", "name": "Old Tool",
            "location": "/Applications/Old.app", "when": "this_week",
            "ignored_at": "2026-11-27T10:00:00Z", "by_agent": false,
        ]
    ]
    let output = try renderAdvisoryOutput(
        things: [mixedRepoThing()], advisories: sampleAdvisories(), ignored: ignored)
    let model = PanelModel()
    let (view, _) = makeRenderPanel(output, model: model)
    try await renderPanel(view, name: "advisories-mixed")
}

@MainActor
@Test func advisoriesSearchRendersInDarkAndLight() async throws {
    let output = try renderAdvisoryOutput(things: [mixedRepoThing()], advisories: sampleAdvisories())
    let model = PanelModel()
    let (view, presenter) = makeRenderPanel(output, model: model)
    model.showAdvisories()
    model.openSearch()
    typeSearch("maple", model: model, presenter: presenter)
    try await renderPanel(view.environment(\.panelSearchFocused, true), name: "advisories-search")
}

@MainActor
@Test func confirmedAdvisoryPaneRendersInDarkAndLight() async throws {
    // A certain match with no upgrade target: the engine sends confirmed true,
    // so the pane must show "No upgrade target yet", not the doubt title.
    let key = "adv|maple-cli|CVE-2026-5021"
    let confirmed: [String: Any] = [
        "key": key,
        "thing_id": "homebrew|maple-cli",
        "area": "mac",
        "name": "maple-cli",
        "version": "3.1.0",
        "location": "/opt/homebrew/Cellar/maple-cli/3.1.0",
        "context": "Maple CLI",
        "flaws": [
            advisoryFlaw(
                id: "CVE-2026-5021", title: "Command argument injection in maple-cli archive helper",
                level: "high", url: "https://example.com/advisories/CVE-2026-5021",
                reason: "This version is affected: versions up to 3.1.0 have this flaw. The data names no upgrade target yet.",
                confirmed: true),
        ],
    ]
    let output = try renderAdvisoryOutput(things: [mixedRepoThing()], advisories: [confirmed])
    let item = try #require(output.advisories.first { $0.key == key })
    #expect(item.flaws.first?.confirmed == true)
    let model = PanelModel()
    let (view, _) = makeRenderPanel(output, model: model)
    model.showAdvisories(selecting: key)
    try await renderPanel(view, name: "advisory-confirmed")
}
