import AppKit
import SwiftUI
import Testing

@testable import FlareKit

// The helpers of the render and behavior tests of the two-part panel (plan of
// the two-part panel, Task 1; R806). Every picture is drawn at the size of
// the panel, in both color schemes, at scale 2, and written to the render
// folder as panel-<name>.png and panel-<name>-light.png, so the builder and
// the reviewer can put it next to the prototype's pictures. A render test
// asserts only the size of each picture; a pixel compare would break on
// every font or spacing change.

/// HostedPanel keeps a view of the panel in a borderless window that is
/// never shown, so its `onAppear` and `onChange` run as in the app, and
/// gives the pixels of the whole view or of one rectangle of it. The panel
/// has a fixed size (R803), so the window has that size and no fitting pass.
@MainActor
final class HostedPanel {
    /// The hosting view: of an `AnyView` for `init(_:size:scheme:)`, of
    /// `PanelRoot` for `init(openedAsThePanel:scheme:)`.
    let hosting: NSView
    let window: NSWindow
    let size: CGSize

    /// Holds `view` at `size` in `scheme`. The hosting view gets the
    /// appearance of the scheme too, so AppKit's own controls in it and the
    /// color pairs agree.
    init(_ view: some View, size: CGSize = Theme.panelSize, scheme: ColorScheme = .dark) async {
        self.size = size
        hosting = NSHostingView(
            rootView: AnyView(
                view.frame(width: size.width, height: size.height).environment(\.colorScheme, scheme)))
        hosting.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
        window = NSWindow(
            contentRect: NSRect(origin: .zero, size: size), styleMask: [.borderless], backing: .buffered,
            defer: false)
        window.contentView = hosting
        await turns()
    }

    /// Holds `view` as the menu bar panel holds its content at its first
    /// open: the hosting view of `MenuBarController.panelHost`, the one that
    /// the app makes, goes into a panel of 1 by 1 point, as `install()` makes
    /// it, through `holdContent`. So the first appear and the first settle
    /// run at the moment of the app, which a window made at its size does not
    /// show. It covers `holdContent` and the host, not the call of
    /// `holdContent` in `present()`, which needs the real status item; the
    /// owner's live check covers that call and the first frame on screen.
    init(openedAsThePanel view: some View, scheme: ColorScheme = .dark) async {
        size = Theme.panelSize
        let host = MenuBarController.panelHost(AnyView(view.environment(\.colorScheme, scheme)))
        host.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
        hosting = host
        window = NSPanel(
            contentRect: NSRect(x: 0, y: 0, width: 1, height: 1), styleMask: [.borderless, .nonactivatingPanel],
            backing: .buffered, defer: true)
        window.holdContent(hosting, contentRect: NSRect(origin: .zero, size: size))
        await turns()
    }

    /// turns lays the view out and gives the queued tasks their turns, with
    /// no sleep, so a change of an observed object reaches the drawing.
    func turns() async {
        for _ in 0..<50 {
            hosting.layoutSubtreeIfNeeded()
            await Task.yield()
        }
    }

    /// image draws `rect`, in the view's points from its top left corner, at
    /// scale 2 whatever the screen of this Mac, so every picture has the
    /// same pixels on every Mac.
    func image(of rect: CGRect? = nil) async throws -> NSBitmapImageRep {
        await turns()
        let wanted = rect ?? CGRect(origin: .zero, size: size)
        let y = hosting.isFlipped ? wanted.minY : hosting.bounds.height - wanted.maxY
        let place = NSRect(x: wanted.minX, y: y, width: wanted.width, height: wanted.height)
        let rep = try #require(
            NSBitmapImageRep(
                bitmapDataPlanes: nil, pixelsWide: Int(wanted.width * 2), pixelsHigh: Int(wanted.height * 2),
                bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
                bytesPerRow: 0, bitsPerPixel: 0))
        rep.size = wanted.size
        hosting.cacheDisplay(in: place, to: rep)
        return rep
    }

    /// pixels gives the bytes of one region of the panel, for a test that
    /// compares a part before and after a change.
    func pixels(_ region: PanelRegion) async throws -> Data {
        try #require(try await image(of: region.rect(in: size)).tiffRepresentation)
    }
}

/// PanelRegion names a rectangle of the panel for `HostedPanel.pixels`.
enum PanelRegion {
    /// The list column.
    case list
    /// The pane, with its action bar.
    case pane
    /// The action bar at the bottom of the pane.
    case actionBar
    /// The band of the pane just above the action bar, where the small note
    /// of an Ignore shows (O6): as high as the bar.
    case aboveActionBar
    /// The top band of the pane, 200 points high: the header and the reason
    /// box of an update, which the note of an Ignore must not move.
    case paneTop
    /// The bottom band of the list column, `height` points high, where the
    /// status zone shows. It leaves out the line at the right edge of the
    /// column, so it matches a zone drawn alone (`zoneAlone`).
    case statusZone(height: CGFloat)

