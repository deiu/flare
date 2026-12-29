import Foundation

// The owner's Mac always has updates, so the owner never sees the empty
// states of the panel in the live app: the all clear art, the "Checked"
// lines and the words of an empty tab. A local build (`make app`, which
// compiles with FLARE_PREVIEW) can take a launch argument that hides things
// from what the app shows, for that launch only. This hides findings with no
// evidence, which docs/conventions/hide-only-on-evidence.md forbids for any
// build that people use; it is allowed here only because a notarized or
// released build has no code that reads the argument or calls the filter,
// and the owner asks for it on each launch.

/// EmptyStatePreview is one empty state that a local build can show on the
/// owner's request. Its raw value is the value of the launch argument.
public enum EmptyStatePreview: String, Sendable, CaseIterable {
    /// No update and nothing ignored: the art and the "Checked" lines.
    case allClear = "all-clear"
    /// No update, with ignored items and advisories as the engine gave them.
    case allClearIgnored = "all-clear-ignored"
    /// No update in the Urgent tab; High and Low keep theirs.
    case emptyTab = "empty-tab"
}

/// previewed gives `output` as the preview shows it: without the things that
/// the preview hides, and for `.allClear` without ignored items or advisories. Every
/// other field stays as the engine gave it, so the scan times keep the
/// "Checked" lines true, and the banner and its alerts, which the engine
/// recorded as sent, are still posted. Only a build with FLARE_PREVIEW calls
/// it (app/Sources/Flare/FlareApp.swift); it compiles in every build so that
/// `swift test` checks it.
///
/// For `.emptyTab` a thing goes to the tab where the presenter puts it: the
/// tab of its time word, and for the Docker group the tab of its most urgent
/// entry that shows at `now` (ruling R571). A pending ignore is not seen
/// here, so a group whose only Urgent entry waits for its marks still goes.
public func previewed(_ output: ScanOutput, as preview: EmptyStatePreview, now: Date) -> ScanOutput {
    var copy = output
    switch preview {
    case .allClear:
        copy.things = []
        copy.ignored = []
        copy.advisories = []
        copy.networkItems = []
    case .allClearIgnored:
        copy.things = []
    case .emptyTab:
        copy.things = output.things.filter { thing in
            if thing.kind == dockerGroupKind, let group = thing.docker, !group.entries.isEmpty {
                return shownDockerGroup(group, hidden: [], now: now)?.tab != .urgent
            }
            return UrgencyTab.of(when: thing.when) != .urgent
        }
    }
    return copy
}
