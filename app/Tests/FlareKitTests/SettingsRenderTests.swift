import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The render tests of the Settings window (app stages 3 and 4 plan, Tasks 14
// to 18). As in RenderTests.swift, they write PNG files for a person to read
// next to board D, and assert only sizes. The window's controls are native
// (the time picker), and ImageRenderer draws a native control as a
// placeholder, so these tests draw through an NSHostingView that sits in no
// window: AppKit draws it, and no window opens on the screen.

/// settingsRenders is one folder for the PNG files of these tests, under the
/// temporary folder, so a run never writes into the repo.
private let settingsRenders: URL = {
    let url = FileManager.default.temporaryDirectory
        .appending(path: "flare-app-renders", directoryHint: .isDirectory)
    try? FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
    return url
}()

/// renderSettings draws `view` in a hosting view of its own size, writes it
/// to `name`.png and gives the size of the view in points.
@MainActor
private func renderSettings(_ view: some View, name: String) throws -> CGSize {
    let hosting = NSHostingView(rootView: view.environment(\.colorScheme, .dark))
    hosting.frame.size = hosting.fittingSize
    hosting.layoutSubtreeIfNeeded()
    let rep = try #require(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds), "\(name) did not render")
    hosting.cacheDisplay(in: hosting.bounds, to: rep)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = settingsRenders.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    return hosting.bounds.size
}

// The General tab shows the stored summary time, start at login and the
// notification state, with the button when notifications are off (Task 14)
// and the line of each login state that needs one (Task 15). The last row
// is a register that failed outside the Applications folder (ruling R245).
// The time is 18:30, so the PNG shows whether the picker keeps the hour and
// the minute.
@MainActor
@Test(arguments: [
    (NotifyPermission.allowed, LoginState.off, false, "settings-general"),
    (.denied, .off, false, "settings-general-notifications-off"),
    (.allowed, .on, false, "settings-general-login-on"),
    (.allowed, .needsApproval, false, "settings-general-login-needs-approval"),
    (.allowed, .off, true, "settings-general-login-outside-applications"),
])
func theGeneralTabRenders(
    permission: NotifyPermission, login: LoginState, failedOutside: Bool, name: String
) async throws {
    let store = DictStore()
    SummaryTime(hour: 18, minute: 30).save(to: store)
    let teller = Teller(notifier: FakeNotifier(permission), clock: TestClock())
    await teller.refreshPermission()
    let control = FakeLoginControl(login)
    let model = LoginModel(control: control, app: URL(filePath: "/tmp/build/Flare.app"), applicationFolders: [])
    if failedOutside {
        control.failLeaving = login
        model.set(true)
    }
    let tab = GeneralTab(
        store: store, teller: teller, login: model, notificationsButton: { _ in }, timeChanged: {})
    let size = try renderSettings(tab, name: name)
    #expect(size.width == settingsWidth)
    // The summary row, the login row and the notification line, each at
    // least 44 points.
    #expect(size.height >= 3 * 44)
}

// The gear of the Settings window sits in the popover header (Task 14). The
// header must still hold "Checked" and the age next to "Scan now" at the
// ages that a person sees most, with a scan every 4 hours: minutes, a few
// hours, and the longest words, 23 hours (owner, stage 1 polish). A person
// reads the PNG files for the word; the test asserts the size.
@MainActor
@Test(arguments: [(2_700.0, "header-45-min"), (10_800.0, "header-3-hours"), (82_800.0, "header-23-hours")] as [(Double, String)])
func theHeaderKeepsCheckedNextToTheGear(age: Double, name: String) throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(age)
    presenter.apply(.output(output), now: now)
    let view = PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {})
    let size = try renderSettings(view.frame(width: popoverWidth), name: name)
    #expect(size.width == popoverWidth)
}

// The Code folders tab (Task 16): two folders, no folder with its line, and
// a change that the engine refused, with the reason and the terminal command
// (ruling R189). The model reads the fake engine before the draw, so the PNG
// shows the list and not the state before the read.
@MainActor
@Test(arguments: [
    (["/Users/me/dev", "/Users/me/Documents/Projects"], false, "settings-folders"),
    ([], false, "settings-folders-none"),
    (["/Users/me/dev"], true, "settings-folders-refused"),
] as [([String], Bool, String)])
func theFoldersTabRenders(stored: [String], refused: Bool, name: String) async throws {
    let runner = FakeSettingsRunner(stored: stored)
    let model = FoldersModel(
        runner: runner, picker: FakeFolderPicker([URL(filePath: "/Users/me/work", directoryHint: .isDirectory)]),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"), scanNow: {})
    await model.load()
    if refused {
        runner.setResult = .refused("this build of Flare is not signed")
        await model.add()
    }
    let size = try renderSettings(FoldersTab(model: model), name: name)
    #expect(size.width == settingsWidth)
    // The add row, and a row or the line for no folder, each at least 44
    // points.
    #expect(size.height >= 2 * 44)
}
