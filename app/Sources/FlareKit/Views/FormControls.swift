import AppKit
import SwiftUI

// The drawn controls of Settings and the welcome window, after the Settings
// window of the prototype that the owner approved on 2026-11-28
// (docs/design/ui/mockups-2026-11-28/style.css: `.switch`, `.seg`,
// `.field`): the switch, the segments, the quiet time field and the label of
// a menu button. The macOS controls have the look of macOS, and in a window
// that is not key they turn gray; these draw with Theme only, so they look
// the same in every window state. Each rule of their look is a function
// (`SwitchLook`, `SegmentWords`, `TimeField.digits`): FormControlsTests holds
// the table of the switch, and ThemeTests reads each color for its contrast.

// MARK: The name of a row

extension View {
    /// nameReadByTheControl hides the visible name of a row from VoiceOver,
    /// for a row whose control carries a name of its own: the switch of
    /// `labelsHidden()` in a LabeledContent, the segments and the time
    /// field carry the name of the row, and the menu button of the Agent
    /// Access tab carries the name of its group ("Connect an agent"), as
    /// the macOS menu before it did. A native control takes the name of
    /// its row as its own; the drawn ones carry their own, so without this
    /// VoiceOver would read the name once alone and once with the control.
    /// The control keeps its value and its actions, and a line under the
    /// name stays readable.
    func nameReadByTheControl() -> some View {
        accessibilityHidden(true)
    }
}

// MARK: The switch

/// SwitchLook is the look of the drawn switch in one state: the fill of the
/// track, its ring, the knob, the place of the knob and how much of the
/// switch shows. It is 34 by 20 points with a knob of 16, as the
/// prototype's `.switch`.
///
/// The prototype's colors miss the contrast of a mark (3 to 1, WCAG 1.4.11)
/// in three places, so the look keeps the prototype's shape and changes only
/// those colors: the white knob on the dark scheme's `accent` is 1.8 to 1,
/// so the knob of a switch that is on is `onAccent`, which is the
/// prototype's white in the light scheme and the dark ink of the accent's
/// words in the dark one; the off track (`softHi`) is 1.2 to 1.4 to 1 on
/// the group, and the white knob on it is 1.4 to 1 in the light scheme, so a
/// switch that is off has a ring and a knob of `t3` on its `softHi` track.
struct SwitchLook: Equatable {
    let track: Mark
    /// The 1 point ring inside the edge of the track, or nil for none.
    let ring: Mark?
    let knob: Mark
    /// The distance of the knob from the left edge of the track.
    let knobX: CGFloat
    /// True when the knob has the small shadow of the prototype. Only the
    /// knob of a switch that is on has it: on the ring of a switch that is
    /// off a shadow would blur the mark.
    let shadow: Bool
    /// How much of the switch shows: half when it is disabled, the dim of a
    /// disabled button.
    let opacity: Double

    static let width: CGFloat = 34
    static let height: CGFloat = 20
    static let knobSize: CGFloat = 16
    /// The gap between the knob and the edge of the track.
    static let inset: CGFloat = 2

    /// Mark is one color of the switch, named by its token, so a test reads
    /// the look and the contrast table checks the same colors.
    enum Mark: Equatable {
        case accent, onAccent, softHi, t3

        var color: Color {
            switch self {
            case .accent: Theme.accent
            case .onAccent: Theme.onAccent
            case .softHi: Theme.softHi
            case .t3: Theme.t3
            }
        }
    }

    /// of gives the look of a switch that is on or off, and enabled or not.
    /// The knob sits at the left when off and at the right when on, 2
    /// points from the edge.
    static func of(isOn: Bool, isEnabled: Bool) -> SwitchLook {
        let opacity = FlareButtonStyle.opacity(isEnabled: isEnabled, isPressed: false)
        if isOn {
            return SwitchLook(
                track: .accent, ring: nil, knob: .onAccent, knobX: width - knobSize - inset, shadow: true,
                opacity: opacity)
        }
        return SwitchLook(track: .softHi, ring: .t3, knob: .t3, knobX: inset, shadow: false, opacity: opacity)
    }

