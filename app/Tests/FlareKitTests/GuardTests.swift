import Foundation
import Testing

@testable import FlareKit

// Unit tests for Guard decoding, section grouping, alert dot rules, flow
// endpoint orientation, selection settling and prompt generation.

private func decodeOutputWithGuard(_ guardItems: [[String: Any]]?) throws -> ScanOutput {
    var body: [String: Any] = [
        "schema": 4,
        "generated": "2026-12-29T14:00:00Z",
        "things": [],
    ]
    if let guardItems {
        body["guard"] = guardItems
    }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

@Test func scanOutputDecodesMissingGuardFieldAsEmpty() throws {
    let output = try decodeOutputWithGuard(nil)
    #expect(output.guardItems.isEmpty)
}

@MainActor
@Test func modeSwitchStaysHiddenOnUpdatesWhenGuardIsQuietAndShowsWhenFlaggedOrOpen() throws {
    let clean = try decodeOutputWithGuard([])
    let presenter = Presenter()
    let now = clean.generated.addingTimeInterval(60)
    presenter.apply(.output(clean), now: now)
    let model = PanelModel()
    settlePanel(model, presenter: presenter)

    #expect(presenter.panelSight(model: model, held: nil, notice: false).showsModeSwitch == false)

    // Opening Guard from the menu shows the switch so Updates is one click away.
    pressGuard(model: model, checks: nil)
    #expect(presenter.panelSight(model: model, held: nil, notice: false).showsModeSwitch == true)

    // With a flagged Guard item, the switch also shows while on Updates.
    pressUpdates(model: model, checks: nil)
    let flagged = try decodeOutputWithGuard([
        [
            "id": "docker-exposure|dev-toolbox", "kind": "exposure", "area": "docker", "verdict": "passive",
            "target": "~/.ssh", "origin": "container · dev-toolbox", "badge": "Advisory",
            "summary": "Sensitive host path mounted.",
        ],
    ])
    presenter.apply(.output(flagged), now: now)
    #expect(presenter.panelSight(model: model, held: nil, notice: false).showsModeSwitch == true)
}

@Test func guardSectionsOrderRuntimeEventsBeforePassiveExposureAndAlertOnlyOnBlockedOrUrgent() throws {
    let output = try decodeOutputWithGuard([
        [
            "id": "docker-exposure|dev-toolbox",
            "kind": "exposure",
            "area": "docker",
            "verdict": "passive",
            "target": "~/.ssh, /var/run/docker.sock",
            "origin": "container · dev-toolbox",
            "origin_sub": "local/dev-toolbox:latest",
            "target_sub": "Sensitive host mount",
            "flow_label": "mounted in",
            "flow_meta": "ro / rw",
            "badge": "Advisory",
            "summary": "No outbound leak has been observed.",
        ],
        [
            "id": "guard-event|1",
            "kind": "event",
            "area": "code",
            "verdict": "blocked",
            "urgent": true,
            "target": "~/.ssh/id_ed25519",
            "origin": "npm install · checkout-web",
            "badge": "Blocked",
            "summary": "Blocked secret read.",
        ],
    ])

    let sections = guardSections(output.guardItems)
    #expect(sections.count == 2)
    #expect(sections[0].id == "event")
    #expect(sections[0].urgent == true)
    #expect(sections[1].id == "exposure")
    #expect(sections[1].urgent == false)
    #expect(guardHasAlert(output.guardItems) == true)

    // Passive Docker exposure alone must not light the red alert dot.
    let passiveOnly = output.guardItems.filter { $0.kind == "exposure" }
    #expect(guardHasAlert(passiveOnly) == false)

    // Docker mount exposure reads cleanly as subject + Host mounts + ro/rw tag.
    let subject = guardSubject(for: passiveOnly[0])
    #expect(subject.title == "dev-toolbox")
    #expect(subject.sub == "local/dev-toolbox:latest")
    #expect(guardExposureLabel(for: passiveOnly[0]) == "Host mounts")
    #expect(guardExposureTag(for: passiveOnly[0]) == "ro / rw")
    #expect(guardRowTime(for: passiveOnly[0], now: output.generated) == "Mounted")
}

@Test func dockerRuntimeFlagsShowRuntimeAccessAndSuppressRedundantRuntimeTag() throws {
    let output = try decodeOutputWithGuard([
        [
            "id": "docker-exposure|spannercg-omni",
            "kind": "exposure",
            "area": "docker",
            "verdict": "passive",
            "target": "host network",
            "target_sub": "Host network",
            "origin": "container · spannercg-omni",
            "origin_sub": "spannercg-omni:local",
            "flow_label": "granted to",
            "flow_meta": "runtime",
            "badge": "Advisory",
            "summary": "No outbound leak has been observed.",
        ],
    ])
    let item = output.guardItems[0]
    #expect(guardSubject(for: item).title == "spannercg-omni")
    #expect(guardExposureLabel(for: item) == "Runtime access")
    #expect(guardExposureTag(for: item) == "")
    #expect(guardRowTime(for: item, now: output.generated) == "Host net")
}

@MainActor
@Test func panelModelSwitchesBetweenUpdatesAndGuardAndStepsWithArrows() throws {
    let output = try decodeOutputWithGuard([
        [
            "id": "guard-event|1", "kind": "event", "area": "code", "verdict": "blocked", "urgent": true,
            "target": "~/.ssh/id_ed25519", "origin": "npm install · checkout-web", "badge": "Blocked",
            "summary": "Blocked secret read.",
        ],
        [
            "id": "docker-exposure|dev-toolbox", "kind": "exposure", "area": "docker", "verdict": "passive",
            "target": "~/.ssh", "origin": "container · dev-toolbox", "badge": "Advisory",
            "summary": "Sensitive host path mounted.",
        ],
    ])
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(60)
    presenter.apply(.output(output), now: now)
    let model = PanelModel()
    settlePanel(model, presenter: presenter)

    pressGuard(model: model, checks: nil)
    let sight = presenter.panelSight(model: model, held: nil, notice: false)
    #expect(sight.list == .guardList)
    #expect(sight.selectedGuard == "guard-event|1")

    pressStep(.down, sight: sight, model: model, checks: nil, presenter: presenter)
    #expect(model.selectedGuard == "docker-exposure|dev-toolbox")

    // Escape leaves Guard and returns to Updates.
    pressEscape(keys: sight.keys, model: model)
    #expect(model.mode == .updates)
}

@Test func guardPromptIncludesOriginTargetAndDetails() throws {
    let output = try decodeOutputWithGuard([
        [
            "id": "docker-exposure|dev-toolbox",
            "kind": "exposure",
            "area": "docker",
            "verdict": "passive",
            "target": "~/.ssh",
            "origin": "container · dev-toolbox",
            "badge": "Advisory",
            "summary": "Running container can read SSH keys.",
            "details": [
                ["label": "SSH keys", "value": "~/.ssh -> /root/.ssh (ro)", "tone": "warn"],
            ],
        ],
    ])
    let prompt = guardPrompt(for: output.guardItems[0])
    #expect(prompt.contains("container · dev-toolbox"))
    #expect(prompt.contains("~/.ssh -> /root/.ssh (ro)"))
}
