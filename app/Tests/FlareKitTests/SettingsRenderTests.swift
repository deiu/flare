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

private let settingsRenders = renderFolder()

/// renderSettings draws `view` in a hosting view of its own size, writes it
/// to `name`.png and gives the size of the view in points. The scheme is
/// dark unless the test names another (R706); the hosting view gets its
/// appearance too, so the native controls follow it and not this Mac.
@MainActor
private func renderSettings(_ view: some View, name: String, scheme: ColorScheme = .dark) throws -> CGSize {
    let hosting = NSHostingView(rootView: view.environment(\.colorScheme, scheme))
    hosting.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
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

// The General tab shows the switch "Notifications" with the macOS state
// under it (R669), the stored summary time, start at login and the switch
// "Scan when something changes". The macOS line is quiet when macOS allows
// Flare's notifications and has its button when it does not; with the
// switch off it does not show, and the summary picker is off. The login
// rows show the line of each login state that needs one (Task 15); one is a
// register that failed outside the Applications folder (ruling R245). The
// time is 18:30, so the PNG shows whether the picker keeps the hour and the
// minute. The last row has the switch "Scan when something changes" off.
@MainActor
@Test(arguments: [
    (NotifyPermission.allowed, true, LoginState.off, false, false, "settings-general"),
    (.denied, true, .off, false, false, "settings-general-macos-denied"),
    (.notAsked, true, .off, false, false, "settings-general-macos-not-asked"),
    (.denied, false, .off, false, false, "settings-general-notifications-off"),
    (.allowed, true, .on, false, false, "settings-general-login-on"),
    (.allowed, true, .needsApproval, false, false, "settings-general-login-needs-approval"),
    (.allowed, true, .off, true, false, "settings-general-login-outside-applications"),
    (.allowed, true, .off, false, true, "settings-general-scan-on-change-off"),
] as [(NotifyPermission, Bool, LoginState, Bool, Bool, String)])
func theGeneralTabRenders(
    permission: NotifyPermission, notifications: Bool, login: LoginState, failedOutside: Bool, scanOff: Bool,
    name: String
) async throws {
    let size = try await renderGeneralTab(
        permission: permission, notifications: notifications, login: login, failedOutside: failedOutside,
        scanOff: scanOff, name: name)
    #expect(size.width == settingsWidth)
    // The notifications row, the summary row, the login row and the scan
    // row, each at least 44 points.
    #expect(size.height >= 4 * 44)
}

/// renderGeneralTab draws the General tab with the given states and gives
/// its size.
@MainActor
private func renderGeneralTab(
    permission: NotifyPermission, notifications: Bool, login: LoginState = .off, failedOutside: Bool = false,
    scanOff: Bool = false, name: String
) async throws -> CGSize {
    let store = DictStore()
    EventScanSetting.set(!scanOff, in: store)
    NotificationSetting.set(notifications, in: store)
    SummaryTime(hour: 18, minute: 30).save(to: store)
    let teller = Teller(notifier: FakeNotifier(permission), store: store, clock: TestClock())
    await teller.refreshPermission()
    let control = FakeLoginControl(login)
    let model = LoginModel(control: control, app: URL(filePath: "/tmp/build/Flare.app"), applicationFolders: [])
    if failedOutside {
        control.failLeaving = login
        model.set(true)
    }
    let tab = GeneralTab(
        store: store, teller: teller, login: model, notificationsButton: { _ in }, timeChanged: {})
    return try renderSettings(tab, name: name)
}

// R296: the Settings window takes the height of the tab when the tab shows
// and does not grow later. The macOS line comes and goes with the switch and
// the permission, so the tab must keep one height in each of their states,
// or a line would be cut when the person turns the switch on.
@MainActor
@Test func theGeneralTabKeepsOneHeightInEveryNotificationState() async throws {
    var heights: [CGFloat] = []
    for (permission, on) in [(NotifyPermission.allowed, true), (.denied, true), (.notAsked, true), (.allowed, false)] {
        let name = "settings-general-height-\(permission)-\(on ? "on" : "off")"
        heights.append(try await renderGeneralTab(permission: permission, notifications: on, name: name).height)
    }
    #expect(Set(heights).count == 1, "heights: \(heights)")
}

// The gear of the Settings window sits in the popover header (Task 14). The
// header must still hold "Checked" and the age next to the "Scan now" arrow
// at the ages that a person sees most, with a scan at least once a day:
// minutes, a few hours, and the longest words, 23 hours (owner, stage 1
// polish). A person reads the PNG files for the word; the test asserts the
// size.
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
// The worktree switch shows off in the first three and on in the fourth
// (R660), each with its help line. In the last, a switch change that the
// engine refused shows its reason under the switch, in sight, below a list
// of seven folders that scrolls.
@MainActor
@Test(arguments: [
    (["/Users/me/dev", "/Users/me/Documents/Projects"], false, false, false, "settings-folders"),
    ([], false, false, false, "settings-folders-none"),
    (["/Users/me/dev"], true, false, false, "settings-folders-refused"),
    (["/Users/me/dev"], false, true, false, "settings-folders-worktrees-on"),
    ((1...7).map { "/Users/me/dev/project-\($0)" }, false, false, true, "settings-folders-worktrees-refused"),
] as [([String], Bool, Bool, Bool, String)])
func theFoldersTabRenders(stored: [String], refused: Bool, worktrees: Bool, switchRefused: Bool, name: String)
    async throws
{
    let runner = FakeSettingsRunner(stored: stored)
    runner.scanWorktrees = worktrees
    let model = FoldersModel(
        runner: runner, picker: FakeFolderPicker([URL(filePath: "/Users/me/work", directoryHint: .isDirectory)]),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"), scanNow: {})
    await model.load()
    if refused {
        runner.setResult = .refused("this build of Flare is not signed")
        await model.add()
    }
    if switchRefused {
        runner.worktreesResult = .refused("this build of Flare is not signed")
        await model.setWorktrees(true)
    }
    let size = try renderSettings(FoldersTab(model: model), name: name)
    #expect(size.width == settingsWidth)
    // The add row, and a row or the line for no folder, each at least 44
    // points.
    #expect(size.height >= 2 * 44)
}

// The Agent access tab (Task 17): off, on with its date, and an enable that
// the engine refused, with the reason and the terminal command (ruling
// R189). The setup lines are the text that `flare-engine agent setup`
// prints for an engine in /Applications, so the PNG shows the real length.
// The model reads the fake engine before the draw.
@MainActor
@Test(arguments: [
    (false, false, "settings-agent-off"),
    (true, false, "settings-agent-on"),
    (false, true, "settings-agent-refused"),
] as [(Bool, Bool, String)])
func theAgentTabRenders(on: Bool, refused: Bool, name: String) async throws {
    let runner = FakeSettingsRunner(stored: [])
    runner.access = on
    runner.accessSince = on ? fakeEnableTime : nil
    runner.setup = .success(setupText)
    let model = AgentModel(
        runner: runner, confirmer: FakeConfirmer(true),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"),
        claudeDesktop: FakeClaudeDesktop(file: URL(filePath: "/x/Flare.mcpb"), app: URL(filePath: "/x/Claude.app")))
    await model.load()
    if refused {
        runner.agentResult = .refused("this build of Flare is not signed")
        await model.turnOn()
    }
    let size = try renderSettings(AgentTab(model: model), name: name)
    #expect(size.width == settingsWidth)
    // The access row and the setup section, each at least 44 points.
    #expect(size.height >= 2 * 44)
}

/// setupText is what `flare-engine agent setup` prints for the engine of an
/// app in /Applications (internal/agent/setup.go), without its last line end.
let setupText = """
    Connect your agent to Flare with one of these. Flare does not edit these files.

    Claude Code (run in a terminal):

    claude mcp add --scope user flare -- /Applications/Flare.app/Contents/MacOS/flare-engine mcp

    Cursor (add to ~/.cursor/mcp.json):

    {
      "mcpServers": {
        "flare": {
          "command": "/Applications/Flare.app/Contents/MacOS/flare-engine",
          "args": ["mcp"]
        }
      }
    }

    Codex and ChatGPT desktop (add to ~/.codex/config.toml):

    [mcp_servers.flare]
    command = "/Applications/Flare.app/Contents/MacOS/flare-engine"
    args = ["mcp"]

    The agent gets no data until you run: flare-engine agent enable
    """

// The Settings window takes the height of a tab when the tab shows, and does
// not grow when the tab's content grows later (owner report: the Agent
// access tab was cut off at the bottom until a second tab switch). The
// Agent access and Code folders tabs read the engine after they show, and
// the person's actions add lines to them, so each tab must have the same
// height before its read as after it and after an action, and stay on a
// 13 inch screen. Each row draws the tab once before the read, then reads
// the fake engine, makes the change and draws it again.
@MainActor
@Test(arguments: [
    ("agent", false, "settings-agent-before-load"),
    ("agent", true, "settings-agent-refused-after-load"),
    ("folders", false, "settings-folders-before-load"),
    ("folders", true, "settings-folders-refused-after-load"),
] as [(String, Bool, String)])
func aSettingsTabKeepsItsHeightAfterItsReadAndAnAction(tab: String, refused: Bool, name: String) async throws {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/Documents/Projects", "/Users/me/work/api"])
    runner.setup = .success(setupText)
    let engine = URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine")
    let before: CGSize
    let after: CGSize
    if tab == "agent" {
        let model = AgentModel(runner: runner, confirmer: FakeConfirmer(true), engine: engine)
        before = try renderSettings(AgentTab(model: model), name: name)
        await model.load()
        if refused {
            runner.agentResult = .refused("this build of Flare is not signed")
            await model.turnOn()
        }
        after = try renderSettings(AgentTab(model: model), name: "\(name)-after")
    } else {
        let model = FoldersModel(
            runner: runner, picker: FakeFolderPicker([URL(filePath: "/Users/me/new", directoryHint: .isDirectory)]),
            engine: engine, scanNow: {})
        before = try renderSettings(FoldersTab(model: model), name: name)
        await model.load()
        if refused {
            runner.setResult = .refused("this build of Flare is not signed")
            await model.add()
        }
        after = try renderSettings(FoldersTab(model: model), name: "\(name)-after")
    }
    #expect(before.height == after.height)
    // The window with its toolbar must fit the 800 point high screen of a
    // 13 inch Mac.
    #expect(after.height <= 650)
}

// The Sources tab (ruling R420): the NVD notice, the line about the full
// notice and the list of sources, which scrolls. A person reads the PNG for
// the words; the test asserts the size. The list is taller than the tab, so
// the tab must scroll and stay on the 800 point high screen of a 13 inch Mac
// with the window's toolbar.
@MainActor
@Test func theSourcesTabRenders() throws {
    let size = try renderSettings(SourcesTab(), name: "settings-sources")
    #expect(size.width == settingsWidth)
    #expect(size.height <= 650)
}

// The About tab (owner request of 2026-11-11): the name, the version and the
// contact link. The test runs in no app bundle, so it passes the committed
// master of the app icon and a fixed version, and the PNG shows the tab as
// the installed app draws it.
@MainActor
@Test func theAboutTabRenders() throws {
    let master = URL(filePath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "Resources/AppIcon-1024.png")
    let icon = try #require(NSImage(contentsOf: master))
    let size = try renderSettings(AboutTab(icon: icon, version: "Version 0.1.0 (412)"), name: "settings-about")
    #expect(size.width == settingsWidth)
    #expect(size.height <= 650)
}

/// renderMeasured draws `view` as renderSettings does, after the view had
/// turns to measure itself: the Health tab sets the cap of its scroll from
/// the measured height of its last scan section in a second pass, so one
/// layout would draw a long page shorter. The hosting view sits in no
/// window.
@MainActor
private func renderMeasured(_ view: some View, name: String) async throws -> CGSize {
    try await renderMeasuredImage(view, name: name).size
}

/// renderMeasuredImage is renderMeasured in the scheme `scheme`, and gives
/// the picture too.
@MainActor
private func renderMeasuredImage(
    _ view: some View, name: String, scheme: ColorScheme = .dark
) async throws -> (size: CGSize, image: CGImage) {
    let hosting = NSHostingView(rootView: view.environment(\.colorScheme, scheme))
    hosting.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
    for _ in 0..<20 {
        hosting.layoutSubtreeIfNeeded()
        hosting.frame.size = hosting.fittingSize
        await Task.yield()
    }
    let rep = try #require(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds), "\(name) did not render")
    hosting.cacheDisplay(in: hosting.bounds, to: rep)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = settingsRenders.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    return (hosting.bounds.size, try #require(rep.cgImage))
}

// The Health tab (Task 18; ruling R196):
// - a clean scan on fresh data, with the clear line;
// - a clean scan on data 2 days old, with the yellow light (R309);
// - the fixture, a clean scan of golden layer 1 inputs on data 5 days old,
//   which says that the feed's publisher has made no newer feed (R297);
// - the fixture after a scan that failed as a whole, whose footer error
//   shows at the top, and which no longer blames the publisher (R297);
// - a scan with a failed part, a stale shard, error lines, a group of more
//   than 5 items that folds and a reason code with no sentence;
// - a scan with 30 error lines and 40 items, which scrolls (R380);
// - the tab before the first output.
// And the causes of old data (R297), with the app's "Scan now" set:
// - a feed 6 days old after a scan 2 hours ago: the publisher;
// - the same with a stale shard, which adds "Scan now";
// - a last scan 5 days ago, and a later scan that failed in the sync;
// - the same while a scan runs.
// And the feed times of a newer engine (R317, R318), with the feed line
// under the age line:
// - a feed 2 days old from a host that expired 2 hours ago, read by a scan
//   2 hours ago: red, a warm age line and no "Scan now";
// - a feed 6 days old that no sync has read for 5 days, in an output that a
//   scan without a sync saved 2 hours ago, with "Scan now".
// The fixture renders show "Feed: a folder on this Mac".
// The freshness light next to "Last scan" (R309) is green in the clean and
// long renders, yellow in a render on data 2 days old, and red in the other
// renders with an output.
// The paths are made up.
@MainActor
@Test(arguments: [
    ("clean", "settings-health-clear"),
    ("aging", "settings-health-aging"),
    ("fixture", "settings-health-old-data"),
    ("failed", "settings-health-scan-failed"),
    ("problems", "settings-health-problems"),
    ("long", "settings-health-long"),
    ("none", "settings-health-no-scan"),
    ("publisher", "settings-health-feed-not-published"),
    ("publisher and parts", "settings-health-feed-and-parts"),
    ("no scan", "settings-health-no-recent-scan"),
    ("scanning", "settings-health-no-recent-scan-scanning"),
    ("expired", "settings-health-feed-expired"),
    ("not read", "settings-health-feed-not-read"),
])
func theHealthTabRenders(output: String, name: String) async throws {
    let (presenter, now) = try healthPresenter(output)
    let tab = HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation())
        .environment(\.scanNow, ScanNowAction {})
    let size = try await renderMeasured(tab, name: name)
    #expect(size.width == settingsWidth)
    // The last scan part; and the clear line or at least one more part,
    // except before an output and on old data with nothing else to say.
    // CGFloat makes the sum a size: Swift 6.1 infers an Int for it and then
    // cannot compare it with a CGFloat.
    #expect(size.height >= CGFloat(60 + (output == "none" || output == "fixture" ? 0 : 44)))
    if output == "long" {
        // The tab scrolls at its cap, where the parts below the last scan
        // add 500 points (R380): more than 500, which a scroll that never
        // measured its content would not reach, and much less than 30
        // lines and 40 rows.
        #expect(size.height >= 500)
        #expect(size.height <= 700)
    }
    // Each cause of old data has its words, and "Scan now" its button. The
    // floors sit between the tab with them and the same tab without them
    // (90, 187 and 128 points), and above the tab with the words and no
    // button. The two feed rows also have the feed line: their floors sit
    // above the same tab without that line (139 and 145 points of 158 and
    // 164).
    let floors: [String: CGFloat] = [
        "publisher": 120, "publisher and parts": 280, "no scan": 180, "scanning": 180, "expired": 150,
        "not read": 155,
    ]
    if let floor = floors[output] {
        #expect(size.height >= floor, "\(name): \(size.height)")
    }
}

// The appearance (R706): the General tab, with the setting "Appearance" set
// to the scheme of the draw, and the Health tab with a failed part, drawn
// light and dark. The light pictures must be light on the whole and the
// dark ones dark.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theGeneralAndHealthTabsFollowTheAppearance(scheme: ColorScheme) async throws {
    let suffix = scheme == .light ? "light" : "dark"
    let store = DictStore()
    AppearanceSetting.set(scheme == .light ? .light : .dark, in: store)
    let teller = Teller(notifier: FakeNotifier(.allowed), store: store, clock: TestClock())
    await teller.refreshPermission()
    let login = LoginModel(control: FakeLoginControl(.off), app: URL(filePath: "/tmp/build/Flare.app"), applicationFolders: [])
    let general = try await renderMeasuredImage(
        GeneralTab(store: store, teller: teller, login: login, notificationsButton: { _ in }, timeChanged: {}),
        name: "appearance-settings-general-\(suffix)", scheme: scheme)
    #expect(general.size.width == settingsWidth)
    #expect((meanLightness(general.image) > 0.5) == (scheme == .light))
    let (presenter, now) = try healthPresenter("problems")
    let health = try await renderMeasuredImage(
        HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation())
            .environment(\.scanNow, ScanNowAction {}),
        name: "appearance-settings-health-\(suffix)", scheme: scheme)
    #expect(health.size.width == settingsWidth)
    #expect((meanLightness(health.image) > 0.5) == (scheme == .light))
}

