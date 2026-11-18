import SwiftUI

// The Health tab of the Settings window (app stages 3 and 4 plan, Task 18;
// rulings R193 and R196), a grouped form with a verdict first since the
// redesign (R699, R701; mockup 6.4): the light of R309 with "Flare is
// working" or "Flare needs attention" and "Scan Now"; then the last scan,
// the age of the data with where the feed comes from (R317), and why the
// last scan ran (R592) as label and value; then "Problems", one row per
// kind (the causes of old data of R297 and R318, the stale shards, the
// parts that failed, the error lines and the footer error), each opening to
// its raw lines; then "Not checked", one row per reason with its sentence
// and count, opening to its inputs; then "Copy the technical details". The
// rows come from Present/Health.swift; this view only lays them out. Paths
// show only here, in the app on this Mac.

/// HealthRow names a row of the tab that opens, so the tab can keep which
/// rows are open, and a test can draw one open.
enum HealthRow: Hashable {
    /// A row of "Problems", by its kind (HealthProblemKind.rowKey).
    case problem(String)
    /// A row of "Not checked", by its reason code.
    case notChecked(String)
}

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
    /// The rows that show open. Every row starts closed, so the verdict and
    /// the plain words come first, and the raw lines are one click away.
    @State private var open: Set<HealthRow>

    /// Makes the tab with the rows `open` open (a render test shows an open
    /// row; the app starts with none).
    init(
        presenter: Presenter, now: @escaping () -> Date, store: (any ChoiceStore)? = nil,
        navigation: SettingsNavigation, open: Set<HealthRow> = []
    ) {
        self.presenter = presenter
        self.now = now
        self.store = store
        self.navigation = navigation
        _open = State(initialValue: open)
    }

    var body: some View {
        // The ages are words such as "2 min ago", so the tab draws them
        // again each minute while the window is open.
        TimelineView(.periodic(from: .now, by: 60)) { _ in
            content(page: healthPage(presenter.output), now: now())
        }
    }

    private func content(page: HealthPage, now: Date) -> some View {
        let screen = presenter.screen
        let problems = healthProblems(page: page, screen: screen, now: now)
        let verdict = healthVerdict(
            page: page, problems: problems, laterScanGaveNoOutput: screen.laterScanGaveNoOutput,
            scanFailed: screen.scanFailed, now: now)
        let rows = notCheckedRows(page: page, sentence: page.sentence(of:))
        // The form is the Settings pane of R699: on macOS 15 the window opens
        // at its height and follows it when a scan adds a row (R676), and in
        // a window that gives it less height, as R296 saw, the whole form
        // scrolls, so no line is cut (R380).
        return SettingsForm(scrolls: { scroll($0, page: page) }, scrollAsk: navigation.healthPart) {
            Section {
                VerdictRow(
                    verdict: verdict, lines: verdictLines(verdict, page: page, screen: screen, now: now),
                    offersScan: offersScanNow(page: page, problems: problems, now: now), scanning: screen.scanning)
                    // The verdict is the top of the page. The first group has
                    // no header, so it starts at the same place as the first
                    // group of every tab (R731).
                    .id(HealthPart.top)
                if let lastScan = page.lastScan {
                    facts(page: page, lastScan: lastScan, now: now)
                }
            }
            if !problems.isEmpty {
                Section {
                    ForEach(problems, id: \.kind.rowKey) { problem in
                        HealthFoldRow(
                            words: problem.words, note: problemNote(problem.kind), count: nil,
                            hasDetail: !problem.detail.isEmpty, isOpen: binding(.problem(problem.kind.rowKey))
                        ) {
                            RawLines(lines: problem.detail)
                        }
                        // The footer warning of a failed part names this row
                        // (footerPart); the case keeps its first name.
                        .id(problem.kind.rowKey == partFailedKey ? AnyHashable(HealthPart.failedAreas) : problem.kind.rowKey)
                    }
                } header: {
                    FormHeader(verdict.heading)
                }
            }
            if !rows.isEmpty {
                Section {
                    ForEach(rows, id: \.reason) { row in
                        HealthFoldRow(
                            words: row.words, note: otherReasonsNote(row), count: row.count, hasDetail: true,
                            isOpen: binding(.notChecked(row.reason))
                        ) {
                            NotCheckedItems(items: page.notChecked.first { $0.reason == row.reason }?.items ?? [])
                        }
                        .id(HealthPart.notChecked(reason: row.reason))
                    }
                } header: {
                    FormHeader("Not checked")
                }
            }
            Section {
            } footer: {
                // The button starts at the left edge of the groups, as the
                // mockup draws it, and not in the middle of the footer.
                CopyDetailsButton { technicalDetails(page: page, screen: screen, now: now) }
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    /// facts are the three rows under the verdict, as label and value
    /// (R701): the last scan, the age of the data with where it comes from
    /// (R317), and why the last scan ran, only when the app knows (R592).
    @ViewBuilder
    private func facts(page: HealthPage, lastScan: Date, now: Date) -> some View {
        LabeledContent("Last scan") {
            Text(checkedAgo(lastScan, now: now))
                .foregroundStyle(Theme.muted)
        }
        LabeledContent {
            // The value is warm for old data, which includes an expired feed
            // before 3 days, so it agrees with the light (R263, R318).
            Text(dataAgeValue(page, now: now))
                .foregroundStyle(dataIsOld(page, now: now) ? Theme.apricot : Theme.muted)
        } label: {
            VStack(alignment: .leading, spacing: 2) {
                Text("Vulnerability data")
                // An older engine does not say where the data comes from,
                // and the line does not show.
                if let feed = feedLine(page) {
                    FormSubtitle(feed)
                        .textSelection(.enabled)
                }
            }
        }
        if let reason = reasonWords(store.flatMap(ScanReasonRecord.load(from:)), lastScan: page.lastScan) {
            LabeledContent("Why the last scan ran") {
                Text(reason)
                    .foregroundStyle(Theme.muted)
                    .multilineTextAlignment(.trailing)
            }
        }
    }

    /// verdictLines are the small lines under the verdict: the count of the
    /// problems, then what the tab says with no output (R170), or the clear
    /// line of R262 when nothing that Flare knows says otherwise.
    private func verdictLines(_ verdict: HealthVerdict, page: HealthPage, screen: Screen, now: Date) -> [String] {
        var lines = verdict.line.map { [$0] } ?? []
        if page.lastScan == nil {
            lines.append(noOutputWords(screen))
        } else if showsClearLine(page: page, footerError: screen.footerError, now: now) {
            lines.append(HealthPage.clearWords)
        }
        return lines
    }

    private func binding(_ row: HealthRow) -> Binding<Bool> {
        Binding(
            get: { open.contains(row) },
            set: { isOpen in
                if isOpen {
                    open.insert(row)
                } else {
                    open.remove(row)
                }
            })
    }

    /// scroll moves the tab to the part that the navigation asks for, and
    /// clears it, so the part is used once and a later visit keeps the
    /// person's own place (R676). A part that the page does not show, such
    /// as a group that a new scan removed, gives the top. The row of the
    /// part opens, so the person lands on its lines and not only on its
    /// words (builder), and at the top the row of a failed scan opens.
    private func scroll(_ proxy: ScrollViewProxy, page: HealthPage) {
        guard let asked = navigation.healthPart else { return }
        navigation.healthPart = nil
        let part = shownPart(asked, on: page)
        switch part {
        case .notChecked(let reason): open.insert(.notChecked(reason))
        case .failedAreas: open.insert(.problem(partFailedKey))
        case .top:
            // A failed scan sends the person to the top (footerPart), where
            // its row is right under the verdict; the row opens too, so the
            // engine's words of the failure show as the lines of a failed
            // part do (review of R742).
            if presenter.screen.scanFailed {
                open.insert(.problem(HealthProblemKind.lastScanFailed.rowKey))
            }
        }
        // The rows are laid out only after this turn when the tab has just
        // appeared, and a scroll before that has no place to go. The form
        // draws its first group below a margin of 20 points, and the verdict
        // is the first row of that group, so a top anchor would scroll the
        // margin out of view. The bottom anchor puts the verdict at the
        // bottom of the window, which asks for a scroll above the start, and
        // the scroll stops at the start: the tab shows as it opens.
        Task { @MainActor in
            proxy.scrollTo(part, anchor: part == .top ? .bottom : .top)
        }
    }
}

extension HealthProblemKind {
    /// rowKey names the row of a kind. Each data cause and each other kind
    /// is at most one row, so the key is unique in the group.
    var rowKey: String {
        switch self {
        case .data(.feedNotPublished): "feedNotPublished"
        case .data(.notScannedSince): "notScannedSince"
        case .data(.partsNotUpdated): "partsNotUpdated"
        case .data(.feedExpired): "feedExpired"
        case .data(.feedNotRead): "feedNotRead"
        case .partFailed: "partFailed"
        case .errors: "errors"
        case .lastScanFailed: "lastScanFailed"
        }
    }
}

/// partFailedKey is the row key of the failed parts, the row that the
/// footer warning "Part of the scan failed" opens at.
private let partFailedKey = HealthProblemKind.partFailed(area: "").rowKey

/// VerdictRow is the first row of the tab (R701): the light of R309, the
/// verdict and its small lines, and "Scan Now" at the right when a scan can
/// help (R297), a neutral button of the row size as the mockup draws it. A neutral button has its
/// fill, so its padding is inside the button and not an indent, as the plain
/// "Scan now" of the old tab had (Task 3 review).
private struct VerdictRow: View {
    let verdict: HealthVerdict
    let lines: [String]
    /// True when a scan can help (offersScanNow).
    let offersScan: Bool
    /// True while a scan runs, so "Scan Now" shows "Scanning…" as in the
    /// popover header.
    let scanning: Bool
    @Environment(\.scanNow) private var scanNow

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                if let light = verdict.light {
                    Image(systemName: light.symbol)
                        .font(.system(size: 12))
                        .foregroundStyle(light.color)
                        .help(light.label)
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(verdict.words)
                        .font(Theme.text(.bodyMedium))
                        .foregroundStyle(Theme.text)
                    ForEach(lines, id: \.self) { line in
                        FormSubtitle(line)
                    }
                }
            }
            // VoiceOver reads the verdict, the level of the light and the
            // lines as one heading, so the level is never read apart from
            // what it is about; "Scan Now" stays a button of its own.
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(([verdict.words] + (verdict.light.map { [$0.label] } ?? []) + lines).joined(separator: ". "))
            .accessibilityAddTraits(.isHeader)
            .frame(maxWidth: .infinity, alignment: .leading)
            // The button shows only when a scan can help (R297, kept by the
            // controller's ruling of the Task 9 review): never on a clean
            // page, and never when only the feed's publisher can make the
            // data newer, whose row says "A scan cannot fix this.". While a
            // scan runs it stays, to show "Scanning…" until the scan ends.
            if let scanNow, offersScan || scanning {
                ScanNowButton(scanning: scanning, words: "Scan Now", look: .neutral, size: .inRow) { scanNow() }
                    .fixedSize()
            }
        }
    }
}

