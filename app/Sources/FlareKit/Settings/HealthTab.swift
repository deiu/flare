import SwiftUI

// The Health tab of the Settings window (app stages 3 and 4 plan, Task 18;
// rulings R193 and R196): the time of the last scan with the freshness
// light (R309), the age of the vulnerability data and where the feed comes
// from (R317), with the causes of old data, an expired feed among them, and
// "Scan now" when a scan can help (R297, R318), the parts of the scan that failed, the feed shards
// that the sync could not update, every error line as the engine wrote it,
// and the inputs that Flare did not check, grouped by reason. The page is made by healthPage from the presenter's output;
// this view only lays it out. Paths show only here, in the app on this Mac.

/// HealthTab is the fourth tab of the Settings window.
struct HealthTab: View {
    @ObservedObject var presenter: Presenter
    /// The time that the ages count from; the app gives the real clock, a
    /// test a fixed time.
    let now: () -> Date
    /// Where the reasons of the last scan are kept (R592); nil shows none.
    var store: (any ChoiceStore)?
    /// The window's navigation, which holds the part to scroll to (R676).
    @ObservedObject var navigation: SettingsNavigation

    var body: some View {
        // The ages are words such as "2 min ago", so the tab draws them
        // again each minute while the window is open.
        TimelineView(.periodic(from: .now, by: 60)) { _ in
            content(page: healthPage(presenter.output), now: now())
        }
    }

    private func content(page: HealthPage, now: Date) -> some View {
        // The whole tab is one scroll, as tall as its content up to its
        // cap, so a short page gives a short window. R296 saw a Settings
        // window that takes the height of the tab when the tab shows and
        // does not grow later, and a scan can then add lines anywhere in the
        // tab: the feed line, the causes of old data, "Scan now", the
        // footer error. The scroll then takes the height of the window and
        // scrolls, so no line is cut or drawn over (R380). On macOS 15 the
        // window follows the tab's minimum height instead, so it opens at
        // the tab's height and grows with it up to the cap (R676). One
        // scroll for the whole tab, not one for the parts below the last
        // scan: a clear page has no parts, and a growth taller than the
        // parts would still run past the bottom.
        // The cap is the height of the Last scan section, plus the padding,
        // plus the most that the parts add. The section is given as the base
        // of the cap, so the cap is right on the first layout pass (R662).
        // The base never scans: its "Scan now" would spin out of sight while
        // a scan runs, and both states of the button have the same height.
        CappedScroll(maxHeight: 16 + Self.maxPartsHeight, shrinks: true) {
            lastScan(page: page, now: now, scanning: false)
        } content: {
            // The reader sits inside the scroll, so the scroll stays the
            // first subview that CappedHeight measures.
            ScrollViewReader { proxy in
                VStack(alignment: .leading, spacing: 0) {
                    lastScan(page: page, now: now)
                    if page.lastScan != nil {
                        if showsClearLine(page: page, footerError: presenter.screen.footerError, now: now) {
                            HealthLine(symbol: "checkmark.circle", color: Theme.muted, words: HealthPage.clearWords)
                        }
                        if !page.isClear {
                            parts(page)
                        }
                    }
                }
                .padding(.vertical, 8)
                // The top is the whole page with its padding, so a scroll to
                // it shows the page as it opens with no scroll.
                .id(HealthPart.top)
                // The link of the popover footer sets the part before the
                // window opens, so the tab scrolls when it shows; a link
                // while the tab shows already changes the part (R676).
                .onAppear { scroll(proxy, page: page) }
                .onChange(of: navigation.healthPart) { scroll(proxy, page: page) }
            }
        }
        .frame(width: settingsWidth, alignment: .topLeading)
        .background(Theme.surface)
        .foregroundStyle(Theme.text)
    }

    /// scroll moves the tab to the part that the navigation asks for, and
    /// clears it, so the part is used once and a later visit keeps the
    /// person's own place (R676). A part that the page does not show, such
    /// as a group that a new scan removed, gives the top.
    private func scroll(_ proxy: ScrollViewProxy, page: HealthPage) {
        guard let asked = navigation.healthPart else { return }
        navigation.healthPart = nil
        let part = shownPart(asked, on: page)
        // The rows are laid out only after this turn when the tab has just
        // appeared, and a scroll before that has no place to go.
        Task { @MainActor in
            proxy.scrollTo(part, anchor: .top)
        }
    }

    private func lastScan(page: HealthPage, now: Date, scanning: Bool? = nil) -> some View {
        LastScanSection(
            page: page, reason: reasonLine(store.flatMap(ScanReasonRecord.load(from:)), lastScan: page.lastScan),
            footerError: presenter.screen.footerError, footerErrorDetail: presenter.screen.footerErrorDetail,
            noOutput: noOutputWords(presenter.screen),
            now: now, scanning: scanning ?? presenter.screen.scanning,
            laterScanGaveNoOutput: presenter.screen.laterScanGaveNoOutput)
    }