    func rect(in size: CGSize) -> CGRect {
        let list = Theme.listWidth
        let bar = ActionBar.height
        switch self {
        case .list: return CGRect(x: 0, y: 0, width: list, height: size.height)
        case .pane: return CGRect(x: list, y: 0, width: size.width - list, height: size.height)
        case .actionBar: return CGRect(x: list, y: size.height - bar, width: size.width - list, height: bar)
        case .aboveActionBar:
            return CGRect(x: list, y: size.height - 2 * bar, width: size.width - list, height: bar)
        case .paneTop: return CGRect(x: list, y: 0, width: size.width - list, height: 200)
        case .statusZone(let height):
            return CGRect(x: 0, y: size.height - height, width: list - 1, height: height)
        }
    }
}

/// PanelResultChecker answers every check with one result, as the app's
/// scheduler answers a check with the run that covers it. It runs `applied`
/// first, because the scheduler gives the result to the presenter before the
/// check ends (`Scheduler.onResult`). With a gate, the check waits until the
/// test opens it, so a test can draw a check that runs. With `resume`, it
/// waits after `applied` until the test opens that gate, as the scheduler
/// awaits `afterResult` there, so a test can draw the time between the
/// output and the end of the check.
@MainActor
final class PanelResultChecker: CheckRequesting {
    let result: ScanResult
    let gate: Gate?
    let resume: Gate?
    let applied: () async -> Void

    init(
        _ result: ScanResult, gate: Gate? = nil, resume: Gate? = nil, applied: @escaping () async -> Void = {}
    ) {
        self.result = result
        self.gate = gate
        self.resume = resume
        self.applied = applied
    }

    func check(_ area: ScanArea) async -> ScanResult {
        await gate?.wait()
        await applied()
        await resume?.wait()
        return result
    }
}

/// HostBox holds the hosted panel of a test for a fake that is made before
/// it.
@MainActor
final class HostBox {
    var panel: HostedPanel?
}

/// renderPanel draws `view` at `size`, once dark (`.darkAqua`) and once
/// light (`.aqua`), at scale 2, writes panel-<name>.png and
/// panel-<name>-light.png to the render folder, checks the size of both
/// pictures and gives them.
@MainActor
@discardableResult
func renderPanel(
    _ view: some View, name: String, size: CGSize = Theme.panelSize
) async throws -> (dark: CGImage, light: CGImage) {
    var images: [CGImage] = []
    for (scheme, suffix) in [(ColorScheme.dark, ""), (.light, "-light")] {
        let host = await HostedPanel(view, size: size, scheme: scheme)
        let rep = try await host.image()
        let image = try #require(rep.cgImage, "panel-\(name)\(suffix) did not render")
        #expect(image.width == Int(size.width * 2) && image.height == Int(size.height * 2))
        let png = try #require(rep.representation(using: .png, properties: [:]))
        let url = renderFolder().appending(path: "panel-\(name)\(suffix).png")
        try png.write(to: url)
        print("render: \(url.path)")
        images.append(image)
    }
    // The size is that of the bitmap that `image` makes, so it shows only
    // that the draw worked; the lightness shows that each scheme reached the
    // colors, and that neither picture is empty.
    #expect(meanLightness(images[1]) > meanLightness(images[0]) + 0.3, "panel-\(name) does not follow the scheme")
    return (images[0], images[1])
}

/// zoneAlone draws `line` in the status zone alone, at the width of the list
/// column without its edge line, on the ground of the list, under the dark
/// look, with the status view closed, and gives its pixels and its
/// height, so a test compares it with the band of a hosted panel
/// (`PanelRegion.statusZone`).
@MainActor
func zoneAlone(_ line: StatusLine) async throws -> (pixels: Data, height: CGFloat) {
    let width = Theme.listWidth - 1
    let hosting = NSHostingView(
        rootView: StatusZone(
            line: line, act: { _ in }, press: {}, pressed: false, reduceMotion: false,
            scanWordsAbove: false)
            .frame(width: width)
            .fixedSize(horizontal: false, vertical: true)
            .environment(\.colorScheme, .dark))
    hosting.appearance = NSAppearance(named: .darkAqua)
    let window = NSWindow(
        contentRect: NSRect(x: 0, y: 0, width: width, height: 200), styleMask: [.borderless], backing: .buffered,
        defer: false)
    window.contentView = hosting
    for _ in 0..<20 {
        hosting.layoutSubtreeIfNeeded()
        window.setContentSize(hosting.fittingSize)
        await Task.yield()
    }
    let rect = hosting.bounds
    let rep = try #require(
        NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: Int(rect.width * 2), pixelsHigh: Int(rect.height * 2),
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
            bytesPerRow: 0, bitsPerPixel: 0))
    rep.size = rect.size
    hosting.cacheDisplay(in: rect, to: rep)
    return (try #require(rep.tiffRepresentation), rect.height)
}

