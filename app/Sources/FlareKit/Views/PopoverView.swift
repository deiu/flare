import AppKit
import SwiftUI

// The popover of the menu bar icon (app stages design, section 4, stage 1;
// board D; popover redesign, spec 3). Top to bottom: the header with the
// time of the last scan, "Scan now" and "Quit Flare", the tabs Urgent, High
// and Low, the progress line of the Urgent tab, the card of the shown tab
// (or its calm block), "Then" with the 3 things after the card, the line
// that notifications are off, the note of an Ignore, and the footer, which
// shows only an error or a warning. "Details" opens the detail of the
// card's thing, and the link under "Then" opens the list of the tab, inside
// the popover; a detail opens the list of all the flaws of its thing.
// Navigation is a plain stack of routes and not a NavigationStack, because
// a MenuBarExtra window has no navigation bar, and ImageRenderer draws a
// NavigationStack blank in the render tests. The stack lives in a
// PopoverRouter that the app owns, so code outside the view can open a view.

/// checkedAgo gives the age of the last scan in words for the header. The
/// words are written here and not by RelativeDateTimeFormatter, because that
/// formatter's words change with the language of the Mac, and the render
/// tests must give the same picture on every Mac. A time in the future (a
/// clock that moved back) reads as "just now".
func checkedAgo(_ date: Date, now: Date) -> String {
    let seconds = now.timeIntervalSince(date)
    let minutes = Int(seconds / 60)
    let hours = minutes / 60
    let days = hours / 24
    switch true {
    case minutes < 1: return "just now"
    case hours < 1: return "\(minutes) min ago"
    case hours == 1: return "1 hour ago"
    case days < 1: return "\(hours) hours ago"
    case days == 1: return "yesterday"
    default: return "\(days) days ago"
    }
}

/// firstScanMessage gives the main text before the first result: the title
/// and an optional second line. It says "first" only when the engine said
/// that no scan has finished on this Mac (`screen.noSavedScan`, ruling
/// R170); otherwise Flare does not know, and the text leaves the word out.
/// After a scan that failed or met the lock, "checking" is no longer true,
/// so the text says that the scan could not finish (ruling R135). It names
/// no retry time, because a failed scan and a locked scan retry at
/// different times; the footer holds the error and the exact retry text.
func firstScanMessage(_ screen: Screen) -> (title: String, line: String?) {
    if screen.footerError != nil {
        let title = screen.noSavedScan ? "Flare could not finish its first scan." : "Flare could not finish its scan."
        return (title, "Press Scan now, or Flare tries again later.")
    }
    return (screen.noSavedScan ? "Flare is checking your Mac for the first time." : "Flare is checking your Mac.", nil)
}

/// PopoverView is everything that the menu bar icon opens.
public struct PopoverView: View {
    @ObservedObject var presenter: Presenter
    @ObservedObject var router: PopoverRouter
    let now: Date
    let scanNow: () -> Void
    let notice: String?
    let chooser: EditorChooser?
    let teller: Teller?
    let notificationsButton: (NotificationsOff) -> Void
    let settings: SettingsNavigation?
    let ignore: IgnoreController?
    let checks: CheckController?
    /// Opens the window of the app's Settings scene (ruling R193).
    @Environment(\.openSettings) private var openSettings

