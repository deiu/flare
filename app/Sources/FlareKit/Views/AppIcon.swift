import AppKit
import CoreGraphics
import SwiftUI

// The app icon: the arc flare of board E, candidate A (owner), in the lavender
// accent on a dark rounded square, with the spark filled as on the board
// (boards/IconOptions.dc.html). It draws ArcTrail and ArcSpark of
// MenuIcon.swift, so the app icon and the menu bar icon never drift apart.
// The app does not call this code: the bundle carries the committed
// app/Resources/AppIcon.icns, and scripts/make-app-icon.sh makes that file
// again with the FlareIcon program. The drawing is here and not in FlareIcon
// because the two shapes are internal to FlareKit.
//
// The grid and the small-size rules are ruling R295: the square is 824 of
// 1024 pixels, as in Apple's macOS icon template, so the 100 pixel margin
// keeps room for the shadow; the glyph is a little bigger below 64 pixels,
// and the stroke never goes below 1 pixel.

/// AppIcon draws the Flare app icon with CoreGraphics only, off screen, so
/// the generator needs no window, no app and no main thread.
public enum AppIcon {
    /// image draws the icon on a square canvas of `pixels` pixels. Every size
    /// of the iconset comes from this one drawing, scaled by the pixel size.
    public static func image(pixels: Int) -> CGImage? {
        guard pixels > 0,
            let space = CGColorSpace(name: CGColorSpace.sRGB),
            let ctx = CGContext(
                data: nil, width: pixels, height: pixels, bitsPerComponent: 8, bytesPerRow: 0,
                space: space, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
        else { return nil }

        let n = CGFloat(pixels)
        let k = n / 1024
        // The shapes use SwiftUI coordinates, where y grows down, and a bitmap
        // context has y up; without this flip the trail would fall from the
        // top left to a spark at the bottom right.
        ctx.translateBy(x: 0, y: n)
        ctx.scaleBy(x: 1, y: -1)

        // Apple's template puts a 824 pixel square at 100 pixels in the 1024
        // canvas, with corners of about 22.5 percent. The continuous corners
        // give the macOS squircle and not a plain rounded rectangle.
        let side = 824 * k
        let tileRect = CGRect(x: 100 * k, y: 100 * k, width: side, height: side)
        let tile = RoundedRectangle(cornerRadius: side * 0.225, style: .continuous)
            .path(in: tileRect).cgPath

        // A soft shadow under the square, as in Apple's template. Shadow
        // offsets ignore the flip above, so a negative height points down.
        ctx.saveGState()
        ctx.setShadow(
            offset: CGSize(width: 0, height: -10 * k), blur: 20 * k,
            color: CGColor(gray: 0, alpha: 0.3))
        ctx.addPath(tile)
        ctx.setFillColor(cgColor(Theme.surface))
        ctx.fillPath()
        ctx.restoreGState()

        // The lighter edge of the board is 1 pixel on its 112 pixel and its 32
        // pixel icon, so it scales with the square and never gets thinner than
        // 1 pixel. Only the inner half of the line is inside the clip.
        let edge = max(side / 112, 1)
        ctx.saveGState()
        ctx.addPath(tile)
        ctx.clip()
        ctx.addPath(tile)
        ctx.setLineWidth(edge * 2)
        ctx.setStrokeColor(cgColor(edgeColor))
        ctx.strokePath()
        ctx.restoreGState()

        // The board draws the 16 point glyph box at 64 of 112 pixels, centered
        // in the square. Below 64 pixels the box grows to 72 of 112, because
        // at 64 of 112 the spark of the 16 pixel file is a blob of about 3
        // pixels; a bigger box would push the spark into the edge line.
        // ArcTrail and ArcSpark scale by the box width only and ignore its
        // origin, so the context moves to the box instead.
        let box = side * (pixels < 64 ? 72.0 / 112 : 64.0 / 112)
        ctx.saveGState()
        ctx.translateBy(x: tileRect.midX - box / 2, y: tileRect.midY - box / 2)
        let glyphRect = CGRect(x: 0, y: 0, width: box, height: box)
        let trail = ArcTrail().path(in: glyphRect).cgPath
        let spark = ArcSpark().path(in: glyphRect).cgPath
        // The menu bar stroke is 1.5 of 16 points. In the 16 pixel file that
        // is under 1 pixel and the trail fades out, so it stops at 1 pixel.
        ctx.setLineWidth(max(box * 1.5 / 16, 1))
        ctx.setLineCap(.round)
        ctx.setLineJoin(.round)
        ctx.setFillColor(cgColor(Theme.accent))
        ctx.setStrokeColor(cgColor(Theme.accent))
        ctx.addPath(spark)
        ctx.fillPath()
        ctx.addPath(spark)
        ctx.strokePath()
        ctx.addPath(trail)
        ctx.strokePath()
        ctx.restoreGState()

        return ctx.makeImage()
    }

    /// edgeColor is the lighter edge line of the board's app icon. Theme has
    /// no color for it, because no view of the popover uses it.
    static let edgeColor = Color(hex: 0x2B303A)

    /// cgColor gives the sRGB form of a Theme color, so the PNG files carry
    /// the exact hex values of the board.
    static func cgColor(_ color: Color) -> CGColor {
        let ns = NSColor(color).usingColorSpace(.sRGB) ?? NSColor(color)
        return ns.cgColor
    }
}
