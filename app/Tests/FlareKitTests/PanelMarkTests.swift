import AppKit
import CoreGraphics
import SwiftUI
import Testing

@testable import FlareKit

// The mark of the header and of the all clear pane follows the menu bar
// icon: the trail runs into the spark. The geometry is data
// (`MarkGeometry`), so the test reads where the trail ends.

/// inside says whether `point` lies inside the closed polygon `outline`,
/// by the even-odd rule.
private func inside(_ point: CGPoint, _ outline: [CGPoint]) -> Bool {
    var crossings = 0
    for i in outline.indices {
        let a = outline[i]
        let b = outline[(i + 1) % outline.count]
        if (a.y > point.y) != (b.y > point.y) {
            let x = a.x + (point.y - a.y) / (b.y - a.y) * (b.x - a.x)
            if point.x < x { crossings += 1 }
        }
    }
    return crossings % 2 == 1
}

// The end of the trail meets the body of the spark: its center and both
// corners of its end lie inside the outline of the spark, and the trail
// heads at the center of the spark at its end, within a quarter of the
// waist of the spark.
@Test func theTrailEndsInTheSpark() {
    let spark = MarkGeometry.sparkOutline
    #expect(inside(MarkGeometry.trailEnd, spark), "the end of the trail is not in the spark")
    let outline = MarkGeometry.trailOutline()
    #expect(inside(outline[0], spark) && inside(outline[outline.count - 1], spark), "the end is not in the spark")
    let end = MarkGeometry.trailEnd
    let direction = MarkGeometry.trailEndDirection
    let length = (direction.dx * direction.dx + direction.dy * direction.dy).squareRoot()
    let center = MarkGeometry.sparkCenter
    // The distance from the center to the line of the end of the trail.
    let miss = abs(direction.dx * (center.y - end.y) - direction.dy * (center.x - end.x)) / length
    #expect(miss < MarkGeometry.sparkRadii.inner / 4, "the trail heads \(miss) points past the center")
}

/// inkReach gives the pixels that ink joins to the pixel at `start` (8
/// neighbors) in a picture drawn at scale 2, `rep`. A pixel is ink when one
/// of its channels differs from `ground` by more than `least`.
private func inkReach(_ rep: NSBitmapImageRep, from start: (Int, Int), ground: [Double], least: Double) -> Set<Int> {
    let (width, height) = (rep.pixelsWide, rep.pixelsHigh)
    func ink(_ x: Int, _ y: Int) -> Bool {
        colorStep(pointColor(rep, x: CGFloat(x) / 2, y: CGFloat(y) / 2), ground) > least
    }
    var reached: Set<Int> = []
    var queue = [start]
    while let (x, y) = queue.popLast() {
        guard x >= 0, y >= 0, x < width, y < height, !reached.contains(y * width + x), ink(x, y) else { continue }
        reached.insert(y * width + x)
        for dy in -1...1 {
            for dx in -1...1 where dx != 0 || dy != 0 {
                queue.append((x + dx, y + dy))
            }
        }
    }
    return reached
}

// The mark alone, at the 20 points of the header and the 64 points of the
// all clear pane, lit and not lit, and the outline form of the all clear
// pane, in both schemes, to read next to the menu bar icon. In the drawn
// mark of the header the trail runs into the spark, as on the menu bar icon
// (R833), so the ink of the spark and the ink of the tail of
// the trail are one shape, lit and not lit, in both schemes. A pixel is ink
// when it differs from the ground by more than half of the step from the
// ground to the trail, so the soft edge of a shape and the faint part of the
// glow of a lit spark do not count.
@MainActor
@Test func theTrailRunsIntoTheSparkInTheDrawnMark() async throws {
    let marks: [(String, PanelMark)] = [
        ("mark-20", PanelMark(lit: false)),
        ("mark-20-lit", PanelMark(lit: true)),
        ("mark-64", PanelMark(lit: false, size: 64)),
        ("mark-64-lit", PanelMark(lit: true, size: 64)),
        ("mark-64-outline", PanelMark(lit: false, size: 64, outline: true)),
    ]
    for (name, mark) in marks {
        // A margin of a quarter of the mark leaves room for the glow.
        let side = mark.size * 1.5
        let (dark, light) = try await renderPanel(
            mark.frame(width: side, height: side).background(Theme.ink0), name: name,
            size: CGSize(width: side, height: side))
        guard mark.size == 20, !mark.outline else { continue }
        /// pixel gives the pixel of a point of the box of `MarkGeometry`, in
        /// the picture of the mark, which sits in the middle of its side.
        func pixel(_ point: CGPoint) -> (Int, Int) {
            let box = MarkGeometry.viewBox
            let origin = (side - mark.size) / 2
            let scale = mark.size / box.width
            return (
                Int((origin + (point.x - box.minX) * scale) * 2), Int((origin + (point.y - box.minY) * scale) * 2)
            )
        }
        let spark = pixel(MarkGeometry.sparkCenter)
        let tail = pixel(MarkGeometry.trail[MarkGeometry.trail.count - 2])
        for (scheme, image) in [(ColorScheme.dark, dark), (.light, light)] {
            var ground = try rgba(Theme.ink0, scheme)
            ground.removeLast()
            let t3 = try rgba(Theme.t3, scheme)
            let trail = (0..<3).map { t3[$0] * 0.75 + ground[$0] * 0.25 }
            let rep = NSBitmapImageRep(cgImage: image)
            let shape = inkReach(rep, from: spark, ground: ground, least: colorStep(trail, ground) / 2)
            #expect(
                shape.contains(tail.1 * rep.pixelsWide + tail.0),
                "\(name) in \(scheme): the trail and the spark are apart (\(shape.count) pixels from the spark)")
        }
    }
}
