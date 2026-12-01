import SwiftUI

// The status zone at the bottom of the list column (prototype `.q-foot`;
// plan of the two-part panel, Task 7; M17, R801). `statusLine` decides what
// it shows; this file only draws it. While Flare works fine it draws
// nothing: no line, no height and no hairline. A line as high as the action
// bar of the pane (`ActionBar.height`, where the prototype's `.q-foot` has
// 40) holds the lamp and its words, or the scan words, so the hairline of
// the zone and the hairline of the bar are one line across the panel; a
// click on it opens the status view of the pane, and a second click closes
// it (plan Task 11, the prototype's `status`), and the line looks pressed
// while the view shows (`.state[aria-pressed]`). With no line, "Flare
// status" of the more menu of the header is the way to the view. A message
// has a box that grows with the sentence, with its button under the
// sentence, because the messages of today are longer than one line of the
// list (prototype `.q-foot.warn`, `.notice`); the box looks pressed too
// while the view shows (`.notice.on`).
// With a message the line is not drawn, so the sentence of the message is
// the toggle of the status view (the prototype's `.notice-text`): a message
// with no "Learn more" ("Notifications are off", "Launch Docker", the
// Chrome note with "Open Settings", or a wait) still has a way to the view.
// The note of an Ignore is not here: it shows above the action bar (O6).

/// StatusZone draws one `StatusLine`, or nothing for none.
struct StatusZone: View {
    let line: StatusLine?
    /// Does what the button of a message says. It gets the action that the
    /// person saw, so a state that changes between the draw and the click
    /// cannot change what the button does.
    let act: (StatusAction) -> Void
    /// The click on the line, or on the sentence of a message: it opens or
    /// closes the status view (`pressStatusLine`).
    let press: () -> Void
    /// The status view shows, so the line and the box of a message look
    /// pressed. It is a value, not a closure that reads the model, because
    /// SwiftUI skips the body of a view whose stored values did not change.
    let pressed: Bool
    /// A press of "Learn more" of the message closes the status view
    /// (`learnMoreCloses`), so its tooltip says "Hide the details". A value,
    /// as `pressed` is.
    var learnMoreCloses = false
    /// Reduce motion, as the slot read it: the ring of the scan words
    /// stands still then.
    let reduceMotion: Bool
    /// The line "Scanning…" shows above the box of a message
    /// (`statusScanWordsAbove`).
    let scanWordsAbove: Bool

    /// The height of the line of the lamp or the scan: the height of the
    /// action bar, so the two hairlines at the bottom of the panel line up.
    static let lineHeight: CGFloat = ActionBar.height
    /// The height of the scan words above the box of a message: the 40 of
    /// the prototype's `.q-foot`, which the no-code row has too
    /// (`noCodeRowOwnHeight`), because that line is not the zone's only
    /// line and lines up with nothing.
    static let wordsAboveHeight: CGFloat = noCodeRowOwnHeight

    var body: some View {
        if let line {
            zone(line)
        }
    }

