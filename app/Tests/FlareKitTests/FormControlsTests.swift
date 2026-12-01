import AppKit
import SwiftUI
import Testing

@testable import FlareKit

// The rules of the drawn controls of Settings and the welcome window
// (`Views/FormControls.swift`): the table of the switch, the dim of a
// disabled switch, the update and the focus ring of the time field. The
// rest of the look is in the render tests, and the contrast of these
// colors in ThemeTests.

// The switch: the accent track with the knob at the right when on, the
// quiet track with its ring and the knob at the left when off, and half of
// it when disabled, in each pair of states.
@Test(arguments: [
    ("on", true, true, SwitchLook.Mark.accent, nil, SwitchLook.Mark.onAccent, 16.0, true, 1.0),
    ("off", false, true, .softHi, .t3, .t3, 2, false, 1),
    ("on and disabled", true, false, .accent, nil, .onAccent, 16, true, 0.5),
    ("off and disabled", false, false, .softHi, .t3, .t3, 2, false, 0.5),
] as [(String, Bool, Bool, SwitchLook.Mark, SwitchLook.Mark?, SwitchLook.Mark, CGFloat, Bool, Double)])
func theSwitchShowsItsState(
    name: String, isOn: Bool, isEnabled: Bool, track: SwitchLook.Mark, ring: SwitchLook.Mark?,
    knob: SwitchLook.Mark, knobX: CGFloat, shadow: Bool, opacity: Double
) {
    let want = SwitchLook(track: track, ring: ring, knob: knob, knobX: knobX, shadow: shadow, opacity: opacity)
    #expect(SwitchLook.of(isOn: isOn, isEnabled: isEnabled) == want, "\(name)")
}

// The knob moves in a short animation, and with Reduce motion on it jumps.
@Test(arguments: [("Reduce motion off", false, true), ("Reduce motion on", true, false)])
func theKnobMovesOnlyWithoutReduceMotion(name: String, reduceMotion: Bool, moves: Bool) {
    #expect((SwitchLook.motion(reduceMotion: reduceMotion) != nil) == moves, "\(name)")
}

/// drawnOnGround draws `view` with 10 points of the ground `ink1` around it,
/// in a window that never shows, at the scale of its bitmap (2 on a Retina
/// Mac). With a `name` it also writes the picture to the render folder, so
/// a person can see the disabled switches.
@MainActor
private func drawnOnGround(_ view: some View, scheme: ColorScheme, name: String? = nil) async throws
    -> NSBitmapImageRep
{
    let host = NSHostingView(rootView: view.padding(10).background(Theme.ink1).environment(\.colorScheme, scheme))
    host.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
    let window = NSWindow(
        contentRect: NSRect(origin: .zero, size: host.fittingSize), styleMask: [.borderless], backing: .buffered,
        defer: false)
    window.isReleasedWhenClosed = false
    window.contentView = host
    defer { window.contentView = nil }
    for _ in 0..<5 {
        host.layoutSubtreeIfNeeded()
        await Task.yield()
    }
    let rep = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
    host.cacheDisplay(in: host.bounds, to: rep)
    if let name {
        let url = renderFolder().appending(path: "\(name).png")
        try #require(rep.representation(using: .png, properties: [:])).write(to: url)
        print("render: \(url.path)")
    }
    return rep
}

/// pixel gives the sRGB red, green and blue of the point `x`, `y` (in
/// points from the top left) of a picture of `drawnOnGround`.
private func pixel(_ rep: NSBitmapImageRep, x: CGFloat, y: CGFloat, width: CGFloat) throws -> [Double] {
    let scale = CGFloat(rep.pixelsWide) / width
    let color = try #require(rep.colorAt(x: Int(x * scale), y: Int(y * scale))?.usingColorSpace(.sRGB))
    return [color.redComponent, color.greenComponent, color.blueComponent].map { Double($0) }
}

// A disabled switch shows at the opacity of `SwitchLook`, and only once: a
// button style that dims a disabled label too would halve it again, and the
// switch would look gone. The track of the drawn switch is compared with
// its token at the opacity of the look, drawn by the same renderer on the
// same ground, at a point of the track away from the knob, the ring and
// the round ends. Only the rows of a switch that is on can show a second
// dim: the off track is so faint that a track dimmed twice differs from it
// by little more than the tolerance. The off rows draw the picture.
@MainActor
@Test(arguments: [true, false], [ColorScheme.dark, .light])
func aDisabledSwitchIsDimmedOnce(isOn: Bool, scheme: ColorScheme) async throws {
    let look = SwitchLook.of(isOn: isOn, isEnabled: false)
    let name = "switch-disabled-\(isOn ? "on" : "off")-\(scheme)"
    let drawn = try await drawnOnGround(
        Toggle("Generic switch", isOn: .constant(isOn)).labelsHidden().toggleStyle(.flareSwitch).disabled(true),
        scheme: scheme, name: name)
    let want = try await drawnOnGround(
        Rectangle().fill(look.track.color).opacity(look.opacity)
            .frame(width: SwitchLook.width, height: SwitchLook.height),
        scheme: scheme)
    let width = SwitchLook.width + 20
    // The knob is at the left when off and at the right when on.
    let x = 10 + (isOn ? 7 : SwitchLook.width - 7)
    let y = 10 + SwitchLook.height / 2
    let track = try pixel(drawn, x: x, y: y, width: width)
    let token = try pixel(want, x: x, y: y, width: width)
    for (part, wanted) in zip(track, token) {
        #expect(abs(part - wanted) < 0.02, "\(name): the track is \(track), not \(token)")
    }
}

