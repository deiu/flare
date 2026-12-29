import AppKit
import SwiftUI

// The illustration of the all clear pane: a laptop with a list, a shield with
// a check mark, a folder and a box (`app/Resources/art/all-clear.svg`, whose
// text is `AllClearArtData.svg`). The file keeps a palette for each scheme in
// its style block, for a preview in a browser. The app cannot use it:
// NSImage picks the rules of `prefers-color-scheme` by the appearance of the
// Mac, and the panel has its own appearance choice in Settings, so the app
// puts in rules for the one scheme that the view draws, from the tokens of
// `Theme.allClearArt`.

/// AllClearArt draws the all clear illustration in the colors of the color
/// scheme of its environment, at the aspect ratio of its view box. It is
/// decorative, so VoiceOver skips it.
struct AllClearArt: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Group {
            if let image = AllClearArt.image(scheme) {
                Image(nsImage: image)
                    .resizable()
                    .aspectRatio(image.size, contentMode: .fit)
            } else {
                PanelFlare()
            }
        }
        .accessibilityHidden(true)
    }

    /// The image of each scheme. The text of the drawing never changes while
    /// the app runs, and the tokens do not either, so one image for each
    /// scheme lasts for the life of the app.
    @MainActor private static var images: [ColorScheme: NSImage] = [:]

    /// image gives the illustration for `scheme`, or nil when AppKit cannot
    /// read the drawing; the view then shows the mark of the app.
    @MainActor
    static func image(_ scheme: ColorScheme) -> NSImage? {
        if let image = images[scheme] { return image }
        guard let image = NSImage(data: Data(svg(scheme).utf8)) else { return nil }
        images[scheme] = image
        return image
    }

    /// svg gives the text of the drawing with its style block replaced by
    /// `palette(scheme)`.
    @MainActor
    static func svg(_ scheme: ColorScheme) -> String {
        let text = AllClearArtData.svg
        guard let start = text.range(of: #"<style id="palette">"#),
            let end = text.range(of: "</style>", range: start.upperBound..<text.endIndex)
        else { return text }
        return text.replacingCharacters(
            in: start.lowerBound..<end.upperBound, with: #"<style id="palette">"# + palette(scheme) + "</style>")
    }

    /// palette gives one CSS rule for each role of `Theme.allClearArt`, in
    /// the form of its token for `scheme`. An opacity of 1 gets no property,
    /// so a shape that sets its own opacity (the light face of the box in
    /// the list) keeps it: a rule of a class wins over an attribute.
    @MainActor
    static func palette(_ scheme: ColorScheme) -> String {
        Theme.allClearArt.map { role in
            let (token, opacity) = scheme == .dark ? role.dark : role.light
            let paint = role.paint.rawValue
            var rule = ".\(role.name){\(paint):\(Theme.hex(token, scheme))"
            if opacity < 1 { rule += ";\(paint)-opacity:\(opacity)" }
            return rule + "}"
        }.joined()
    }
}

/// The flare from the app icon has no tile, so the smoke fades into the
/// panel in either appearance. It makes no claim about the scan result.
struct PanelFlare: View {
    private static let image = Data(base64Encoded: PanelFlareData.png).flatMap { NSImage(data: $0) }

    var body: some View {
        if let image = Self.image {
            Image(nsImage: image)
                .resizable()
                .interpolation(.high)
                .frame(width: 112, height: 112)
                .accessibilityHidden(true)
        } else {
            PanelMark(lit: false, size: 64, outline: true)
        }
    }
}
