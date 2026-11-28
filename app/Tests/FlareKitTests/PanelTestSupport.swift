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

    func rect(in size: CGSize) -> CGRect {
        let list = PanelTheme.listWidth
        switch self {
        case .list: return CGRect(x: 0, y: 0, width: list, height: size.height)
        case .pane: return CGRect(x: list, y: 0, width: size.width - list, height: size.height)
        case .actionBar: return CGRect(x: list, y: size.height - 54, width: size.width - list, height: 54)
        }
    }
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
