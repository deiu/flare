import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The shell of the two-part panel (plan of the two-part panel, Task 1): the
// list column with the Urgent tab and the pane of its first update, drawn in
// both schemes at 780 by 580 points, to compare with the prototype's
// shots/dark.png and shots/light.png. The names are generic, because the PNG
// files go into Git (inventory-stays-on-the-mac).

/// sliceOutput is a small output of six updates: five Urgent ones, an
/// exploited app first, and one High. The app has two steps, three flaws and
/// the chips of the prototype, so the picture compares the layout and not
/// the length of the words. One flaw is fixed in a version that the title
/// does not name, so its row draws the fixed words. `extra` adds that many
/// generic Urgent apps after the others, for a list that must scroll.
func sliceOutput(extra: Int = 0) throws -> ScanOutput {
    func flaw(
        _ id: String, _ title: String, level: String, exploited: Bool = false, fixed: String = "157.0.1"
    ) -> [String: Any] {
        ["id": id, "title": title, "level": level, "exploited": exploited, "fixed": fixed,
         "url": "https://example.com/advisory/\(id)"]
    }
    func thing(
        _ id: String, kind: String = "app", name: String, location: String? = nil, when: String = "today",
        reason: (String, String), effort: (String, String), title: String, steps: [String] = []
    ) -> [String: Any] {
        ["id": id, "place": kind == "repo" ? "code" : "mac", "kind": kind, "name": name,
         "location": location ?? "/Applications/\(name).app", "when": when,
         "reason": ["code": reason.0, "label": reason.1], "not_sure": false,
         "effort": ["code": effort.0, "label": effort.1],
         "action": ["type": "update_app", "title": title, "steps": steps], "flaws": 1, "critical": 1]
    }
    var browser = thing(
        "app|browser", name: "Example Browser", reason: ("exploited", "Used in real attacks"),
        effort: ("update", "Update, a few min"), title: "Update Example Browser to 157.0.1",
        steps: ["Open Example Browser, then its About window.", "Install 157.0.1. Example Browser relaunches."])
    browser["flaws"] = 3
    browser["critical"] = 2
    browser["counts"] = ["exploited": 1, "likely": 0, "critical": 2, "high": 1, "medium": 0, "low": 0, "unknown": 0]
    browser["flaw_list"] = [
        flaw("CVE-2026-21001", "Race condition in the file picker", level: "critical", exploited: true),
        flaw("CVE-2026-21003", "Privilege escalation through the helper tool", level: "critical"),
        flaw("CVE-2026-21006", "Type confusion in the script engine", level: "high", fixed: "156.0.4"),
    ]
    var things: [[String: Any]] = [
        browser,
        thing(
            "macos", kind: "macos", name: "macOS", location: "", reason: ("exploited", "Used in real attacks"),
            effort: ("restart", "Restart, about 20 min"), title: "Update macOS to 27.2.1"),
        thing(
            "repo|web", kind: "repo", name: "web", location: "/Users/example/dev/web",
            reason: ("malicious", "Malicious package"), effort: ("code_change", "Code change"),
            title: "Update the dependencies of web"),
        thing(
            "runtime|node", kind: "runtime", name: "node 26", location: "/usr/local/bin/node",
            reason: ("reachable", "Reachable from the internet"), effort: ("one_command", "One command"),
            title: "Update node 26 to 26.3.1"),
        thing(
            "app|notes", name: "Example Notes", reason: ("critical", "Critical flaw"),
            effort: ("update", "Update, a few min"), title: "Update Example Notes to 2.0"),
        thing(
            "app|mail", name: "Example Mail", when: "this_week", reason: ("security_fix", "Security fix"),
            effort: ("update", "Update, a few min"), title: "Update Example Mail to 9.1"),
    ]
    things += (0..<extra).map { index in
        thing(
            "app|extra\(index)", name: "Example App \(index + 1)", reason: ("critical", "Critical flaw"),
            effort: ("update", "Update, a few min"), title: "Update Example App \(index + 1)")
    }
    let body: [String: Any] = [
        "schema": 4, "generated": "2026-11-28T09:39:00Z", "things": things,
        // The data has an age, as a real output has, so the status zone
        // draws no line, as while Flare works fine, and not the dot of "no
        // light".
        "feed_generated": "2026-11-28T09:30:00Z",
        "texts": ["exploited": "Attackers use a flaw here now. Update today."],
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

// The Urgent tab of the slice, with the first update selected by the first
// settle, so the pane shows "Do this first" (O2).
@MainActor
@Test func theSliceOfThePanelRenders() async throws {
    let output = try sliceOutput()
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let model = PanelModel()
    var view = PanelView(presenter: presenter, model: model, now: now, scanNow: {})
    view.exists = { _ in true }
    try await renderPanel(view, name: "slice")
    #expect(model.selected[.urgent] == "app|browser")
}

// The panel at the least height and at the least width that `panelSize`
// gives on a real screen (M20, B7): the list and the pane scroll inside the
// height, and the action bar and the status zone stay in view. The list keeps
// its 304 points (`Theme.listWidth`) and the pane takes the rest.
@MainActor
@Test func thePanelDrawsAtTheSizesOfTheRule() async throws {
    let output = try sliceOutput(extra: 14)
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    for (name, size) in [("short", CGSize(width: 780, height: 420)), ("narrow", CGSize(width: 692, height: 580))] {
        let model = PanelModel()
        var view = PanelView(presenter: presenter, model: model, now: now, scanNow: {})
        view.exists = { _ in true }
        try await renderPanel(view, name: name, size: size)
        #expect(model.selected[.urgent] == "app|browser", "\(name)")
    }
}

// The window of "Keep open in a window" (stage 3, O8): the state of
// `panel-slice` at the content size of the window, with the window surface in
// the environment, so the two pictures compare. The list column is 320
// points wide on the window and 304 on the panel, and the window draws the
// hairline of the prototype's title row across its top. The edge line of the
// list column is read from the pixels of both pictures, at a height where
// both columns show only their grounds next to the edge.
@MainActor
@Test func theWindowDrawsItsOwnListWidthAndTopHairline() async throws {
    let output = try sliceOutput()
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    /// view is the slice with its first update selected, as the slice draws.
    func view() -> some View {
        var view = PanelView(presenter: presenter, model: PanelModel(), now: now, scanNow: {})
        view.exists = { _ in true }
        return view
    }
    let surface = PanelSurface.window
    let drawn = try await renderPanel(
        view().environment(\.panelSurface, surface), name: "window", size: surface.contentSize)
    let window = NSBitmapImageRep(cgImage: drawn.dark)
    // The panel is held, not written, because `panel-slice` is its picture.
    let panel = try await HostedPanel(view()).image()
    #expect(listEdge(of: panel, at: edgeHeight) == Theme.listWidth - 1)
    #expect(listEdge(of: window, at: edgeHeight) == Theme.windowListWidth - 1)
    // The hairline crosses the top of both columns on the window only: the
    // top point differs from the point under it in the list and in the pane.
    for x in [CGFloat(250), 600] {
        #expect(color(of: window, x: x, y: 0.5) != color(of: window, x: x, y: 1.5), "no hairline at \(x)")
        #expect(color(of: panel, x: x, y: 0.5) == color(of: panel, x: x, y: 1.5), "a hairline at \(x)")
    }
}

/// edgeHeight is a height of the slice, in points, where the list column and
/// the pane show only their grounds near the edge of the list.
private let edgeHeight: CGFloat = 400

/// listEdge gives the x, in points, of the one point between 280 and 340
/// whose color differs from both its neighbors at height `y`: the edge line
/// of the list column. It gives nil when there is none or more than one.
private func listEdge(of rep: NSBitmapImageRep, at y: CGFloat) -> CGFloat? {
    let xs = stride(from: CGFloat(280), through: 340, by: 1).filter { x in
        let here = color(of: rep, x: x + 0.5, y: y)
        return here != color(of: rep, x: x - 0.5, y: y) && here != color(of: rep, x: x + 1.5, y: y)
    }
    return xs.count == 1 ? xs[0] : nil
}

/// color gives the bytes of the pixel at the point (`x`, `y`) of a picture
/// drawn at scale 2, from its top left corner.
private func color(of rep: NSBitmapImageRep, x: CGFloat, y: CGFloat) -> [Int] {
    var pixel = [Int](repeating: 0, count: 4)
    rep.getPixel(&pixel, atX: Int(x * 2), y: Int(y * 2))
    return pixel
}
