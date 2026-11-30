import AppKit
import SwiftUI

// The welcome window at the first launch (welcome design, sections 5 and 6).
// One page shows at a time, with "Back" and the page dots at the bottom left
// (R776) and the buttons at the bottom right. The view holds no setting:
// each press goes to WelcomeModel, which changes the setting through the
// model that owns it (spec 5). The colors and the type come from PanelTheme
// only (plan of the two-part panel, Task 14), after the welcome window of
// the prototype that the owner approved on 2026-11-28, so the window has the
// look of the panel and a dark and a light form (R706). The buttons are the
// shared ones of Views/, which have the colors of the panel's buttons since
// plan Task 16.

/// welcomeSize is the fixed size of the welcome window in points (spec 5).
/// Every page fits it, so the window never changes its size between pages
/// and the buttons never move under the pointer. The height is the tallest
/// page, the done page with a failed folder save and the agent switch, and
/// a margin of about 10, rounded (owner, 2026-11-24: the window was too
/// tall for its content; R781). The margin is for a font that draws a
/// point taller on another macOS: a real window cuts what does not fit. The
/// render test fails when a page no longer fits.
public let welcomeSize = CGSize(width: 480, height: 390)

/// WelcomeView draws the pages of the welcome window: five, or the Login
/// page and Done for a welcome of the Login page only (R747), with "Back"
/// on each page after the first (R776).
public struct WelcomeView: View {
    @ObservedObject var model: WelcomeModel
    let presenter: Presenter
    let openFlare: () -> Void
    let openFolders: () -> Void
    let icon: NSImage?
    /// True when the view takes the height of its content in place of the
    /// fixed height of the window. Only the render test sets it, to check
    /// that every page fits `welcomeSize`: in the fixed frame a page that is
    /// too tall is cut or hidden by the footer strip, and the size still
    /// matches.
    var naturalHeight = false

    /// The press of the main button that runs. It names its page, because
    /// on the notifications page the press waits for the macOS dialog while
    /// "Not now" moves on: the main button of the next page must work at
    /// once, and only a second click on the same page is held back.
    @State private var press: Press?

    private struct Press: Equatable {
        let page: WelcomePage
        let id: UUID
    }

    /// Makes the view. `openFlare` closes the window and opens the popover;
    /// `openFolders` opens the Folders tab of the Settings window, for code
    /// folders that the engine did not store (spec 7).
    public init(
        model: WelcomeModel, presenter: Presenter, openFlare: @escaping () -> Void,
        openFolders: @escaping () -> Void
    ) {
        self.init(
            model: model, presenter: presenter, openFlare: openFlare, openFolders: openFolders,
            icon: AboutTab.bundleIcon())
    }