    /// Makes the popover. `router` holds the views opened on top of the
    /// main view. `now` is the time that the header counts the age of the
    /// last scan from; the app gives the real time, a test a fixed one.
    /// `scanNow` starts a scan. With a `notice`, the popover shows only
    /// that sentence and no "Scan now", because no scan can run (for example
    /// when the engine is missing from the app bundle). `chooser` makes the
    /// editor list of a repo in its detail view. When the permission of
    /// `teller` is not `allowed`, the main view says that notifications are
    /// off, and its button calls `notificationsButton` with the line that
    /// the person saw. No teller shows no line, for the tests that are not
    /// about it. `settings` is the tab of the Settings window: with it, the
    /// footer has a "Learn more" link that opens the Health tab (ruling R193);
    /// with none, the footer has no link. `ignore` runs Ignore and Undo and
    /// holds the note above the footer; with none, the card has no Ignore
    /// button, for the tests that are not about it. `checks` runs "Check again"
    /// and holds its results; with none, no view has the button.
    public init(
        presenter: Presenter, router: PopoverRouter, now: Date, scanNow: @escaping () -> Void,
        notice: String? = nil, chooser: EditorChooser? = nil, teller: Teller? = nil,
        notificationsButton: @escaping (NotificationsOff) -> Void = { _ in },
        settings: SettingsNavigation? = nil, ignore: IgnoreController? = nil,
        checks: CheckController? = nil
    ) {
        self.presenter = presenter
        self.router = router
        self.now = now
        self.scanNow = scanNow
        self.notice = notice
        self.chooser = chooser
        self.teller = teller
        self.notificationsButton = notificationsButton
        self.settings = settings
        self.ignore = ignore
        self.checks = checks
    }

    public var body: some View {
        // The controller is optional and a property wrapper cannot be, so a
        // small view observes it and draws the popover again when a result
        // or the held card changes. The panel leaving clears the results
        // (R674); onDisappear would not say it, because a MenuBarExtra
        // window can keep its views between opens.
        Group {
            if let checks {
                CheckObserver(checks: checks) { content }
            } else {
                content
            }
        }
        .onPanelLeave { checks?.clear() }
    }

    private var content: some View {
        VStack(alignment: .leading, spacing: 0) {
            switch router.stack.last {
            case nil:
                main
            case .list(let tab):
                listView(tab)
            case .detail(let id):
                if let group = presenter.dockerGroup(id) {
                    dockerGroupView(group)
                } else if presenter.thing(id)?.kind == dockerGroupKind {
                    // Every entry is ignored or put aside: the group is not
                    // gone, and "Show again" is in the Ignored list.
                    header(back: true, title: "Docker images")
                    MessageBlock(
                        symbol: "checkmark", title: "No Docker entry is left to show",
                        line: "Entries that you ignored are in the Ignored list.")
                } else if let thing = presenter.thing(id) {
                    // The detail view scrolls its lower part itself and keeps
                    // its top in place.
                    DetailView(
                        thing: thing, sentence: presenter.sentence(for:), back: { router.stack.removeLast() },
                        showFlaws: { router.stack.append(.flaws(id)) }, chooser: chooser,
                        checkAgain: checkAgain(thing), check: checks?.state(for: thing.id))
                } else {
                    gone(id)
                }
            case .flaws(let id):
                if let thing = presenter.thing(id) {
                    header(back: true, title: "Flaws", count: thing.flawList.count)
                    Rule()
                    CappedScroll(maxHeight: Self.maxScrollHeight) {
                        FlawListView(thing: thing)
                    }
                } else {
                    gone(id)
                }
            case .ignored:
                ignoredView
            }
            // The note shows above the footer in every view (ruling R550):
            // an Undo is still in reach when the Ignore emptied the main
            // view into the all-clear view, and a failed Show again of the
            // ignored list says why where it was pressed.
            if let ignore {
                IgnoreNoteSlot(ignore: ignore, undo: undo)
            }
            footer
        }
        // Command-Q quits from every view of the popover, also from a
        // detail view, whose header has no quit button. The button that
        // holds the shortcut is invisible, because the visible one shows
        // only in the main header.
        .background {
            Button("Quit Flare", action: quit)
                .keyboardShortcut("q", modifiers: .command)
                .opacity(0)
                .frame(width: 0, height: 0)
                .accessibilityHidden(true)
        }
        .frame(width: popoverWidth)
        .background(Theme.surface)
        .foregroundStyle(Theme.text)
    }

    /// The view of a detail or a flaw list whose thing a new scan no longer
    /// has: it is done, or the scan changed. Back still works. A check that
    /// ended for this thing says why it is gone: it is fixed, or it left the
    /// list with no proof (R674).
    @ViewBuilder private func gone(_ id: Thing.ID) -> some View {
        header(back: true, title: "Flare")
        switch checks?.state(for: id) {
        case .done(.fixed, let name, _)?:
            FixedLine(name: name, imagesLeft: nil, nextThing: nil)
                .padding(16)
        case .done(.leftList, let name, _)?:
            CheckNoteLine(words: CheckWords.leftList(name))
                .padding(16)
        default:
            MessageBlock(symbol: "checkmark", title: "The last scan no longer has this thing", line: nil)
        }
    }

