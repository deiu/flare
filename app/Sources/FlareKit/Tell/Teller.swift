import Foundation

// The Teller decides when a run may record its notifications as sent, and
// shows the banner of a scan that recorded (app stages 3 and 4 plan, Task 5;
// rulings R180, R187 and R188). The spec's anti-goal rules it: the app must
// never record a notification as sent that the person did not see. Flare's
// own switch "Notifications" (R669) and the state of the display (R735) join
// the permission here, in the one gate, so no caller can forget them.

/// Teller reads the notification permission for each run that may record,
/// and posts the banner of each scan that recorded. It never sees the output
/// of `flare-engine last`: that banner was shown when its scan ran (ruling
/// R188), so it takes only the result of a scan that this app ran.
@MainActor
public final class Teller: ObservableObject {
    /// The permission as macOS said it at the last read. The status zone of
    /// the panel shows "Notifications are off" from it (Task 10) while the switch is on
    /// (R669). A read that timed out does not change it, because macOS
    /// said nothing then.
    @Published public private(set) var permission: NotifyPermission

    /// The style of the notifications as macOS said it at the same read as
    /// `permission` (R790). `unknown` until the first read.
    @Published public private(set) var style: NotifyStyle = .unknown

    /// switchOn is Flare's own switch "Notifications" of the General tab
    /// (R669). Off acts as a macOS "no": the gate gives false, so no scan
    /// records and no summary or alert runs, and the line of the panel does
    /// not show, because the person chose the quiet.
    @Published public private(set) var switchOn: Bool

    /// permissionLimit is how long the gate waits for macOS to say the
    /// permission (ruling R210). The scheduler waits for the gate before
    /// every scan, and the daily summary waits for both, so a read that never
    /// ends would stop every scan.
    nonisolated public static let permissionLimit: Duration = .seconds(10)

    /// heldForDisplay is true when the gate said no only because the
    /// display slept, since the app last took it (R735). The app takes it
    /// when the display wakes, and then runs the scan and the summary that
    /// the display held back.
    public private(set) var heldForDisplay = false

    /// heldPosts are the notifications that the engine recorded and that
    /// were ready while the display slept, in the order they were held
    /// (R735). The engine's record cannot be taken back, so they wait for
    /// the display wake (`releaseHeld`). A newer one with the same ID takes
    /// the place of the older one, so a repeat is not posted twice.
    public private(set) var heldPosts: [NotificationContent] = []

    private let notifier: (any Notifying)?
    /// The displays of the Mac; nil counts as awake, for the tests and the
    /// previews, so they never read the real displays.
    private let display: (any DisplayState)?
    /// Where the switch is kept; nil keeps it in memory only, for tests and
    /// previews, so they never read the app's defaults.
    private let store: (any ChoiceStore)?
    // The clock is kept as its sleep only, as in Scheduler, so the class
    // needs no generic parameter for the clock type.
    private let sleep: @Sendable (Duration) async throws -> Void
    private let limit: Duration

    /// Makes a teller for `notifier`; nil is a build without an app bundle,
    /// which can never show a notification, so its runs never record. The
    /// switch is read from and saved to `store`; nil reads as on. The gate
    /// reads `display`; nil counts as awake. The `clock` times the wait for
    /// the permission (`limit`).
    public init(
        notifier: (any Notifying)?, store: (any ChoiceStore)? = nil, display: (any DisplayState)? = nil,
        clock: some Clock<Duration> = ContinuousClock(), limit: Duration = Teller.permissionLimit
    ) {
        self.notifier = notifier
        self.store = store
        self.display = display
        switchOn = store.map(NotificationSetting.isOn(in:)) ?? true
        self.sleep = { try await clock.sleep(for: $0) }
        self.limit = limit
        // Without a notifier nothing can show, which is what "off" means to
        // the person; with one, macOS has not said anything yet.
        permission = notifier == nil ? .denied : .notAsked
    }