    /// motion is the move of the knob: short, and none with Reduce motion on,
    /// so the knob then jumps to its place.
    static func motion(reduceMotion: Bool) -> Animation? {
        reduceMotion ? nil : .easeOut(duration: 0.12)
    }
}

/// FlareSwitchStyle draws every Toggle of Settings and the welcome window
/// as the drawn switch, with the label at the left and the switch at the
/// right. The label and the switch sit in a LabeledContent, so a group of
/// Settings lays the row out as every labeled row (`SettingsRowStyle`), and
/// a label that the caller hides (`labelsHidden()`) leaves the switch alone.
///
/// VoiceOver reads the row as one native switch with the label and its
/// state (`accessibilityRepresentation`), so the drawn parts are never read
/// apart, and its action toggles the same binding.
struct FlareSwitchStyle: ToggleStyle {
    func makeBody(configuration: Configuration) -> some View {
        LabeledContent {
            FlareSwitch(isOn: configuration.$isOn)
        } label: {
            configuration.label
        }
        .accessibilityRepresentation {
            Toggle(isOn: configuration.$isOn) { configuration.label }
                .toggleStyle(.switch)
        }
    }
}

extension ToggleStyle where Self == FlareSwitchStyle {
    /// flareSwitch is the drawn switch of Settings and the welcome window.
    static var flareSwitch: FlareSwitchStyle { FlareSwitchStyle() }
}

/// FlareSwitch is the track and the knob of the drawn switch. It is a
/// button, so a click toggles it and, with keyboard navigation on, Tab
/// reaches it and Space toggles it; it draws its own focus ring in the
/// accent, because the system ring of a button follows no token.
private struct FlareSwitch: View {
    @Binding var isOn: Bool
    @Environment(\.isEnabled) private var isEnabled
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @FocusState private var focused: Bool

    var body: some View {
        let look = SwitchLook.of(isOn: isOn, isEnabled: isEnabled)
        Button {
            isOn.toggle()
        } label: {
            ZStack(alignment: .leading) {
                track.fill(look.track.color)
                if let ring = look.ring {
                    track.strokeBorder(ring.color, lineWidth: 1)
                }
                Circle()
                    .fill(look.knob.color)
                    .frame(width: SwitchLook.knobSize, height: SwitchLook.knobSize)
                    .shadow(color: look.shadow ? Theme.segShadow : .clear, radius: 1, y: 1)
                    .offset(x: look.knobX)
            }
            .frame(width: SwitchLook.width, height: SwitchLook.height)
            .contentShape(track)
        }
        .buttonStyle(SwitchButtonStyle())
        .focused($focused)
        .focusEffectDisabled()
        .overlay {
            if focused {
                FocusRing(shape: RoundedRectangle(cornerRadius: SwitchLook.height / 2 + 4, style: .circular))
            }
        }
        .opacity(look.opacity)
        .animation(SwitchLook.motion(reduceMotion: reduceMotion), value: isOn)
        .fixedSize()
    }

    /// The shape of the track: the radius of 10 of the prototype, half the
    /// height, so the ends are round.
    private var track: RoundedRectangle {
        RoundedRectangle(cornerRadius: SwitchLook.height / 2, style: .circular)
    }
}

/// SwitchButtonStyle draws the label of the switch as it is. The plain style
/// of SwiftUI dims a disabled label by itself, and the switch dims by the
/// opacity of `SwitchLook` too, so in that style a disabled switch would
/// show at about a quarter. With this style the look is the one place of
/// the dim.
private struct SwitchButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
    }
}

/// FocusRing is the ring of a drawn control that has the keyboard focus: 2
/// points of `color`, 2 points outside the control, so it never covers the
/// control's own colors. The tabs of the Settings strip draw it too.
struct FocusRing<S: InsettableShape>: View {
    let shape: S

    var body: some View {
        shape.strokeBorder(FocusRingColor.color, lineWidth: 2).padding(-4)
    }
}

