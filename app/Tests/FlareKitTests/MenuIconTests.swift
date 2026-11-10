import AppKit
import Testing

@testable import FlareKit

// The menu bar icon (rulings R423 to R425): the attention image carries
// the orange dot with a gap around it and draws its glyph in the color of
// the appearance, the dim image is fainter than the idle one, and every
// image has the same size, so the status item never changes its width.

/// Pixels is one image drawn into an sRGB bitmap at `scale` (2 by default,
/// as on a Retina menu bar), on a clear ground, under one appearance.
private struct Pixels {
    let rep: NSBitmapImageRep
    let scale: CGFloat

    @MainActor
    init(_ image: NSImage, appearance: NSAppearance.Name, scale: CGFloat = 2) throws {
        self.scale = scale
        let width = Int(image.size.width * scale)
        let height = Int(image.size.height * scale)
        rep = try #require(
            NSBitmapImageRep(
                bitmapDataPlanes: nil, pixelsWide: width, pixelsHigh: height, bitsPerSample: 8,
                samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
                bytesPerRow: 0, bitsPerPixel: 0))
        let context = try #require(NSGraphicsContext(bitmapImageRep: rep))
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = context
        try #require(NSAppearance(named: appearance)).performAsCurrentDrawingAppearance {
            image.draw(in: NSRect(x: 0, y: 0, width: width, height: height))
        }
        context.flushGraphics()
        NSGraphicsContext.restoreGraphicsState()
    }

    /// colors gives the color of each pixel whose alpha is above `alpha`,
    /// with the color components not premultiplied.
    func colors(alphaAbove alpha: CGFloat) -> [(r: CGFloat, g: CGFloat, b: CGFloat, a: CGFloat)] {
        var out: [(CGFloat, CGFloat, CGFloat, CGFloat)] = []
        for y in 0..<rep.pixelsHigh {
            for x in 0..<rep.pixelsWide {
                guard let c = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB), c.alphaComponent > alpha else { continue }
                out.append((c.redComponent, c.greenComponent, c.blueComponent, c.alphaComponent))
            }
        }
        return out
    }

    /// grayAlphas gives the alpha of each gray pixel (the glyph, not the
    /// orange dot) that lies whole between `inner` and `outer` points from
    /// `center`, a point in points from the top left of the image.
    func grayAlphas(around center: CGPoint, from inner: CGFloat, to outer: CGFloat) -> [CGFloat] {
        // Half the diagonal of a pixel, in points: a pixel whose center is
        // this far inside the ring has no part outside it.
        let margin = 0.5.squareRoot() / scale
        var out: [CGFloat] = []
        for y in 0..<rep.pixelsHigh {
            for x in 0..<rep.pixelsWide {
                let distance = hypot((CGFloat(x) + 0.5) / scale - center.x, (CGFloat(y) + 0.5) / scale - center.y)
                guard distance >= inner + margin, distance <= outer - margin,
                    let c = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB), c.alphaComponent > 0,
                    abs(c.redComponent - c.greenComponent) < 0.1, abs(c.greenComponent - c.blueComponent) < 0.1
                else { continue }
                out.append(c.alphaComponent)
            }
        }
        return out
    }

    var maxAlpha: CGFloat {
        colors(alphaAbove: 0).map(\.a).max() ?? 0
    }

    /// orangeCount counts the pixels of the dot's orange: red high, green
    /// in the middle, blue low. A white, black or gray glyph has none.
    var orangeCount: Int {
        colors(alphaAbove: 0.5).filter { $0.r > 0.8 && $0.g > 0.45 && $0.g < 0.8 && $0.b < 0.3 }.count
    }
}

private let states: [IconState] = [.idle, .noResult, .attention(count: 3)]

