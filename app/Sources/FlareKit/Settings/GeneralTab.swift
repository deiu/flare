import SwiftUI

// The General tab of the Settings window (app stages 3 and 4 plan, Task 14;
// rulings R193 and R194): Flare's own switch "Notifications" with the macOS
// state and the button of the popover line (Task 10, rulings R198 and R669),
// the time of the daily summary, start at login (Task 15, ruling R197) and
// the switch "Scan when something changes" (R598) and the setting
// "Appearance" (R706).

/// settingsWidth is the width of the Settings window's content in points.
public let settingsWidth: CGFloat = 480

/// settingsMaxHeight is the most height that a tab of the Settings window
/// takes, in points (R738). Each tab is as tall as its content up to this
/// cap (SettingsTabFrame), so the window fits each tab as a native settings
/// window does, and a taller content scrolls inside the cap. It is the
/// height that the content of Agent Access and Sources needs, and with the
/// toolbar the window still fits the 800 point high screen of a 13 inch
/// Mac.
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
        SettingsTabFrame {
            // The switch comes first, because the summary below it depends
            // on it (R669).
            if let teller {
                NotificationsRow(teller: teller, action: notificationsButton)
            } else {
                SummaryRow(time: pickerTime, switchOn: true, ruleOnTop: false)
            }
            // The rows are shorter than the cap in every state (R738), and
            // theGeneralTabRenders checks it. They still scroll below the
            // first row: the login row adds the button "Open Login Items"
            // when the read of the login state in onAppear finds an approval
            // that macOS waits for, and a window that does not follow the
            // tab must not cut the last row (R296).
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if let teller {
                        FollowingSummaryRow(teller: teller, time: pickerTime)
                    }
                    LoginRow(login: login)
                    ScanOnChangeRow(store: store, changed: scanOnChange)
                    AppearanceRow(store: store, changed: appearanceChanged)
                }
            }
            .settingsScroll()
        }
        .background(Theme.surface)
        .foregroundStyle(Theme.text)
        // The person can change login items in System Settings, so the
        // toggle reads the system each time the tab shows (ruling R197).
        // The same holds for the notification permission, so the macOS line
        // of the switch row is true when the person looks (R669). The read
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
    /// False for the first row of the tab, which has no rule above it.
    let ruleOnTop: Bool

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text("Daily summary at")
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(switchOn ? Theme.text : Theme.muted)
                Text(line)
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.muted)
            }
            Spacer(minLength: 0)
            // The native picker follows the Mac's choice of a 12 or 24
            // hour clock, and takes typed digits and the arrow keys, so
            // any minute is quick to set (ruling R194). It shows and sets
            // the time in GMT, as the picker date is made (see
            // SummaryTime.pickerDate), so no time zone or daylight saving
            // change can move the hour that the person sees.
            DatePicker("Daily summary at", selection: time, displayedComponents: .hourAndMinute)
                .labelsHidden()
                .datePickerStyle(.stepperField)
                .environment(\.timeZone, SummaryTime.pickerCalendar.timeZone)
                .environment(\.calendar, SummaryTime.pickerCalendar)
                .disabled(!switchOn)
        }
        .padding(.horizontal, 16)
        .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
        .overlay(alignment: .top) {
            if ruleOnTop { Rule() }
        }
    }

    /// line is the help line: what the summary does, or what keeps it from
    /// showing.
    private var line: String {
        if !switchOn { return "Turn on notifications to get the summary." }
        if !macOSAllows { return "Turn on notifications in macOS to get the summary." }
        return "Flare tells you then what is new."
    }
}

/// FollowingSummaryRow is the summary row that follows the switch of
/// `teller`, so the picker turns off and on with it.
struct FollowingSummaryRow: View {
    @ObservedObject var teller: Teller
    let time: Binding<Date>

    var body: some View {
        SummaryRow(
            time: time, switchOn: teller.switchOn, macOSAllows: teller.permission == .allowed, ruleOnTop: true)
    }
}

/// NotificationsRow is Flare's own switch "Notifications" (R669), with the
/// macOS state under it while the switch is on: a quiet line when macOS
/// shows Flare's notifications, and else a line in the warning color with
/// the button of the popover line (R198). It replaces the separate state
/// row of R239, which would say the same thing twice.
///
/// The macOS line comes and goes with the switch and the permission, so the
/// row holds hidden copies of its tallest states and keeps one height in
/// every state: the rows under it stay in one place when the person turns
/// the switch on or off, and the tab and the window keep one height. The
/// spare height is under the visible row.
struct NotificationsRow: View {
    @ObservedObject var teller: Teller
    /// Called with the line that the person saw, so a permission that
    /// changes between the drawing and the click cannot change the action.
    let action: (NotificationsOff) -> Void