/// FocusRingColor is the color of the focus ring of the drawn controls: the
/// accent, the color of what a person can press. ThemeTests holds it to 3
/// to 1 on the grounds of the controls.
enum FocusRingColor {
    static let color = Theme.accent
}

// MARK: The segments

/// SegmentWords gives the color of the words of a segment, in Settings and
/// in the tab bar of the panel (`PanelTabBar`). The selected one is `t1` on
/// its raised fill. The others are `t2`, not the prototype's `t3`: `t3` on
/// the segment ground (`soft` on the group) is 4.4 to 1 in the dark scheme,
/// and on the track of the tabs under the warm light of the corner it is
/// about 4.1 to 1 in the light scheme, under the 4.5 to 1 of words.
enum SegmentWords {
    static func color(selected: Bool) -> Color {
        selected ? Theme.t1 : Theme.t2
    }
}

/// RaisedSegment is the fill of a selected segment, as the prototype's
/// `.seg span.on` and `.tab[aria-selected]`: `ink3` with the small shadow
/// `segShadow`. The tab bar of the panel and the segments of Settings draw
/// it, each with its own radius.
struct RaisedSegment: View {
    let radius: CGFloat

    var body: some View {
        RoundedRectangle(cornerRadius: radius, style: .continuous)
            .fill(Theme.ink3)
            .shadow(color: Theme.segShadow, radius: 1, y: 1)
    }
}

/// SegmentedChoice is a row of drawn segments, one for each choice, after
/// the prototype's `.seg`: a `soft` ground with a radius of 8 and 2 points
/// around the segments, each segment 12 points medium with 3 by 10 points
/// around its words, and the selected one raised (`RaisedSegment`, radius
/// 6). It holds no rule of a setting: the caller gives the choices, their
/// words and the selection.
///
/// Each segment is a button, so a click and, with keyboard navigation on,
/// Tab and Space select it. VoiceOver reads the group by `label`, and each
/// segment by its words, as a button that is selected or not.
struct SegmentedChoice<Value: Hashable>: View {
    let label: String
    let choices: [Value]
    let words: (Value) -> String
    @Binding var selection: Value

    var body: some View {
        HStack(spacing: 2) {
            ForEach(choices, id: \.self) { choice in
                Segment(words: words(choice), selected: choice == selection) {
                    selection = choice
                }
            }
        }
        .padding(2)
        .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.soft))
        .fixedSize()
        .accessibilityElement(children: .contain)
        .accessibilityLabel(label)
    }

    private struct Segment: View {
        let words: String
        let selected: Bool
        let select: () -> Void
        @FocusState private var focused: Bool

        var body: some View {
            Button(action: select) {
                Text(words)
                    .font(Theme.font(.label, .medium))
                    .foregroundStyle(SegmentWords.color(selected: selected))
                    .lineLimit(1)
                    .padding(.vertical, 3)
                    .padding(.horizontal, 10)
                    .background {
                        if selected {
                            RaisedSegment(radius: 6)
                        }
                    }
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .focused($focused)
            .focusEffectDisabled()
            .overlay {
                if focused {
                    FocusRing(shape: RoundedRectangle(cornerRadius: 6, style: .continuous))
                        .padding(2)
                }
            }
            .accessibilityAddTraits(selected ? .isSelected : [])
        }
    }
}

// MARK: The time field

/// TimeField is the hour and the minute of a time in the quiet field of the
/// prototype (`.field`: a `soft` fill with a radius of 7, 26 points high,
/// digits of one width in `t1`). The digits are a macOS date picker in its
/// text field style with no bezel and no background, so the person still
/// types the digits, steps them with the arrow keys and moves between them
/// with Tab, and the picker follows the Mac's 12 or 24 hour clock. A
/// disabled field keeps its ground, and the picker draws its digits in the
/// disabled color of AppKit, which overrides the text color; a dim of the
/// whole field on top of it would make the digits hard to read.
///
/// While the picker has the keyboard focus, the
/// field draws the accent ring of the other drawn controls around the whole
/// field, and the picker draws no ring of its own, which would sit tight
/// around the digits.
struct TimeField: View {
    let selection: Binding<Date>
    /// The calendar and time zone of the picker, which carries only the hour
    /// and the minute of `selection`.
    let calendar: Calendar
    /// The VoiceOver label of the picker.
    let label: String
    @State private var focused = false

