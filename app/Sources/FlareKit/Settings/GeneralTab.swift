import SwiftUI

// The General tab of the Settings window (app stages 3 and 4 plan, Task 14;
// rulings R193 and R194): the time of the daily summary, and whether Flare
// may show its notifications, with the button of the popover line (Task 10,
// ruling R198), and start at login (Task 15, ruling R197).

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

    /// The time that the picker shows. It is read from the store once, when
    /// the tab is made; only this tab writes the time.
    @State private var time: SummaryTime

    /// Makes the tab. The summary time is read from and saved to `store`,
    /// and each change calls `timeChanged`, so the running summary loop reads
    /// it at once. `login` is the start at login setting. `teller` gives
    /// the notification state, and its button calls `notificationsButton` as
    /// the popover's line does.
    init(
        store: any ChoiceStore, teller: Teller?, login: LoginModel,
        notificationsButton: @escaping (NotificationsOff) -> Void, timeChanged: @escaping () -> Void,
        scanOnChange: @escaping (Bool) -> Void = { _ in }
    ) {
        self.store = store
        self.teller = teller
        self.login = login
        self.notificationsButton = notificationsButton
        self.timeChanged = timeChanged
        self.scanOnChange = scanOnChange
        _time = State(initialValue: SummaryTime.load(from: store))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center, spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Daily summary at")
                        .font(Theme.font(13, .medium))
                        .foregroundStyle(Theme.text)
                    Text("Flare tells you then what is new.")
                        .font(Theme.font(12))
                        .foregroundStyle(Theme.muted)
                }
                Spacer(minLength: 0)
                // The native picker follows the Mac's choice of a 12 or 24
                // hour clock, and takes typed digits and the arrow keys, so
                // any minute is quick to set (ruling R194). It shows and sets
                // the time in GMT, as the picker date is made (see
                // SummaryTime.pickerDate), so no time zone or daylight saving
                // change can move the hour that the person sees.
                DatePicker("Daily summary at", selection: pickerTime, displayedComponents: .hourAndMinute)
                    .labelsHidden()
                    .datePickerStyle(.stepperField)
                    .environment(\.timeZone, SummaryTime.pickerCalendar.timeZone)
                    .environment(\.calendar, SummaryTime.pickerCalendar)
            }
            .padding(.horizontal, 16)
            .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
            LoginRow(login: login)
            ScanOnChangeRow(store: store, changed: scanOnChange)
            if let teller {
                NotificationsState(teller: teller, action: notificationsButton)
            }
        }
        .padding(.vertical, 8)
        .frame(width: settingsWidth, alignment: .topLeading)
        .background(Theme.surface)
        .foregroundStyle(Theme.text)
        // The person can change login items in System Settings, so the
        // toggle reads the system each time the tab shows (ruling R197).
        .onAppear { login.refresh() }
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

/// NotificationsState says whether Flare may show its notifications. When
/// it may not, it is the line of the popover with its button (ruling R198);
/// when it may, it says so, because the Settings window is where the person
/// looks for the state, and an empty place would say nothing (ruling R239).
struct NotificationsState: View {
    @ObservedObject var teller: Teller
    let action: (NotificationsOff) -> Void

    var body: some View {
        if NotificationsOff(teller.permission) == nil {
            HStack(alignment: .center, spacing: 10) {
                Image(systemName: "bell")
                    .font(.system(size: 11))
                    .foregroundStyle(Theme.quiet)
                Text("Notifications are on.")
                    .font(Theme.font(12))
                    .foregroundStyle(Theme.soft)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .overlay(alignment: .top) { Rule() }
        } else {
            NotificationsOffLine(teller: teller, action: action)
        }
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
                    .font(Theme.font(13, .medium))
                    .foregroundStyle(Theme.text)
                Text(sentence)
                    .font(Theme.font(12))
                    .foregroundStyle(login.message == nil && login.state != .needsApproval ? Theme.muted : Theme.soft)
                    .fixedSize(horizontal: false, vertical: true)
                if login.state == .needsApproval {
                    Button { login.openSystemSettings() } label: {
                        Text("Open Login Items")
                            .font(Theme.font(12, .medium))
                            .foregroundStyle(Theme.soft)
                            .padding(.horizontal, 10)
                            .frame(minHeight: 28)
                            .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.softFill))
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .fixedSize()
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
                    .font(Theme.font(13, .medium))
                    .foregroundStyle(Theme.text)
                Text(
                    on
                        ? "Flare scans when the feed has new data, or when an app, a repo or Docker changes."
                        : "Flare scans once a day and when you press Scan now."
                )
                .font(Theme.font(12))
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
