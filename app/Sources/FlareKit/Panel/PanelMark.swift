import SwiftUI

// The mark of Flare in the header of the list: the spark and its trail, the
// two paths of MARK in the prototype's app.js, on its 24 point grid. It is
// drawn and not an SF Symbol, because it is Flare's own sign; the menu bar
// icon draws the same design from its masks (MenuIcon).

/// PanelMark is the spark and the trail. A lit mark has an ember spark with a
/// glow: the panel lights it while the Urgent tab has updates, as the
/// prototype's "lit" header does.
struct PanelMark: View {
    let lit: Bool
    var size: CGFloat = 20

    var body: some View {
        let scale = size / 24
        ZStack {
            MarkTrail()
                .stroke(PanelTheme.t3, style: StrokeStyle(lineWidth: 2.1 * scale, lineCap: .round))
                .opacity(0.75)
            if lit {
                MarkSpark()
                    .fill(PanelTheme.ember)
                    .shadow(color: PanelTheme.ember, radius: 2.5)
            } else {
                MarkSpark().fill(PanelTheme.t2)
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

/// MarkTrail is the curved trail of the spark.
private struct MarkTrail: Shape {
    func path(in rect: CGRect) -> Path {
        let p = MarkGrid(rect: rect)
        var path = Path()
        path.move(to: p(3.5, 21))
        path.addCurve(to: p(14.6, 8.6), control1: p(5.8, 15.6), control2: p(9.4, 11.6))
        return path
    }
}

/// MarkSpark is the four-pointed spark.
private struct MarkSpark: Shape {
    func path(in rect: CGRect) -> Path {
        let p = MarkGrid(rect: rect)
        var path = Path()
        path.move(to: p(16.5, 1.6))
        path.addCurve(to: p(21.4, 6.5), control1: p(17.0, 4.9), control2: p(17.6, 5.6))
        path.addCurve(to: p(16.5, 11.4), control1: p(17.6, 7.4), control2: p(17.0, 8.1))
        path.addCurve(to: p(11.6, 6.5), control1: p(16.0, 8.1), control2: p(15.4, 7.4))
        path.addCurve(to: p(16.5, 1.6), control1: p(15.4, 5.6), control2: p(16.0, 4.9))
        path.closeSubpath()
        return path
    }
}

/// MarkGrid maps a point of the prototype's 24 point grid into `rect`.
private struct MarkGrid {
    let rect: CGRect

    func callAsFunction(_ x: CGFloat, _ y: CGFloat) -> CGPoint {
        CGPoint(x: rect.minX + x * rect.width / 24, y: rect.minY + y * rect.height / 24)
    }
}
