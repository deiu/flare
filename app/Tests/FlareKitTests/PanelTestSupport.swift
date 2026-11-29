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
    let hosting: NSHostingView<AnyView>
    let window: NSWindow
    let size: CGSize

    /// Holds `view` at `size` in `scheme`. The hosting view gets the
    /// appearance of the scheme too, so AppKit's own controls in it and the
    /// color pairs agree.
    init(_ view: some View, size: CGSize = PanelTheme.panelSize, scheme: ColorScheme = .dark) async {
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
        let list = PanelTheme.listWidth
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
    _ view: some View, name: String, size: CGSize = PanelTheme.panelSize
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
/// look, with no Settings (so no "Learn more"), and gives its pixels and its
/// height, so a test compares it with the band of a hosted panel
/// (`PanelRegion.statusZone`).
@MainActor
func zoneAlone(_ line: StatusLine) async throws -> (pixels: Data, height: CGFloat) {
    let width = PanelTheme.listWidth - 1
    let hosting = NSHostingView(
        rootView: StatusZone(
            line: line, canLearnMore: false, act: { _ in }, openHealth: {}, reduceMotion: false,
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