    /// Makes the view with a fixed icon. A test runs from no app bundle,
    /// where macOS gives the generic icon of a program, so it passes the
    /// committed icon, and the render never depends on the test runner.
    init(
        model: WelcomeModel, presenter: Presenter, openFlare: @escaping () -> Void,
        openFolders: @escaping () -> Void, icon: NSImage?
    ) {
        self.model = model
        self.presenter = presenter
        self.openFlare = openFlare
        self.openFolders = openFolders
        self.icon = icon
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            // 12 points under the page, and 12 above and below the buttons
            // of the footer strip, as the prototype's `.welcome-foot`. The
            // page and the footer together take the room that R781 gave
            // them, so every page has the height that it had.
            page
                .padding(.horizontal, 32)
                .padding(.top, 32)
                .padding(.bottom, 12)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            bottomBar
        }
        .frame(width: welcomeSize.width, height: naturalHeight ? nil : welcomeSize.height)
        // The ground of the pane of the panel (the prototype's `.win`).
        .background(PanelTheme.ink1)
    }

    @ViewBuilder private var page: some View {
        switch model.page {
        case .welcome:
            WelcomeIntroPage(icon: icon)
        case .code:
            WelcomeCodePage(model: model)
        case .notifications:
            WelcomeNotificationsPage()
        case .login:
            WelcomeLoginPage(model: model)
        case .done:
            WelcomeDonePage(model: model, presenter: presenter, openFolders: openFolders)
        }
    }

    private var bottomBar: some View {
        HStack(spacing: 8) {
            // "Back" sits at the left, away from the main button, as in the
            // assistants of macOS (R776). The first page has none. It is off
            // while a move of the model waits, and while a press of this
            // page's main button runs (the macOS dialog of the
            // Notifications page), so a late end never moves a page that
            // the person left. It never stops the folder save, which runs
            // in a task of the model.
            if !model.shown.isEmpty {
                Button("Back") { model.back() }
                    .buttonStyle(FlareButtonStyle(.neutral))
                    .disabled(!model.canGoBack || press?.page == model.page)
                    .help("Go to the previous page")
                    .padding(.trailing, 4)
            }
            WelcomeDots(page: model.page, pages: model.pages)
            Spacer(minLength: 0)
            if let words = secondaryWords {
                Button(words) { model.skip() }
                    .buttonStyle(FlareButtonStyle(.plain))
            }
            Button(mainWords, action: pressMain)
                .buttonStyle(FlareButtonStyle(.main))
                .keyboardShortcut(.defaultAction)
                .disabled(press?.page == model.page)
        }
        // The same side margin as the page above, so the edges of the
        // buttons line up with the text and the boxes of every page.
        .padding(.horizontal, 32)
        .padding(.vertical, 12)
        // The strip of the prototype's `.welcome-foot`: the ground and the
        // top hairline of the panel's action bar, which has the same rule
        // in the prototype, so the two footers agree.
        .frame(maxWidth: .infinity)
        .background(PanelTheme.actionBarFill)
        .overlay(alignment: .top) {
            Rectangle().fill(PanelTheme.line).frame(height: 1)
        }
    }

    /// The words of the main button of each page (spec 6).
    private var mainWords: String {
        switch model.page {
        case .notifications: "Turn On Notifications"
        case .done: "Open Flare"
        case .welcome, .code, .login: "Continue"
        }
    }

    /// The words of the plain button next to the main one, or nil for a page
    /// with none: the welcome page has nothing to skip, and the login page
    /// has its switch.
    private var secondaryWords: String? {
        switch model.page {
        case .code: "Skip"
        case .notifications: "Not now"
        case .welcome, .login, .done: nil
        }
    }

    /// pressMain runs the main button. A press of the model runs in a task,
    /// and the button stays disabled until it ends. A later end of an older
    /// press does not clear a newer one. The press of the welcome page can
    /// end in one turn, when the folder suggestions are found already, too
    /// soon to hold back the second click of a double click, so that click
    /// and a held Return are dropped by their event.
    private func pressMain() {
        if isRepeatedPress(NSApp?.currentEvent) { return }
        if model.page == .done {
            openFlare()
            return
        }
        guard press?.page != model.page else { return }
        let current = Press(page: model.page, id: UUID())
        press = current
        Task {
            await model.next()
            if press == current { press = nil }
        }
    }
}

/// isRepeatedPress is true for the event of a press that the person did not
/// mean as a new press: the second or third click of a quick series, or a
/// Return that the keyboard repeats because the key is held. Without it, a
/// double click on "Continue" of the welcome page would also press
/// "Continue" of the code page and confirm folders that the person has not
/// seen (R744).
func isRepeatedPress(_ event: NSEvent?) -> Bool {
    guard let event else { return false }
    switch event.type {
    case .leftMouseDown, .leftMouseUp: return event.clickCount > 1
    case .keyDown: return event.isARepeat
    default: return false
    }
}