@MainActor
@Test func onlyTheAttentionIconHasTheOrangeDot() throws {
    for appearance in [NSAppearance.Name.aqua, .darkAqua] {
        #expect(try Pixels(MenuIcon.image(for: .attention(count: 3)), appearance: appearance).orangeCount > 4)
        #expect(try Pixels(MenuIcon.image(for: .idle), appearance: appearance).orangeCount == 0)
        #expect(try Pixels(MenuIcon.image(for: .noResult), appearance: appearance).orangeCount == 0)
    }
    // macOS colors a template image for the menu bar, which would turn the
    // orange dot gray; the other two must be templates to get that color.
    #expect(!MenuIcon.image(for: .attention(count: 1)).isTemplate)
    #expect(MenuIcon.image(for: .idle).isTemplate)
    #expect(MenuIcon.image(for: .noResult).isTemplate)
}

// The attention image is not a template, so it picks its glyph color
// itself. This test proves only the branch in its drawing handler: the same
// image, drawn under a dark and then a light drawing appearance
// (performAsCurrentDrawingAppearance), gives a light and then a dark glyph.
// Whether the real menu bar redraws it with its own appearance is checked
// by the owner (docs/QA.md, section 4c, step 31).
@MainActor
@Test(arguments: [(NSAppearance.Name.darkAqua, true), (.aqua, false)])
func theAttentionGlyphFollowsTheAppearance(appearance: NSAppearance.Name, light: Bool) throws {
    let glyph = try Pixels(MenuIcon.image(for: .attention(count: 2)), appearance: appearance)
        .colors(alphaAbove: 0.5)
        .filter { abs($0.r - $0.g) < 0.1 && abs($0.g - $0.b) < 0.1 }
    try #require(glyph.count > 10, "the glyph has no opaque gray pixels")
    let mean = glyph.map { ($0.r + $0.g + $0.b) / 3 }.reduce(0, +) / CGFloat(glyph.count)
    if light {
        #expect(mean > 0.8)
    } else {
        #expect(mean < 0.2)
    }
}

// Ruling R425: the tip of the spark's right arm ends about 2.5 points from
// the center of the dot, so without a gap the two touch and read as one
// blot. The glyph must leave the ring between the dot (radius 2) and the
// gap (radius 2.8) empty. Scale 8 leaves many whole pixels in that ring.
@MainActor
@Test(arguments: [NSAppearance.Name.aqua, .darkAqua])
func theAttentionGlyphLeavesAGapAroundTheDot(appearance: NSAppearance.Name) throws {
    let pixels = try Pixels(MenuIcon.image(for: .attention(count: 2)), appearance: appearance, scale: 8)
    let ring = pixels.grayAlphas(around: CGPoint(x: 17.25, y: 2.0), from: 2.0, to: 2.8)
    #expect(ring.allSatisfy { $0 < 0.02 }, "glyph ink in the gap: \(ring.max() ?? 0)")
}

// Ruling R424: the dim glyph shows dim because its mask has a lower alpha;
// the menu bar gives both templates the same color.
@MainActor
@Test func theNoResultIconIsFainterThanTheIdleIcon() throws {
    let idle = try Pixels(MenuIcon.image(for: .idle), appearance: .aqua).maxAlpha
    let dim = try Pixels(MenuIcon.image(for: .noResult), appearance: .aqua).maxAlpha
    #expect(idle > 0.9)
    #expect(dim < idle * 0.75)
}

// The status item takes the width of its image, so one width for every
// state keeps the icons beside it from moving (ruling R423).
@MainActor
@Test func everyIconHasTheSameWidth() {
    let widths = states.map { MenuIcon.image(for: $0).size.width }
    #expect(Set(widths).count == 1)
}

// Ruling R551: the image has no count since ruling R423, so VoiceOver reads
// the count of the Urgent things shown.
@Test(arguments: [
    (IconState.idle, "Flare"),
    (.noResult, "Flare, no scan result yet"),
    (.attention(count: 1), "Flare, 1 urgent thing"),
    (.attention(count: 4), "Flare, 4 urgent things"),
])
func theVoiceOverLabelSaysUrgent(state: IconState, label: String) {
    #expect(MenuIcon.accessibilityLabel(for: state) == label)
}
