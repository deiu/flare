import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The render folder of every render test, the menu bar icon and the
// pictures of the homepage. The views of the panel draw in the files
// `Panel*RenderTests.swift` (`renderPanel` of `PanelTestSupport.swift`);
// Settings and the welcome window have their own files.

/// Two checkouts of the repo, run in parallel, must not write their pictures
/// into one folder, or each would look at the other's.
@Test func eachCheckoutHasItsOwnRenderFolder() {
    let a = renderFolder(packageFile: "/work/one/app/Tests/FlareKitTests/RenderTests.swift")
    let b = renderFolder(packageFile: "/work/two/app/Tests/FlareKitTests/RenderTests.swift")
    let again = renderFolder(packageFile: "/work/one/app/Tests/FlareKitTests/PanelShellRenderTests.swift")
    #expect(a != b)
    #expect(a == again)
}

private let renderedFolder = renderFolder()

// The menu bar icon at scale 8, twice side by side: on white under a light
// appearance and on a dark gray under a dark one. The menu bar colors a
// template image itself, so the render tints the idle and no-result images
// as the menu bar does (black on light, white on dark); the attention image
// picks its own colors. The test supplies that ink for the templates, so for
// them it proves only that the mask is not empty; for the attention image
// it also proves that its own glyph color shows on both grounds.
@MainActor
@Test(arguments: [(IconState.idle, "icon-idle"), (.attention(count: 4), "icon-attention"), (.noResult, "icon-no-result")])
func theMenuIconRenders(state: IconState, name: String) throws {
    let scale: CGFloat = 8
    let pad: CGFloat = 2
    let icon = MenuIcon.image(for: state)
    let panel = NSSize(width: (icon.size.width + 2 * pad) * scale, height: (icon.size.height + 2 * pad) * scale)
    let rep = try #require(
        NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: Int(panel.width * 2), pixelsHigh: Int(panel.height),
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
            bytesPerRow: 0, bitsPerPixel: 0))
    let context = try #require(NSGraphicsContext(bitmapImageRep: rep))
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = context
    let looks: [(NSAppearance.Name, NSColor, NSColor)] = [
        (.aqua, .white, .black), (.darkAqua, NSColor(white: 0.17, alpha: 1), .white),
    ]
    for (index, (name, ground, ink)) in looks.enumerated() {
        let appearance = try #require(NSAppearance(named: name))
        let frame = NSRect(x: CGFloat(index) * panel.width, y: 0, width: panel.width, height: panel.height)
        ground.setFill()
        frame.fill()
        let glyph = frame.insetBy(dx: pad * scale, dy: pad * scale)
        // The icon goes into a layer of its own, so the tint of a template
        // touches only the icon's pixels and not the ground.
        let layer = NSImage(size: glyph.size, flipped: false) { rect in
            appearance.performAsCurrentDrawingAppearance {
                icon.draw(in: rect)
                if icon.isTemplate {
                    ink.setFill()
                    rect.fill(using: .sourceAtop)
                }
            }
            return true
        }
        appearance.performAsCurrentDrawingAppearance {
            layer.draw(in: glyph)
        }
    }
    context.flushGraphics()
    NSGraphicsContext.restoreGraphicsState()
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = renderedFolder.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    // Each panel has pixels far from its ground color: for a template this
    // means that the mask is not empty, because the ink is the test's own.
    for index in 0..<2 {
        let ground = try #require(rep.colorAt(x: index * Int(panel.width) + 1, y: 1))
        var marked = 0
        for y in 0..<Int(panel.height) {
            for x in (index * Int(panel.width))..<((index + 1) * Int(panel.width)) {
                guard let c = rep.colorAt(x: x, y: y) else { continue }
                let diff = abs(c.redComponent - ground.redComponent) + abs(c.greenComponent - ground.greenComponent)
                    + abs(c.blueComponent - ground.blueComponent)
                if diff > 0.6 { marked += 1 }
            }
        }
        #expect(marked > 100, "\(name): the glyph does not show in panel \(index)")
    }
}

// The pictures of the homepage (feed-less site design, spec 4). They are
// drawn with test data, never with the owner's scan, and written to
// site/images/ of the repo, which `make site-images` commits to the working
// tree. The test is off in a normal run, so `swift test` never writes into
// the repo. Each picture is a state of a panel render test, drawn dark at
// scale 2, and cut from the panel by code, so one run writes every picture
// of the app on the page and no such picture is cut by hand.
private let siteImagesEnabled = ProcessInfo.processInfo.environment["FLARE_WRITE_SITE_IMAGES"] == "1"

/// writeSiteImage writes a picture as PNG to site/images/<name>.png of the
/// repo that holds this file.
private func writeSiteImage(_ image: CGImage, name: String, filePath: String = #filePath) throws {
    var root = URL(filePath: filePath)
    for _ in 0..<4 { root.deleteLastPathComponent() }
    let folder = root.appending(path: "site/images", directoryHint: .isDirectory)
    try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
    let rep = NSBitmapImageRep(cgImage: image)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    try png.write(to: folder.appending(path: "\(name).png"))
    print("site image: \(name).png \(image.width)x\(image.height)")
}

