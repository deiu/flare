import SwiftUI

/// ScanRing is the look of a scan that runs: a thin track in the stronger
/// soft color with a quarter arc in the accent color, which turns once in
/// 0.8 seconds (owner, 2026-11-24, ruling R784). It is drawn with shapes and
/// takes its colors from PanelTheme, so it shows in the light and the dark
/// scheme, as the system spinner did before (R706, R784). The track is
/// `softHi`, the track of the prototype's `.ring`: with the fainter `soft`
/// the track could hardly be seen on the dark pane, and an arc with no track
/// looks like a loose mark and not like a turn that runs.
///
/// The angle comes from the clock of a TimelineView and not from a
/// `repeatForever` animation that starts in `onAppear`, so every draw has an
/// angle, also a picture of ImageRenderer, which runs no animation.
///
/// A caller draws the ring only while the work runs, so it never turns out of
/// sight. With `turning` false the arc stands still, for Reduce motion.
struct ScanRing: View {
    var size: CGFloat = 13
    var lineWidth: CGFloat = 2
    var turning = true

    /// The seconds of one turn.
    static let turnSeconds = 0.8
    /// The part of the circle that the arc covers.
    static let arcLength = 0.25

    /// angle gives the turn of the arc, in degrees, at `time` seconds. A
    /// ring that stands still keeps the arc at the top.
    static func angle(at time: TimeInterval, turning: Bool) -> Double {
        guard turning else { return 0 }
        let fraction = time.truncatingRemainder(dividingBy: turnSeconds) / turnSeconds
        return fraction * 360
    }

    var body: some View {
        // The clock is capped at 60 draws a second, so a ProMotion display
        // does not redraw the ring at 120 Hz for a scan of minutes.
        // A ring that stands still needs no clock, so it asks for no draws.
        if turning {
            TimelineView(.animation(minimumInterval: 1.0 / 60)) { context in
                ring(angle: Self.angle(at: context.date.timeIntervalSinceReferenceDate, turning: true))
            }
        } else {
            ring(angle: 0)
        }
    }

    private func ring(angle: Double) -> some View {
        ZStack {
            Circle().stroke(PanelTheme.softHi, lineWidth: lineWidth)
            Circle()
                .trim(from: 0, to: Self.arcLength)
                .stroke(PanelTheme.accent, style: StrokeStyle(lineWidth: lineWidth, lineCap: .round))
                .rotationEffect(.degrees(angle - 90))
        }
        // The stroke is centered on the edge, so the frame leaves half a line
        // on each side and the ring keeps the size that the caller asked for.
        .padding(lineWidth / 2)
        .frame(width: size, height: size)
        // The buttons and the words around the ring say that the work runs,
        // so VoiceOver skips the ring.
        .accessibilityHidden(true)
    }
}
