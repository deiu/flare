import SwiftUI

// The one line at the bottom of the popover (redesign proposal 5.2, mockup
// 1.5; R693). It takes the place of the note of an Ignore, the line
// "Notifications are off" and the footer, which could stack as three bars.
// It also draws "Docker was not running", with "Launch Docker" when
// Docker.app is on the Mac (R761), and the note of the Chrome folder that
// Flare cannot read (R712), with "Open Settings" when the popover can open
// Full Disk Access (R766).
// `bottomMessage` decides what it says; this file only draws it.

/// BottomLineView draws one message of the bottom line: its glyph, its
/// words and its button or link.
struct BottomLineView: View {
    let message: BottomMessage
    /// Takes back the ignore of the note.
    let undo: (Thing.ID) -> Void
    /// The button of an update, of "Notifications are off", "Launch
    /// Docker" or "Open Settings". It gets the message that the person saw, so a state that changes between the
    /// drawing and the click cannot change what the button does.
    let action: (BottomMessage) -> Void
    /// Opens the Health tab at a part; nil gives no "Learn more" link, for a
    /// popover with no Settings window.
    let learnMore: ((HealthPart) -> Void)?

    /// The least height of the line. A line with a button is 40 points (the
    /// button of 24 and the padding), and every line of one row takes that
    /// height, so the popover does not change its height when the note of an
    /// Ignore takes such a line for 5 seconds and gives it back (R663). A
    /// line of two rows ("Notifications are off", the Chrome note) is 46
    /// points, so an Ignore note over it makes the popover 6 points shorter
    /// for those 5 seconds (R663, R712).
    static let minHeight: CGFloat = 40

    /// lineLimit gives the most lines that the words of `message` take: two,
    /// except a failed Ignore, whose note gives the engine's reason in full
    /// (R550; ruling of the Task 3 review).
    static func lineLimit(_ message: BottomMessage) -> Int? {
        if case .ignored(let note) = message, note.undo == nil { return nil }
        return 2
    }

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            Image(systemName: glyph.symbol)
                .font(.system(size: 11))
                .foregroundStyle(glyph.color)
                .accessibilityHidden(true)
            Text(words)
                .font(Theme.text(.small))
                .foregroundStyle(Theme.soft)
                .lineLimit(Self.lineLimit(message))
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            trailing
        }
        .padding(.leading, 16)
        .padding(.trailing, 12)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, minHeight: Self.minHeight, alignment: .leading)
        .background(Theme.footerFill)
        .overlay(alignment: .top) { Rule(color: Theme.border) }
    }

    /// The words of the line.
    private var words: String {
        switch message {
        case .ignored(let note): note.text
        case .error(let words, _), .data(let words, _), .notChecked(let words, _, _): words
        case .update(let version): UpdateWords.ready(version)
        case .notificationsOff: NotificationsOff.sentence
        case .dockerOff(.starting): BottomLineWords.dockerStarting
        case .dockerOff: BottomLineWords.dockerOff
        }
    }

    /// The glyph of the line and its color. Only an error is red, and only a
    /// warning and the note of inputs that Flare did not check are apricot,
    /// as in the footer before; the others are quiet, because they are no
    /// problem of the results. The Chrome note has the look of a warning
    /// (R712): the results miss the Chrome extensions until the person
    /// gives Flare access.
    private var glyph: (symbol: String, color: Color) {
        switch message {
        case .ignored(let note):
            // A failed ignore says so with the color of an error, so it does
            // not read as a done ignore (R550).
            note.undo == nil ? ("exclamationmark.circle", Theme.urgent) : ("eye.slash", Theme.quiet)
        case .error: ("exclamationmark.circle", Theme.urgent)
        case .data, .dockerOff, .notChecked: ("exclamationmark.triangle", Theme.apricot)
        case .update: ("arrow.down.circle", Theme.quiet)
        case .notificationsOff: ("bell.slash", Theme.quiet)
        }
    }

    @ViewBuilder private var trailing: some View {
        switch message {
        case .ignored(let note):
            if let id = note.undo {
                lineButton("Undo", help: "Show it again in its tab") { undo(id) }
            }
        case .dockerOff(.launch):
            lineButton(
                BottomLineWords.launchDocker, help: "Open Docker, then check the Docker images when it runs"
            ) { action(message) }
        case .dockerOff(.starting):
            // No button while Flare waits: a second press would do nothing
            // (R761).
            EmptyView()
        case .notChecked(_, _, .openSettings):
            lineButton(
                BottomLineWords.openSettings,
                help: "Open Full Disk Access in System Settings, then check the Chrome extensions when you come back"
            ) { action(message) }
        case .notChecked(_, _, .checking):
            // No button while the check runs, as while Docker starts: the
            // check answers what a press would ask (R766).
            EmptyView()
        case .error, .data, .dockerOff(.learnMore), .notChecked(_, _, .learnMore):
            if let learnMore, let part = message.learnMorePart {
                LearnMoreLink { learnMore(part) }
            }
        case .update:
            lineButton(UpdateWords.update, help: "Install the new version of Flare") { action(message) }
        case .notificationsOff(let off):
            lineButton(off.button, help: off.help) { action(message) }
        }
    }

    /// A button of the line: neutral, because it acts, and 24 points high,
    /// as a button inside a row (R691).
    private func lineButton(_ title: String, help: String, action: @escaping () -> Void) -> some View {
        Button(title, action: action)
            .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
            .fixedSize()
            .help(help)
    }
}