/// welcomeRepoWords gives the count of a code row, or nil when the row says
/// none. A folder that the person chose was not counted (nil), and "0 Git
/// repos" would read as a warning about a folder that may still hold code.
/// The suggestions stop counting at the limit, so the limit reads as "or
/// more".
func welcomeRepoWords(_ count: Int?) -> String? {
    guard let count, count > 0 else { return nil }
    if count >= FolderSuggestions.countLimit { return "\(FolderSuggestions.countLimit)+ Git repos" }
    return count == 1 ? "1 Git repo" : "\(count) Git repos"
}

/// WelcomeDots shows which page shows, of the pages of this welcome: five,
/// or two for a welcome of the Login page only (R747). They are a picture of
/// the place in the welcome, so VoiceOver reads them as one line. Their
/// colors are those of the prototype's `.welcome-foot .dots`.
private struct WelcomeDots: View {
    let page: WelcomePage
    let pages: [WelcomePage]

    var body: some View {
        let index = pages.firstIndex(of: page) ?? 0
        HStack(spacing: 6) {
            ForEach(pages.indices, id: \.self) { i in
                Circle()
                    .fill(i == index ? PanelTheme.accent : PanelTheme.softHi)
                    .frame(width: 6, height: 6)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Page \(index + 1) of \(pages.count)")
    }
}

/// WelcomeTitle is the title of a page, with its lines under it. The title
/// has the look of the heading of a calm pane of the panel (`CalmPane`),
/// the size nearest to the prototype's `.welcome h2` (21 points, weight
/// 650); the lines are the prototype's `.welcome p`.
private struct WelcomeTitle: View {
    let title: String
    let lines: [String]

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(title)
                .font(PanelTheme.font(.heading, .semibold))
                .tracking(-0.3)
                .foregroundStyle(PanelTheme.t1)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
            ForEach(lines, id: \.self) { line in
                Text(line)
                    .font(PanelTheme.font(.body))
                    .foregroundStyle(PanelTheme.t2)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }
}

/// WelcomeIntroPage is page 1 (spec 6.1). The Mac scan runs already, and
/// the page says so without its progress.
private struct WelcomeIntroPage: View {
    let icon: NSImage?

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            // The slot keeps its size with no icon, so the page has one
            // height in a test and in the app.
            Group {
                if let icon {
                    Image(nsImage: icon).resizable().interpolation(.high)
                } else {
                    Color.clear
                }
            }
            .frame(width: 64, height: 64)
            // The icon has the margin of Apple's icon grid, 100 of 1024
            // pixels at each side, so it moves left by that margin to line
            // up with the title.
            .padding(.leading, -6)
            .accessibilityHidden(true)
            WelcomeTitle(
                title: "Welcome to Flare",
                lines: [
                    "Flare finds known vulnerabilities in the apps, tools, code dependencies and Docker images on this Mac, and tells you what to fix first.",
                    // The words of the first privacy point of the done page
                    // (R777): the window also offers agent access, so it
                    // must not say that the list never leaves the Mac.
                    welcomePrivacyPoints[0],
                ])
            // The small quiet line of the prototype's `.lockline`.
            Text("Flare is checking your Mac now.")
                .font(PanelTheme.font(.label))
                .foregroundStyle(PanelTheme.t3)
        }
    }
}

/// WelcomeCodePage is page 2 (spec 6.2): the folders that may hold code,
/// each with a checkbox, and the folder picker.
private struct WelcomeCodePage: View {
    @ObservedObject var model: WelcomeModel

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            WelcomeTitle(
                title: "Which folders hold your code?",
                lines: ["Flare reads the lock files and Dockerfiles in these folders. It changes nothing."])
            if !model.rows.isEmpty {
                // The rows show in full while they fit; a long list scrolls
                // inside the page, so the window keeps its fixed size.
                // The box is drawn around the scroll view, so a list that
                // scrolls keeps its border and its round corners.
                ViewThatFits(in: .vertical) {
                    rowList
                    ScrollView { rowList }
                }
                // The well and the hairline of the panel's command box, as
                // the setup block of the Agent Access tab.
                .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                .background(PanelTheme.well, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(PanelTheme.line))
            }
            Button("Choose a folder…") {
                Task { await model.chooseFolder() }
            }
            .buttonStyle(FlareButtonStyle(.neutral))
            .help("Choose a folder that holds code")
        }
    }

    private var rowList: some View {
        VStack(spacing: 0) {
            ForEach(Array(model.rows.enumerated()), id: \.element.id) { index, row in
                if index > 0 { Rule(color: PanelTheme.line) }
                WelcomeCodeRow(row: row) { model.toggle(row.path) }
            }
        }
    }
}

