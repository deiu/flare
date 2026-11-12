import Foundation

// The Teller decides when a run may record its notifications as sent, and
// shows the banner of a scan that recorded (app stages 3 and 4 plan, Task 5;
// rulings R180, R187 and R188). The spec's anti-goal rules it: the app must
// never record a notification as sent that the person did not see. Flare's
// own switch "Notifications" (R669) joins the permission here, in the one
// gate, so no caller can forget it.

/// Teller reads the notification permission for each run that may record,
/// and posts the banner of each scan that recorded. It never sees the output
/// of `flare-engine last`: that banner was shown when its scan ran (ruling
/// R188), so it takes only the result of a scan that this app ran.
@MainActor
public final class Teller: ObservableObject {
    /// The permission as macOS said it at the last read. The main view shows
    /// "Notifications are off" from it (Task 10) while the switch is on
    /// (R669). A read that timed out does not change it, because macOS
    /// said nothing then.
    @Published public private(set) var permission: NotifyPermission

    /// switchOn is Flare's own switch "Notifications" of the General tab
    /// (R669). Off acts as a macOS "no": the gate gives false, so no scan
    /// records and no summary or alert runs, and the popover line does not
    /// show, because the person chose the quiet.
    @Published public private(set) var switchOn: Bool

    /// permissionLimit is how long the gate waits for macOS to say the
    /// permission (ruling R210). The scheduler waits for the gate before
    /// every scan, and the daily summary waits for both, so a read that never
    /// ends would stop every scan.
    nonisolated public static let permissionLimit: Duration = .seconds(10)

    private let notifier: (any Notifying)?
    /// Where the switch is kept; nil keeps it in memory only, for tests and
    /// previews, so they never read the app's defaults.
    private let store: (any ChoiceStore)?
    // The clock is kept as its sleep only, as in Scheduler, so the class
    // needs no generic parameter for the clock type.
    private let sleep: @Sendable (Duration) async throws -> Void
    private let limit: Duration

    /// Makes a teller for `notifier`; nil is a build without an app bundle,
    /// which can never show a notification, so its runs never record. The
    /// switch is read from and saved to `store`; nil reads as on. The
    /// `clock` times the wait for the permission (`limit`).
    public init(
        notifier: (any Notifying)?, store: (any ChoiceStore)? = nil,
        clock: some Clock<Duration> = ContinuousClock(), limit: Duration = Teller.permissionLimit
    ) {
        self.notifier = notifier
        self.store = store
        switchOn = store.map(NotificationSetting.isOn(in:)) ?? true
        self.sleep = { try await clock.sleep(for: $0) }
        self.limit = limit
        // Without a notifier nothing can show, which is what "off" means to
        // the person; with one, macOS has not said anything yet.
        permission = notifier == nil ? .denied : .notAsked
    }

    /// start reads the permission at launch and asks the person once, when
    /// macOS has not asked yet. The app does not wait for it before the first
    /// scan: that scan reads the gate as it stands and may record no
    /// notification (it keeps its state, R670). With the switch off it does
    /// not ask: a macOS dialog would contradict the person's choice (R669). turnOn calls it too when the person turns the
    /// switch on; the switch is read after the read of the permission, so a
    /// person who turns it off again during that read gets no dialog.
    public func start() async {
        guard let notifier, let now = await readPermission(notifier) else { return }
        keep(now)
        if now == .notAsked && switchOn {
            keep(await notifier.askPermission())
        }
    }

    /// turnOn turns the switch on and shows the macOS dialog when macOS has
    /// never asked (owner, 2026-11-12): the person who turns notifications
    /// on wants them, so a second press on "Allow" would be one step too
    /// many. When macOS already said yes or no, it only reads the state
    /// again, because macOS shows its dialog once only.
    public func turnOn() async {
        setSwitch(true)
        await start()
    }

    /// askPermission asks the person (the "Allow" button of Task 10) and
    /// keeps the answer.
    public func askPermission() async {
        guard let notifier else { return }
        keep(await notifier.askPermission())
    }

    /// refreshPermission reads the permission again and keeps it, and never
    /// asks. The person can change it in System Settings while Flare runs,
    /// and a scan can be a day away (R593), so the app calls this when
    /// it becomes active or one of its windows (the popover) becomes key.
    /// Then the line "Notifications are off" is true when the person looks
    /// (Task 10). It never asks, because it runs each time the popover
    /// opens. A read with no answer within `limit` keeps the known
    /// permission (ruling R210).
    public func refreshPermission() async {
        guard let notifier, let now = await readPermission(notifier) else { return }
        keep(now)
    }