/// siteShot draws `rect` of `view`, held at the size of the panel in the
/// dark scheme, at scale 2.
@MainActor
private func siteShot(_ view: some View, _ rect: CGRect) async throws -> CGImage {
    let host = await HostedPanel(view, scheme: .dark)
    return try #require(try await host.image(of: rect).cgImage)
}

/// contentBottom gives the lowest row of `image`, in points from its top,
/// whose pixels differ from the ground of the pane, so a crop can end under
/// the last content of a view whose height depends on its words. The
/// ground is read in the bottom left corner, which the views of the pane
/// leave empty.
private func contentBottom(_ image: CGImage) throws -> CGFloat {
    let rep = NSBitmapImageRep(cgImage: image)
    let ground = try #require(rep.colorAt(x: 4, y: rep.pixelsHigh - 4))
    for y in stride(from: rep.pixelsHigh - 1, through: 0, by: -1) {
        for x in stride(from: 0, to: rep.pixelsWide, by: 2) {
            guard let c = rep.colorAt(x: x, y: y) else { continue }
            let diff = abs(c.redComponent - ground.redComponent) + abs(c.greenComponent - ground.greenComponent)
                + abs(c.blueComponent - ground.blueComponent)
            if diff > 0.06 { return CGFloat(y + 1) / 2 }
        }
    }
    return 0
}

@MainActor
@Test(.enabled(if: siteImagesEnabled))
func writeTheSiteImages() async throws {
    let size = Theme.panelSize
    let pane = PanelRegion.pane.rect(in: size)
    // The pane above its action bar: the bar holds only the button of the
    // pane, which the page does not need, and a cut there ends in the fade
    // of the page (`.shot.cut`).
    let paneAboveBar = CGRect(x: pane.minX, y: 0, width: pane.width, height: size.height - ActionBar.height)

    // The hero: the whole panel on the Urgent tab, with the first update in
    // the pane ("Do this first"), as `panel-slice`. It has no "Update" pill,
    // because an update of Flare itself is not what the page shows.
    let slice = try sliceOutput()
    let presenter = Presenter()
    let now = slice.generated.addingTimeInterval(120)
    presenter.apply(.output(slice), now: now)
    var hero = PanelView(presenter: presenter, model: PanelModel(), now: now, scanNow: {})
    hero.exists = { _ in true }
    try writeSiteImage(try await siteShot(hero, CGRect(origin: .zero, size: size)), name: "panel")
    // The same state with the pane alone, for the top of the page on a
    // phone: the whole panel is 780 points wide and would show there at less
    // than half its size, too small to read.
    try writeSiteImage(try await siteShot(hero, pane), name: "update")

    // The list column alone, with a heading in each tone, as `list-groups`.
    // It leaves out the edge line at the right of the column, which would
    // read as a frame on the page.
    let list = CGRect(x: 0, y: 0, width: Theme.listWidth - 1, height: size.height)
    try writeSiteImage(try await siteShot(try siteListPanel(), list), name: "list")

    // The pane of a repo with its fix plan, as `panel-plan`. The plan is
    // longer than the pane, so the page fades the cut (`.shot.cut`).
    try writeSiteImage(try await siteShot(try sitePlanPanel(), paneAboveBar), name: "plan")

    // Settings on Agent Access with access on and the setup of Claude Code.
    // The tab is shorter than the pane, so the crop ends under its last line,
    // with the margin of the pane below it.
    let agentPane = try await siteShot(try await siteAgentPanel(), paneAboveBar)
    let agentHeight = min(paneAboveBar.height, (try contentBottom(agentPane) + 24).rounded(.up))
    let agent = try #require(agentPane.cropping(to: CGRect(x: 0, y: 0, width: agentPane.width, height: Int(agentHeight * 2))))
    try writeSiteImage(agent, name: "agent")

    // The pane of an update after "Check again" with the result "Fixed", as
    // `check-fixed`: the header, the result and the first three fixed flaws.
    // The crop ends just above the hairline under the third flaw, so no line
    // of text is cut.
    let check = CGRect(x: pane.minX, y: 0, width: pane.width, height: 350)
    let checkImage = try await siteShot(try await siteCheckFixedPanel(), check)
    // The height is a fixed number, so a row that changes its height can
    // move a line of text into the cut. The writer then stops, and the
    // number gets a new value.
    let lastPoints = CGRect(x: 0, y: check.height - 4, width: check.width, height: 4)
    try #require(
        bandSpread(NSBitmapImageRep(cgImage: checkImage), lastPoints) < 0.02,
        "check.png: the cut goes through content; give the crop a new height")
    try writeSiteImage(checkImage, name: "check")

    // The Network pane with a live outgoing tool connection, its process
    // details and the Block / Allow / Reviewed action bar.
    try writeSiteImage(try await siteShot(try siteNetworkPanel(), pane), name: "network")
}
