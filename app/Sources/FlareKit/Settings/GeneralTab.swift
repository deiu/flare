import SwiftUI

// The General tab of the Settings window (app stages 3 and 4 plan, Task 14;
// rulings R193 and R194), a grouped form since the redesign (R699): the
// group "Notifications" with Flare's own switch, the macOS state as a row
// only when there is a problem (Task 10, rulings R198 and R669) and the time
// of the daily summary; the group "Scanning" with the switch "Scan when
// something changes" (R598) and start at login (Task 15, ruling R197); and
// the setting "Appearance" (R706).

/// settingsWidth is the width of the Settings window's content in points.
public let settingsWidth: CGFloat = 480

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
            Section {
                // The switch comes first, because the summary below it
                // depends on it (R669).
                if let teller {
                    NotificationsRows(teller: teller, time: pickerTime, action: notificationsButton)
                } else {
                    SummaryRow(time: pickerTime, enabled: summaryTimeEnabled(switchOn: true, permission: nil))
                }
            } header: {
                FormHeader("Notifications")
            } footer: {
                FormFooter(
                    "Flare interrupts only for a flaw that attackers use, or for a malicious package. "
                        + "The rest comes in the daily summary.")
            }
            Section {
                ScanOnChangeRow(store: store, changed: scanOnChange)
                LoginRows(login: login)
            } header: {
                FormHeader("Scanning")
            }
            // Appearance came after the mockup of the form (R706), so its
            // place is the builder's: a group of its own at the end, where
            // the groups above keep the order of the mockup.
            Section {
                AppearanceRow(store: store, changed: appearanceChanged)
            }
        }
        // The person can change login items in System Settings, so the
        // toggle reads the system each time the tab shows (ruling R197).
        // The same holds for the notification permission, so the macOS row
        // is true when the person looks (R669). The read never asks.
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

/// summaryTimeEnabled says whether the person can change the time of the
/// daily summary: only while Flare can show the summary. With the switch
/// "Send notifications" off (R669), or with macOS saying no or allowing no
/// banner style (R180), no summary shows, so the time is disabled (Task 7
/// review ruling, which changes R669's working picker with macOS saying no);
/// the stored time stays for when the person turns them on again. When
/// macOS has not asked yet, the macOS row above asks with one click, so the
/// time stays enabled. With no notifier (`permission` nil) the time works.
func summaryTimeEnabled(switchOn: Bool, permission: NotifyPermission?) -> Bool {
    switchOn && permission != .denied
}

/// SummaryRow is the time of the daily summary, enabled as
/// summaryTimeEnabled says; the macOS row above it says what to do when it
/// is not.
struct SummaryRow: View {
    let time: Binding<Date>
    let enabled: Bool

    var body: some View {
        // The native picker follows the Mac's choice of a 12 or 24 hour
        // clock, and takes typed digits and the arrow keys, so any minute is
        // quick to set (ruling R194). It shows and sets the time in GMT, as
        // the picker date is made (see SummaryTime.pickerDate), so no time
        // zone or daylight saving change can move the hour that the person
        // sees.
        DatePicker("Daily summary", selection: time, displayedComponents: .hourAndMinute)
            .datePickerStyle(.stepperField)
            .environment(\.timeZone, SummaryTime.pickerCalendar.timeZone)
            .environment(\.calendar, SummaryTime.pickerCalendar)
            .disabled(!enabled)
    }
}

/// NotificationsRows are the rows of the group "Notifications": Flare's own
/// switch (R669), then the macOS state as a row of its own only when macOS
/// does not show Flare's notifications or has not asked yet (R699), with the
/// button of the popover line (R198), then the summary time, which follows
/// the switch. "macOS allows Flare's notifications" is no news, so it has no
/// row.
///
/// On macOS 15 the Settings window follows the pane when the row comes or
/// goes (R676), so the pane no longer keeps hidden copies of its tallest
/// state, which in a form would draw as empty rows (this changes the one
/// height of R669).
struct NotificationsRows: View {
    @ObservedObject var teller: Teller
    let time: Binding<Date>
    /// Called with the state that the person saw, so a permission that
    /// changes between the drawing and the click cannot change the action.
    let action: (NotificationsOff) -> Void

    var body: some View {
        Toggle("Send notifications", isOn: binding)
        if case .needed(let off) = MacNotificationsLine(switchOn: teller.switchOn, permission: teller.permission) {
            ProblemRow(words: Self.words(off), button: Self.button(off)) { action(off) }
        }
        SummaryRow(time: time, enabled: summaryTimeEnabled(switchOn: teller.switchOn, permission: teller.permission))
    }

    /// words is the row of a macOS state with a problem. The words of a
    /// denial are the mockup's; those of a question that macOS never asked
    /// are the builder's.
    static func words(_ off: NotificationsOff) -> String {
        switch off {
        case .turnOn: "macOS does not show Flare's notifications"
        case .allow: "macOS has not asked you about Flare's notifications"
        }
    }

    /// button says where the button goes (proposal 5.8): System Settings for
    /// a denial. "Allow" goes nowhere: it shows the macOS dialog, so it keeps
    /// the word of the popover line.
    static func button(_ off: NotificationsOff) -> String {
        switch off {
        case .turnOn: "Open System Settings\u{2026}"
        case .allow: off.button
        }
    }

    /// binding saves the switch through the teller, which the gate and the
    /// popover line read. Turning it on reads the permission again, so the
    /// macOS row is true at once, and shows the macOS dialog when macOS has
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
        Toggle(isOn: isOn) {
            Text("Start Flare at login")
            if let message = login.message {
                FormSubtitle(message)
            }
        }
        if login.state == .needsApproval {
            ProblemRow(words: "macOS needs your approval in Login Items", button: "Open Login Items") {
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
/// count, in both states.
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
        Picker("Appearance", selection: binding) {
            ForEach(AppearanceChoice.allCases, id: \.self) { choice in
                Text(choice.title).tag(choice)
            }
        }
        .pickerStyle(.segmented)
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