/// WelcomeCodeRow is one folder of the code page: a checkbox, the path with
/// `~` for the home folder and the count of its Git repos. A folder under
/// Documents, Desktop or Downloads says that macOS will ask (spec 6.2).
private struct WelcomeCodeRow: View {
    let row: WelcomeRow
    let toggle: () -> Void

    var body: some View {
        // The whole row is the label of the checkbox, so a click on the
        // path or the count selects it too.
        Toggle(isOn: Binding(get: { row.selected }, set: { _ in toggle() })) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 8) {
                    // A path is body text, not the name of a setting, so it
                    // has the regular weight. It is the main text of its
                    // row here, so it is `t1`.
                    Text((row.path as NSString).abbreviatingWithTildeInPath)
                        .font(PanelTheme.font(.body))
                        .foregroundStyle(PanelTheme.t1)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Spacer(minLength: 0)
                    if let words = welcomeRepoWords(row.repoCount) {
                        Text(words)
                            .font(PanelTheme.font(.label))
                            .monospacedDigit()
                            .foregroundStyle(PanelTheme.t3)
                    }
                }
                if row.protected {
                    Text("macOS asks whether Flare may read this folder. Choose Allow, or Flare cannot check this code.")
                        .font(PanelTheme.font(.label))
                        .foregroundStyle(PanelTheme.t3)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .toggleStyle(.checkbox)
        .tint(PanelTheme.accent)
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
    }
}

/// WelcomeNotificationsPage is page 3 (spec 6.3). The words follow the alert
/// rule R69: only a problem of the Urgent tab interrupts, and the rest waits
/// for the daily summary, at the standard time while the person has not
/// chosen another.
private struct WelcomeNotificationsPage: View {
    var body: some View {
        let time = SummaryTime.standard
        VStack(alignment: .leading, spacing: 16) {
            WelcomeTitle(
                title: "Flare tells you when something needs action",
                lines: [
                    "Flare notifies you at once only for a problem that needs action now.",
                    "The rest comes in one summary a day, at \(time.hour):\(String(format: "%02d", time.minute)).",
                ])
        }
    }
}

