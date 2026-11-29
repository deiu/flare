import AppKit
import Foundation
import SwiftUI
import Synchronization
import Testing

@testable import FlareKit

// "Launch Docker" (owner, 2026-11-24; R761 to R764): the press opens
// Docker.app, the controller probes with the Docker stream until Docker
// answers, then asks for one check of the Docker area. Every part of the
// Mac is a fake: the stream gives what each run of the script says, the
// opener records the app, and the waits sleep on a test clock, so no test
// sleeps, opens an app or talks to Docker.

private let dockerApp = URL(fileURLWithPath: "/Applications/Docker.app")

/// ScriptedDocker stands in for `flare-engine docker-events`. Each run does
/// the next step of the script; with the script used up, a run ends with
/// exit 9 (Docker off). A run that waits ends only when it is cancelled,
/// with 0, as the engine does at the end of its input.
private final class ScriptedDocker: DockerEventStreaming {
    enum Step: Sendable {
        /// The run ends with this code before `ready`.
        case ends(Int32)
        /// The engine did not start.
        case noEngine
        /// The run prints `ready`, then waits until it is cancelled.
        case ready
        /// The run prints nothing and waits until it is cancelled.
        case hangs
    }

    private struct State {
        var script: [Step]
        var runs = 0
        var cancelled: [Int] = []
    }

    private let state: Mutex<State>

    init(_ script: [Step]) { state = Mutex(State(script: script)) }

    var runCount: Int { state.withLock { $0.runs } }
    func cancelled(_ run: Int) -> Bool { state.withLock { $0.cancelled.contains(run) } }

    func dockerEvents(_ onLine: @escaping @Sendable (DockerEventLine) -> Void) async -> Int32? {
        let (run, step) = state.withLock { s in
            defer { s.runs += 1 }
            return (s.runs, s.script.isEmpty ? Step.ends(9) : s.script.removeFirst())
        }
        switch step {
        case .ends(let code): return code
        case .noEngine: return nil
        case .ready, .hangs:
            if case .ready = step { onLine(DockerEventLine(type: "ready")) }
            let (stop, finish) = AsyncStream<Void>.makeStream()
            await withTaskCancellationHandler {
                for await _ in stop {}
            } onCancel: {
                state.withLock { $0.cancelled.append(run) }
                finish.finish()
            }
            return 0
        }
    }
}

/// FakeChecker records the areas of the checks, and how many times the
/// event watch had heard that Docker answers when each check ran. It
/// answers at once, or, with a gate, when the test opens the gate.
@MainActor
private final class FakeChecker: CheckRequesting {
    var areas: [ScanArea] = []
    var startedAtCheck: [Int] = []
    var gate: Gate?
    var started: () -> Int = { 0 }

    func check(_ area: ScanArea) async -> ScanResult {
        areas.append(area)
        startedAtCheck.append(started())
        await gate?.wait()
        return .locked
    }
}

/// Rig is one controller with its fakes.
@MainActor
private final class Rig {
    let clock = TestClock()
    let docker: ScriptedDocker
    let checker = FakeChecker()
    var opened: [URL] = []
    var opens = true
    var started = 0
    var launch: DockerLaunch!

    init(_ script: [ScriptedDocker.Step]) {
        docker = ScriptedDocker(script)
        let clock = clock
        checker.started = { [unowned self] in started }
        launch = DockerLaunch(
            streamer: docker, checker: checker,
            open: { [unowned self] app in
                opened.append(app)
                return opens
            },
            dockerStarted: { [unowned self] in started += 1 },
            sleep: { try await clock.sleep(for: $0) })
    }

    /// The offer of the Docker line for a popover that found Docker.app.
    var offer: DockerStart { .of(canLaunch: true, starting: launch.starting) }
}

// Docker that answers at the first probe gives one check of the Docker
// area, and the stream stops once it printed `ready`. The event watch
// learns that Docker answers before the check runs (R763).
@MainActor
@Test func dockerThatAnswersGivesOneCheckOfTheDockerArea() async {
    let rig = Rig([.ready])
    rig.launch.launch(app: dockerApp)
    #expect(rig.offer == .starting)
    await eventually("the check") { rig.checker.areas == [.docker] }
    await eventually("the end of the wait") { !rig.launch.starting }
    await eventually("the stream stopped") { rig.docker.cancelled(0) }
    #expect(rig.opened == [dockerApp])
    #expect(rig.docker.runCount == 1)
    #expect(rig.checker.startedAtCheck == [1], "the check ran before the event watch heard of Docker")
    // The limit of 2 minutes no longer waits.
    #expect(rig.clock.sleeperCount == 0)
}

