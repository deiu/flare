import AppKit
import SwiftUI

// The popover of the menu bar icon (app stages design, section 4, stage 1;
// board D). Top to bottom: the header with the time of the last scan, "Scan
// now" and "Quit Flare", the Next up card, the other Today things split into
// "Apps and tools" and "In your code", one quiet strip for This week and Later,
// and the footer, which shows only an error or a warning. A click on a row
// opens its detail, and a click on a strip half opens its list, inside the
// popover; a detail opens the list of all the flaws of its thing.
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
    /// footer has a "Details" link that opens the Health tab (ruling R193);
    /// with none, the footer has no link.
    public init(
        presenter: Presenter, router: PopoverRouter, now: Date, scanNow: @escaping () -> Void,
        notice: String? = nil, chooser: EditorChooser? = nil, teller: Teller? = nil,
        notificationsButton: @escaping (NotificationsOff) -> Void = { _ in },
        settings: SettingsNavigation? = nil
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
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            switch router.stack.last {
            case nil:
                main
            case .list(let list):
                listView(list)
            case .detail(let id):
                if let thing = presenter.thing(id) {
                    // The detail view scrolls its lower part itself and keeps
                    // its top in place.
                    DetailView(
                        thing: thing, sentence: presenter.sentence(for:), back: { router.stack.removeLast() },
                        showFlaws: { router.stack.append(.flaws(id)) }, chooser: chooser)
                } else {
                    gone
                }
            case .flaws(let id):
                if let thing = presenter.thing(id) {
                    header(back: true, title: "Flaws", count: thing.flawList.count)
                    Rule()
                    CappedScroll(maxHeight: Self.maxScrollHeight) {
                        FlawListView(thing: thing)
                    }
                } else {
                    gone
                }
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
    /// has: it is done, or the scan changed. Back still works.
    @ViewBuilder private var gone: some View {
        header(back: true, title: "Flare")
        MessageBlock(symbol: "checkmark", title: "The last scan no longer has this thing", line: nil)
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
                AllClearView()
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
        // Until Task 10 of the popover redesign draws the tabs, the card is
        // the Urgent tab's card, and a step on it shows the Urgent tab, so
        // the step reaches the card that the person sees.
        let stepper = presenter.stepper(for: .urgent)
        if let id = stepper.current, let thing = presenter.thing(id) {
            NextUpCard(
                thing: thing, stepper: stepper,
                step: {
                    presenter.chooseTab(.urgent)
                    presenter.stepCard($0)
                }
            ) {
                router.stack.append(.detail(id))
            }
        } else {
            // No Urgent thing: board D shows its calm block for that day, so
            // the popover is not only a header and a strip.
            MessageBlock(symbol: "checkmark", title: "Nothing urgent today", line: "The things below can wait.")
        }
        // The card may show a later thing, and then the rows hold the first
        // one in its place, so no thing shows twice and none goes missing.
        // The rows, the section counts, the "more" rows and the lists that
        // they open all read the same two lists.
        let (todayMac, todayCode) = urgentRows
        if !todayMac.isEmpty {
            SectionLabel(title: "Apps and tools")
            rows(todayMac, more: .todayMac, moreWord: "more")
        }
        if !todayCode.isEmpty {
            SectionLabel(title: "In your code", trailing: repoCount(todayCode.count))
                .overlay(alignment: .top) { if !todayMac.isEmpty { Rule() } }
                .padding(.top, todayMac.isEmpty ? 0 : 6)
            rows(todayCode, more: .todayCode, moreWord: todayCode.count - Self.rowLimit == 1 ? "more repo" : "more repos")
        }
        Spacer().frame(height: 6)
        strip
    }

    /// rows shows the first rows of a Today section, and one row that opens
    /// the whole section when it has more. The owner's Mac has 16 Today
    /// things, and the popover must fit on the screen (board D: "9 more
    /// repos").
    @ViewBuilder private func rows(_ ids: [Thing.ID], more list: TimeList, moreWord: String) -> some View {
        ForEach(ids.prefix(Self.rowLimit), id: \.self) { id in
            if let thing = presenter.thing(id) {
                ThingRow(thing: thing) { router.stack.append(.detail(id)) }
            }
        }
        if ids.count > Self.rowLimit {
            Button { router.stack.append(.list(list)) } label: {
                HStack(spacing: 10) {
                    Spacer().frame(width: 28)
                    Text("\(ids.count - Self.rowLimit) \(moreWord)")
                        .font(Theme.font(13))
                        .foregroundStyle(Theme.muted)
                    Spacer(minLength: 0)
                    Chevron()
                }
                .padding(.horizontal, 8)
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .padding(.horizontal, 8)
        }
    }

    /// urgentRows are the rows below the card until Task 10 replaces them
    /// with "Then": the Urgent things but the one that the card shows, in
    /// the engine order, split into "Apps and tools" and "In your code". A
    /// place that this app does not know goes to "Apps and tools", for the
    /// same reason as an unknown time word (ruling R131).
    private var urgentRows: (mac: [Thing.ID], code: [Thing.ID]) {
        let stepper = presenter.stepper(for: .urgent)
        let rest = stepper.ids.filter { $0 != stepper.current }
        return (
            rest.filter { presenter.thing($0)?.place != "code" }, rest.filter { presenter.thing($0)?.place == "code" }
        )
    }

    private func repoCount(_ count: Int) -> String {
        count == 1 ? "1 repo" : "\(count) repos"
    }

    /// The strip with This week and Later: quiet, with counts, so the rest
    /// waits (board D). A half with no thing does not open.
    private var strip: some View {
        HStack(spacing: 0) {
            StripHalf(title: "This week", count: presenter.screen.tabs[.high]?.count ?? 0) {
                router.stack.append(.list(.thisWeek))
            }
            Rectangle().fill(Theme.divider).frame(width: 1)
            StripHalf(title: "Later", count: presenter.screen.tabs[.low]?.count ?? 0) {
                router.stack.append(.list(.later))
            }
        }
        .fixedSize(horizontal: false, vertical: true)
        .overlay(alignment: .top) { Rule() }
    }

    // MARK: Lists

    private func listView(_ list: TimeList) -> some View {
        let ids = ids(of: list)
        return VStack(alignment: .leading, spacing: 0) {
            header(back: true, title: list.title, count: ids.count)
            Rule()
            CappedScroll(maxHeight: Self.maxScrollHeight) {
                VStack(spacing: 0) {
                    ForEach(ids, id: \.self) { id in
                        if let thing = presenter.thing(id) {
                            ThingRow(thing: thing) { router.stack.append(.detail(id)) }
                        }
                    }
                }
                .padding(.vertical, 6)
            }
        }
    }

    private func ids(of list: TimeList) -> [Thing.ID] {
        let tabs = presenter.screen.tabs
        switch list {
        case .todayMac: return urgentRows.mac
        case .todayCode: return urgentRows.code
        case .thisWeek: return tabs[.high] ?? []
        case .later: return tabs[.low] ?? []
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
                Text(title).font(Theme.font(15, .semibold))
                if let count {
                    Text("· \(count)").font(Theme.font(15)).foregroundStyle(Theme.quiet)
                }
            }
            .fixedSize()
            .frame(maxWidth: .infinity, alignment: .leading)
            .layoutPriority(-1)
            if notice == nil {
                if !back, let lastScan = presenter.screen.lastScan {
                    // Warm, as a footer warning, when a regular scan was
                    // missed; else muted, because a fresh time is no news.
                    // With the system font, "Checked 23 hours ago" fits next
                    // to "Scan now", the gear and the power button. A wider
                    // font or larger text may not fit; the words then drop
                    // "Checked" and never cut the age itself (ruling R238).
                    let ago = checkedAgo(lastScan, now: now)
                    ViewThatFits(in: .horizontal) {
                        Text("Checked \(ago)")
                        Text(ago)
                    }
                        .font(Theme.font(12))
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

    /// showSettings brings Flare to the front and then opens the Settings
    /// window (ruling R193), because an app with no Dock icon (LSUIElement)
    /// does not come to the front by itself, and the window would open
    /// behind the window that the person used last. If the owner's check
    /// shows the window behind other windows, the fallback is
    /// `NSApp.setActivationPolicy(.regular)` before the activation, and
    /// `.accessory` again when the Settings window closes; a Window scene in
    /// place of the Settings scene does not change the activation.
    private func showSettings() {
        NSApp.activate()
        openSettings()
    }

    /// showHealth opens the Settings window on the Health tab, for the
    /// "Details" link of the footer (Task 18). The tab is set first, so the
    /// window opens on it and not on the tab that the person saw last; then
    /// the window opens as from the gear.
    private func showHealth() {
        settings?.tab = .health
        showSettings()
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
    /// the header, next to "Scan now". Next to the line, "Details" opens the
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
                    DetailsLink(action: showHealth)
                }
            }
            .font(Theme.font(12))
            .foregroundStyle(Theme.quiet)
            .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
            .padding(.horizontal, 16)
            .padding(.vertical, 6)
            .background(Color.black.opacity(0.12))
            .overlay(alignment: .top) { Rule(color: Theme.border) }
        }
    }

    /// How many rows a Today section shows before its "more" row (board D
    /// shows 3).
    private static let rowLimit = 3
    /// The most that a list or a detail view grows before it scrolls, so the
    /// popover stays on a 13 inch screen.
    static let maxScrollHeight: CGFloat = 560
}

/// TimeList is a list that the popover can open: a whole Today section, or
/// This week, or Later.
public enum TimeList: Equatable {
    case todayMac, todayCode, thisWeek, later

    var title: String {
        switch self {
        case .todayMac: "Apps and tools"
        case .todayCode: "In your code"
        case .thisWeek: "This week"
        case .later: "Later"
        }
    }
}

/// StripHalf is one half of the This week and Later strip.
struct StripHalf: View {
    let title: String
    let count: Int
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 8) {
                Text("\(Text(title).foregroundStyle(Theme.soft)) \(Text("· \(count)").foregroundStyle(Theme.quiet))")
                    .font(Theme.font(13))
                Spacer(minLength: 0)
                if count > 0 { Chevron() }
            }
            .padding(.leading, 16)
            .padding(.trailing, 12)
            .frame(maxWidth: .infinity, minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(count == 0)
    }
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
            .font(Theme.font(12, .medium))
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
/// purpose.
struct NotificationsOffLine: View {
    @ObservedObject var teller: Teller
    /// Called with the line that the person saw, so a permission that
    /// changes between the drawing and the click cannot change the action.
    let action: (NotificationsOff) -> Void

    var body: some View {
        if let line = NotificationsOff(teller.permission) {
            content(line)
        }
    }

    private func content(_ line: NotificationsOff) -> some View {
        HStack(alignment: .center, spacing: 10) {
            Image(systemName: "bell.slash")
                .font(.system(size: 11))
                .foregroundStyle(Theme.quiet)
            Text(NotificationsOff.sentence)
                .font(Theme.font(12))
                .foregroundStyle(Theme.soft)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            Button { action(line) } label: {
                Text(line.button)
                    .font(Theme.font(12, .medium))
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

/// DetailsLink is the quiet link at the end of the footer line that opens
/// the Health tab of the Settings window.
struct DetailsLink: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text("Details")
                .font(Theme.font(12, .medium))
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

/// CappedScroll is as tall as its content up to `maxHeight`, and scrolls
/// beyond it. A plain ScrollView in a MenuBarExtra window does not size to
/// its content, so the height is measured and set here.
///
/// With `shrinks`, it also takes less height when its container has less,
/// and scrolls in that height. The Health tab needs this: the Settings
/// window takes the height of a tab when the tab shows and does not grow
/// later (ruling R296), so when the tab grows, the tab must give up height,
/// and only a scroll can do so without hiding words (R380).
/// The popover keeps the fixed height: its window sizes to its content, a
/// fixed height is what the owner checked there, and a height that gives
/// way could let that window stay short.
struct CappedScroll<Content: View>: View {
    let maxHeight: CGFloat
    var shrinks = false
    @ViewBuilder let content: () -> Content

    @State private var height: CGFloat = 0

    var body: some View {
        let capped = min(max(height, 1), maxHeight)
        ScrollView {
            content()
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
        }
        // The ideal height is the measured height, so a window that sizes
        // to the content gets the same height with or without `shrinks`.
        .frame(minHeight: shrinks ? 1 : capped, idealHeight: capped, maxHeight: capped)
    }
}