    private func zone(_ line: StatusLine) -> some View {
        Group {
            switch line {
            case .scanning:
                scanWords(height: Self.lineHeight)
            case .lamp(let tone, let words):
                lineButton {
                    Circle()
                        .fill(tone.lampColor)
                        .frame(width: 7, height: 7)
                        .accessibilityHidden(true)
                    Text(words)
                }
            case .message(let message):
                VStack(spacing: 0) {
                    if scanWordsAbove {
                        scanWords(height: Self.wordsAboveHeight)
                    }
                    MessageBox(
                        message: message, action: statusAction(message), pressed: pressed,
                        learnMoreCloses: learnMoreCloses, press: press, act: act)
                        .padding(.horizontal, 8)
                        .padding(.top, scanWordsAbove ? 0 : 8)
                        .padding(.bottom, 8)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.ink0)
        .overlay(alignment: .top) {
            Rectangle().fill(Theme.line).frame(height: 1)
        }
    }

    /// scanWords is the line of a running scan: the ring of the header, which
    /// stands still with Reduce motion, and "Scanning…".
    private func scanWords(height: CGFloat) -> some View {
        lineButton(height: height) {
            ScanRing(size: 13, lineWidth: 1.8, turning: !reduceMotion)
            Text(statusScanningWords)
        }
    }

    /// lineButton is a line of `height`: a button of 28 points whose
    /// hover fill starts 6 points before the lamp, as the prototype's
    /// `.state`, so the lamp sits 14 points from the edge. It is a toggle:
    /// its tooltip says what a click does now, and VoiceOver reads it as
    /// selected while the status view shows.
    private func lineButton(
        height: CGFloat = Self.lineHeight, @ViewBuilder content: () -> some View
    ) -> some View {
        Button(action: press) {
            HoverLine(content: content(), pressed: pressed)
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 8)
        .frame(height: height)
        .help(StatusLineWords.help(statusShows: pressed))
        .accessibilityAddTraits(pressed ? .isSelected : [])
    }
}

/// The colors of each tone: the one map that the lamp of the status line and
/// the tile of the status view (`StatusPane.swift`) take, so the tile never
/// has another color than the lamp.
extension StatusTone {
    /// The lamp of each tone: green, warm ochre or red (prototype `.lamp`,
    /// `.lamp.warn`, `.lamp.bad`), and `t4` when the status view draws no
    /// light: a dot in the color of marks, which reads as no state in both
    /// schemes, as the view shows no light then.
    var lampColor: Color {
        switch self {
        case .working: Theme.ok
        case .aging: Theme.aging
        case .attention: Theme.attack
        case .quiet: Theme.t4
        }
    }

    /// The glyph of the tile of the status view: the color of the lamp,
    /// except `t3` for the quiet tone. The glyph of 20 points is the only
    /// sign of the tile's state, and `t4` is about 2.7 to 1 on the light
    /// ground, under the 3 to 1 that a glyph with a meaning needs; the dot of
    /// the lamp has its words beside it.
    var tileColor: Color {
        self == .quiet ? Theme.t3 : lampColor
    }
}

/// HoverLine is the content of the status line on its hover fill: the
/// words in `t2`, cut at the end, because the line is one row. While the
/// status view shows (`pressed`) it has the accent tint and the words in
/// `t1`, as the prototype's pressed `.state`.
private struct HoverLine<Content: View>: View {
    let content: Content
    let pressed: Bool
    @State private var hovered = false

    var body: some View {
        HStack(spacing: 8) {
            content
        }
        .font(Theme.font(.label))
        .foregroundStyle(pressed ? Theme.t1 : Theme.t2)
        .lineLimit(1)
        .truncationMode(.tail)
        .padding(.horizontal, 6)
        .frame(maxWidth: .infinity, alignment: .leading)
        .frame(height: 28)
        .background(
            RoundedRectangle(cornerRadius: 7, style: .continuous)
                .fill(pressed ? Theme.accentTint : hovered ? Theme.hover : .clear))
        .contentShape(Rectangle())
        .onHover { hovered = $0 }
        .accessibilityElement(children: .combine)
    }
}

/// MessageBox is one message in its box (prototype `.notice`): the glyph in
/// the tone of the message, the sentence in full, and the button under it.
/// The box grows with the sentence, so no word is ever cut. While the status
/// view shows (`pressed`), the box has the accent tint (`.notice.on`).
///
/// The glyph and the sentence are one button, the click on the status line
/// (`press`), as the prototype's `.notice-text`: it has the tooltip and the
/// selected state of the line, and no hover look and no pointer of its own,
/// as `.notice-text` has none. The button of the message is a control of
/// its own under the sentence, at the left edge of the sentence, so a click
/// on it never also toggles the view.
private struct MessageBox: View {
    let message: BottomMessage
    let action: StatusAction?
    let pressed: Bool
    let learnMoreCloses: Bool
    let press: () -> Void
    let act: (StatusAction) -> Void

    /// The width of the glyph and the gap after it, where the sentence and
    /// the button of the message start.
    private static let glyphWidth: CGFloat = 15
    private static let glyphGap: CGFloat = 8

    var body: some View {
        let glyph = message.glyph
        VStack(alignment: .leading, spacing: 0) {
            Button(action: press) {
                HStack(alignment: .top, spacing: Self.glyphGap) {
                    Image(systemName: glyph.symbol)
                        .font(.system(size: 13))
                        .foregroundStyle(color(glyph.tone))
                        .frame(width: Self.glyphWidth, height: 17)
                        .accessibilityHidden(true)
                    Text(message.words)
                        .font(Theme.font(.label))
                        .foregroundStyle(Theme.t1)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                        .lineBox(.label)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(StatusLineWords.help(statusShows: pressed))
            .accessibilityAddTraits(pressed ? .isSelected : [])
            if let action {
                TextButton(action: action, help: action.help(closes: learnMoreCloses)) { act(action) }
                    .padding(.leading, Self.glyphWidth + Self.glyphGap)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.top, 8)
        .padding(.horizontal, 10)
        // The button of 24 points has room around its words, so the box ends
        // closer under it, as the prototype's padding of 5.
        .padding(.bottom, action == nil ? 8 : 5)
        .background(
            RoundedRectangle(cornerRadius: 9, style: .continuous).fill(pressed ? Theme.accentTint : Theme.soft))
    }

    private func color(_ tone: MessageTone) -> Color {
        switch tone {
        case .error: Theme.attack
        case .warning: Theme.aging
        case .quiet: Theme.t3
        }
    }
}

/// TextButton is the button of a message (prototype `.text-btn` in
/// `.notice`): accent words with no fill, 24 points high, underlined under
/// the pointer.
private struct TextButton: View {
    let action: StatusAction
    /// The tooltip, which says what a press does now (`StatusAction.help`).
    let help: String
    let press: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: press) {
            Text(action.words)
                .font(Theme.font(.label, .semibold))
                .underline(hovered)
                .foregroundStyle(Theme.accent)
                .frame(height: 24)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .fixedSize()
        .onHover { hovered = $0 }
        .help(help)
    }
}

/// StatusZoneSlot makes the status zone from the state that it observes:
/// the permission of the teller, the wait of a Docker launch and the check
/// after "Open Settings". Each is optional and a property wrapper cannot
/// be, so each is read only when it is given. Each level hands the next one
/// the value that it read, never a closure that reads it: SwiftUI skips the
/// body of a view whose stored values did not change, and a closure that
/// reads looks the same each time.
///
/// The slot gives `content` the line that it decided and the zone that
/// draws it, and `content` places the zone. The list column wraps the zone
/// and reads the same line for the height of its no-code row
/// (`noCodeRowHeight`), so the row never follows a line that the zone does
/// not draw, and the rule of the line runs once. The list column is inside
/// the levels of the slot, so the three controllers must stay given or not
/// given for the life of the content: one that came or went later would make
/// the list column again, and its scroll place and its search with it.
struct StatusZoneSlot<Content: View>: View {
    let teller: Teller?
    let dockerLaunch: DockerLaunch?
    let chromeAccess: ChromeAccessCheck?
    let inputs: StatusInputs
    let act: (StatusAction) -> Void
    /// The click on the line (`StatusZone.press`).
    let press: () -> Void
    /// The status view while it shows, nil while it is closed: it gives the
    /// pressed look (`StatusZone.pressed`) and what "Learn more" does
    /// (`StatusInputs.learnMoreClosesView`). It is a value, as every input
    /// of the slot is.
    let status: StatusViewState?
    /// What the slot draws, given the line (nil for none) and the zone.
    @ViewBuilder let content: (StatusLine?, StatusZone) -> Content
    @Environment(\.accessibilityReduceMotion) private var systemReduceMotion
    @Environment(\.panelReduceMotion) private var renderReduceMotion

    var body: some View {
        let reduceMotion = renderReduceMotion ?? systemReduceMotion
        return PanelValueReader(
            object: teller, fallback: nil,
            read: { MacNotificationsLine(switchOn: $0.switchOn, permission: $0.permission) }
        ) { notifications in
            PanelValueReader(object: dockerLaunch, fallback: false, read: \.starting) { starting in
                PanelValueReader(object: chromeAccess, fallback: false, read: \.checking) { checking in
                    let line = inputs.line(
                        notifications: notifications, dockerStarting: starting, chromeChecking: checking,
                        reduceMotion: reduceMotion)
                    content(
                        line,
                        StatusZone(
                            line: line, act: act, press: press, pressed: status != nil,
                            learnMoreCloses: inputs.learnMoreClosesView(line, status: status),
                            reduceMotion: reduceMotion,
                            scanWordsAbove: statusScanWordsAbove(
                                line: line, scanning: inputs.screen.scanning, reduceMotion: reduceMotion)))
                }
            }
        }
    }
}

/// PanelValueReader gives its content one value of an object that it
/// observes, or `fallback` when there is no object. The object is optional
/// and a property wrapper cannot be, so the reader observes it only when it
/// is given, and hands the content the value, never a closure.
struct PanelValueReader<Object: ObservableObject, Value, Content: View>: View {
    let object: Object?
    let fallback: Value
    let read: (Object) -> Value
    @ViewBuilder let content: (Value) -> Content

    var body: some View {
        if let object {
            Observing(object: object, read: read, content: content)
        } else {
            content(fallback)
        }
    }

    private struct Observing: View {
        @ObservedObject var object: Object
        let read: (Object) -> Value
        let content: (Value) -> Content

        var body: some View { content(read(object)) }
    }
}