// MARK: The states of the status view

/// healthPresenter gives a presenter that shows the case `output` of
/// theStatusViewRenders, and the time to draw it at. The states were those
/// of the Health tab of Settings (the `settings-health-*` pictures), until
/// plan Task 12 moved the page to the status view of the panel.
@MainActor
func healthPresenter(_ output: String) throws -> (Presenter, Date) {
    let presenter = Presenter()
    var now = Date(timeIntervalSince1970: 1_793_000_000)
    var scan: ScanOutput?
    switch output {
    case "clean", "failed fresh":
        scan = try healthOutput(feed: "2026-11-04T01:00:00Z")
    case "aging":
        // Two days old at the time of the draw: not old by R263, so the
        // light is yellow, and the age value is warm with it.
        scan = try healthOutput(feed: "2026-11-02T14:00:00Z")
    case "fixture", "failed":
        scan = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
    case "problems":
        scan = try healthProblemsOutput()
    case "long":
        scan = try healthOutput(feed: "2026-11-04T01:00:00Z", errors: 30, items: 40)
    case "expired":
        // Expired 2 hours before the draw, at 48 hours after the feed (the
        // default of R315), and read by the scan of the output.
        scan = try healthOutput(
            feed: "2026-11-02T12:00:00Z", expires: "2026-11-04T12:00:00Z", checked: "2026-11-04T12:00:00Z",
            source: "127.0.0.1:8787")
    case "not read":
        scan = try healthOutput(
            feed: "2026-10-29T06:00:00Z", checked: "2026-10-30T14:00:00Z", source: "feed.example.org")
    case "publisher", "publisher and parts", "no scan", "scanning":
        let stale = output == "publisher and parts" ? ["npm": "download failed: connection reset"] : [:]
        scan = try healthOutput(feed: "2026-10-29T06:00:00Z", stale: stale)
    default:
        break
    }
    if let scan {
        let hours: Double = output == "no scan" || output == "scanning" ? 120 : 2
        now = scan.generated.addingTimeInterval(hours * 3_600)
        presenter.apply(.output(scan), now: now)
    }
    if output == "failed" || output == "failed fresh" {
        presenter.apply(.failed("The scan stopped: the engine database is damaged."), now: now)
    }
    if output == "no scan" || output == "scanning" {
        presenter.apply(
            .failed("feedsync: read manifest: open /Volumes/feed/manifest.json: no such file or directory"), now: now)
    }
    if output == "scanning" {
        presenter.scanStarted()
    }
    // The first scan on a Mac where no scan has finished, while it runs:
    // no output yet.
    if output == "first scan" {
        presenter.applySaved(.noSavedScan, now: now)
        presenter.scanStarted()
    }
    return (presenter, now)
}