    private func parts(_ page: HealthPage) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            if !page.failedAreas.isEmpty {
                HealthSection(title: "Parts that failed") {
                    ForEach(Array(page.failedAreas.enumerated()), id: \.offset) { _, name in
                        Text("The \(name) scan did not finish.")
                            .font(Theme.text(.body))
                            .foregroundStyle(Theme.soft)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .id(HealthPart.failedAreas)
            }
            if !page.stale.isEmpty {
                HealthSection(title: "Data not updated") {
                    Text("Flare could not update this vulnerability data, so it may miss a recent flaw.")
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.soft)
                        .fixedSize(horizontal: false, vertical: true)
                    ErrorBlock(lines: page.stale.map { "\($0.name): \($0.reason)" })
                }
            }
            if !page.errors.isEmpty {
                HealthSection(title: "Errors") {
                    ErrorBlock(lines: page.errors)
                }
            }
            if !page.notChecked.isEmpty {
                HealthSection(title: "Not checked") {
                    ForEach(page.notChecked, id: \.reason) { group in
                        NotCheckedGroup(group: group)
                            .id(HealthPart.notChecked(reason: group.reason))
                    }
                }
            }
        }
    }

    /// The most that the parts below the last scan add to the height of
    /// the tab before the tab scrolls, so the window stays on a 13 inch
    /// screen. The cap of the scroll counts the last scan section and the
    /// padding as well, so the first size of the window is the one it had
    /// when only these parts scrolled (R380).
    private static let maxPartsHeight: CGFloat = 500
}

/// LastScanSection is the top of the tab: when the last scan ran and how
/// old its data is, in the words of the popover header and footer. It also
/// shows the footer error of the popover, because the "Learn more" link next
/// to that line opens this tab, and a scan that failed as a whole leaves no
/// line in the output that the rest of the page reads.
private struct LastScanSection: View {
    let page: HealthPage
    /// The line "Reason: …" of the scan shown, or nil (R592).
    let reason: String?
    let footerError: String?
    /// The raw text of a failed scan, which the popover's line leaves out
    /// (R693); nil for every other footer error.
    let footerErrorDetail: String?
    /// What the section says before the first output.
    let noOutput: String
    let now: Date
    /// True while a scan runs, so "Scan now" shows "Scanning…" while the
    /// spinner of the popover header shows.
    let scanning: Bool
    /// True when a scan after the shown output gave no output (Screen).
    let laterScanGaveNoOutput: Bool
    @Environment(\.scanNow) private var scanNow

    var body: some View {
        // The light says at a glance how fresh the data is (R309).
        let light = freshness(page: page, laterScanGaveNoOutput: laterScanGaveNoOutput, now: now)
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                if let light {
                    Image(systemName: light.symbol)
                        .font(.system(size: 12))
                        .foregroundStyle(light.color)
                        .help(light.label)
                }
                Text("Last scan")
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
            }
            // VoiceOver reads the title and the level as one heading, so
            // the level is never read apart from what it is about.
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(light.map { "Last scan. \($0.label)" } ?? "Last scan")
            .accessibilityAddTraits(.isHeader)
            if let lastScan = page.lastScan {
                Text("Checked \(checkedAgo(lastScan, now: now))")
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.soft)
                if let reason {
                    Text(reason)
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
                // The age line is warm for old data, which includes an
                // expired feed before 3 days, so it agrees with the light
                // and the causes (R318).
                Text(dataAgeWords(page, now: now))
                    .font(Theme.text(.body))
                    .foregroundStyle(dataIsOld(page, now: now) ? Theme.apricot : Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
                // Where the data comes from, a host or a folder on this
                // Mac (R317); an older engine does not say, and the line
                // does not show.
                if let feed = feedLine(page) {
                    Text(feed)
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                }
                // Old data says why it is old, so the person knows whether
                // a scan can help or only the feed's publisher can (R297).
                let causes = dataCauses(page: page, laterScanGaveNoOutput: laterScanGaveNoOutput, now: now)
                ForEach(Array(causes.enumerated()), id: \.offset) { _, cause in
                    Text(dataCauseWords(cause, now: now))
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.soft)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                }
                if let scanNow, offersScanNow(causes) {
                    ScanNowButton(scanning: scanning) { scanNow() }
                        .padding(.top, 4)
                }
            } else {
                Text(noOutput)
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.soft)
            }
            if let footerError {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Image(systemName: "exclamationmark.circle")
                        .font(.system(size: 11))
                        .foregroundStyle(Theme.urgent)
                    // The words of the popover's line come first, so the
                    // person finds what "Learn more" was about; the raw text
                    // of a failed scan follows, because the line no longer
                    // shows it (R693). A line with no raw text, such as a
                    // locked scan or a missed notification, shows alone.
                    VStack(alignment: .leading, spacing: 2) {
                        Text(footerError)
                            .font(Theme.text(.body))
                            .foregroundStyle(Theme.soft)
                            .fixedSize(horizontal: false, vertical: true)
                        if let footerErrorDetail {
                            Text(footerErrorDetail)
                                .font(Theme.text(.small))
                                .foregroundStyle(Theme.muted)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    .textSelection(.enabled)
                }
                .padding(.top, 4)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
    }
}

