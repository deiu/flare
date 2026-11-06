import Combine
import FlareKit
import SwiftUI

/// FlareApp is the menu bar app (app stages design, section 4, stage 1): the
/// arc flare icon and the popover of board D, read only.
@main
struct FlareApp: App {
    // The model is made when the app starts, not when the popover first
    // opens: a MenuBarExtra makes its content view only on the first click,
    // and the first scan must run at launch.
    @StateObject private var model = AppModel()

    var body: some Scene {
        MenuBarExtra {
            // The header says "Checked 2 min ago", and turns it warm when a
            // regular scan was missed; the timeline redraws it each minute
            // while the popover is open.
            TimelineView(.periodic(from: .now, by: 60)) { context in
                PopoverView(
                    presenter: model.presenter, now: context.date, scanNow: model.scanNow, notice: model.notice,
                    chooser: model.chooser)
            }
        } label: {
            Image(nsImage: MenuIcon.templateImage(model.presenter.screen.icon))
                .accessibilityLabel("Flare")
        }
        .menuBarExtraStyle(.window)
    }
}

/// AppModel owns the presenter and the scheduler for the life of the app.
@MainActor
final class AppModel: ObservableObject {
    let presenter = Presenter()
    /// The editor list of a repo reads the real Mac (Launch Services) and
    /// keeps the choices of the person in the app's UserDefaults (repo fix
    /// plan design, section 4.5).
    let chooser = EditorChooser(environment: MacEditorEnvironment(), store: DefaultsChoiceStore())
    /// The sentence that the popover shows in place of the lists when no
    /// scan can run; nil when the engine is in the bundle.
    let notice: String?
    private let scheduler: FlareKit.Scheduler?

    init() {
        // scripts/build-app.sh puts the engine next to the app binary in
        // Contents/MacOS. A `swift run` build has no bundle and no engine.
        guard let engine = Bundle.main.url(forAuxiliaryExecutable: "flare-engine") else {
            notice = "The engine is missing from the app bundle"
            scheduler = nil
            return
        }
        notice = nil
        let runner = EngineRunner(executable: engine)
        let scheduler = FlareKit.Scheduler(runner: runner, clock: ContinuousClock())
        scheduler.onScanStart = { [presenter] in
            presenter.scanStarted()
        }
        // The scheduler gets no gate yet, so every scan stays dry, as in
        // stage 1, and no scan records.
        scheduler.onResult = { [presenter] result, _ in
            presenter.apply(result, now: Date())
        }
        self.scheduler = scheduler
        // The first scan and `last` start together. `last` shows the saved
        // output of the last scan, so a relaunch shows the last answer at
        // once and not "for the first time". The scan does not wait for it,
        // so a hung `last` (timeout 30 seconds) never holds up the first
        // scan; the presenter takes the two in either order (ruling R171).
        // The task runs on the main actor, but the engine runs in a child
        // process, so the wait never blocks it.
        scheduler.start()
        Task { [presenter] in
            presenter.applySaved(await runner.last(), now: Date())
        }
        // The label reads the presenter through the model, so a change of
        // the presenter must also tell the model's observers.
        presenterChanges = presenter.objectWillChange.sink { [weak self] _ in
            self?.objectWillChange.send()
        }
    }

    private var presenterChanges: AnyCancellable?

    func scanNow() {
        scheduler?.scanNow()
    }
}