    /// digits is the color of the digits. ThemeTests holds it to the
    /// contrast of words on the field.
    static let digits = Theme.t1

    var body: some View {
        TimePicker(selection: selection, calendar: calendar, label: label, focusChanged: { focused = $0 })
            .padding(.horizontal, 9)
            .frame(height: 26)
            .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.soft))
            .overlay {
                // A picker that an update turns off gives up the first
                // responder and reports it, so a disabled field shows no
                // ring.
                if focused {
                    FocusRing(shape: RoundedRectangle(cornerRadius: 7 + 4, style: .continuous))
                }
            }
            .fixedSize()
    }
}

/// TimePicker is the AppKit date picker inside TimeField. SwiftUI's own
/// picker styles all draw a bezel or a stepper, so the field holds an
/// NSDatePicker through public AppKit only.
///
/// An update sets a property of the picker only when it differs from what
/// the picker has. Each typed digit writes the binding, and SwiftUI then
/// updates the picker; a set of the calendar, the time zone or the date in
/// that pass can end AppKit's edit of the hour, so a second digit would
/// start a new hour.
struct TimePicker: NSViewRepresentable {
    let selection: Binding<Date>
    let calendar: Calendar
    let label: String
    /// Called with true when the picker takes the keyboard focus and with
    /// false when it gives it up.
    let focusChanged: (Bool) -> Void

    func makeNSView(context: Context) -> NSDatePicker {
        let picker = FocusReportingDatePicker()
        let coordinator = context.coordinator
        picker.focusChanged = { coordinator.focusChanged($0) }
        Self.setUp(picker, calendar: calendar, coordinator: context.coordinator)
        return picker
    }

    func updateNSView(_ picker: NSDatePicker, context: Context) {
        context.coordinator.selection = selection
        context.coordinator.focusChanged = focusChanged
        Self.apply(
            to: picker, date: selection.wrappedValue, calendar: calendar,
            isEnabled: context.environment.isEnabled, label: label)
    }

    /// setUp gives a new picker its style, its font, its color, its action
    /// and the calendar and time zone, which an update then sets only when
    /// they change.
    static func setUp(_ picker: NSDatePicker, calendar: Calendar, coordinator: Coordinator) {
        picker.datePickerStyle = .textField
        picker.datePickerElements = .hourMinute
        picker.isBezeled = false
        picker.isBordered = false
        picker.drawsBackground = false
        // The field draws the ring of the drawn controls (TimeField).
        picker.focusRingType = .none
        picker.font = .monospacedDigitSystemFont(ofSize: PanelTextSize.body.points, weight: .regular)
        // The AppKit form of the token keeps both of its forms, so AppKit
        // draws the digits in the form of the window's appearance, also
        // after a change of "Appearance" while the field shows.
        picker.textColor = NSColor(TimeField.digits)
        picker.calendar = calendar
        picker.timeZone = calendar.timeZone
        picker.target = coordinator
        picker.action = #selector(Coordinator.changed(_:))
    }

    /// apply brings the picker to the state of the view, and sets only what
    /// differs, so an update after a typed digit changes nothing.
    static func apply(to picker: NSDatePicker, date: Date, calendar: Calendar, isEnabled: Bool, label: String) {
        if picker.calendar != calendar {
            picker.calendar = calendar
        }
        if picker.timeZone != calendar.timeZone {
            picker.timeZone = calendar.timeZone
        }
        if picker.dateValue != date {
            picker.dateValue = date
        }
        if picker.isEnabled != isEnabled {
            picker.isEnabled = isEnabled
        }
        if picker.accessibilityLabel() != label {
            picker.setAccessibilityLabel(label)
        }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: NSDatePicker, context: Context) -> CGSize? {
        // The picker's own size, whatever the offer, so the row has one
        // height on every layout pass (R662).
        nsView.fittingSize
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(selection: selection, focusChanged: focusChanged)
    }