/// healthOutput is a scan with no things, on the feed time `feed`, with
/// `errors` error lines, `items` apps that the mapping does not know, the
/// stale shards `stale` and, when given, the end of the feed, its last read
/// and its source.
func healthOutput(
    feed: String, errors: Int = 0, items: Int = 0, stale: [String: String] = [:], expires: String? = nil,
    checked: String? = nil, source: String? = nil
) throws -> ScanOutput {
    var json: [String: Any] = [
        "schema": 4, "generated": "2026-11-04T12:00:00Z", "feed_generated": feed, "things": [], "stale": stale,
        "errors": (0..<errors).map { "code: /Users/me/dev/app\($0)/package-lock.json: unexpected end of JSON input" },
        "not_checked": (0..<items).map {
            ["kind": "app", "name": "com.example.tool\($0)", "version": "1.0",
             "location": "/Applications/Tool \($0).app", "reason": "not_in_mapping"]
        },
        "texts": ["not_in_mapping": "Flare does not know which vulnerability reports apply to this item."],
    ]
    // The engine leaves each of these out when it does not know it.
    for (key, value) in ["feed_expires": expires, "feed_checked": checked, "feed_source": source] {
        if let value {
            json[key] = value
        }
    }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

/// healthProblemsOutput is a scan with something in every part of the
/// status view. The feed is 5 days old, so the age turns warm.
func healthProblemsOutput() throws -> ScanOutput {
    var notChecked: [[String: String]] = (1...7).map {
        ["kind": "app", "name": "com.example.tool\($0)", "version": "1.0",
         "location": "/Applications/Tool \($0).app", "reason": "not_in_mapping"]
    }
    notChecked.insert(
        ["kind": "lockfile", "name": "/Users/me/dev/old", "version": "", "location": "/Users/me/dev/old",
         "reason": "folder_not_found"], at: 2)
    let json: [String: Any] = [
        "schema": 4, "generated": "2026-11-04T12:00:00Z", "feed_generated": "2026-10-30T01:00:00Z",
        "things": [], "failed_areas": ["docker"], "stale": ["npm": "download failed: connection reset"],
        "errors": [
            "code: /Users/me/dev/shop/package-lock.json: unexpected end of JSON input",
            "docker: image \"web:latest\": manifest unknown",
        ],
        "not_checked": notChecked,
        "texts": [
            "not_in_mapping":
                "Flare does not know which vulnerability reports apply to this item, so it did not check it."
        ],
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

// MARK: The shapes of real data

/// RealShape names a shape of the panes that real data gives, with generic
/// names: the test data of the prototype has short titles and one fix, and
/// real data has long advisory titles, groups with other fixes, runtimes
/// whose title does not hold their name, long commands and empty fixes.
/// `fields` are the fields of the thing that differ from an Urgent app; the
/// helpers of each test file put them over their own base thing.
enum RealShape: String, CaseIterable, Sendable {
    /// A: an app whose fix is to read the advisory, with a description, a
    /// place, release notes, doubt and one step that holds a URL.
    case advisoryApp
    /// B: the Homebrew group with no place, whose main fix is to read the
    /// advisory (two steps, no command), and two other fixes with commands.
    case advisoryHomebrew
    /// C: a runtime whose action title does not hold its name, with a
    /// command and three long steps.
    case runtimeLead
    /// D: a Go toolchain in the module cache of a home folder with a long
    /// account name, whose command has 230 characters: more than 4 lines of 52, the line count
    /// of "How to fix" on the menu bar panel, so the box folds it.
    case runtimeLongCommand
    /// E: a runtime whose action has no command and no step.
    case runtimeNoSteps

    /// The step of an advisory that the engine writes (`advisoryStep`).
    static let advisoryStep =
        "Read the advisory at https://www.cve.org/CVERecord?id=CVE-2026-21001: it says which versions have the flaw and which version fixes it."

    /// The toolchain folder of shape D and the command that removes it.
    static let toolchainFolder =
        "/Users/example-with-a-long-account-name/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.26.10.darwin-arm64"
    static let toolchainCommand = "chmod -R u+w '\(toolchainFolder)' && rm -rf '\(toolchainFolder)'"

    var fields: [String: Any] {
        switch self {
        case .advisoryApp:
            return [
                "id": "app|browser", "kind": "app", "name": "Example Browser",
                "location": "/Applications/Example Browser.app", "description": "A web browser.",
                "release_notes_url": "https://example.com/browser/releases", "version": "141.0.7390.108",
                "reason": ["code": "may_be_behind", "label": "May be behind on security fixes"], "not_sure": true,
                "effort": ["code": "check_advisory", "label": "Check the advisory"],
                "action": [
                    "type": "check_advisory",
                    "title": "Flare cannot tell which versions of Example Browser have this flaw: check the advisory",
                    "steps": [Self.advisoryStep],
                ],
            ]
        case .advisoryHomebrew:
            let main: [String: Any] = [
                "type": "check_advisory", "title": "No upgrade target for example-lib in the data: check the advisory",
                "steps": [
                    "Versions up to 2.4.1 have this flaw, and the data names no upgrade target for example-lib. Check the advisory for a newer release or another fix.",
                    Self.advisoryStep,
                ],
            ]
            return [
                "id": "homebrew", "kind": "homebrew", "name": "Homebrew", "location": "",
                "reason": ["code": "critical", "label": "Critical flaw"],
                "effort": ["code": "check_advisory", "label": "Check the advisory"],
                "action": main,
                "actions": [
                    main,
                    ["type": "brew_upgrade", "title": "Upgrade Homebrew packages",
                     "command": "brew upgrade example-a example-b"],
                    ["type": "brew_upgrade", "title": "Update example-a to 3.5.10", "command": "brew upgrade example-a"],
                ],
            ]
        case .runtimeLead:
            return [
                "id": "runtime|apple|python|3.9", "kind": "runtime", "name": "python 3.9",
                "location": "/Library/Developer/CommandLineTools/usr/bin/python3",
                "reason": ["code": "may_be_behind", "label": "May be behind on security fixes"], "not_sure": true,
                "effort": ["code": "update", "label": "Update, a few min"],
                "action": [
                    "type": "update_os", "title": "Update the Command Line Tools", "command": "softwareupdate --list",
                    "steps": [
                        "Open Software Update in System Settings and install the newest Command Line Tools, or run the command to list them.",
                        "Apple builds this Python with its own fixes, so Flare cannot tell whether it has the fixes of these flaws.",
                        "For your own projects, use another Python of this Mac, such as python 3.13 from Homebrew, which has the fixes.",
                    ],
                ],
            ]
        case .runtimeLongCommand:
            return [
                "id": "runtime|gotoolchain|go|1.26.10", "kind": "runtime", "name": "Go toolchain 1.26",
                "location": Self.toolchainFolder,
                "reason": ["code": "security_fix", "label": "Security fix"],
                "effort": ["code": "one_command", "label": "One command"],
                "action": [
                    "type": "update_app", "title": "Remove the old Go toolchain 1.26.10",
                    "command": Self.toolchainCommand,
                    "steps": [
                        "Go downloaded go1.26.10 by itself; it is not a Go that you installed. No go.mod in your code folders asks for it now.",
                        "Run go env GOTOOLCHAIN. If it names go1.26.10, change it to go1.26.12 or later, or to auto.",
                        "Then run the command. It removes only this toolchain from the module cache, and that closes this update. If something still asks for go1.26.10, Go downloads it again and this update comes back.",
                    ],
                ],
            ]
        case .runtimeNoSteps:
            return [
                "id": "runtime|homebrew|go|1.27", "kind": "runtime", "name": "go 1.27",
                "location": "/opt/homebrew/Cellar/go/1.27.2/bin/go",
                "reason": ["code": "security_fix", "label": "Security fix"],
                "effort": ["code": "update", "label": "Update, a few min"],
                "action": ["type": "update_app", "title": "Update stdlib to 1.27.4", "steps": [String]()],
            ]
        }
    }
}

// MARK: Pixels of a picture

/// pointColor gives the red, green and blue of the pixel at the point (`x`,
/// `y`) of a picture drawn at scale 2, from its top left corner, each from 0
/// to 1.
func pointColor(_ rep: NSBitmapImageRep, x: CGFloat, y: CGFloat) -> [Double] {
    var pixel = [Int](repeating: 0, count: 4)
    rep.getPixel(&pixel, atX: Int(x * 2), y: Int(y * 2))
    return pixel.prefix(3).map { Double($0) / 255 }
}

/// colorStep gives the largest difference of one channel between two
/// colors of `pointColor`.
func colorStep(_ a: [Double], _ b: [Double]) -> Double {
    zip(a, b).map { abs($0 - $1) }.max() ?? 0
}

/// bandSpread gives the spread of lightness over the pixels of `rect` of a
/// picture drawn at scale 2, in points from its top left corner: near 0 for
/// a band of plain ground, and large where words or marks show in it at full
/// strength.
func bandSpread(_ rep: NSBitmapImageRep, _ rect: CGRect) -> Double {
    var low = 1.0
    var high = 0.0
    for py in Int(rect.minY * 2)..<Int(rect.maxY * 2) {
        for px in Int(rect.minX * 2)..<Int(rect.maxX * 2) {
            let color = pointColor(rep, x: CGFloat(px) / 2, y: CGFloat(py) / 2)
            let lightness = color.reduce(0, +) / 3
            low = min(low, lightness)
            high = max(high, lightness)
        }
    }
    return max(high - low, 0)
}

/// hairlineY gives the y, in points, of the first pixel row under `start`
/// whose color at `x` differs from the color at `start`: the top of a
/// hairline that crosses a plain ground. It gives nil when the column does
/// not change down to `end`.
func hairlineY(_ rep: NSBitmapImageRep, x: CGFloat, from start: CGFloat, to end: CGFloat) -> CGFloat? {
    let ground = pointColor(rep, x: x, y: start)
    var py = Int(start * 2)
    while py < Int(end * 2) {
        if colorStep(pointColor(rep, x: x, y: CGFloat(py) / 2), ground) > 0.5 / 255 { return CGFloat(py) / 2 }
        py += 1
    }
    return nil
}