    /// checkAgain gives the press of "Check again" for a thing of the detail
    /// view, or nil with no controller. `shownAt` is the time of the part of
    /// the output that showed the thing (R674).
    private func checkAgain(_ thing: Thing) -> (() -> Void)? {
        guard let checks else { return nil }
        return {
            let shownAt = presenter.output?.partTime(of: thing.kind) ?? .distantPast
            Task { await checks.check(thing, shownAt: shownAt, tab: nil, group: nil, after: { nil }) }
        }
    }

    // MARK: Main view

    @ViewBuilder private var main: some View {
        header(back: false, title: "Flare")
        if let notice {
            MessageBlock(symbol: "exclamationmark.triangle", title: notice, line: nil, tint: Theme.urgent)
        } else {
            switch presenter.screen.state {
            case .firstScan:
                let message = firstScanMessage(presenter.screen)
                MessageBlock(symbol: "magnifyingglass", title: message.title, line: message.line)
            case .needsUpdate:
                MessageBlock(
                    symbol: "arrow.down.circle", title: "Flare needs an update",
                    line: "This app cannot read the results of its engine.")
            case .allClear:
                // A fix can empty the whole list while the check holds its
                // card: the card stays above the all clear view until the
                // person goes on (R674).
                if let held = checks?.held, drawsHeldCard(state: .allClear, held: held) {
                    progressLine(held.tab)
                    if let card = mainCard(held: held, stepperCurrent: nil, thing: presenter.thing) {
                        mainCardView(card, tab: held.tab)
                    }
                }
                AllClearView(ignoredCount: presenter.ignoredCount, openIgnored: openIgnored)
            case .things:
                things
            }
            // The line is in the main view only, under its content and above
            // the footer (ruling R198): a list or a detail is about one part
            // of the results. With a notice no scan can run, so no scan can
            // record either, and the notice is the one thing to say.
            if let teller {
                NotificationsOffLine(teller: teller, action: notificationsButton)
            }
        }
    }

    @ViewBuilder private var things: some View {
        // A held card keeps the tab of the press, which the result may have
        // emptied, so the shown tab moved (R674).
        let tab = cardTab(held: checks?.held, shown: presenter.shownTab)
        let tabs = presenter.screen.tabs
        TabBar(tabs: tabs, shown: tab, choose: { checks?.dismissHeld(); presenter.chooseTab($0) })
        progressLine(tab)
        let stepper = presenter.stepper(for: presenter.shownTab)
        // The card that a check holds stays whatever tab or step the new
        // output gives, until the person goes on (R674).
        if let card = mainCard(held: checks?.held, stepperCurrent: stepper.current, thing: presenter.thing) {
            mainCardView(card, tab: tab)
            let window = presenter.cardWindow
            let then = window.then.compactMap(presenter.thing)
            ThenList(
                things: then, linkWords: thenLinkWords(moreAfter: window.moreAfter),
                select: { checks?.dismissHeld(); presenter.showOnCard($0) },
                openList: { checks?.dismissHeld(); router.stack.append(.list(tab)) },
                groups: presenter.dockerGroups(of: then))
        } else {
            let link = emptyTabLink(from: tab, tabs: tabs)
            EmptyTabBlock(
                tab: tab, link: link.map { ($0, tabs[$0]?.count ?? 0) }, ignoredCount: presenter.ignoredCount,
                choose: { checks?.dismissHeld(); presenter.chooseTab($0) }, openIgnored: openIgnored)
        }
    }

    /// progressLine shows "N of M fixed" on the Urgent tab. The engine
    /// counts progress only for its Today things, so the line shows on the
    /// Urgent tab alone (spec 3.3, ruling R548).
    @ViewBuilder private func progressLine(_ tab: UrgencyTab) -> some View {
        if tab == .urgent, let progress = presenter.progress {
            UrgentProgressLine(progress: progress)
        }
    }

