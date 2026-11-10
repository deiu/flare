import AppKit
import ImageIO

// The menu bar icon of the owner's design of 2026-11-08: the spark and the
// trail. scripts/extract-icons.py draws the glyph from points traced on the
// design as two masks (MenuGlyphData), and this file only fills them
// (rulings R423 and R425). The canvas is 20 x 18 points in every
// state: the glyph is the 18 point square at the left, and the 2 points at
// the right leave room for the dot of the attention state, so the status
// item never changes its width.

/// MenuIcon makes the image of the menu bar icon for each icon state, and
/// the words that VoiceOver reads for it.
public enum MenuIcon {
    /// size is the canvas of every state, in points. It fits the 22 point
    /// menu bar.
    static let size = NSSize(width: 20, height: 18)
    /// The glyph mask covers this square of the canvas; AppKit draws images
    /// with y up, so y 0 is the bottom edge.
    static let glyphRect = NSRect(x: 0, y: 0, width: 18, height: 18)
    /// The orange of the design's dot. A template image cannot carry it, so
    /// the attention image is not a template (ruling R423).
    static let dotColor = NSColor(srgbRed: 0xFC / 255, green: 0xA5 / 255, blue: 0x1B / 255, alpha: 1)
    /// The dot of the design has a radius of 1.3 points at this scale; 2
    /// points keep it visible in the menu bar (ruling R423). Its center is
    /// (17.25, 2.0) points from the top left of the canvas.
    static let dotRect = NSRect(x: 17.25 - 2, y: 18 - 2.0 - 2, width: 4, height: 4)
    /// The attention glyph is not drawn within 0.8 points of the dot, so the
    /// dot never touches the tip of the spark's right arm and both read as
    /// two shapes in the menu bar (ruling R425).
    static let dotGap = dotRect.insetBy(dx: -0.8, dy: -0.8)

    /// image gives the menu bar image for `state`. Idle and no result are
    /// template images, so macOS colors them for a light or a dark menu bar;
    /// the no-result mask has a lower alpha by itself, so it shows dim in
    /// both (ruling R424). The attention image draws its own colors.
    public static func image(for state: IconState) -> NSImage {
        switch state {
        case .idle: images.idle
        case .noResult: images.noResult
        case .attention: images.attention
        }
    }

    /// accessibilityLabel gives what VoiceOver reads for the icon. The image
    /// has no count since ruling R423, so the count of the Urgent things
    /// shown is here (ruling R551).
    public static func accessibilityLabel(for state: IconState) -> String {
        switch state {
        case .idle: "Flare"
        case .noResult: "Flare, no scan result yet"
        case .attention(let count): count == 1 ? "Flare, 1 urgent thing" : "Flare, \(count) urgent things"
        }
    }

    /// The three images are made once: the masks are decoded from their PNG
    /// data on the first use, and the attention image picks its glyph color
    /// each time it draws, so one image serves every appearance. NSImage is
    /// not Sendable; these images are only read after they are made, which
    /// is why the unchecked box is safe.
    private struct Images: @unchecked Sendable {
        let idle: NSImage
        let noResult: NSImage
        let attention: NSImage
    }

    private static let images: Images = {
        let idle = mask(MenuGlyphData.idle)
        let dim = mask(MenuGlyphData.dim)
        return Images(
            idle: templateImage(idle), noResult: templateImage(dim), attention: attentionImage(idle))
    }()

    /// templateImage fills the mask in black and marks the image as a
    /// template; macOS then draws it in the menu bar color, also while the
    /// status item is pressed.
    private static func templateImage(_ mask: CGImage?) -> NSImage {
        let image = NSImage(size: size, flipped: false) { _ in
            fill(mask, with: .black)
            return true
        }
        image.isTemplate = true
        return image
    }

    /// attentionImage draws the glyph in the color of the current drawing
    /// appearance, white for a dark one and black for a light one, as macOS
    /// draws a template, with a gap around the dot, and then the orange dot.
    private static func attentionImage(_ mask: CGImage?) -> NSImage {
        let image = NSImage(size: size, flipped: false) { _ in
            let dark = NSAppearance.currentDrawing().bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
            fill(mask, with: dark ? .white : .black, except: dotGap)
            dotColor.setFill()
            NSBezierPath(ovalIn: dotRect).fill()
            return true
        }
        image.isTemplate = false
        return image
    }

    /// fill paints `color` through the glyph mask into the current context,
    /// but not inside the circle `gap`. The gap is a clip and not a clear
    /// fill, because the handler may draw straight into the context of the
    /// menu bar, and a clear fill would cut a hole into what is under the
    /// icon. With no mask (data that did not decode) it paints nothing, so
    /// the worst case is an empty icon and never a crash at launch.
    private static func fill(_ mask: CGImage?, with color: NSColor, except gap: NSRect? = nil) {
        guard let mask, let ctx = NSGraphicsContext.current?.cgContext else { return }
        ctx.saveGState()
        if let gap {
            ctx.addRect(glyphRect)
            ctx.addEllipse(in: gap)
            ctx.clip(using: .evenOdd)
        }
        ctx.clip(to: glyphRect, mask: mask)
        ctx.setFillColor(color.cgColor)
        ctx.fill(glyphRect)
        ctx.restoreGState()
    }

    /// mask decodes one glyph mask: a grayscale PNG where the gray level is
    /// the alpha. CGContext.clip(to:mask:) takes a gray image as an alpha
    /// mask only in a device gray color space with no alpha, and a decoded
    /// PNG has a calibrated gray space, so the pixels are drawn again into a
    /// device gray bitmap.
    static func mask(_ base64: String) -> CGImage? {
        guard let data = Data(base64Encoded: base64),
            let source = CGImageSourceCreateWithData(data as CFData, nil),
            let png = CGImageSourceCreateImageAtIndex(source, 0, nil),
            let ctx = CGContext(
                data: nil, width: png.width, height: png.height, bitsPerComponent: 8, bytesPerRow: 0,
                space: CGColorSpaceCreateDeviceGray(), bitmapInfo: CGImageAlphaInfo.none.rawValue)
        else { return nil }
        ctx.draw(png, in: CGRect(x: 0, y: 0, width: png.width, height: png.height))
        return ctx.makeImage()
    }
}