// Docker that is still off ends a probe before `ready`; the next probe
// comes after the probe interval. Exit 9 is the engine's "Docker is off",
// and another code also counts as not yet, because a Docker Desktop that
// starts can answer the ping before it serves its events (R762).
@MainActor
@Test(arguments: [Int32(9), 1])
func aProbeThatEndsBeforeReadyProbesAgainThenChecks(code: Int32) async {
    let rig = Rig([.ends(code), .ready])
    rig.launch.launch(app: dockerApp)
    // The limit and the wait before the second probe.
    await rig.clock.waitForSleepers(2)
    #expect(rig.docker.runCount == 1)
    #expect(rig.checker.areas.isEmpty)
    rig.clock.advance(by: DockerLaunch.probeInterval)
    await eventually("the check") { rig.checker.areas == [.docker] }
    #expect(rig.docker.runCount == 2)
    await eventually("the end of the wait") { !rig.launch.starting }
}

// The limit stops at the first `ready`: the check can wait behind a long
// full scan (R673), and the line keeps its waiting state until the check
// ends, also past 2 minutes after the press (R762).
@MainActor
@Test func theLimitStopsWhenDockerAnswersAndTheWaitLastsUntilTheCheckEnds() async {
    let rig = Rig([.ready])
    let gate = Gate()
    rig.checker.gate = gate
    rig.launch.launch(app: dockerApp)
    await eventually("the check") { rig.checker.areas == [.docker] }
    rig.clock.advance(by: DockerLaunch.timeout + .seconds(1))
    await settle()
    #expect(rig.launch.starting, "the limit ended the wait while the check ran")
    gate.open()
    await eventually("the end of the wait") { !rig.launch.starting }
}

// A Docker that never answers ends the wait after 2 minutes, with no check,
// and the stream that still waits is stopped. The button comes back, and a
// new press opens Docker.app and probes again (R762).
@MainActor
@Test func theLimitEndsTheWaitWithNoCheckAndTheButtonComesBack() async {
    let rig = Rig([.hangs, .hangs])
    rig.launch.launch(app: dockerApp)
    await eventually("the first probe") { rig.docker.runCount == 1 }
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: DockerLaunch.timeout - .seconds(1))
    await settle()
    #expect(rig.launch.starting)
    rig.clock.advance(by: .seconds(1))
    await eventually("the end of the wait") { !rig.launch.starting }
    await eventually("the probe stopped") { rig.docker.cancelled(0) }
    #expect(rig.checker.areas.isEmpty)
    #expect(rig.offer == .launch)

    rig.launch.launch(app: dockerApp)
    await eventually("the probe of the new press") { rig.docker.runCount == 2 }
    #expect(rig.opened == [dockerApp, dockerApp])
}

// An engine that did not start ends the wait at once, and an opener that
// could not open Docker.app starts no probe: in both cases the button
// comes back with no check.
@MainActor
@Test(arguments: [false, true])
func aWaitThatCannotProbeEndsAtOnce(opens: Bool) async {
    let rig = Rig([.noEngine])
    rig.opens = opens
    rig.launch.launch(app: dockerApp)
    await eventually("the end of the wait") { !rig.launch.starting }
    await eventually("the limit stopped") { rig.clock.sleeperCount == 0 }
    #expect(rig.docker.runCount == (opens ? 1 : 0))
    #expect(rig.checker.areas.isEmpty)
    #expect(rig.started == 0)
}

// One wait at a time: a second press while Flare waits opens nothing and
// starts no second probe.
@MainActor
@Test func aSecondPressWhileItWaitsDoesNothing() async {
    let rig = Rig([.hangs])
    rig.launch.launch(app: dockerApp)
    await eventually("the first probe") { rig.docker.runCount == 1 }
    rig.launch.launch(app: dockerApp)
    await settle()
    #expect(rig.opened == [dockerApp])
    #expect(rig.docker.runCount == 1)
}

// A shown scan whose output has the images checked ends the wait with no
// check of its own: the line that the wait was for is gone. An output that
// still has Docker off keeps the wait (R761).
@MainActor
@Test func aShownScanWithTheImagesCheckedEndsTheWait() async throws {
    let rig = Rig([.hangs])
    rig.launch.launch(app: dockerApp)
    await eventually("the first probe") { rig.docker.runCount == 1 }

    rig.launch.resultShown(.output(try outputWithDockerOff()))
    rig.launch.resultShown(.failed("boom"))
    await settle()
    #expect(rig.launch.starting)

    rig.launch.resultShown(.output(try smallOutput()))
    #expect(!rig.launch.starting)
    await eventually("the probe stopped") { rig.docker.cancelled(0) }
    await settle()
    #expect(rig.checker.areas.isEmpty)
}