    /// mainCardView draws the card of the main view: the held card or the
    /// stepper's card. `tab` names its label: the tab of the press for a held
    /// card, else the shown tab.
    @ViewBuilder private func mainCardView(_ card: (thing: Thing, outcome: CheckOutcome?), tab: UrgencyTab) -> some View {
        // The label counts in the tab that it names.
        let stepper = presenter.stepper(for: presenter.shownTab)
        let labelIndex = presenter.stepper(for: tab).index
        let thing = card.thing
        let group = presenter.dockerGroup(thing.id)
        // The state of a held card is keyed by the thing that was
        // checked; a group card that runs a check is keyed by its main
        // entry, as the controller keys it.
        let held = checks?.held != nil
        let stateID = checks?.held?.snapshot.id ?? group?.main.id ?? thing.id
        // The steps move the card of the shown tab only; they make no
        // tab choice, because the person did not choose one.
        NextUpCard(
            thing: thing, label: cardLabel(tab: tab, index: labelIndex), stepper: stepper,
            step: { direction in
                // The card of a result that keeps its thing in the list
                // is the stepper's card, so the step moves on from it. A
                // fixed card and one that left the list are not: the
                // stepper already shows the next thing, so the step only
                // lets go. The code tells them by the held ID, which is
                // the stepper's card only for the first kind.
                let heldCard = checks?.held
                checks?.dismissHeld()
                if heldCard == nil || heldCard?.id == stepper.current { presenter.stepCard(direction) }
            },
            open: { router.stack.append(.detail(thing.id)) },
            ignore: ignore.map { controller in
                {
                    // An Ignore moves the card on (R547), so a held card
                    // lets go.
                    checks?.dismissHeld()
                    Task { await controller.ignore(thing) }
                }
            },
            group: group, check: shownCheck(checks?.state(for: stateID), held: held),
            checkAgain: checks.map { checks in
                {
                    let shownAt = presenter.output?.partTime(of: (group?.main ?? thing).kind) ?? .distantPast
                    Task {
                        await checks.check(
                            thing, shownAt: shownAt, tab: tab, group: group,
                            after: { presenter.dockerGroup(thing.id) })
                    }
                }
            },
            nextThing: checks.map { checks in { checks.dismissHeld() } })
    }

    /// openIgnored opens the list of the ignored things of every tab (ruling
    /// R549).
    private func openIgnored() {
        router.stack.append(.ignored)
    }

    /// undo takes back the ignore that the note names. When its thing is
    /// back in the shown tab, the card shows it again, because the person
    /// undid the ignore of the thing on the card: a stepped card would else
    /// stay on the thing that took its place (R550). A thing of
    /// another tab does not move the person there, since showOnCard would
    /// then record a tab choice that the person did not make.
    private func undo(_ id: Thing.ID) {
        guard let ignore else { return }
        Task {
            await ignore.undo(id)
            if presenter.screen.tabs[presenter.shownTab]?.contains(id) == true {
                presenter.showOnCard(id)
            }
        }
    }

    // MARK: Lists

    private func listView(_ tab: UrgencyTab) -> some View {
        let ids = presenter.screen.tabs[tab] ?? []
        let things = ids.compactMap(presenter.thing)
        return VStack(alignment: .leading, spacing: 0) {
            header(back: true, title: tab.title, count: ids.count)
            Rule()
            CappedScroll(maxHeight: Self.maxScrollHeight) {
                WholeListView(
                    things: things, cardID: presenter.stepper(for: tab).current,
                    ignored: ignoredRows(output: presenter.screen.ignored, pending: presenter.pendingIgnores, tab: tab),
                    select: openOnCard, showAgain: showAgainAction, docker: presenter.dockerGroups(of: things))
            }
        }
    }