/// The look of each level of the light (ruling R309). Each level has its
/// own glyph and words as well as its color, so a person who cannot tell
/// the colors apart, or who uses VoiceOver, still reads the level. The
/// glyphs are filled, and yellow is a triangle, so the three levels differ
/// in shape.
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

/// HealthFoldRow is a row of "Problems" or "Not checked" (R701): its plain words,
/// an optional second line and count, and a chevron when it has something
/// to open. The whole row is one button, so it is reachable by keyboard, and
/// it says "collapsed" or "expanded" to VoiceOver (proposal 4.5). It opens
/// with no animation, as the folds of the plan and the Docker group do, so
/// the window that follows the form's height never moves with it.
struct HealthFoldRow<Detail: View>: View {
    let words: String
    let note: String?
    let count: Int?
    let hasDetail: Bool
    @Binding var isOpen: Bool
    @ViewBuilder let detail: () -> Detail

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if hasDetail {
                Button {
                    isOpen.toggle()
                } label: {
                    label
                }
                .buttonStyle(.plain)
                .help(isOpen ? "Hide the details" : "Show the details")
                .accessibilityValue(isOpen ? "expanded" : "collapsed")
                if isOpen {
                    detail()
                }
            } else {
                label
            }
        }
    }

    private var label: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(words)
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
                if let note {
                    FormSubtitle(note)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let count {
                Text("\(count)")
                    .monospacedDigit()
                    .foregroundStyle(Theme.muted)
            }
            if hasDetail {
                Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(Theme.faint)
                    .frame(width: 14)
            }
        }
        // A row that opens shows the fill of R733 under the pointer, a
        // little wider and taller than its words, as the selected folder
        // of the Folders tab; the fill stays inside the row of the form.
        .hoverFill(.row, radius: 5, outset: 6, outsetY: 4, active: hasDetail)
        .contentShape(Rectangle())
    }
}

