import Foundation
import ServiceManagement
import Testing

@testable import FlareKit

// Start at login (app stages 3 and 4 plan, Task 15; ruling R197). No test
// may call SMAppService: its register and unregister change the person's
// login items, so the model is tested with a fake control, and the real
// control is tested only through its pure status mapping.

/// FakeLoginControl stands in for SMAppService.mainApp. A change sets the
/// state that a test chose for after it, as macOS sets its status.
@MainActor
final class FakeLoginControl: LoginItemControl {
    /// What the system says now.
    var state: LoginState
    /// The state that a turnOn that succeeds leaves.
    var stateAfterOn: LoginState = .on
    /// When set, turnOn and turnOff throw, and leave this state.
    var failLeaving: LoginState?
    /// The number of register and unregister calls.
    private(set) var registered = 0
    private(set) var unregistered = 0
    /// Whether the app opened Login Items in System Settings.
    private(set) var opened = false

    struct ChangeFailed: Error {}

    init(_ state: LoginState) {
        self.state = state
    }

    func turnOn() throws {
        registered += 1
        if let failLeaving {
            state = failLeaving
            throw ChangeFailed()
        }
        state = stateAfterOn
    }

    func turnOff() throws {
        unregistered += 1
        if let failLeaving {
            state = failLeaving
            throw ChangeFailed()
        }
        state = .off
    }

    func openSystemSettings() {
        opened = true
    }
}

@MainActor
@Test func turningOnRegistersAndShowsOn() {
    let control = FakeLoginControl(.off)
    let model = LoginModel(control: control)
    model.set(true)
    #expect(control.registered == 1)
    #expect(model.state == .on)
    #expect(model.message == nil)
}

// The register can succeed and still leave Flare waiting for the person in
// System Settings, or throw because the person turned Flare off there; in
// both the line and its button say what to do, and no failure message
// shows (ruling R241).
@MainActor
@Test(arguments: [false, true])
func aRegisterThatNeedsApprovalOffersSystemSettings(registerThrows: Bool) {
    let control = FakeLoginControl(.off)
    if registerThrows {
        control.failLeaving = .needsApproval
    } else {
        control.stateAfterOn = .needsApproval
    }
    let model = LoginModel(control: control)
    model.set(true)
    #expect(model.state == .needsApproval)
    #expect(model.message == nil)
    model.openSystemSettings()
    #expect(control.opened)
}

// A change that throws shows the state that the system reads after it,
// never the state that the person asked for, and says that it failed. A
// later change that works takes the message away (ruling R242). An
// unregister that fails while Flare waits for approval also says so: the
// approval line does not explain why the switch is still on (ruling R241).
@MainActor
@Test(arguments: [LoginState.on, .needsApproval])
func aFailedChangeKeepsTheSystemStateAndSaysSo(state: LoginState) {
    let control = FakeLoginControl(state)
    control.failLeaving = state
    let model = LoginModel(control: control)
    model.set(false)
    #expect(model.state == state)
    #expect(model.message == LoginModel.failed)
    control.failLeaving = nil
    model.set(false)
    #expect(model.state == .off)
    #expect(model.message == nil)
}

// macOS says "not found" for an app that was never registered, also in
// the Applications folder, so the switch always tries the register. Only a
// register that fails for an app outside the Applications folders gives
// the hint about that folder (ruling R245).
@MainActor
@Test(arguments: [
    ("/Users/someone/dev/flare/build/Flare.app", LoginModel.outsideApplications),
    ("/Applications/Flare.app", LoginModel.failed),
    ("/Users/someone/Applications/Flare.app", LoginModel.failed),
])
func anAppOutsideApplicationsCannotStartAtLogin(app: String, message: String) {
    let control = FakeLoginControl(.off)
    control.failLeaving = .off
    let model = LoginModel(
        control: control, app: URL(filePath: app),
        applicationFolders: [URL(filePath: "/Applications"), URL(filePath: "/Users/someone/Applications")])
    model.set(true)
    #expect(control.registered == 1)
    #expect(model.state == .off)
    #expect(model.message == message)
}

// The person can change login items in System Settings while the Settings
// window is open, so the model shows what the system says at each read,
// never a copy from before (ruling R197). The message of a failed change
// stays while the state stays, and goes when the state changes (ruling
// R242).
@MainActor
@Test(arguments: [(LoginState.on, LoginModel.failed as String?), (.off, nil)])
func theModelReadsTheSystemStateAgain(after: LoginState, message: String?) {
    let control = FakeLoginControl(.on)
    control.failLeaving = .on
    let model = LoginModel(control: control)
    model.set(false)
    control.state = after
    model.refresh()
    #expect(model.state == after)
    #expect(model.message == message)
}

// A redraw of the toggle sets the value that it shows; that must never
// register or unregister again (ruling R244).
@MainActor
@Test(arguments: [(LoginState.on, true), (.off, false), (.needsApproval, true)])
func aToggleSetToItsOwnStateChangesNothing(state: LoginState, on: Bool) {
    let control = FakeLoginControl(state)
    let model = LoginModel(control: control)
    model.set(on)
    #expect(control.registered == 0)
    #expect(control.unregistered == 0)
}

@Test(arguments: [
    (SMAppService.Status.enabled, LoginState.on),
    (.notRegistered, .off),
    (.requiresApproval, .needsApproval),
    // macOS says "not found" for a main app that was never registered,
    // also in the Applications folder (ruling R245).
    (.notFound, .off),
])
func eachSystemStatusGivesItsLoginState(status: SMAppService.Status, want: LoginState) {
    #expect(MainAppLoginItem.state(for: status) == want)
}