    var body: some View {
        // The row is pinned to the top and the spare height is under it, so
        // the switch stays in one place in every state and a second click
        // does not miss it.
        ZStack(alignment: .topLeading) {
            // The copies are laid out only to be measured: they are never
            // drawn, hit or read by VoiceOver, and disabled, so the Tab key
            // never stops on their switches and buttons.
            Group {
                content(on: true, line: .needed(.turnOn), isOn: .constant(true))
                content(on: true, line: .needed(.allow), isOn: .constant(true))
                content(on: false, line: nil, isOn: .constant(false))
            }
            .hidden()
            .disabled(true)
            .accessibilityHidden(true)
            content(
                on: teller.switchOn,
                line: MacNotificationsLine(switchOn: teller.switchOn, permission: teller.permission),
                isOn: binding)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
    }

    private func content(on: Bool, line: MacNotificationsLine?, isOn: Binding<Bool>) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center, spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Notifications")
                        .font(Theme.text(.bodyMedium))
                        .foregroundStyle(Theme.text)
                    Text(
                        on
                            ? "Flare tells you about urgent flaws, sends the daily summary and tells you when scans stop."
                            : "Flare sends no notifications. The menu bar icon and the list still show every flaw."
                    )
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
                Toggle("Notifications", isOn: isOn)
                    .labelsHidden()
                    .toggleStyle(.switch)
            }
            if let line {
                macLine(line)
            }
        }
    }

    private func macLine(_ line: MacNotificationsLine) -> some View {
        let color = line == .allowed ? Theme.quiet : Theme.apricot
        return HStack(alignment: .center, spacing: 8) {
            Image(systemName: line == .allowed ? "bell" : "bell.slash")
                .font(.system(size: 11))
                .foregroundStyle(color)
            Text(line.sentence)
                .font(Theme.text(.caption))
                .foregroundStyle(color)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            if case .needed(let off) = line {
                Button { action(off) } label: {
                    Text(off.button)
                        .font(Theme.text(.smallMedium))
                        .foregroundStyle(Theme.soft)
                        .padding(.horizontal, 10)
                        .frame(minHeight: 28)
                        .hoverFill(.neutral, radius: 7)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .fixedSize()
                .help(off.help)
            }
        }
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

/// LoginRow is the start at login toggle, with the line of a state that
/// needs one (ruling R197): the approval that macOS waits for, with a button
/// to Login Items, or a change that failed (ruling R245). The switch is
/// never disabled, because macOS cannot say before a register whether it
/// will work.
struct LoginRow: View {
    @ObservedObject var login: LoginModel

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text("Start at login")
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                Text(sentence)
                    .font(Theme.text(.caption))
                    .foregroundStyle(login.message == nil && login.state != .needsApproval ? Theme.muted : Theme.soft)
                    .fixedSize(horizontal: false, vertical: true)
                if login.state == .needsApproval {
                    Button { login.openSystemSettings() } label: {
                        Text("Open Login Items")
                            .font(Theme.text(.smallMedium))
                            .foregroundStyle(Theme.soft)
                            .padding(.horizontal, 10)
                            .frame(minHeight: 28)
                            .hoverFill(.neutral, radius: 7)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .fixedSize()
                    .help("Open Login Items in System Settings")
                    .padding(.top, 6)
                }
            }
            Spacer(minLength: 0)
            Toggle("Start at login", isOn: isOn)
                .labelsHidden()
                .toggleStyle(.switch)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
    }

    /// sentence is the line under the title. A failed change comes first,
    /// because the state line under it would not say why nothing changed.
    private var sentence: String {
        if let message = login.message {
            return message
        }
        switch login.state {
        case .needsApproval: return "macOS needs your approval in Login Items."
        case .on: return "Flare starts when you log in to this Mac."
        case .off: return "Flare does not start when you log in."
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
/// `changed` tells the running event watch.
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
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text("Scan when something changes")
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                Text(
                    on
                        ? "Flare scans when the feed has new data, or when an app, a repo or Docker changes."
                        : "Flare scans once a day and when you press Scan now."
                )
                .font(Theme.text(.caption))
                .foregroundStyle(Theme.muted)
                .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
            Toggle("Scan when something changes", isOn: binding)
                .labelsHidden()
                .toggleStyle(.switch)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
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
/// and `changed` applies it to the app at once. It is the last row, so the
/// rows above keep their places (builder); Task 7 moves it into the grouped
/// form of the tab.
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
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text("Appearance")
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                Text(line)
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
            Picker("Appearance", selection: binding) {
                ForEach(AppearanceChoice.allCases, id: \.self) { choice in
                    Text(choice.title).tag(choice)
                }
            }
            .labelsHidden()
            .pickerStyle(.segmented)
            .fixedSize()
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
    }

    /// line says what the choice does (builder words).
    private var line: String {
        switch choice {
        case .system: "Flare follows the appearance of macOS."
        case .light: "Flare is always light."
        case .dark: "Flare is always dark."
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
