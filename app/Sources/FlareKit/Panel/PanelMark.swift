import SwiftUI

// The mark of Flare in the header of the list: the spark and its trail. It
// follows the menu bar icon, the design that the owner chose for the glyph
// (ruling R425): the points that `scripts/extract-icons.py` traced on the
// icon design, so the trail curves up, gets thinner and runs into the center
// of a sharp four-point spark with thin, long arms. The prototype's `MARK`
// ends its trail short of the spark, which at 20 points reads as a star over
// a line. The menu bar masks (`MenuGlyphData`) cannot serve here, because
// the trail and the spark have two colors. It is drawn and not an SF Symbol,
// because it is Flare's own sign.

/// PanelMark is the spark and the trail. A lit mark has an ember spark with a
/// glow: the panel lights it while the Urgent tab has updates, as the
/// prototype's "lit" header does. The outline mark is the big mark of the
/// all clear pane (prototype `.bigmark`): a thin accent spark with a soft
/// glow over a quiet trail.
struct PanelMark: View {
    let lit: Bool
    var size: CGFloat = 20
    var outline = false

    var body: some View {
        // The line of the outline spark is as wide as the prototype's
        // (`.bigmark .spark`: a stroke of 0.9 in the view box of 24 of its
        // `MARK`), so it grows with the mark: 2.4 points at 64.
        let sparkLine = 0.9 * size / 24
        if outline {
            ZStack {
                // The spark is only a line here, so the trail stops at its
                // edge and does not show through it.
                MarkTrail(cutBySpark: true)
                    .fill(Theme.t4)
                MarkSpark()
                    .stroke(Theme.accent, style: StrokeStyle(lineWidth: sparkLine, lineJoin: .round))
                    .shadow(color: Theme.accentLine, radius: 5)
            }
            .frame(width: size, height: size)
            .accessibilityHidden(true)
        } else {
            mark
        }
    }