    /// A picker that leaves the view tree reports no focus any more: its
    /// field is gone.
    static func dismantleNSView(_ picker: NSDatePicker, coordinator: Coordinator) {
        (picker as? FocusReportingDatePicker)?.focusChanged = nil
    }

    /// Coordinator is the target of the picker's action, and passes on the
    /// changes of its focus.
    @MainActor
    final class Coordinator: NSObject {
        var selection: Binding<Date>
        var focusChanged: (Bool) -> Void

        init(selection: Binding<Date>, focusChanged: @escaping (Bool) -> Void) {
            self.selection = selection
            self.focusChanged = focusChanged
        }

        @objc func changed(_ sender: NSDatePicker) {
            selection.wrappedValue = sender.dateValue
        }
    }
}

/// FocusReportingDatePicker is a date picker that says when it takes and
/// gives up the keyboard focus, through the public responder calls, so the
/// field around it can draw its ring.
final class FocusReportingDatePicker: NSDatePicker {
    var focusChanged: ((Bool) -> Void)?

    override func becomeFirstResponder() -> Bool {
        let became = super.becomeFirstResponder()
        if became { report(true) }
        return became
    }

    override func resignFirstResponder() -> Bool {
        let resigned = super.resignFirstResponder()
        if resigned { report(false) }
        return resigned
    }

    /// report tells the field one turn of the main actor later. AppKit can
    /// change the first responder inside an update of SwiftUI (the first
    /// key view of a window, a control that an update turns off), and the
    /// field keeps the focus as view state, which must not change during
    /// an update.
    private func report(_ focused: Bool) {
        Task { @MainActor [weak self] in self?.focusChanged?(focused) }
    }
}

// MARK: The menu button

/// MenuButtonLabel is the label of a menu of choices in Settings: the chosen
/// words and a small arrow, with the look of the neutral button in a row
/// (`soft`, `t2`, lit `softHi`, `t1`; 24 points high, radius 6), as the
/// soft buttons of the panel. The caller puts it in a Menu in the plain
/// button style and gives the Menu its look (`menuButtonLook()`), because a
/// Menu takes the pointer and the focus from its label.
struct MenuButtonLabel: View {
    let words: String

    var body: some View {
        HStack(spacing: 5) {
            Text(words)
                .lineLimit(1)
            Image(systemName: "chevron.down")
                .font(.system(size: 9, weight: .bold))
                .accessibilityHidden(true)
        }
        .font(Theme.font(.label, FlareButtonStyle.Look.neutral.weight))
        .padding(.horizontal, 8)
        .frame(height: FlareButtonStyle.Size.inRow.height)
        .contentShape(Rectangle())
    }
}

/// MenuButtonLook is the fill and the words of the neutral button in a row,
/// lit under the pointer, and the accent ring of the drawn controls while
/// the Menu has the keyboard focus, outside the fill.
private struct MenuButtonLook: ViewModifier {
    @FocusState private var focused: Bool

    func body(content: Content) -> some View {
        content
            .modifier(
                HoverFill(
                    look: .neutral, radius: FlareButtonStyle.Size.inRow.radius,
                    words: FlareButtonStyle.Look.neutral.words))
            .focused($focused)
            .focusEffectDisabled()
            .overlay {
                if focused {
                    FocusRing(
                        shape: RoundedRectangle(
                            cornerRadius: FlareButtonStyle.Size.inRow.radius + 4, style: .continuous))
                }
            }
    }
}

extension View {
    /// menuButtonLook gives a Menu with a MenuButtonLabel the look of the
    /// neutral button in a row and the focus ring of the drawn controls.
    func menuButtonLook() -> some View {
        modifier(MenuButtonLook())
    }
}