/// RawLines shows the raw lines of a problem whole, one per line, in a mono
/// block that the person can select and copy: they name the file and the
/// cause in the engine's words, and are never reworded (ruling R196).
private struct RawLines: View {
    let lines: [String]

    var body: some View {
        Text(lines.joined(separator: "\n"))
            .font(Theme.text(.code))
            .foregroundStyle(Theme.soft)
            .textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.ground))
            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.border))
    }
}

/// NotCheckedItems is the inputs of one reason, every one of them: the row
/// that opens them already said how many there are.
private struct NotCheckedItems: View {
    let items: [NotCheckedEntry]

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(Array(items.enumerated()), id: \.offset) { _, item in
                NotCheckedItem(item: item)
            }
        }
    }
}

/// NotCheckedItem is one input: its name, and where it is. The home folder
/// shows as ~, as in the Code Folders tab, and the full place is the help
/// text.
private struct NotCheckedItem: View {
    let item: NotCheckedEntry

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(item.name)
                .font(Theme.text(.small))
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

/// CopyDetailsButton copies one text with every raw line of the tab for a
/// report (R701), and says "Copied" in its place for 2 seconds (R691). The
/// text is made at the click, so it has the lines of that moment.
private struct CopyDetailsButton: View {
    let text: () -> String

    private var copied = CopiedFlag(for: .seconds(2))

    init(text: @escaping () -> String) {
        self.text = text
    }

    var body: some View {
        Button {
            Opener.copy(text())
            copied.show()
        } label: {
            CopyLabel(words: "Copy the technical details", isOn: copied.isOn)
        }
        .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
        .fixedSize()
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
