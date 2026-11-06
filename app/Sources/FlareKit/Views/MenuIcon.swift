import AppKit
import SwiftUI

// The menu bar icon: the arc flare of board E, candidate A (owner). A thin
// trail rises from the lower left to a 4-point spark. The spark is hollow
// when Today has no thing and filled, with the count beside it, when it has
// some (app stages design, section 4, stage 1). The paths are the ones of
// boards/IconOptions.dc.html, in its 16 point box with a 1.5 point stroke.

/// ArcTrail is the rising trail of the arc flare, in a 16 point box.
struct ArcTrail: Shape {
    func path(in rect: CGRect) -> Path {
        let s = rect.width / 16
        var p = Path()
        p.move(to: CGPoint(x: 2.5 * s, y: 14.5 * s))
        p.addCurve(
            to: CGPoint(x: 7.3 * s, y: 7.6 * s),
            control1: CGPoint(x: 2.6 * s, y: 12 * s),
            control2: CGPoint(x: 5.5 * s, y: 8.9 * s))
        return p
    }
}

/// ArcSpark is the 4-point spark at the top right of the arc flare.
struct ArcSpark: Shape {
    func path(in rect: CGRect) -> Path {
        let s = rect.width / 16
        let points: [(CGFloat, CGFloat)] = [
            (11.40, 0.70), (12.57, 3.43), (15.30, 4.60), (12.57, 5.77),
            (11.40, 8.50), (10.23, 5.77), (7.50, 4.60), (10.23, 3.43),
        ]
        var p = Path()
        p.addLines(points.map { CGPoint(x: $0.0 * s, y: $0.1 * s) })
        p.closeSubpath()
        return p
    }
}

/// MenuIcon is the menu bar icon for one icon state. It draws in black only,
/// because the app turns it into a template image and macOS colors it.
public struct MenuIcon: View {
    let state: IconState

    /// Makes the icon for `state`. The app gives the icon state of the
    /// presenter and nothing else, so the icon always agrees with the Today
    /// count of the popover.
    public init(state: IconState) {
        self.state = state
    }

    public var body: some View {
        let stroke = StrokeStyle(lineWidth: 1.5, lineCap: .round, lineJoin: .round)
        HStack(spacing: 3) {
            ZStack {
                ArcTrail().stroke(Color.black, style: stroke)
                if case .attention = state {
                    ArcSpark().fill(Color.black)
                    ArcSpark().stroke(Color.black, style: stroke)
                } else {
                    ArcSpark().stroke(Color.black, style: stroke)
                }
            }
            .frame(width: 16, height: 16)
            if case .attention(let count) = state {
                Text("\(count)")
                    .font(.system(size: 12, weight: .medium))
                    .monospacedDigit()
                    .foregroundStyle(Color.black)
            }
        }
        .frame(height: 18)
    }

    /// templateImage draws the icon into an image that macOS treats as a
    /// template, so the menu bar gives it the right color in light and dark
    /// mode. A MenuBarExtra label shows an image reliably, but not a custom
    /// shape or a stack of views, so the count is drawn into the image too.
    @MainActor
    public static func templateImage(_ state: IconState) -> NSImage {
        let renderer = ImageRenderer(content: MenuIcon(state: state))
        // Scale 2 keeps the 1.5 point stroke sharp on a Retina display; the
        // image keeps its size in points.
        renderer.scale = 2
        guard let cgImage = renderer.cgImage else { return NSImage() }
        let image = NSImage(
            cgImage: cgImage, size: NSSize(width: CGFloat(cgImage.width) / 2, height: CGFloat(cgImage.height) / 2))
        image.isTemplate = true
        return image
    }
}