/// healthPresenter gives a presenter that shows the case `output` of
/// theHealthTabRenders, and the time to draw it at.
@MainActor
private func healthPresenter(_ output: String) throws -> (Presenter, Date) {
    let presenter = Presenter()
    var now = Date(timeIntervalSince1970: 1_793_000_000)
    var scan: ScanOutput?
    switch output {
    case "clean":
        scan = try healthOutput(feed: "2026-11-04T01:00:00Z")
    case "aging":
        // Two days old at the time of the draw: not old by R263, so the
        // light is yellow and the age line is not warm.
        scan = try healthOutput(feed: "2026-11-02T14:00:00Z")
    case "fixture", "failed":
        scan = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
    case "problems":
        scan = try healthProblemsOutput()
    case "long":
        scan = try healthOutput(feed: "2026-11-04T01:00:00Z", errors: 30, items: 40)
    case "expired":
        // Expired 2 hours before the draw, at 48 hours after the feed (the
        // default of R315), and read by the scan of the output.
        scan = try healthOutput(
            feed: "2026-11-02T12:00:00Z", expires: "2026-11-04T12:00:00Z", checked: "2026-11-04T12:00:00Z",
            source: "127.0.0.1:8787")
    case "not read":
        scan = try healthOutput(
            feed: "2026-10-29T06:00:00Z", checked: "2026-10-30T14:00:00Z", source: "feed.example.org")
    case "publisher", "publisher and parts", "no scan", "scanning":
        let stale = output == "publisher and parts" ? ["npm": "download failed: connection reset"] : [:]
        scan = try healthOutput(feed: "2026-10-29T06:00:00Z", stale: stale)
    default:
        break
    }
    if let scan {
        let hours: Double = output == "no scan" || output == "scanning" ? 120 : 2
        now = scan.generated.addingTimeInterval(hours * 3_600)
        presenter.apply(.output(scan), now: now)
    }
    if output == "failed" {
        presenter.apply(.failed("The scan stopped: the engine database is damaged."), now: now)
    }
    if output == "no scan" || output == "scanning" {
        presenter.apply(
            .failed("feedsync: read manifest: open /Volumes/feed/manifest.json: no such file or directory"), now: now)
    }
    if output == "scanning" {
        presenter.scanStarted()
    }
    return (presenter, now)
}

