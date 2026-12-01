import SwiftUI

// The General tab of the Settings window (app stages 3 and 4 plan, Task 14;
// rulings R193 and R194), a form of groups (R699): the first group has
// Flare's own switch "Notifications" with the macOS state and the button of
// the popover line under it (Task 10, rulings R198 and R669) and the time of
// the daily summary; the group "Scanning" has the switch "Scan when
// something changes" (R598) and start at login (Task 15, ruling R197); the
// last group has the setting "Appearance" (R706).

/// settingsWidth is the width of the Settings window's content in points.
public let settingsWidth: CGFloat = 480

/// settingsMaxHeight is the most height that a tab of the Settings window
/// takes, in points (R738). Each tab is as tall as its content up to this
/// cap (SettingsTabFrame), so the window fits each tab as a native settings
/// window does, and a taller content scrolls inside the cap. Sources
/// reaches it; with the title bar and the tab strip the window still fits
/// the 800 point high screen of a 13 inch Mac.
public let settingsMaxHeight: CGFloat = 580

/// GeneralTab is the first tab of the Settings window.
struct GeneralTab: View {
    let store: any ChoiceStore
    let teller: Teller?
    let login: LoginModel
    let notificationsButton: (NotificationsOff) -> Void
    let timeChanged: () -> Void
    /// Called with the new state when the person turns the switch "Scan
    /// when something changes" on or off; the tab has saved it already.
    let scanOnChange: (Bool) -> Void
    /// Called with the new choice when the person picks another appearance;
    /// the tab has saved it already.
    let appearanceChanged: (AppearanceChoice) -> Void

    /// The time that the picker shows. It is read from the store once, when
    /// the tab is made; only this tab writes the time.
    @State private var time: SummaryTime

    /// Makes the tab. The summary time is read from and saved to `store`,
    /// and each change calls `timeChanged`, so the running summary loop reads
    /// it at once. `login` is the start at login setting. `teller` holds
    /// the switch "Notifications" and the macOS state, and the button of
    /// that state calls `notificationsButton` as the popover's line does.
    /// `appearanceChanged` applies a new appearance to the app.
    init(
        store: any ChoiceStore, teller: Teller?, login: LoginModel,
        notificationsButton: @escaping (NotificationsOff) -> Void, timeChanged: @escaping () -> Void,
        scanOnChange: @escaping (Bool) -> Void = { _ in },
        appearanceChanged: @escaping (AppearanceChoice) -> Void = { _ in }
    ) {
        self.store = store
        self.teller = teller
        self.login = login
        self.notificationsButton = notificationsButton
        self.timeChanged = timeChanged
        self.scanOnChange = scanOnChange
        self.appearanceChanged = appearanceChanged
        _time = State(initialValue: SummaryTime.load(from: store))
    }

    var body: some View {
        SettingsForm {
            // The first group has no name: its first row is the switch
            // "Notifications", which names it, and the first group of every
            // tab starts at the same place (R731).
            SettingsGroup {
                // The switch comes first, because the summary below it
                // depends on it (R669).
                if let teller {
                    NotificationsRows(teller: teller, time: pickerTime, action: notificationsButton)
                } else {
                    SummaryRow(time: pickerTime, switchOn: true)
                }
            }
            SettingsGroup {
                ScanOnChangeRow(store: store, changed: scanOnChange)
                LoginRows(login: login)
            } header: {
                FormHeader("Scanning")
            }
            // Appearance came after the mockup of the form (R706), so its
            // place is the builder's: a group of its own at the end, where
            // the groups above keep the order of the mockup.
            SettingsGroup {
                AppearanceRow(store: store, changed: appearanceChanged)
            }
        }
        // The person can change login items in System Settings, so the
        // toggle reads the system each time the tab shows (ruling R197).
        // The same holds for the notification permission, so the macOS line
        // under the switch is true when the person looks (R669). The read
        // never asks.
        .onAppear {
            login.refresh()
            if let teller {
                Task { await teller.refreshPermission() }
            }
        }
    }

    /// pickerTime binds the picker to the stored time. A change saves the
    /// time and tells the loop; a set to the same time does nothing, so a
    /// redraw never moves the summary.
    private var pickerTime: Binding<Date> {
        Binding(
            get: { time.pickerDate },
            set: { date in
                let chosen = SummaryTime(pickerDate: date)
                guard chosen != time else { return }
                time = chosen
                chosen.save(to: store)
                timeChanged()
            })
    }
}