/// WelcomeLoginPage is page 4 (spec 6.4). Outside the Applications folders
/// macOS refuses a login item, so the switch is off and disabled there, and
/// a line says how to make it work.
private struct WelcomeLoginPage: View {
    @ObservedObject var model: WelcomeModel

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            WelcomeTitle(
                title: "Start Flare when you log in?",
                lines: ["Flare checks in the background. If it does not run, it cannot tell you about a new problem."])
            VStack(alignment: .leading, spacing: 6) {
                // One labeled control, as the switches of Settings (R662), so
                // VoiceOver reads the label once, with the switch.
                // The name of the setting has the look of a row's label in
                // Settings (13 points, medium), where the same switch shows.
                LabeledContent {
                    Toggle("Start Flare at login", isOn: $model.startAtLogin)
                        .labelsHidden()
                        .toggleStyle(.switch)
                        .tint(PanelTheme.accent)
                        .disabled(!model.loginAvailable)
                } label: {
                    Text("Start Flare at login")
                        .font(PanelTheme.font(.body, .medium))
                        .foregroundStyle(PanelTheme.t1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(PanelTheme.well, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(PanelTheme.line))
                if !model.loginAvailable {
                    Text("Move Flare to the Applications folder and open it again. Flare can start at login only from there.")
                        .font(PanelTheme.font(.label))
                        .foregroundStyle(PanelTheme.t3)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }
}

/// WelcomeDonePage is page 5 (spec 6.5). It alone reads the presenter, so
/// a scan result redraws only this page. Its status lines say that the
/// first scan runs and what happens to the code folders
/// (`welcomeDoneLines`); then come the two privacy points and the switch of
/// agent access (owner, 2026-11-24; R777, R778).
private struct WelcomeDonePage: View {
    @ObservedObject var model: WelcomeModel
    @ObservedObject var presenter: Presenter
    let openFolders: () -> Void

    var body: some View {
        // The gaps of this page are a little smaller than those of the other
        // pages (10 and 6, not 12 and 8): it is the tallest page, and the
        // window keeps a margin under it for a font that draws a point
        // taller on another macOS (`welcomeSize`).
        VStack(alignment: .leading, spacing: 10) {
            MenuBarPointer()
            VStack(alignment: .leading, spacing: 6) {
                // The look of the title of every other page (WelcomeTitle).
                Text("Flare is in the menu bar")
                    .font(PanelTheme.font(.heading, .semibold))
                    .tracking(-0.3)
                    .foregroundStyle(PanelTheme.t1)
                    .accessibilityAddTraits(.isHeader)
                ForEach(welcomeDoneLines(screen: presenter.screen, folders: model.folders), id: \.self) { line in
                    Text(line)
                        .font(PanelTheme.font(.body))
                        .foregroundStyle(PanelTheme.t2)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let failed = welcomeFoldersFailedRow(model.folders) {
                    // The button sits in the row of its line, in the size of
                    // a button in a row, so the page needs no row for it and
                    // the window can stay short (R781).
                    HStack(spacing: 12) {
                        Text(failed)
                            .font(PanelTheme.font(.body))
                            .foregroundStyle(PanelTheme.t2)
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 0)
                        Button("Open Settings", action: openFolders)
                            .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                            .fixedSize()
                            .help("Open the Folders tab of Settings")
                    }
                }
            }
            WelcomePrivacyPoints()
            if let agent = model.agent {
                WelcomeAgentSwitch(model: model, agent: agent)
            }
        }
    }
}

/// WelcomePrivacyPoints are the two privacy points of the done page (R777),
/// as two short lines of text with no glyph: the welcome shows no icon but
/// the app icon and the menu bar picture (owner, 2026-11-24; R780).
private struct WelcomePrivacyPoints: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(welcomePrivacyPoints, id: \.self) { line in
                Text(line)
                    .font(PanelTheme.font(.label))
                    .foregroundStyle(PanelTheme.t2)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }
}

/// WelcomeAgentSwitch is the switch of agent access on the done page
/// (R778). It shows the state that the engine reports, read as the Agent
/// Access tab reads it, and changes it through the welcome model, which
/// asks with the dialog of R191 before access goes on. The setup of an
/// agent stays in Settings; the line under the switch points there.
private struct WelcomeAgentSwitch: View {
    let model: WelcomeModel
    @ObservedObject var agent: AgentModel

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            // One labeled control, as the login switch, so VoiceOver reads
            // the label once, with the switch. The words are those of the
            // Settings tab, so the person finds the same switch there.
            // The name of the setting has the look of a row's label in
            // Settings (13 points, medium), and the line under it the look
            // of a second line there (12 points, `t3`).
            LabeledContent {
                Toggle("Let agents read what Flare found", isOn: isOn)
                    .labelsHidden()
                    .toggleStyle(.switch)
                    .tint(PanelTheme.accent)
                    .disabled(agent.busy)
            } label: {
                Text("Let agents read what Flare found")
                    .font(PanelTheme.font(.body, .medium))
                    .foregroundStyle(PanelTheme.t1)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .background(PanelTheme.well, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(PanelTheme.line))
            Text(welcomeAgentLine(on: agent.on, waitingToTurn: agent.waitingToTurn, problem: agent.problem))
                .font(PanelTheme.font(.label))
                .foregroundStyle(PanelTheme.t3)
                .fixedSize(horizontal: false, vertical: true)
        }
        // A terminal or the Settings tab can change the access, so the
        // switch reads it each time the page shows, as the tab does.
        .task { await agent.load() }
    }

    /// isOn turns access on only through the welcome model, which shows
    /// the dialog first; the switch stays off until the engine says that
    /// access is on.
    private var isOn: Binding<Bool> {
        Binding(
            get: { agent.on },
            set: { wanted in Task { await model.setAgentAccess(wanted) } })
    }
}

/// welcomeAgentLine gives the line under the agent switch of the done
/// page (R778): what the switch means, and with access on where an agent
/// is connected; else the wait for a scan, or a problem. Every line is a
/// fixed sentence of at most two rows, so the page keeps one height and
/// fits the window. A problem gets no text of the engine, whose reason or
/// error line can be of any length; the switch of the Agent Access tab
/// says why when the person uses it there, with the terminal command of a
/// refusal (R189).
func welcomeAgentLine(on: Bool, waitingToTurn: Bool?, problem: FoldersProblem?) -> String {
    if let waitingToTurn {
        return agentWaitLine(turningOn: waitingToTurn)
            + (waitingToTurn ? " Your agent then sends what it reads to its AI provider." : "")
    }
    if problem != nil {
        return "Flare could not read or change agent access here. Use the switch in Settings, Agent Access, which says why."
    }
    // Each line says that the agent sends what it reads off the Mac, as the
    // dialog of R191 does, because the privacy points above it say what
    // Flare never sends.
    return on
        ? "An agent on this Mac can read what Flare found and send it to its AI provider. To connect one, open Settings, Agent Access."
        : "With this on, an agent on this Mac, such as Claude, can read what Flare found and send it to its AI provider. You can change it in Settings."
}

/// MenuBarPointer is a small picture of the right end of the menu bar with
/// the Flare icon in it and an arrow toward it, so the person knows where
/// the window went after it closes (spec 6.5). The other menu bar items are
/// plain bars, because their icons are not Flare's to draw.
private struct MenuBarPointer: View {
    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            Spacer(minLength: 0)
            VStack(alignment: .trailing, spacing: 6) {
                HStack(spacing: 14) {
                    // The other items are marks, not words, so they take
                    // the color of marks (`t4`), as soft as before.
                    ForEach([18, 26, 14], id: \.self) { width in
                        Capsule().fill(PanelTheme.t4.opacity(0.5)).frame(width: CGFloat(width), height: 6)
                    }
                    // The Flare item is lit as a selected part of the panel
                    // is (`accentTint`).
                    Image(nsImage: MenuIcon.image(for: .idle))
                        .renderingMode(.template)
                        .foregroundStyle(PanelTheme.t1)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 3)
                        .background(PanelTheme.accentTint, in: RoundedRectangle(cornerRadius: 5, style: .continuous))
                    Text("9:41")
                        .font(PanelTheme.font(.label, .medium))
                        .foregroundStyle(PanelTheme.t3)
                }
                .padding(.horizontal, 12)
                .frame(height: 30)
                .background(PanelTheme.well, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(PanelTheme.line))
                // The arrow sits below and left of the icon and points at it,
                // toward the top right of the screen, where the icon is.
                Image(systemName: "arrow.up.right")
                    .font(.system(size: 18, weight: .semibold))
                    .foregroundStyle(PanelTheme.accent)
                    .padding(.trailing, 82)
            }
        }
        .accessibilityHidden(true)
    }
}