/// outputWithDockerOff is the small fixture with the not checked entry that
/// a scan with Docker off gives. Its feed is as new as the scan, so the
/// warning of old data does not take the bottom line.
private func outputWithDockerOff() throws -> ScanOutput {
    let url = try engineOutputFixture()
    var json = try #require(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    json["feed_generated"] = json["generated"]
    json["not_checked"] = [
        ["kind": "docker", "name": "Docker images", "location": "", "reason": "docker_not_running"]
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

// The popover offers "Launch Docker" only when its look-up on enter found
// Docker.app, shows the waiting line with no button as soon as the
// controller waits, and gives the button back when the wait ends (R761).
// A test process has no accessibility tree to press, so the wait starts
// through the controller, and the test compares pictures of the bottom
// line of one hosted popover.
@MainActor
@Test func thePopoverFollowsTheLookUpAndTheWait() async throws {
    let output = try outputWithDockerOff()
    let now = output.generated.addingTimeInterval(120)
    let presenter = Presenter()
    presenter.apply(.output(output), now: now)
    let rig = Rig([.hangs])
    var lookUps = 0

    let noDockerApp = try await HostedPopover(
        PopoverView(
            presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, findDocker: { nil },
            dockerLaunch: rig.launch))
    let popover = try await HostedPopover(
        PopoverView(
            presenter: presenter, router: PopoverRouter(), now: now, scanNow: {},
            findDocker: {
                lookUps += 1
                return dockerApp
            }, dockerLaunch: rig.launch))
    #expect(lookUps >= 1, "the popover did not look for Docker.app when it showed")
    let launch = try await popover.bottomLine()
    #expect(try await noDockerApp.bottomLine() != launch, "the line is the same with no Docker.app")

    rig.launch.launch(app: dockerApp)
    let starting = try await popover.bottomLine()
    #expect(starting != launch, "the line did not change when the wait began")

    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: DockerLaunch.timeout)
    await eventually("the end of the wait") { !rig.launch.starting }
    #expect(try await popover.bottomLine() == launch, "the button did not come back")
}

// The panel offers "Launch Docker" in its status zone only when its look-up
// on enter found Docker.app, shows the waiting words with no button as soon
// as the controller waits, and gives the button back when the wait ends
// (R761). It replaces `thePopoverFollowsTheLookUpAndTheWait`, which goes with
// the old popover. The wait starts through the controller, and the test
// compares pictures of the bottom band of the list column, where the zone
// is; the box of the button is less than 120 points high.
@MainActor
@Test func thePanelFollowsTheLookUpAndTheWait() async throws {
    let output = try outputWithDockerOff()
    let now = output.generated.addingTimeInterval(120)
    let presenter = Presenter()
    presenter.apply(.output(output), now: now)
    let rig = Rig([.hangs])
    var lookUps = 0
    let zone = PanelRegion.statusZone(height: 120)

    let noDockerApp = await HostedPanel(
        PanelView(
            presenter: presenter, model: PanelModel(), now: now, scanNow: {}, findDocker: { nil },
            dockerLaunch: rig.launch))
    let panel = await HostedPanel(
        PanelView(
            presenter: presenter, model: PanelModel(), now: now, scanNow: {},
            findDocker: {
                lookUps += 1
                return dockerApp
            }, dockerLaunch: rig.launch))
    #expect(lookUps >= 1, "the panel did not look for Docker.app when it showed")
    let launch = try await panel.pixels(zone)
    #expect(try await noDockerApp.pixels(zone) != launch, "the zone is the same with no Docker.app")

    rig.launch.launch(app: dockerApp)
    let starting = try await panel.pixels(zone)
    #expect(starting != launch, "the zone did not change when the wait began")

    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: DockerLaunch.timeout)
    await eventually("the end of the wait") { !rig.launch.starting }
    #expect(try await panel.pixels(zone) == launch, "the button did not come back")
}

/// HostedPopover holds a popover in a window that is never shown, so its
/// `onAppear` runs, and draws its bottom line.
@MainActor
final class HostedPopover {
    let hosting: NSHostingView<PopoverView>
    let window: NSWindow

    init(_ view: PopoverView) async throws {
        hosting = NSHostingView(rootView: view)
        hosting.appearance = NSAppearance(named: .darkAqua)
        window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: popoverWidth, height: 400), styleMask: [.borderless],
            backing: .buffered, defer: false)
        window.contentView = hosting
        await turns()
    }

    /// turns lays the view out and gives the queued tasks their turns, with
    /// no sleep, so a change of an observed object reaches the drawing.
    func turns() async {
        for _ in 0..<200 {
            hosting.layoutSubtreeIfNeeded()
            window.setContentSize(hosting.fittingSize)
            await Task.yield()
        }
    }

    /// bottomLine gives the pixels of the bottom line, the lowest
    /// `BottomLineView.minHeight` points of the popover.
    func bottomLine() async throws -> Data {
        await turns()
        let bounds = hosting.bounds
        let height = BottomLineView.minHeight
        let y = hosting.isFlipped ? bounds.maxY - height : bounds.minY
        let rect = NSRect(x: bounds.minX, y: y, width: bounds.width, height: height)
        let rep = try #require(hosting.bitmapImageRepForCachingDisplay(in: rect))
        hosting.cacheDisplay(in: rect, to: rep)
        return try #require(rep.tiffRepresentation)
    }
}