extension SummaryTime {
    /// pickerCalendar is the calendar of the time picker: GMT has no
    /// daylight saving time, so every hour and minute exists on its day.
    /// The summary loop reads the stored time in the Mac's time zone (ruling
    /// R194); the picker only carries the hour and the minute.
    static let pickerCalendar: Calendar = {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = .gmt
        return calendar
    }()

    /// pickerDate is this time on a fixed day of the picker calendar.
    var pickerDate: Date {
        Self.pickerCalendar.date(from: DateComponents(year: 2001, month: 1, day: 1, hour: hour, minute: minute))
            ?? Date(timeIntervalSinceReferenceDate: TimeInterval(hour * 3600 + minute * 60))
    }

    /// Makes the time that `pickerDate` shows in the picker calendar.
    init(pickerDate: Date) {
        let parts = Self.pickerCalendar.dateComponents([.hour, .minute], from: pickerDate)
        self.init(hour: parts.hour ?? Self.standard.hour, minute: parts.minute ?? Self.standard.minute)
    }
}

/// SummaryRow is the time of the daily summary. While Flare's switch
/// "Notifications" is off, no summary shows (R669), so the picker is
/// disabled and the line says why; the stored time stays for when the person
/// turns the switch on again.
struct SummaryRow: View {
    let time: Binding<Date>
    let switchOn: Bool
    /// False when macOS does not show Flare's notifications; the line then
    /// says where to turn them on.
    var macOSAllows = true

    var body: some View {
        // The drawn field holds the macOS picker, which follows the Mac's
        // choice of a 12 or 24 hour clock and takes typed digits and the
        // arrow keys, so any minute is quick to set (ruling R194). It shows
        // and sets the time in GMT, as the picker date is made (see
        // SummaryTime.pickerDate), so no time zone or daylight saving change
        // can move the hour that the person sees.
        LabeledContent {
            TimeField(selection: time, calendar: SummaryTime.pickerCalendar, label: "Daily summary at")
        } label: {
            Text("Daily summary at")
                .foregroundStyle(switchOn ? Theme.t1 : Theme.t3)
                .nameReadByTheControl()
            FormSubtitle(line)
        }
        .disabled(!switchOn)
    }

    /// line is the help line: what the summary does, or what keeps it from
    /// showing.
    private var line: String {
        if !switchOn { return "Turn on notifications to get the summary." }
        if !macOSAllows { return "Turn on notifications in macOS to get the summary." }
        return "Flare tells you then what is new."
    }
}

/// NotificationsRows are the rows of the first group: Flare's own switch
/// "Notifications" (R669), then the macOS state while the switch is on, then
/// the summary time, which follows the switch. The macOS state is a quiet
/// line when macOS shows Flare's notifications, and else a row with the
/// warning glyph and the button of the popover line (R198). It replaces the
/// separate state row of R239, which would say the same thing twice.
///
/// The rows come and go with the switch and the permission. The tab no
/// longer keeps hidden copies of its tallest state (R699, which changes the
/// one height of R669): in a form they would draw as empty rows, and the
/// window follows the tab when it grows or gets shorter (R676, R738). The
/// switch is the first row, so it stays in one place in every state and a
/// second click does not miss it.
struct NotificationsRows: View {
    @ObservedObject var teller: Teller
    let time: Binding<Date>
    /// Called with the line that the person saw, so a permission that
    /// changes between the drawing and the click cannot change the action.
    let action: (NotificationsOff) -> Void

    var body: some View {
        Toggle(isOn: binding) {
            Text("Notifications")
            FormSubtitle(
                teller.switchOn
                    ? "Flare tells you about urgent flaws, sends the daily summary and tells you when scans stop."
                    : "Flare sends no notifications. The menu bar icon and the list still show every flaw.")
        }
        switch MacNotificationsLine(
            switchOn: teller.switchOn, permission: teller.permission, style: teller.style)
        {
        case .allowed:
            Label {
                Text(MacNotificationsLine.allowed.sentence)
                    .font(Theme.font(.label))
                    .foregroundStyle(Theme.t3)
                    .fixedSize(horizontal: false, vertical: true)
            } icon: {
                Image(systemName: "bell")
                    .font(Theme.font(.body))
                    .foregroundStyle(Theme.t3)
            }
        case .temporary:
            // The same button and settings page as "Turn on" (R790), so the
            // action is the one for `turnOn`.
            ProblemRow(
                words: MacNotificationsLine.temporary.sentence, button: MacNotificationsLine.temporaryButton,
                help: NotificationsOff.turnOn.help
            ) {
                action(.turnOn)
            }
        case .needed(let off):
            ProblemRow(words: MacNotificationsLine.needed(off).sentence, button: off.button, help: off.help) {
                action(off)
            }
        case nil:
            EmptyView()
        }
        SummaryRow(time: time, switchOn: teller.switchOn, macOSAllows: teller.permission == .allowed)
    }