// The bottom line of the popover has "Learn more" next to its words (Task
// 18; ruling R193). A failed scan with a long raw text says only "The last
// scan failed.", and the raw text is in the Health tab (R693).
@MainActor
@Test func theFooterKeepsLearnMoreNextToALongError() throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(5 * 60)
    presenter.apply(.output(output), now: now)
    presenter.apply(
        .failed("The engine stopped with exit code 1: the feed signature does not match the key in the app."),
        now: now)
    let view = PopoverView(
        presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, settings: SettingsNavigation())
    let size = try renderSettings(view.frame(width: popoverWidth), name: "footer-learn-more-long-error")
    #expect(size.width == popoverWidth)
}

/// healthOutput is a scan with no things, on the feed time `feed`, with
/// `errors` error lines, `items` apps that the mapping does not know, the
/// stale shards `stale` and, when given, the end of the feed, its last read
/// and its source.
func healthOutput(
    feed: String, errors: Int = 0, items: Int = 0, stale: [String: String] = [:], expires: String? = nil,
    checked: String? = nil, source: String? = nil
) throws -> ScanOutput {
    var json: [String: Any] = [
        "schema": 4, "generated": "2026-11-04T12:00:00Z", "feed_generated": feed, "things": [], "stale": stale,
        "errors": (0..<errors).map { "code: /Users/me/dev/app\($0)/package-lock.json: unexpected end of JSON input" },
        "not_checked": (0..<items).map {
            ["kind": "app", "name": "com.example.tool\($0)", "version": "1.0",
             "location": "/Applications/Tool \($0).app", "reason": "not_in_mapping"]
        },
        "texts": ["not_in_mapping": "Flare does not know which vulnerability reports apply to this item."],
    ]
    // The engine leaves each of these out when it does not know it.
    for (key, value) in ["feed_expires": expires, "feed_checked": checked, "feed_source": source] {
        if let value {
            json[key] = value
        }
    }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

/// healthProblemsOutput is a scan with something in every part of the
/// Health tab. The feed is 5 days old, so the age turns warm.
private func healthProblemsOutput() throws -> ScanOutput {
    var notChecked: [[String: String]] = (1...7).map {
        ["kind": "app", "name": "com.example.tool\($0)", "version": "1.0",
         "location": "/Applications/Tool \($0).app", "reason": "not_in_mapping"]
    }
    notChecked.insert(
        ["kind": "lockfile", "name": "/Users/me/dev/old", "version": "", "location": "/Users/me/dev/old",
         "reason": "folder_not_found"], at: 2)
    let json: [String: Any] = [
        "schema": 4, "generated": "2026-11-04T12:00:00Z", "feed_generated": "2026-10-30T01:00:00Z",
        "things": [], "failed_areas": ["docker"], "stale": ["npm": "download failed: connection reset"],
        "errors": [
            "code: /Users/me/dev/shop/package-lock.json: unexpected end of JSON input",
            "docker: image \"web:latest\": manifest unknown",
        ],
        "not_checked": notChecked,
        "texts": [
            "not_in_mapping":
                "Flare does not know which vulnerability reports apply to this item, so it did not check it."
        ],
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

// The Settings window takes the height of the Health tab when the tab
// shows, and does not grow when the tab grows later (ruling R296). For
// example, the app first shows the saved output (`flare-engine last`), and
// an older engine saved it without the feed source, so the tab has no feed
// line (R317). A scan then gives an output with the feed source while the
// tab shows, which adds the feed line to the Last scan section (owner
// report: the feed line was cut in half, and the rule of "Not checked" ran
// through it). Each row draws the tab once in a view of its own size, then
// changes the presenter and draws the tab again in a view of the same size,
// as the window does:
// - a tab with parts below the last scan, which gets the feed line;
// - a clear tab, which has no parts that can give up height, and gets the
//   feed line;
// - a tab with one part on old data, after a scan that failed in the sync
//   with a long error, which adds the footer error, a longer cause and "Scan
//   now": more height than the part has.
// The whole tab must scroll in the window (R380). The window shows the top
// of the tab as the same tab with all the room it needs draws it, so no
// line is squeezed or drawn over, and a scroll view ends at the bottom of
// the window, so the lines below can be reached.
@MainActor
@Test(arguments: [
    ("feed line", "settings-health-grows-feed-line"),
    ("clear", "settings-health-grows-clear"),
    ("failed scan", "settings-health-grows-failed-scan"),
])
func theHealthTabScrollsWhenItGrowsInAWindowThatDoesNotGrow(change: String, name: String) async throws {
    let presenter = Presenter()
    let feed = change == "failed scan" ? "2026-10-29T06:00:00Z" : "2026-11-04T09:00:00Z"
    let items = change == "clear" ? 0 : change == "failed scan" ? 1 : 12
    let saved = try healthOutput(feed: feed, items: items)
    let now = saved.generated.addingTimeInterval(change == "failed scan" ? 120 * 3_600 : 5 * 60)
    presenter.apply(.output(saved), now: now)
    func tab() -> some View {
        HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation())
            .environment(\.scanNow, ScanNowAction {})
            .environment(\.colorScheme, .dark)
    }
    let window = NSHostingView(rootView: tab())
    for _ in 0..<20 {
        window.layoutSubtreeIfNeeded()
        window.frame.size = window.fittingSize
        await Task.yield()
    }

    if change == "failed scan" {
        presenter.apply(
            .failed(
                "feedsync: read manifest: open /Volumes/feed/manifest.json: no such file or directory; "
                    + "read shard npm: open /Volumes/feed/shards/npm/0001.zst: no such file or directory; "
                    + "read shard PyPI: open /Volumes/feed/shards/PyPI/0001.zst: no such file or directory; "
                    + "read shard Go: open /Volumes/feed/shards/Go/0001.zst: no such file or directory"),
            now: now)
    } else {
        let scanned = try healthOutput(feed: feed, items: items, source: "127.0.0.1:9787")
        presenter.apply(.output(scanned), now: now)
    }
    for _ in 0..<20 {
        window.layoutSubtreeIfNeeded()
        await Task.yield()
    }
    let shown = try bitmap(of: window, name: name)

    // The same tab with all the room it needs.
    let roomy = NSHostingView(rootView: tab())
    for _ in 0..<20 {
        roomy.layoutSubtreeIfNeeded()
        roomy.frame.size = roomy.fittingSize
        await Task.yield()
    }
    #expect(roomy.bounds.height > window.bounds.height, "\(name): the tab did not grow")
    // The window shows the top of the whole tab, as the roomy tab draws it,
    // so no line was squeezed or drawn over.
    let whole = try bitmap(of: roomy, name: "\(name)-roomy")
    #expect(differentRows(shown, whole) == 0, "\(name): the window does not show the top of the tab")
    // The rest can be reached: a scroll view ends at the bottom of the
    // window, where the tab is cut.
    let scroll = try #require(firstScroll(in: window), "\(name): nothing scrolls")
    let frame = window.convert(scroll.bounds, from: scroll)
    let bottom = window.isFlipped ? window.bounds.maxY - frame.maxY : frame.minY - window.bounds.minY
    #expect(abs(bottom) <= 0.5, "\(name): the scroll ends \(bottom) points above the bottom")
}

/// bitmap draws `view` at its size, writes it to `name`.png and gives the
/// drawing.
@MainActor
private func bitmap(of view: NSView, name: String) throws -> NSBitmapImageRep {
    let rep = try #require(view.bitmapImageRepForCachingDisplay(in: view.bounds), "\(name) did not render")
    view.cacheDisplay(in: view.bounds, to: rep)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = settingsRenders.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    return rep
}

/// differentRows counts the rows of pixels of `top` that differ from the
/// same rows at the top of `whole`. Row 0 is the top in both. A channel
/// that differs by a few steps is the same: the edge of the "Scan now"
/// button is drawn one step apart in two hosting views.
private func differentRows(_ top: NSBitmapImageRep, _ whole: NSBitmapImageRep) -> Int {
    guard top.pixelsWide == whole.pixelsWide, top.bytesPerRow == whole.bytesPerRow,
          top.pixelsHigh <= whole.pixelsHigh, let a = top.bitmapData, let b = whole.bitmapData
    else { return Int.max }
    return (0..<top.pixelsHigh).filter { row in
        (0..<top.bytesPerRow).contains { abs(Int(a[row * top.bytesPerRow + $0]) - Int(b[row * whole.bytesPerRow + $0])) > 4 }
    }.count
}

/// firstScroll gives the first scroll view in `view`.
@MainActor
private func firstScroll(in view: NSView) -> NSScrollView? {
    if let scroll = view as? NSScrollView { return scroll }
    return view.subviews.lazy.compactMap { firstScroll(in: $0) }.first
}

// The Health tab scrolls to the part that the navigation names when it
// shows, and to its top for the gear (R676). The owner clicked the link next
// to "Docker was not running" and landed in another group of the not checked
// list. The Docker group is last, under the error lines and a long group,
// so it is out of view at the top of a window of 300 points; the tab must
// scroll to it once it appears, and back to the top when the navigation
// asks again while it shows.
@MainActor
@Test func theHealthTabScrollsToThePartThatTheNavigationNames() async throws {
    var notChecked: [[String: String]] = (0..<30).map {
        ["kind": "app", "name": "com.example.tool\($0)", "version": "1.0",
         "location": "/Applications/Tool \($0).app", "reason": "not_in_mapping"]
    }
    notChecked.append(
        ["kind": "docker", "name": "Docker", "version": "", "location": "", "reason": "docker_not_running"])
    let json: [String: Any] = [
        "schema": 4, "generated": "2026-11-04T12:00:00Z", "feed_generated": "2026-11-04T09:00:00Z", "things": [],
        "not_checked": notChecked,
        "errors": (0..<30).map { "code: /Users/me/dev/app\($0)/package-lock.json: unexpected end of JSON input" },
        "texts": ["not_in_mapping": "Flare does not know which vulnerability reports apply to this item."],
    ]
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(5 * 60)
    presenter.apply(.output(output), now: now)
    let navigation = SettingsNavigation(tab: .health)
    navigation.healthPart = footerPart(presenter.screen)
    let host = NSHostingView(
        rootView: HealthTab(presenter: presenter, now: { now }, navigation: navigation)
            .environment(\.colorScheme, .dark))
    host.sizingOptions = []
    // A scroll view scrolls only in a window; the window is never shown.
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: settingsWidth, height: 300), styleMask: [.borderless],
        backing: .buffered, defer: false)
    window.contentView = host
    func offset() async throws -> CGFloat {
        for _ in 0..<50 {
            host.layoutSubtreeIfNeeded()
            await Task.yield()
        }
        return try #require(firstScroll(in: host)).contentView.bounds.origin.y
    }
    let atDocker = try await offset()
    #expect(atDocker > 250, "the tab did not scroll to the Docker group: \(atDocker)")
    #expect(navigation.healthPart == nil, "the part was not used up")
    navigation.healthPart = .top
    let atTop = try await offset()
    #expect(abs(atTop) < 1, "the tab did not scroll to its top: \(atTop)")
}

// The Health tab names why the last scan ran, under "Checked" (R592). The
// record has the time of the scan shown, so the line shows.
@MainActor
@Test func theHealthTabRendersTheReasonOfTheLastScan() async throws {
    let (presenter, now) = try healthPresenter("clean")
    let scan = try #require(presenter.output).generated
    let store = DictStore()
    ScanReasonRecord(generated: scan, reasons: [.feed, .code]).save(to: store)
    let with = try await renderMeasured(
        HealthTab(presenter: presenter, now: { now }, store: store, navigation: SettingsNavigation())
            .environment(\.scanNow, ScanNowAction {}),
        name: "settings-health-reason")
    let without = try await renderMeasured(
        HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation())
            .environment(\.scanNow, ScanNowAction {}),
        name: "settings-health-clear-no-reason")
    #expect(with.width == settingsWidth)
    // The reason line adds one line of 12 point text.
    #expect(with.height > without.height)
}
