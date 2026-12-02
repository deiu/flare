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
// the repo. Until stage 4 of the plan of the two-part panel it writes only
// agent.png (B17): the pictures of the old popover went with it, and the
// homepage keeps its committed pictures until the new ones are drawn.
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

@MainActor
@Test(.enabled(if: siteImagesEnabled))
func writeTheSiteImages() async throws {
    // The Agent tab with access on.
    let runner = FakeSettingsRunner(stored: [])
    runner.access = true
    runner.accessSince = fakeEnableTime
    // The setup of one agent, so that the picture holds whole elements and no cut text.
    runner.setup = .success(try agentSetupFixture())
    let model = AgentModel(
        runner: runner, confirmer: FakeConfirmer(true),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"),
        claudeDesktop: FakeClaudeDesktop(file: URL(filePath: "/x/Flare.mcpb"), app: URL(filePath: "/x/Claude.app")))
    await model.load()
    model.choice = .claudeCode
    // The width of the old Settings window, so the picture of the homepage
    // keeps its size now that the tab takes the width of the pane (R838).
    let hosting = NSHostingView(
        rootView: AgentTab(model: model, question: PaneAccessQuestion()).frame(width: 480)
            .environment(\.colorScheme, .dark))
    hosting.frame.size = hosting.fittingSize
    hosting.layoutSubtreeIfNeeded()
    let rep = try #require(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds))
    hosting.cacheDisplay(in: hosting.bounds, to: rep)
    let agent = try #require(rep.cgImage)
    // The window is taller than its content; the crop sits below the last line.
    let agentTop = try #require(agent.cropping(to: CGRect(x: 0, y: 0, width: agent.width, height: min(agent.height, 680))))
    try writeSiteImage(agentTop, name: "agent")
}
