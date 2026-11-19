import Foundation
import ServiceManagement
import os

// Start at login (app stages 3 and 4 plan, Task 15; ruling R197). The login
// item sits behind the LoginItemControl protocol, so every test uses a fake:
// SMAppService's register and unregister change the person's real login
// items. The model never keeps its own copy of the setting. The person can
// change login items in System Settings at any time, so the model shows
// what the system says at each read, and Flare never turns the setting on
// by itself.

/// LoginState is what macOS says about Flare as a login item.
public enum LoginState: Sendable, Equatable {
    /// Flare does not start at login.
    case off
    /// Flare starts at login.
    case on
    /// Flare is a login item, but the person must allow it in System
    /// Settings, Login Items, before it starts.
    case needsApproval
}

/// LoginItemControl reads and changes whether Flare starts at login.
/// MainAppLoginItem is the real one; the tests use a fake.
@MainActor
public protocol LoginItemControl: AnyObject {
    /// The state as the system says it now.
    var state: LoginState { get }
    /// Makes Flare start at login. It throws when macOS refuses.
    func turnOn() throws
    /// Stops Flare from starting at login. It throws when macOS refuses.
    func turnOff() throws
    /// Opens System Settings at Login Items, where the person approves.
    func openSystemSettings()
}

/// MainAppLoginItem is the real login item: the app itself, through
/// SMAppService.mainApp. Making one calls nothing; only its members reach
/// the system. No test may make one.
@MainActor
public final class MainAppLoginItem: LoginItemControl {
    /// Makes the control.
    public init() {}

    public var state: LoginState {
        Self.state(for: SMAppService.mainApp.status)
    }

    public func turnOn() throws {
        try SMAppService.mainApp.register()
    }

    public func turnOff() throws {
        try SMAppService.mainApp.unregister()
    }

    public func openSystemSettings() {
        SMAppService.openSystemSettingsLoginItems()
    }

    /// state gives the login state of a status of SMAppService. macOS says
    /// "not found" for a main app that was never registered, also in the
    /// Applications folder (seen on macOS 26.6), so it counts as off and the
    /// switch can still register (ruling R245). A status that a later macOS
    /// adds counts as off too, and the read after a try shows what macOS
    /// did (ruling R240). It is apart from `state` so a test can check the
    /// mapping without reaching the system.
    nonisolated static func state(for status: SMAppService.Status) -> LoginState {
        switch status {
        case .enabled: .on
        case .notRegistered, .notFound: .off
        case .requiresApproval: .needsApproval
        @unknown default: .off
        }
    }
}

/// LoginModel is the start at login setting of the General tab.
@MainActor
public final class LoginModel: ObservableObject {
    /// The sentence that shows when macOS refuses a change. The error goes
    /// to the log only, because its words are for a developer.
    public nonisolated static let failed = "Flare could not change this setting."
    /// The sentence that shows when macOS refuses to start Flare at login
    /// and Flare is not in an Applications folder, the likely cause (ruling
    /// R245).
    public nonisolated static let outsideApplications = "Start at login works when Flare is in the Applications folder."

    /// The state as the system said it at the last read.
    @Published public private(set) var state: LoginState
    /// The failure of the last change, or nil.
    @Published public private(set) var message: String?

    private let control: any LoginItemControl
    /// Whether the app sits in one of the Applications folders, read once:
    /// a running app does not move. The welcome window reads it to turn its
    /// switch off where macOS refuses a login item.
    public let inApplications: Bool
    private let log = Logger(subsystem: "dev.deiu.flare", category: "login")

    /// Makes the model and reads the state from `control`. `app` is the
    /// app's bundle, and `applicationFolders` the folders where macOS lets an
    /// app start at login; a test sets both.
    public init(
        control: any LoginItemControl, app: URL = Bundle.main.bundleURL,
        applicationFolders: [URL] = [
            URL(filePath: "/Applications"),
            FileManager.default.homeDirectoryForCurrentUser.appending(path: "Applications"),
        ]
    ) {
        self.control = control
        let path = app.standardizedFileURL.path
        inApplications = applicationFolders.contains { path.hasPrefix($0.standardizedFileURL.path + "/") }
        state = control.state
    }

    /// refresh reads the state again. The tab calls it each time it shows,
    /// and the app each time it becomes active, because the person may have
    /// changed the setting in System Settings. When the state has changed
    /// since the last read, it also takes away the message of an earlier
    /// change, which the new state makes old; while the state stays, the
    /// message stays true (ruling R242).
    public func refresh() {
        let now = control.state
        if now != state {
            message = nil
        }
        state = now
    }

    /// set turns start at login on or off, as the person asked with the
    /// toggle. It reads the system first and changes nothing when the system
    /// already has that state, so a toggle that redraws never registers
    /// again (ruling R244). A Flare that waits for approval counts as on
    /// (ruling R241). After the change, the toggle shows what the system
    /// reads, never what was asked.
    public func set(_ on: Bool) {
        state = control.state
        let isOn = state == .on || state == .needsApproval
        guard on != isOn else { return }
        do {
            if on {
                try control.turnOn()
            } else {
                try control.turnOff()
            }
            message = nil
        } catch {
            // The domain and the code say what went wrong; the description
            // can hold a path in the home folder, so it stays private.
            let error = error as NSError
            log.error(
                "start at login: \(on ? "register" : "unregister", privacy: .public) failed: \(error.domain, privacy: .public) \(error.code, privacy: .public): \(error.localizedDescription, privacy: .private)"
            )
            message = on && !inApplications ? Self.outsideApplications : Self.failed
        }
        state = control.state
        // macOS refuses a register when the person turned Flare off in
        // Login Items, and leaves the item waiting for approval. The line of
        // that state says what to do, so the failure sentence would only
        // repeat it. A failed unregister keeps its sentence: the approval
        // line does not say why the switch is still on (ruling R241).
        if on && state == .needsApproval {
            message = nil
        }
    }

    /// openSystemSettings opens Login Items, where the person approves.
    public func openSystemSettings() {
        control.openSystemSettings()
    }
}