    /// The Docker group view (ruling R569): the entries that show, with
    /// Ignore on one entry at a time and the ignored entries at the end. The
    /// back button returns to the view that opened it; the header counts the
    /// entries.
    private func dockerGroupView(_ group: ShownDockerGroup) -> some View {
        let ignoredEntries = ignoredRows(
            output: presenter.screen.ignored, pending: presenter.pendingIgnores, tab: nil
        ).filter { $0.kind == "docker_entry" }
        return VStack(alignment: .leading, spacing: 0) {
            header(back: true, title: "Docker images", count: group.entries.count)
            Rule()
            CappedScroll(maxHeight: Self.maxScrollHeight) {
                DockerGroupView(
                    group: group, ignored: ignoredEntries, open: { router.stack.append(.detail($0)) },
                    ignore: ignore.map { controller in { entry in Task { await controller.ignore(entry) } } },
                    showAgain: showAgainAction)
            }
        }
    }

    /// The list of every ignored thing, most urgent tab first (ruling R549).
    private var ignoredView: some View {
        VStack(alignment: .leading, spacing: 0) {
            header(back: true, title: "Ignored", count: presenter.ignoredCount)
            Rule()
            CappedScroll(maxHeight: Self.maxScrollHeight) {
                IgnoredSection(
                    title: nil,
                    rows: ignoredRows(output: presenter.screen.ignored, pending: presenter.pendingIgnores, tab: nil),
                    showTab: true, showAgain: showAgainAction
                )
                .padding(.vertical, 6)
            }
        }
    }

    /// A click on a row of the whole list moves the card to that thing and
    /// goes back to the main view; it counts as a step (ruling R543).
    private func openOnCard(_ id: Thing.ID) {
        checks?.dismissHeld()
        presenter.showOnCard(id)
        router.stack.removeAll()
    }

    /// "Show again" of a row: Undo for an entry that no scan has applied,
    /// else a remove of the marks. Nil with no controller, so the button
    /// does not show.
    private var showAgainAction: ((IgnoredRow) -> Void)? {
        guard let ignore else { return nil }
        return { row in
            Task {
                if row.pending {
                    await ignore.undo(row.id)
                } else if let item = presenter.screen.ignored.first(where: { $0.id == row.id }) {
                    await ignore.showAgain(item)
                }
            }
        }
    }

    // MARK: Header and footer

    /// The header: the title, and "Scan now", the one button that acts on
    /// the Mac (stage 1). A view opened on top has a back button in front.
    /// The main header also has a quiet "Quit Flare" button, in every state,
    /// also when no scan can run: a menu bar app has no Dock icon and no
    /// menu, and each stage install must replace the running copy (ruling
    /// R132).
    ///
    /// The main header also has a gear that opens the Settings window
    /// (Task 14), next to the power button and in every state, as that one.
    ///
    /// The main header says when the last scan ran, right before the button
    /// that starts the next one, so the person sees at a glance whether a
    /// scan is due (owner, stage 1 polish). A list header has no room for it
    /// next to its title and count, so it shows only the button.
    private func header(back: Bool, title: String, count: Int? = nil) -> some View {
        HStack(spacing: 6) {
            if back {
                BackButton { router.stack.removeLast() }
                    .padding(.leading, -12)
                    .padding(.trailing, -6)
            }
            // The title takes the free width, in place of a Spacer, whose
            // own two gaps would cost the header room that it needs for the
            // time words, "Scan now", the gear and the power button.
            HStack(spacing: 8) {
                Text(title).font(Theme.text(.title))
                if let count {
                    Text("· \(count)").font(Theme.text(.title)).fontWeight(.regular).monospacedDigit().foregroundStyle(Theme.quiet)
                }
            }
            .fixedSize()
            .frame(maxWidth: .infinity, alignment: .leading)
            .layoutPriority(-1)
            if notice == nil {
                if !back, let lastScan = presenter.screen.lastScan {
                    // Warm, as a footer warning, when a scan was missed
                    // (the safety scan is overdue, R594); else muted,
                    // because a fresh time is no news.
                    // With the system font, "Checked 23 hours ago" fits next
                    // to "Scan now", the gear and the power button. A wider
                    // font or larger text may not fit; the words then drop
                    // "Checked" and never cut the age itself (ruling R238).
                    let ago = checkedAgo(lastScan, now: now)
                    ViewThatFits(in: .horizontal) {
                        Text("Checked \(ago)")
                        Text(ago)
                    }
                        .font(Theme.text(.small))
                        .foregroundStyle(presenter.screen.scanIsOverdue(now: now) ? Theme.apricot : Theme.muted)
                        .lineLimit(1)
                }
                ScanNowButton(scanning: presenter.screen.scanning, action: scanNow)
            }
            if !back {
                // The gear and the power button sit as one pair whose hit
                // areas touch, so the header keeps room for the time words
                // and "Scan now".
                HStack(spacing: 0) {
                    HeaderIconButton(symbol: "gearshape", help: "Settings", action: showSettings)
                    HeaderIconButton(symbol: "power", help: "Quit Flare (⌘Q)", label: "Quit Flare", action: quit)
                }
            }
        }
        .padding(.leading, 16)
        // The glyph buttons of the main header have room around their
        // glyphs, so the header ends closer to the edge there than after
        // "Scan now" in a list or detail header.
        .padding(.trailing, back ? 10 : 8)
        .frame(minHeight: 48)
    }

