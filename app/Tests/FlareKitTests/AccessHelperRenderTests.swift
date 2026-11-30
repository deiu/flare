import AppKit
import Foundation
import SwiftUI
import Testing
import UniformTypeIdentifiers

@testable import FlareKit

// The render test of the drag helper in the look of the two-part panel (plan
// of the two-part panel, Task 15). It draws only the content view of the
// helper, never its NSPanel, because a test process must not put a window on
// the owner's screen, and it needs no System Settings. The pictures go to the
// render folder as panel-drag-helper.png and panel-drag-helper-light.png, so
// a person can put them next to the panel pictures.

/// HelperContentView holds the AppKit content of the helper in SwiftUI, so
/// `renderPanel` draws it as it draws the views of the panel: in a window
/// that never shows, under the appearance of each scheme.
private struct HelperContentView: NSViewRepresentable {
    func makeNSView(context: Context) -> HelperContent { makeHelperContent() }
    func updateNSView(_ nsView: HelperContent, context: Context) {}
}

/// makeHelperContent builds the content view as the panel builds it, with
/// the generic app icon of macOS in place of Flare's (a test has no app
/// icon) and a generic bundle path, which a render never drags.
@MainActor
private func makeHelperContent() -> HelperContent {
    HelperContent(
        icon: NSWorkspace.shared.icon(for: .applicationBundle),
        bundle: URL(fileURLWithPath: "/Applications/Example.app"), onClose: {}, onDragEnd: { _ in })
}

// The ground of the helper is the ground of the panel (`ink1`) in each
// scheme, and it follows the appearance of the view, not that of this Mac:
// the layer color is a fixed CGColor that `updateLayer` resolves again. A
// pixel of the ground, under the words, is compared with the token. The
// words, the arrow and the close button cover too few pixels for a check
// here; a person reads them in the two pictures. The size is the size that
// the panel takes from its content.
@Test @MainActor func theDragHelperHasTheGroundOfThePanelInBothSchemes() async throws {
    let content = makeHelperContent()
    content.layoutSubtreeIfNeeded()
    let size = content.fittingSize
    let images = try await renderPanel(HelperContentView(), name: "drag-helper", size: size)
    for (image, scheme) in [(images.dark, ColorScheme.dark), (images.light, .light)] {
        let rep = NSBitmapImageRep(cgImage: image)
        // Under the two lines of words, away from the edge and the icon.
        let pixel = try #require(rep.colorAt(x: rep.pixelsWide * 5 / 9, y: rep.pixelsHigh * 7 / 8)?.usingColorSpace(.sRGB))
        let ground = try rgba(PanelTheme.ink1, scheme)
        let drawn = [pixel.redComponent, pixel.greenComponent, pixel.blueComponent].map { Double($0) }
        for (part, want) in zip(drawn, ground) {
            #expect(abs(part - want) < 0.02, "the ground of the \(scheme) helper is \(drawn), not ink1 \(ground)")
        }
    }
}