    /// setSwitch saves Flare's own switch and tells the observers, so the
    /// popover line follows at once. A set to the same value does nothing,
    /// so a redraw never tells the observers. It never asks macOS itself;
    /// turnOn does, when macOS has never asked.
    /// The due findings that no scan recorded while it was off alert at the
    /// next scan that records, as after a change in System Settings.
    public func setSwitch(_ on: Bool) {
        guard on != switchOn else { return }
        switchOn = on
        if let store {
            NotificationSetting.set(on, in: store)
        }
    }

    /// keep sets the permission only when it changed. A published value
    /// tells its observers at each set, also with the same value, and the
    /// permission is read before each scan, for the summary and each time a
    /// window of Flare becomes key; the popover redraws only on a change.
    private func keep(_ now: NotifyPermission) {
        if permission != now {
            permission = now
        }
    }

    /// mayRecord is the gate of every run that records: true only when
    /// Flare's own switch is on (R669) and macOS says now that Flare may show
    /// its notifications (ruling R180). The answer is never kept, because the
    /// person can turn notifications off at any time. When macOS does not
    /// answer within `limit`, the run records nothing that tells (ruling
    /// R210): such a scan loses no alert, and the next one asks again. A scan
    /// that may not record still keeps its state (`--keep-state`, R670).
    public func mayRecord() async -> Bool {
        guard switchOn, let notifier, let now = await readPermission(notifier) else { return false }
        keep(now)
        // The read can take up to `limit`, and the person can turn the
        // switch off in that time.
        return now == .allowed && switchOn
    }

    /// scanFinished shows the banner of a scan that recorded. It gives false
    /// when the person may have missed a notification that the engine
    /// recorded as sent: the post failed (ruling R187), the permission was
    /// gone when the banner was ready (ruling R212), or the scan recorded
    /// and gave no output that the app can read, so there is nothing to post
    /// (ruling R209). The caller then sets the footer error. A scan that
    /// records no notification never posts, even with a banner in its output: the engine did not record
    /// that banner, so the next recording scan gives it again.
    public func scanFinished(_ result: ScanResult, recorded: Bool) async -> Bool {
        guard recorded else { return true }
        switch result {
        case .output(let output):
            guard let content = scanNotification(output) else { return true }
            // The gate read the permission before the scan, which can take
            // minutes. A person who turned banners off since then would get
            // the alert only in the Notification Center list, which is not a
            // notification that the person saw (ruling R212). The read has
            // the limit of the gate; no answer counts as not allowed. A switch
            // that the person turned off while the scan ran posts nothing
            // too, and the footer then says what may be missed (R669).
            guard await mayRecord() else { return false }
            return await post(content)
        case .locked:
            // Another engine process held the lock, so this scan recorded
            // nothing (ruling R203).
            return true
        case .failed, .needsUpdate:
            // The engine usually records nothing when a scan fails: its
            // errors before the alert step end the scan, and the errors after
            // it become error lines of an output. But an output that the app
            // cannot read, or a scan stopped late, can have recorded alerts
            // (ruling R203). The app cannot know, so the footer says that a
            // notification may be missed (ruling R209).
            return false
        }
    }

    /// post shows one notification and gives false when macOS refused it or
    /// the app has no notifier. The daily summary and the blind alert use it
    /// too.
    public func post(_ content: NotificationContent) async -> Bool {
        guard let notifier else { return false }
        do {
            try await notifier.post(content)
            return true
        } catch {
            return false
        }
    }

    /// readPermission gives what macOS says, or nil when it says nothing
    /// within `limit`. The read and the timer race in two tasks. A task group
    /// would wait for both children, and the read of the real center does
    /// not stop when it is cancelled, so the wait would have no limit.
    private func readPermission(_ notifier: any Notifying) async -> NotifyPermission? {
        let first = FirstAnswer()
        // A read that never ends stays suspended; it holds only the
        // notifier, which lives as long as the app.
        Task { @MainActor in first.give(await notifier.permission()) }
        let timer = Task { @MainActor [sleep, limit] in
            // A cancelled timer ends its sleep early; the answer is then
            // already given, so its nil is dropped.
            try? await sleep(limit)
            first.give(nil)
        }
        let answer = await first.wait()
        timer.cancel()
        return answer
    }
}

/// FirstAnswer keeps the first answer that it is given and drops the others,
/// so the read of the permission and its timer can race.
@MainActor
private final class FirstAnswer {
    private var given = false
    private var answer: NotifyPermission?
    private var waiter: CheckedContinuation<NotifyPermission?, Never>?

    func give(_ value: NotifyPermission?) {
        guard !given else { return }
        given = true
        answer = value
        waiter?.resume(returning: value)
        waiter = nil
    }

    func wait() async -> NotifyPermission? {
        if given { return answer }
        return await withCheckedContinuation { waiter = $0 }
    }
}
