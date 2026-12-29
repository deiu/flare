import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// Render tests for the dedicated Guard UI in both dark and light schemes at
// the panel size (docs/DESIGN.md, section 9):
// 1. Guard list with passive Docker mount exposure and runtime events, flow
//    card and trace details.
// 2. Quiet empty Guard view when nothing is flagged.

private func renderGuardOutput(guardItems: [[String: Any]]) throws -> ScanOutput {
    let body: [String: Any] = [
        "schema": 4,
        "generated": "2026-12-29T14:00:00Z",
        "feed_generated": "2026-12-29T13:30:00Z",
        "area_scans": [
            "mac": "2026-12-29T14:00:00Z",
            "code": "2026-12-29T14:00:00Z",
            "docker": "2026-12-29T14:00:00Z",
        ],
        "things": [],
        "guard": guardItems,
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

@MainActor
private func makeGuardPanel(_ output: ScanOutput, model: PanelModel) -> PanelView {
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(240)
    presenter.apply(.output(output), now: now)
    settlePanel(model, presenter: presenter)
    var view = PanelView(
        presenter: presenter, model: model, now: now, scanNow: {}, noCodeFolders: false, codeFolders: 2)
    view.exists = { _ in true }
    return view
}

@MainActor
@Test func guardViewWithEventsAndDockerMountExposureRendersInDarkAndLight() async throws {
    let output = try renderGuardOutput(guardItems: [
        [
            "id": "guard-event|1",
            "kind": "event",
            "area": "code",
            "verdict": "blocked",
            "urgent": true,
            "target": "~/.ssh/id_ed25519",
            "target_sub": "-> paste.evil.example:443",
            "origin": "npm install · checkout-web",
            "origin_sub": "node · fast-img-helper",
            "flow_label": "STOPPED",
            "flow_meta": "0 B sent",
            "badge": "Blocked",
            "summary": "Seatbelt stopped a child process of npm install from reading your SSH key.",
            "seen_at": "2026-12-29T14:00:00Z",
            "details": [
                ["label": "Guarded command started", "value": "npm install in ~/dev/checkout-web"],
                ["label": "Secret read blocked", "value": "~/.ssh/id_ed25519", "tone": "stop"],
                ["label": "Outbound request blocked", "value": "CONNECT paste.evil.example:443", "tone": "stop"],
            ],
        ],
        [
            "id": "docker-exposure|dev-toolbox",
            "kind": "exposure",
            "area": "docker",
            "verdict": "passive",
            "target": "~/.ssh, /var/run/docker.sock",
            "target_sub": "Sensitive host mount",
            "origin": "container · dev-toolbox",
            "origin_sub": "local/dev-toolbox:latest",
            "flow_label": "mounted in",
            "flow_meta": "ro / rw",
            "badge": "Advisory",
            "summary": "No outbound leak has been observed. Running container dev-toolbox can read sensitive host files if compromised.",
            "seen_at": "2026-12-29T14:00:00Z",
            "details": [
                ["label": "SSH keys", "value": "~/.ssh -> /root/.ssh (ro)", "tone": "warn"],
                ["label": "Docker socket", "value": "/var/run/docker.sock -> /var/run/docker.sock (rw)", "tone": "warn"],
                ["label": "Image", "value": "local/dev-toolbox:latest"],
            ],
        ],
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
            "summary": "No outbound leak has been observed. Running container spannercg-omni can use the host network stack if compromised.",
            "seen_at": "2026-12-29T14:00:00Z",
            "details": [
                ["label": "Host network", "value": "Shares the Docker VM network stack directly", "tone": "warn"],
                ["label": "Image", "value": "spannercg-omni:local"],
            ],
        ],
    ])
    let model = PanelModel()
    let view = makeGuardPanel(output, model: model)
    model.showGuard(selecting: "docker-exposure|dev-toolbox")
    try await renderPanel(view, name: "guard-docker-exposure")
    model.showGuard(selecting: "docker-exposure|spannercg-omni")
    try await renderPanel(view, name: "guard-docker-host-network")
    model.showGuard(selecting: "guard-event|1")
    try await renderPanel(view, name: "guard-runtime-event")
}

@MainActor
@Test func guardEmptyViewRendersInDarkAndLight() async throws {
    let output = try renderGuardOutput(guardItems: [])
    let model = PanelModel()
    let view = makeGuardPanel(output, model: model)
    model.showGuard()
    try await renderPanel(view, name: "guard-empty")
}