    private var mark: some View {
        ZStack {
            MarkTrail()
                .fill(Theme.t3)
                .opacity(0.75)
            if lit {
                MarkSpark()
                    .fill(Theme.ember)
                    .shadow(color: Theme.ember, radius: 2.5)
            } else {
                MarkSpark().fill(Theme.t2)
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

/// MarkGeometry is the drawing of the mark as data, in the pixels of the box
/// of 176 in which `scripts/extract-icons.py` traced the menu bar glyph, so a
/// test can check that the trail ends in the spark.
enum MarkGeometry {
    /// The center line of the trail, from the spark down to the tail: the
    /// points of `TRAIL` in `scripts/extract-icons.py`.
    static let trail: [CGPoint] = [
        CGPoint(x: 122, y: 44), CGPoint(x: 100, y: 55), CGPoint(x: 83, y: 65), CGPoint(x: 67, y: 77),
        CGPoint(x: 53, y: 89), CGPoint(x: 43, y: 101), CGPoint(x: 36, y: 113), CGPoint(x: 33, y: 126),
        CGPoint(x: 34, y: 140), CGPoint(x: 38, y: 152),
    ]
    /// The width of the trail at the spark and at the tail (`TRAIL_WIDTH`).
    static let trailWidth: (spark: CGFloat, tail: CGFloat) = (4, 20)
    /// The center of the spark and the radii of its points and of its waist
    /// (`STAR_CENTER`, `STAR_RADII`).
    static let sparkCenter = CGPoint(x: 124, y: 42)
    static let sparkRadii: (outer: CGFloat, inner: CGFloat) = (36, 8)

    /// The square of the box that the mark is drawn in: the 176 pixels of the
    /// menu bar glyph, moved so that the mark sits in the middle of it. The
    /// drawing spans x 23 to 160 and y 6 to 162.
    static let viewBox = CGRect(x: 3.5, y: -4, width: 176, height: 176)

    /// trailEnd is the end of the trail at the spark.
    static var trailEnd: CGPoint { trail[0] }

    /// trailEndDirection is the direction of the trail at its end, toward
    /// the spark: the tangent of the curve at its first point, which the
    /// spline of `trailCurve` takes from the first two points.
    static var trailEndDirection: CGVector {
        CGVector(dx: trail[0].x - trail[1].x, dy: trail[0].y - trail[1].y)
    }

    /// sparkOutline is the outline of the spark: eight points that alternate
    /// between the outer and the inner radius, the first one straight up.
    static var sparkOutline: [CGPoint] {
        (0..<8).map { k in
            let angle = -Double.pi / 2 + Double(k) * Double.pi / 4
            let radius = k.isMultiple(of: 2) ? sparkRadii.outer : sparkRadii.inner
            return CGPoint(x: sparkCenter.x + radius * cos(angle), y: sparkCenter.y + radius * sin(angle))
        }
    }

    /// trailCurve gives the center line of the trail as a smooth curve
    /// through the traced points, as the script draws it: a Catmull-Rom
    /// spline with `steps` points for each segment, whose ends are the first
    /// and the last traced point.
    static func trailCurve(steps: Int = 12) -> [CGPoint] {
        let padded = [trail[0]] + trail + [trail[trail.count - 1]]
        var curve: [CGPoint] = []
        for i in 1..<(padded.count - 2) {
            let (p0, p1, p2, p3) = (padded[i - 1], padded[i], padded[i + 1], padded[i + 2])
            for step in 0..<steps {
                let t = CGFloat(step) / CGFloat(steps)
                func axis(_ a: CGFloat, _ b: CGFloat, _ c: CGFloat, _ d: CGFloat) -> CGFloat {
                    0.5 * (2 * b + (-a + c) * t + (2 * a - 5 * b + 4 * c - d) * t * t + (-a + 3 * b - 3 * c + d) * t * t * t)
                }
                curve.append(CGPoint(x: axis(p0.x, p1.x, p2.x, p3.x), y: axis(p0.y, p1.y, p2.y, p3.y)))
            }
        }
        curve.append(trail[trail.count - 1])
        return curve
    }

    /// trailOutline gives the outline of the trail: the curve widened at
    /// each point by a width that grows from the spark to the tail as
    /// t ^ 0.8 of the index of the point, the ramp of the menu bar glyph,
    /// which makes the trail thin near the spark.
    static func trailOutline() -> [CGPoint] {
        let curve = trailCurve()
        let last = curve.count - 1
        var left: [CGPoint] = []
        var right: [CGPoint] = []
        for (i, point) in curve.enumerated() {
            let ahead = curve[min(i + 1, last)]
            let behind = curve[max(i - 1, 0)]
            let (dx, dy) = (ahead.x - behind.x, ahead.y - behind.y)
            let length = max((dx * dx + dy * dy).squareRoot(), 0.000_001)
            let normal = CGVector(dx: -dy / length, dy: dx / length)
            let t = CGFloat(i) / CGFloat(last)
            let half = (trailWidth.spark + (trailWidth.tail - trailWidth.spark) * pow(t, 0.8)) / 2
            left.append(CGPoint(x: point.x + normal.dx * half, y: point.y + normal.dy * half))
            right.append(CGPoint(x: point.x - normal.dx * half, y: point.y - normal.dy * half))
        }
        return left + right.reversed()
    }

    /// polygon gives a closed path through `points` of the box, mapped into
    /// `rect`.
    static func polygon(_ points: [CGPoint], in rect: CGRect) -> Path {
        var path = Path()
        path.addLines(points.map { place($0, in: rect) })
        path.closeSubpath()
        return path
    }

    /// place maps a point of the box into `rect`.
    private static func place(_ point: CGPoint, in rect: CGRect) -> CGPoint {
        CGPoint(
            x: rect.minX + (point.x - viewBox.minX) * rect.width / viewBox.width,
            y: rect.minY + (point.y - viewBox.minY) * rect.height / viewBox.height)
    }
}

/// MarkTrail is the trail of the spark, filled. With `cutBySpark` the part
/// under the spark is left out, for a spark that is only a line.
private struct MarkTrail: Shape {
    var cutBySpark = false

    func path(in rect: CGRect) -> Path {
        let trail = MarkGeometry.polygon(MarkGeometry.trailOutline(), in: rect)
        guard cutBySpark else { return trail }
        return trail.subtracting(MarkGeometry.polygon(MarkGeometry.sparkOutline, in: rect))
    }
}

/// MarkSpark is the four-pointed spark.
private struct MarkSpark: Shape {
    func path(in rect: CGRect) -> Path {
        MarkGeometry.polygon(MarkGeometry.sparkOutline, in: rect)
    }
}