/// The look of each level of the light (ruling R309). Each level has its
/// own glyph and words as well as its color, so a person who cannot tell
/// the colors apart, or who uses VoiceOver, still reads the level. The
/// glyphs are filled, so the light does not look like the outline check of
/// the clear line below it, and yellow is a triangle, so it does not look
/// like the circle of the footer error line.
extension Freshness {
    fileprivate var symbol: String {
        switch self {
        case .fresh: "checkmark.circle.fill"
        case .aging: "exclamationmark.triangle.fill"
        case .stale: "xmark.circle.fill"
        }
    }

    fileprivate var color: Color {
        switch self {
        case .fresh: Theme.fresh
        case .aging: Theme.aging
        case .stale: Theme.urgent
        }
    }

    fileprivate var label: String {
        switch self {
        case .fresh: "Data is up to date"
        case .aging: "Data is getting old"
        case .stale: "Data is old"
        }
    }
}

/// HealthLine is one line of the tab with its glyph, as the clear state.
private struct HealthLine: View {
    let symbol: String
    let color: Color
    let words: String

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: symbol)
                .font(.system(size: 11))
                .foregroundStyle(color)
            Text(words)
                .font(Theme.text(.body))
                .foregroundStyle(Theme.soft)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
    }
}

/// HealthSection is one part of the tab with its title, under a rule.
private struct HealthSection<Content: View>: View {
    let title: String
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title)
                .font(Theme.text(.bodyMedium))
                .foregroundStyle(Theme.text)
            content()
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
    }
}

/// ErrorBlock shows the error lines whole, one per line, in a mono block
/// that the person can select and copy: the lines name the file and the
/// cause in the engine's words, and are never reworded (ruling R196). It
/// folds after 20 lines, as a group of inputs folds after 5.
private struct ErrorBlock: View {
    let lines: [String]
    @State private var open = false

    private static let foldAfter = 20

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            let shown = open ? lines : Array(lines.prefix(Self.foldAfter))
            Text(shown.joined(separator: "\n"))
                .font(Theme.text(.code))
                .foregroundStyle(Theme.soft)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.ground))
                .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.border))
            if !open, lines.count > Self.foldAfter {
                MoreButton(count: lines.count - Self.foldAfter) { open = true }
            }
        }
    }
}

/// MoreButton opens the rest of a folded list.
private struct MoreButton: View {
    let count: Int
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text("\(count) more")
                .font(Theme.text(.smallMedium))
                .foregroundStyle(Theme.accent)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

/// NotCheckedGroup is the inputs of one reason: the sentence, and the code
/// in small mono text when the engine gave no sentence for it, so the
/// person can still look the code up. It folds after 5 items, because the
/// owner's Mac has many apps that the mapping does not know (ruling R196).
private struct NotCheckedGroup: View {
    let group: HealthPage.Group
    @State private var open = false

    private static let foldAfter = 5

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(group.sentence)
                .font(Theme.text(.smallMedium))
                .foregroundStyle(Theme.soft)
                .fixedSize(horizontal: false, vertical: true)
            if !group.known {
                Text(group.reason)
                    .font(Theme.text(.code))
                    .foregroundStyle(Theme.quiet)
                    .textSelection(.enabled)
            }
            let shown = open ? group.items : Array(group.items.prefix(Self.foldAfter))
            ForEach(Array(shown.enumerated()), id: \.offset) { _, item in
                NotCheckedItem(item: item)
            }
            if !open, group.items.count > Self.foldAfter {
                MoreButton(count: group.items.count - Self.foldAfter) { open = true }
            }
        }
        .padding(.bottom, 6)
    }
}

/// NotCheckedItem is one input: its name, and where it is. The home folder
/// shows as ~, as in the Code folders tab, and the full place is the help
/// text.
private struct NotCheckedItem: View {
    let item: NotCheckedEntry

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(item.name)
                .font(Theme.text(.body))
                .foregroundStyle(Theme.text)
                .lineLimit(1)
                .truncationMode(.middle)
                .layoutPriority(1)
            if !item.location.isEmpty, item.location != item.name {
                Text((item.location as NSString).abbreviatingWithTildeInPath)
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.muted)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .help(item.location)
            }
            Spacer(minLength: 0)
        }
        .textSelection(.enabled)
    }
}

/// ScanNowAction starts a scan through the app's scheduler, as "Scan now"
/// in the popover does, so the Health tab never starts a second engine
/// process. It is a type and not a bare closure, as SwiftUI's own
/// OpenURLAction is, because the compiler warns that a bare closure in the
/// environment may draw its readers again on every change.
public struct ScanNowAction: Sendable {
    private let run: @MainActor @Sendable () -> Void

    public init(_ run: @escaping @MainActor @Sendable () -> Void) {
        self.run = run
    }

    @MainActor func callAsFunction() {
        run()
    }
}

extension EnvironmentValues {
    /// scanNow is the app's "Scan now". The app sets it on the Settings
    /// window; nil, in a test or a preview, shows no button. It is
    /// an environment value so that the window's tabs need no new parameter
    /// on the way down.
    @Entry public var scanNow: ScanNowAction? = nil
}