    /// showSettings opens the Settings window from the gear, with the Health
    /// tab at its top (R676).
    private func showSettings() {
        presentSettings(at: .top)
    }

    /// presentSettings opens the Settings window with its Health tab set to
    /// scroll to `part` (R676). The gear opens at the top, so a Health tab
    /// never opens where an earlier link left it.
    ///
    /// It brings Flare to the front before it opens the window (ruling
    /// R193), because an app with no Dock icon (LSUIElement) does not come
    /// to the front by itself, and the window would open behind the window
    /// that the person used last. If the owner's check shows the window
    /// behind other windows, the fallback is
    /// `NSApp.setActivationPolicy(.regular)` before the activation, and
    /// `.accessory` again when the Settings window closes; a Window scene in
    /// place of the Settings scene does not change the activation.
    private func presentSettings(at part: HealthPart) {
        settings?.healthPart = part
        NSApp.activate()
        openSettings()
    }

    /// showHealth opens the Settings window on the Health tab, for the
    /// "Learn more" link of the footer (Task 18). The tab is set first, so the
    /// window opens on it and not on the tab that the person saw last; then
    /// the window opens as from the gear.
    private func showHealth() {
        settings?.tab = .health
        presentSettings(at: footerPart(presenter.screen))
    }

    /// quit ends the app and acts on nothing on the Mac. An engine scan
    /// that runs at that moment is not stopped; it ends on its own, as a
    /// scan from the command line does.
    private func quit() {
        NSApplication.shared.terminate(nil)
    }

    /// The footer is one piece of news (ruling R113, as the stage 1 polish
    /// plan changes it): an error of the last scan when there is one,
    /// because it is the newest; else the one warning that changes the
    /// results. With neither it is hidden: the time of the last scan is in
    /// the header, next to "Scan now". Next to the line, "Learn more" opens the
    /// Health tab, which has the whole story (ruling R193).
    @ViewBuilder private var footer: some View {
        let screen = presenter.screen
        if notice == nil, screen.footerError != nil || screen.footerWarning != nil {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                if let error = screen.footerError {
                    FooterNote(symbol: "exclamationmark.circle", color: Theme.urgent, text: error)
                } else if let warning = screen.footerWarning {
                    FooterNote(symbol: "exclamationmark.triangle", color: Theme.apricot, text: warning)
                }
                if settings != nil {
                    Spacer(minLength: 0)
                    LearnMoreLink(action: showHealth)
                }
            }
            .font(Theme.text(.small))
            .foregroundStyle(Theme.quiet)
            .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
            .padding(.horizontal, 16)
            .padding(.vertical, 6)
            .background(Color.black.opacity(0.12))
            .overlay(alignment: .top) { Rule(color: Theme.border) }
        }
    }

    /// The most that a list or a detail view grows before it scrolls, so the
    /// popover stays on a 13 inch screen.
    static let maxScrollHeight: CGFloat = 560
}

/// CheckObserver draws `content` again when the check controller changes.
private struct CheckObserver<Content: View>: View {
    @ObservedObject var checks: CheckController
    @ViewBuilder let content: () -> Content