    /// binding saves the switch through the teller, which the gate and the
    /// popover line read. Turning it on reads the permission again, so the
    /// macOS line is true at once, and shows the macOS dialog when macOS has
    /// never asked (Teller.turnOn).
    private var binding: Binding<Bool> {
        Binding(
            get: { teller.switchOn },
            set: { value in
                guard value != teller.switchOn else { return }
                // The switch changes at once, so the toggle never shows the
                // old state and a second fast click reads the new one; turnOn
                // then finds it on and only reads and asks.
                teller.setSwitch(value)
                if value {
                    Task { await teller.turnOn() }
                }
            })
    }
}

/// LoginRows are the start at login switch (ruling R197), with a change that
/// failed under it (ruling R245), and the row of the approval that macOS
/// waits for, with a button to Login Items. The switch is never disabled,
/// because macOS cannot say before a register whether it will work. A line
/// that only says the switch's state is gone (R699).
struct LoginRows: View {
    @ObservedObject var login: LoginModel

    var body: some View {
        // The switch sits in a labeled row, and not in a Toggle with the
        // words as its label, so the row has one height on every layout
        // pass: a Toggle with one line of words can ask for 4 points more on
        // its first pass than after it, and a new tab would then first ask
        // for more height than it keeps (R662).
        LabeledContent {
            Toggle("Start Flare at login", isOn: isOn)
                .labelsHidden()
        } label: {
            Text("Start Flare at login")
                .nameReadByTheControl()
            if let message = login.message {
                FormSubtitle(message)
            }
        }
        if login.state == .needsApproval {
            ProblemRow(
                words: "macOS needs your approval in Login Items", button: "Open Login Items",
                help: "Open Login Items in System Settings"
            ) {
                login.openSystemSettings()
            }
        }
    }

    /// isOn shows a Flare that waits for approval as on, because the person
    /// asked for it and turning it off must remove the login item (ruling
    /// R241). A set goes to the model, which reads the system after it.
    private var isOn: Binding<Bool> {
        Binding(
            get: { login.state == .on || login.state == .needsApproval },
            set: { login.set($0) })
    }
}

/// ScanOnChangeRow is the switch "Scan when something changes" (R598). It is
/// on until the person turns it off; the choice is saved in the store, and
/// `changed` tells the running event watch. Its line says which changes
/// count, in both states (R699).
struct ScanOnChangeRow: View {
    let store: any ChoiceStore
    let changed: (Bool) -> Void
    @State private var on: Bool

    init(store: any ChoiceStore, changed: @escaping (Bool) -> Void) {
        self.store = store
        self.changed = changed
        _on = State(initialValue: EventScanSetting.isOn(in: store))
    }

    var body: some View {
        Toggle(isOn: binding) {
            Text("Scan when something changes")
            FormSubtitle("New vulnerability data, an app, a repo or Docker.")
        }
    }

    private var binding: Binding<Bool> {
        Binding(
            get: { on },
            set: { value in
                guard value != on else { return }
                on = value
                EventScanSetting.set(value, in: store)
                changed(value)
            })
    }
}

/// AppearanceRow is the setting "Appearance" (R706): System, Light or Dark,
/// System until the person picks another. The choice is saved in the store,
/// and `changed` applies it to the app at once. The three words say what
/// each does, so the row has no line under it (R699).
struct AppearanceRow: View {
    let store: any ChoiceStore
    let changed: (AppearanceChoice) -> Void
    @State private var choice: AppearanceChoice

    init(store: any ChoiceStore, changed: @escaping (AppearanceChoice) -> Void) {
        self.store = store
        self.changed = changed
        _choice = State(initialValue: AppearanceSetting.choice(in: store))
    }

    var body: some View {
        LabeledContent {
            SegmentedChoice(
                label: "Appearance", choices: AppearanceChoice.allCases, words: \.title, selection: binding)
        } label: {
            Text("Appearance")
                .nameReadByTheControl()
        }
    }

    /// binding saves a new choice and applies it; a set to the same choice
    /// does nothing, so a redraw never applies it again.
    private var binding: Binding<AppearanceChoice> {
        Binding(
            get: { choice },
            set: { value in
                guard value != choice else { return }
                choice = value
                AppearanceSetting.set(value, in: store)
                changed(value)
            })
    }
}