/// BottomLineInputs is the state of the popover that decides the bottom
/// line, apart from the note and the teller, which the slot observes.
struct BottomLineInputs: Equatable {
    let screen: Screen
    let mainView: Bool
    let update: String?
    let notice: Bool
    /// What the Docker line offers (R761); "Learn more" unless the popover
    /// can launch Docker.app.
    var docker: DockerStart = .learnMore
    /// What the Chrome note offers (R766); "Learn more" unless the popover
    /// can open Full Disk Access.
    var chrome: ChromeAccess = .learnMore

    /// message gives the message of the line for `note` and `line`
    /// (bottomMessage).
    func message(note: IgnoreNote?, line: MacNotificationsLine?) -> BottomMessage? {
        bottomMessage(
            note: note, screen: screen, mainView: mainView, update: update, notifications: line, notice: notice,
            docker: docker, chrome: chrome)
    }
}

/// DockerStartReader gives its content whether a launch of Docker waits
/// (`DockerLaunch.starting`, R761). The controller is optional and a
/// property wrapper cannot be, so the reader observes it only when it is
/// given; with none, nothing waits. It hands the content the value, never
/// a closure, for the reason that `BottomLineSlot` gives.
struct DockerStartReader<Content: View>: View {
    let launch: DockerLaunch?
    @ViewBuilder let content: (Bool) -> Content

    var body: some View {
        if let launch {
            Observing(launch: launch, content: content)
        } else {
            content(false)
        }
    }

    private struct Observing: View {
        @ObservedObject var launch: DockerLaunch
        let content: (Bool) -> Content

        var body: some View { content(launch.starting) }
    }
}

/// ChromeAccessReader gives its content whether the check after "Open
/// Settings" runs (`ChromeAccessCheck.checking`, R766), for the reason that
/// `DockerStartReader` gives: the controller is optional, so the reader
/// observes it only when it is given, and hands the content the value.
struct ChromeAccessReader<Content: View>: View {
    let access: ChromeAccessCheck?
    @ViewBuilder let content: (Bool) -> Content

    var body: some View {
        if let access {
            Observing(access: access, content: content)
        } else {
            content(false)
        }
    }

    private struct Observing: View {
        @ObservedObject var access: ChromeAccessCheck
        let content: (Bool) -> Content

        var body: some View { content(access.checking) }
    }
}

/// BottomLineSlot draws the bottom line of the popover from the state that
/// it observes: the note of the ignore controller and the permission of the
/// teller. Both are optional and a property wrapper cannot be, so the slot
/// observes each one that is given (R550, R693).
///
/// Each level hands the next one the value that it read, and never a
/// closure that reads it: SwiftUI skips the body of a view whose stored
/// values did not change, and a closure looks the same each time. A slot
/// that passed a closure kept the note's line after the note went, and the
/// popover stayed 40 points too tall until the next scan.
struct BottomLineSlot: View {
    let ignore: IgnoreController?
    let teller: Teller?
    let inputs: BottomLineInputs
    let undo: (Thing.ID) -> Void
    let action: (BottomMessage) -> Void
    let learnMore: ((HealthPart) -> Void)?

    var body: some View {
        if let ignore {
            NoteReader(ignore: ignore, slot: self)
        } else {
            TellerLevel(note: nil, slot: self)
        }
    }

    /// NoteReader reads the note of the controller that it observes.
    private struct NoteReader: View {
        @ObservedObject var ignore: IgnoreController
        let slot: BottomLineSlot

        var body: some View { TellerLevel(note: ignore.note, slot: slot) }
    }

    /// TellerLevel adds the line of the teller, when there is one.
    private struct TellerLevel: View {
        let note: IgnoreNote?
        let slot: BottomLineSlot

        var body: some View {
            if let teller = slot.teller {
                TellerReader(note: note, teller: teller, slot: slot)
            } else {
                slot.line(slot.inputs.message(note: note, line: nil))
            }
        }
    }

    /// TellerReader reads the line of the teller that it observes.
    private struct TellerReader: View {
        let note: IgnoreNote?
        @ObservedObject var teller: Teller
        let slot: BottomLineSlot

        var body: some View {
            let line = MacNotificationsLine(switchOn: teller.switchOn, permission: teller.permission)
            slot.line(slot.inputs.message(note: note, line: line))
        }
    }

    /// line draws the message, or nothing.
    @ViewBuilder fileprivate func line(_ message: BottomMessage?) -> some View {
        if let message {
            BottomLineView(message: message, undo: undo, action: action, learnMore: learnMore)
        }
    }
}

/// LearnMoreLink is the quiet link at the end of the bottom line that opens
/// the Health tab of the Settings window (R193).
struct LearnMoreLink: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text("Learn more")
                .font(Theme.text(.smallMedium))
                .foregroundStyle(Theme.accent)
                .fixedSize()
                .hoverFill(outset: 6, outsetY: 3)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("Open the Health page in Settings")
    }
}