    var body: some View { content() }
}

/// ScanNowButton starts a scan, and while one runs it shows a spinner and
/// "Scanning…" and takes no click. Both labels are laid out and only one
/// shows, so the button keeps the width of the wider one and the header does
/// not move when a scan starts or ends.
struct ScanNowButton: View {
    let scanning: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            ZStack {
                HStack(spacing: 5) {
                    Image(systemName: "arrow.clockwise").font(.system(size: 11, weight: .semibold))
                    Text("Scan now")
                }
                .opacity(scanning ? 0 : 1)
                HStack(spacing: 5) {
                    // The spinner exists only while a scan runs, so it never
                    // spins out of sight. The clear color keeps its place,
                    // because an empty view with a frame takes no width.
                    ZStack {
                        Color.clear
                        if scanning {
                            // The popover is dark on a light Mac too (Theme),
                            // and the system spinner follows the color scheme,
                            // so it is drawn for dark or it would not show.
                            ProgressView().controlSize(.small).environment(\.colorScheme, .dark)
                        }
                    }
                    .frame(width: Self.spinnerSize, height: Self.spinnerSize)
                    Text("Scanning…")
                }
                .opacity(scanning ? 1 : 0)
            }
            .font(Theme.text(.smallMedium))
            .foregroundStyle(Theme.soft)
            .padding(.horizontal, 8)
            .frame(minHeight: 28)
            .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.softFill))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(scanning)
        .accessibilityLabel(scanning ? "Scanning" : "Scan now")
    }

    /// The side of a small system spinner, in points.
    private static let spinnerSize: CGFloat = 16
}

/// NotificationsOffLine says that Flare cannot tell the person about urgent
/// problems, with the button that can change it (ruling R198), and shows
/// nothing while notifications are allowed. It observes the teller itself,
/// as the popover observes the presenter, so it changes as soon as a read
/// of the permission changes it. It is quiet, as the footer: Flare still
/// shows everything in the popover, and the person may have said no on
/// purpose. It shows nothing while Flare's own switch is off (R669): the
/// person chose the quiet in Flare, and the line would nag.
struct NotificationsOffLine: View {
    @ObservedObject var teller: Teller
    /// Called with the line that the person saw, so a permission that
    /// changes between the drawing and the click cannot change the action.
    let action: (NotificationsOff) -> Void

    var body: some View {
        if case .needed(let line)? = MacNotificationsLine(switchOn: teller.switchOn, permission: teller.permission) {
            content(line)
        }
    }

    private func content(_ line: NotificationsOff) -> some View {
        HStack(alignment: .center, spacing: 10) {
            Image(systemName: "bell.slash")
                .font(.system(size: 11))
                .foregroundStyle(Theme.quiet)
            Text(NotificationsOff.sentence)
                .font(Theme.text(.small))
                .foregroundStyle(Theme.soft)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            Button { action(line) } label: {
                Text(line.button)
                    .font(Theme.text(.smallMedium))
                    .foregroundStyle(Theme.soft)
                    .padding(.horizontal, 10)
                    .frame(minHeight: 28)
                    .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.softFill))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .fixedSize()
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
    }
}

/// HeaderIconButton is a quiet glyph button of the main header: the gear
/// and the power button. Its hit area is 24 points wide, the glyph's width
/// with room around it, because the header holds both next to the time
/// words and "Scan now" on one line.
struct HeaderIconButton: View {
    let symbol: String
    let help: String
    var label: String?
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(Theme.quiet)
                .frame(width: 24, height: 28)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(help)
        .accessibilityLabel(label ?? help)
    }
}

/// LearnMoreLink is the quiet link at the end of the footer line that opens
/// the Health tab of the Settings window.
struct LearnMoreLink: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text("Learn more")
                .font(Theme.text(.smallMedium))
                .foregroundStyle(Theme.accent)
                .fixedSize()
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("Open the Health page in Settings")
    }
}