/// CountingDatePicker records each set of a property that an update of
/// `TimePicker` can make, so a test sees an update that sets a property
/// with the value that the picker has already.
private final class CountingDatePicker: NSDatePicker {
    var sets: [String] = []
    override var calendar: Calendar? { didSet { sets.append("calendar") } }
    override var timeZone: TimeZone? { didSet { sets.append("timeZone") } }
    override var dateValue: Date { didSet { sets.append("dateValue") } }
    override var isEnabled: Bool { didSet { sets.append("isEnabled") } }
    override func setAccessibilityLabel(_ accessibilityLabel: String?) {
        sets.append("label")
        super.setAccessibilityLabel(accessibilityLabel)
    }
}

// A typed time reaches the binding once, and the update that SwiftUI runs
// after it sets no property of the picker: a set of the calendar, the time
// zone or the date in that pass can end AppKit's edit, so the person who
// types "1" and then "8" in the hour would get 08. An update with a new
// value still sets that value.
@MainActor
@Test func aTypedTimeReachesTheBindingOnceAndTheUpdateAfterItSetsNothing() throws {
    _ = NSApplication.shared
    let calendar = SummaryTime.pickerCalendar
    let start = SummaryTime(hour: 8, minute: 30).pickerDate
    let typed = SummaryTime(hour: 18, minute: 30).pickerDate
    var stored = start
    var written: [Date] = []
    let binding = Binding(get: { stored }, set: { written.append($0); stored = $0 })
    let coordinator = TimePicker.Coordinator(selection: binding, focusChanged: { _ in })
    let picker = CountingDatePicker()
    TimePicker.setUp(picker, calendar: calendar, coordinator: coordinator)
    TimePicker.apply(to: picker, date: start, calendar: calendar, isEnabled: true, label: "Generic time")

    // AppKit writes the typed time into the picker, then sends the action.
    picker.dateValue = typed
    picker.sets = []
    #expect(picker.sendAction(picker.action, to: picker.target))
    #expect(written == [typed])

    // SwiftUI then updates the picker with the value of the binding.
    TimePicker.apply(to: picker, date: stored, calendar: calendar, isEnabled: true, label: "Generic time")
    #expect(picker.sets.isEmpty, "the update set \(picker.sets)")

    // A value that differs is still set.
    TimePicker.apply(to: picker, date: start, calendar: calendar, isEnabled: false, label: "Generic time")
    #expect(picker.sets == ["dateValue", "isEnabled"])
    #expect(picker.dateValue == start && !picker.isEnabled)
}

/// firstPicker finds the date picker of a TimeField in a hosted view.
@MainActor
private func firstPicker(in view: NSView) -> FocusReportingDatePicker? {
    if let picker = view as? FocusReportingDatePicker { return picker }
    for child in view.subviews {
        if let picker = firstPicker(in: child) { return picker }
    }
    return nil
}

// The time field has the focus ring of the other drawn controls: the picker
// draws no ring of its own, and the field draws the accent ring around the
// whole field while the picker is the first responder, and none after it
// gives up the focus or while the field is disabled ("Notifications" off,
// which a click can turn off while the picker keeps the focus). The window
// never shows, so the test reads the ring at one point, 3 points left of
// the field, where the ring is and the ground is when there is none.
@MainActor
@Test func theTimeFieldDrawsTheRingOfTheDrawnControlsWhileItHasTheFocus() async throws {
    var stored = SummaryTime(hour: 18, minute: 30).pickerDate
    let field = TimeField(
        selection: Binding(get: { stored }, set: { stored = $0 }), calendar: SummaryTime.pickerCalendar,
        label: "Generic time")
    func shown(disabled: Bool) -> some View {
        field.disabled(disabled).padding(10).background(Theme.ink1).environment(\.colorScheme, .dark)
    }
    let host = NSHostingView(rootView: shown(disabled: false))
    host.appearance = NSAppearance(named: .darkAqua)
    let window = NSWindow(
        contentRect: NSRect(origin: .zero, size: host.fittingSize), styleMask: [.borderless], backing: .buffered,
        defer: false)
    window.isReleasedWhenClosed = false
    window.contentView = host
    defer { window.contentView = nil }
    func draw() async throws -> (ring: [Double], ground: [Double]) {
        for _ in 0..<5 {
            host.layoutSubtreeIfNeeded()
            await Task.yield()
        }
        let rep = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: rep)
        let width = host.bounds.width
        return (try pixel(rep, x: 7, y: 10 + 13, width: width), try pixel(rep, x: 2, y: 2, width: width))
    }
    func lit(_ drawn: (ring: [Double], ground: [Double])) -> Bool {
        zip(drawn.ring, drawn.ground).contains { abs($0 - $1) > 0.2 }
    }
    #expect(!lit(try await draw()))
    let picker = try #require(firstPicker(in: host))
    #expect(picker.focusRingType == .none)
    #expect(window.makeFirstResponder(picker))
    #expect(lit(try await draw()), "no ring while the picker has the focus")
    host.rootView = shown(disabled: true)
    #expect(!lit(try await draw()), "a ring on a disabled field")
    host.rootView = shown(disabled: false)
    #expect(window.makeFirstResponder(picker))
    #expect(lit(try await draw()), "no ring while the picker has the focus again")
    #expect(window.makeFirstResponder(nil))
    #expect(!lit(try await draw()), "a ring after the picker gave up the focus")
}