    /// start reads the permission and asks the person once, when macOS has
    /// not asked yet. The Notifications page of the welcome window calls it;
    /// a launch only reads the permission (welcome design, section 4). With
    /// the switch off it does not ask: a macOS dialog would contradict the
    /// person's choice (R669). turnOn calls it too when the person turns the
    /// switch on; the switch is read after the read of the permission, so a
    /// person who turns it off again during that read gets no dialog.
    public func start() async {
        guard let notifier, let reading = await readPermission(notifier) else { return }
        let now = reading.permission
        keep(reading)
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
    /// it becomes active or one of its windows (the panel) becomes key.
    /// Then the line "Notifications are off" is true when the person looks
    /// (Task 10). It never asks, because it runs each time the panel
    /// opens. A read with no answer within `limit` keeps the known
    /// permission (ruling R210).
    public func refreshPermission() async {
        guard let notifier, let reading = await readPermission(notifier) else { return }
        keep(reading)
    }

    /// setSwitch saves Flare's own switch and tells the observers, so the
    /// line of the panel follows at once. A set to the same value does nothing,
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
    /// window of Flare becomes key; the panel redraws only on a change.
    private func keep(_ now: NotifyPermission) {
        if permission != now {
            permission = now
        }
    }

    private func keep(_ reading: NotifyReading) {
        keep(reading.permission)
        if style != reading.style {
            style = reading.style
        }
    }

    /// mayRecord is the gate of every run that records: true only when
    /// Flare's own switch is on (R669), macOS says now that Flare may show
    /// its notifications (ruling R180) and a display is awake (R735). The
    /// answer is never kept, because the person can turn notifications off
    /// at any time. When macOS does not answer within `limit`, the run
    /// records nothing that tells (ruling R210): such a scan loses no alert,
    /// and the next one asks again. A scan that may not record still keeps
    /// its state (`--keep-state`, R670). Each read also settles the held
    /// posts (`settleHeld`), so the next scan posts what a display wake left.
    public func mayRecord() async -> Bool {
        let answer = await gate()
        await settleHeld(answer)
        return answer == .open
    }

    /// mayRecordScan is `mayRecord` for the scheduler's scans. An open gate
    /// also clears the display hold (R735): this scan records what the held
    /// one would have told, so a catch up scan at the display wake would only
    /// repeat it. The summary and the blind alert read `mayRecord`, which
    /// keeps the hold, because they record no alert of a scan.
    public func mayRecordScan() async -> Bool {
        let open = await mayRecord()
        if open { heldForDisplay = false }
        return open
    }

    /// GateAnswer is the answer of the one gate. `displayAsleep` is a "no"
    /// whose only cause is a sleeping display, and `noAnswer` is a read of
    /// the permission that got no answer within `limit` (ruling R210). A
    /// poster can wait out both. `closed` is a "no" of the switch or of
    /// macOS.
    private enum GateAnswer {
        case open, displayAsleep, noAnswer, closed
    }

    /// gate is the one gate behind `mayRecord`, `tell` and `releaseHeld`.
    private func gate() async -> GateAnswer {
        guard switchOn, let notifier else { return .closed }
        guard let reading = await readPermission(notifier) else {
            // macOS said nothing, so the run records nothing (R210). In a
            // maintenance wake the notification center can be slow too, and
            // the run must still count as held, so the display wake catches
            // up.
            if !(display?.isAwake ?? true) { heldForDisplay = true }
            return .noAnswer
        }
        keep(reading)
        let now = reading.permission
        // The read can take up to `limit`, and the person can turn the
        // switch off in that time.
        guard now == .allowed && switchOn else { return .closed }
        // macOS puts a notification only in the Notification Center list
        // while the display sleeps, as in a maintenance wake. The display is
        // read after the permission, because the read can take up to
        // `limit`. The permission stays as macOS said it, so the panel
        // does not say "Notifications are off" because the display slept.
        guard display?.isAwake ?? true else {
            heldForDisplay = true
            return .displayAsleep
        }
        return .open
    }

    /// TellResult is what became of a notification that the engine has
    /// recorded as sent.
    public enum TellResult: Sendable, Equatable {
        /// macOS took the post.
        case told
        /// The display slept, so the post waits for an open gate (R735). It
        /// counts as told: the person gets it when the display wakes.
        case held
        /// The person may have missed it: the post failed (R187), the switch
        /// or the permission said no (R212, R669), or macOS did not answer
        /// (R210).
        case missed
    }

    /// tell posts a notification that the engine has recorded, right after
    /// a new read of the gate (ruling R212). The run can take minutes, and in
    /// that time the person can turn notifications off, and the display can
    /// go to sleep. A display that sleeps is the one "no" that keeps the
    /// notification: it waits in `heldPosts` for an open gate (R735). The
    /// scan banner and the daily summary use it, so no poster of a recorded
    /// notification can forget the gate or the hold.
    public func tell(_ content: NotificationContent) async -> TellResult {
        let answer = await gate()
        switch answer {
        case .open:
            // The ID of the summary (`summary`) and of a banner of one alert
            // (`alert.<vuln ID>`) is stable, so a held copy with this ID is
            // older and must not post after it. A banner of several alerts
            // has the ID of its own scan (`alerts.<generated time>`), so it
            // never meets a held copy.
            heldPosts.removeAll { $0.id == content.id }
            await settleHeld(answer)
            return await post(content) ? .told : .missed
        case .displayAsleep:
            heldPosts.removeAll { $0.id == content.id }
            heldPosts.append(content)
            return .held
        case .noAnswer, .closed:
            await settleHeld(answer)
            return .missed
        }
    }

    /// withdraw removes the notification with `id`, because it is no longer
    /// true: the update that it names is installed (R791). A held copy goes
    /// too, or it would post at the display wake. It reads no gate: a
    /// removal shows nothing, so the switch, the permission and the display
    /// do not matter.
    public func withdraw(_ id: String) {
        heldPosts.removeAll { $0.id == id }
        notifier?.remove(id: id)
    }

    /// onHeldMissed is called when a held post may be missed: macOS refused
    /// it, or the switch or the permission said no before it could post. The
    /// engine recorded it, so the app says so in the footer (R187, R735).
    public var onHeldMissed: @MainActor () -> Void = {}

    /// releaseHeld reads the gate at the display wake, so the held posts go
    /// out at once (R735). They need no network, so they do not wait for the
    /// quiet time of the catch up scan.
    public func releaseHeld() async {
        guard !heldPosts.isEmpty else { return }
        await settleHeld(await gate())
    }

    /// settleHeld does what an answer of the gate means for the held posts.
    /// An open gate posts them, in the order they were held. A display that
    /// still sleeps, or macOS with no answer, keeps them for the next read.
    /// A switch that is off or a permission that is gone drops them. When
    /// one may be missed, `onHeldMissed` sets the footer, and the display
    /// hold is cleared: the catch up scan of the display wake would give an
    /// output that clears that footer at once, and the alerts that it would
    /// give come at the next scan that records.
    private func settleHeld(_ answer: GateAnswer) async {
        guard !heldPosts.isEmpty else { return }
        switch answer {
        case .displayAsleep, .noAnswer:
            return
        case .closed:
            heldPosts = []
            heldForDisplay = false
            onHeldMissed()
        case .open:
            // One at a time from the list, so a `tell` that comes while a
            // post waits still finds the ones not yet posted and drops an
            // older copy of its own content.
            var allTold = true
            while !heldPosts.isEmpty {
                let content = heldPosts.removeFirst()
                if !(await post(content)) { allTold = false }
            }
            if !allTold {
                heldForDisplay = false
                onHeldMissed()
            }
        }
    }

    /// takeDisplayHold gives whether a run was held back because the
    /// display slept, and clears it, so one display wake catches up once.
    public func takeDisplayHold() -> Bool {
        defer { heldForDisplay = false }
        return heldForDisplay
    }

    /// scanFinished shows the banner of a scan that recorded. It gives false
    /// when the person may have missed a notification that the engine
    /// recorded as sent: the post failed (ruling R187), the permission was
    /// gone when the banner was ready (ruling R212), or the scan recorded
    /// and gave no output that the app can read, so there is nothing to post
    /// (ruling R209). The caller then sets the footer error. A banner that
    /// was ready while the display slept waits for the display wake and
    /// counts as told (R735). A scan that records no notification never
    /// posts, even with a banner in its output: the engine did not record
    /// that banner, so the next recording scan gives it again.
    public func scanFinished(_ result: ScanResult, recorded: Bool) async -> Bool {
        guard recorded else { return true }
        switch result {
        case .output(let output):
            guard let content = scanNotification(output) else { return true }
            // The gate read the permission before the scan, which can take
            // minutes. A person who turned banners off since then would get
            // the alert only in the Notification Center list, which is not a
            // notification that the person saw (ruling R212). A display that
            // went to sleep holds the banner until it wakes (R735). The read
            // has the limit of the gate; no answer counts as not allowed. A
            // switch that the person turned off while the scan ran posts
            // nothing too, and the footer then says what may be missed
            // (R669).
            return await tell(content) != .missed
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
    /// the app has no notifier. It reads no gate: `tell` and the held posts
    /// read it first, and the blind alert reads `mayRecord` first.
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
    private func readPermission(_ notifier: any Notifying) async -> NotifyReading? {
        let first = FirstAnswer()
        // A read that never ends stays suspended; it holds only the
        // notifier, which lives as long as the app.
        Task { @MainActor in first.give(await notifier.reading()) }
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
    private var answer: NotifyReading?
    private var waiter: CheckedContinuation<NotifyReading?, Never>?

    func give(_ value: NotifyReading?) {
        guard !given else { return }
        given = true
        answer = value
        waiter?.resume(returning: value)
        waiter = nil
    }

    func wait() async -> NotifyReading? {
        if given { return answer }
        return await withCheckedContinuation { waiter = $0 }
    }
}