/// FooterNote is a warning or an error in the footer, with its glyph.
struct FooterNote: View {
    let symbol: String
    let color: Color
    let text: String

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Image(systemName: symbol).font(.system(size: 11)).foregroundStyle(color)
            Text(text).foregroundStyle(Theme.soft).lineLimit(2)
        }
    }
}

/// CappedScroll is as tall as its content up to its cap, and scrolls
/// beyond it. A plain ScrollView in a MenuBarExtra window does not size to
/// its content, so the height is set here. The cap is `maxHeight`, plus the
/// ideal height of `capBase` when one is given: the Health tab gives its
/// Last scan section there, so its cap follows that section (R380).
///
/// The height and the cap come from ideal heights in the same layout pass
/// (CappedHeight), not from a measure that a later pass stores. A stored
/// measure starts at 0, so on the first pass the scroll asked for 1 point,
/// and a window that took its size then opened as a strip: the owner saw
/// the Settings window as tall as its tab bar (R662, which changes R380).
/// One content is still not exact on the first pass: a lazy stack, as in
/// the full flaw list (FlawListView), gives an estimate of its height until
/// it has laid out its rows.
///
/// With `shrinks`, it also takes less height when its container has less,
/// and scrolls in that height. The Health tab needs this: R296 saw a
/// Settings window that takes the height of a tab when the tab shows and
/// does not grow later, so when the tab grows there, the tab must give up
/// height, and only a scroll can do so without hiding words (R380). Its
/// minimum size is still its full height (R676): on macOS 15 the Settings
/// window sizes only by the minimum and maximum of its content, so it opens
/// at the tab's height and follows the tab up to the cap.
/// The popover keeps the fixed height: its window sizes to its content, and
/// a height that gives way would let that window keep a height that the
/// content does not need.
struct CappedScroll<Content: View, CapBase: View>: View {
    let maxHeight: CGFloat
    var shrinks = false
    @ViewBuilder let capBase: () -> CapBase
    @ViewBuilder let content: () -> Content

    var body: some View {
        CappedHeight(maxHeight: maxHeight, shrinks: shrinks) {
            ScrollView {
                content()
            }
            // The base is laid out only to be measured: it is never drawn,
            // never hit and never read by VoiceOver. It is placed with no room;
            // its ideal height is asked for apart from that.
            capBase()
                .hidden()
                .accessibilityHidden(true)
        }
    }
}

extension CappedScroll where CapBase == EmptyView {
    /// Makes a scroll whose cap is `maxHeight` alone.
    init(maxHeight: CGFloat, shrinks: Bool = false, @ViewBuilder content: @escaping () -> Content) {
        self.init(maxHeight: maxHeight, shrinks: shrinks, capBase: { EmptyView() }, content: content)
    }
}

/// CappedHeight gives its first subview, a ScrollView, the ideal height of
/// the scroll's content up to `maxHeight` plus the ideal height of its
/// second subview, when there is one. A ScrollView asked for its ideal
/// height answers with the height of its content, so the layout needs no
/// stored state and is right on the first pass, except for the estimate of
/// a lazy stack (see CappedScroll).
private struct CappedHeight: Layout {
    let maxHeight: CGFloat
    let shrinks: Bool

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let scroll = subviews.first else { return .zero }
        let width = ProposedViewSize(width: proposal.width, height: nil)
        let ideal = scroll.sizeThatFits(width)
        let base = subviews.count > 1 ? subviews[1].sizeThatFits(width).height : 0
        var height = min(max(ideal.height, 1), maxHeight + base)
        // The ideal height stays the capped one with `shrinks` too, so a
        // window that sizes to its content gets the same height either way;
        // only a smaller offer makes the scroll smaller. An offer of 0 is
        // the question for the minimum size, and it gets the full height
        // too (R676): on macOS 15 the Settings window takes no ideal size,
        // only its content's minimum and maximum, so a minimum of 1 point
        // let it keep a short restored frame and the tab scrolled in it.
        if shrinks, let offered = proposal.height, offered > 0 {
            height = max(min(height, offered), 1)
        }
        return CGSize(width: ideal.width, height: height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
        if subviews.count > 1 {
            subviews[1].place(at: bounds.origin, proposal: .zero)
        }
    }
}
