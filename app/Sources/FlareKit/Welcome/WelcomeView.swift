import AppKit
import SwiftUI

// The welcome window at the first launch (welcome design, sections 5 and 6).
// One page shows at a time, with the page dots at the bottom left and the
// buttons at the bottom right. The view holds no setting: each press goes to
// WelcomeModel, which changes the setting through the model that owns it
// (spec 5). The colors and the text styles come from Theme only, so the
// window has a dark and a light form (R706) and keeps the four text sizes
// of R690.

/// welcomeSize is the fixed size of the welcome window in points (spec 5).
/// Every page fits it, so the window never changes its size between pages.
public let welcomeSize = CGSize(width: 480, height: 420)

/// WelcomeView draws the pages of the welcome window: five, or the Login
/// page and Done for a welcome of the Login page only (R747).
public struct WelcomeView: View {
    @ObservedObject var model: WelcomeModel
    let presenter: Presenter
    let openFlare: () -> Void
    let openFolders: () -> Void
    let icon: NSImage?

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
            page
                .padding(.horizontal, 32)
                .padding(.top, 32)
                .padding(.bottom, 16)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            bottomBar
        }
        .frame(width: welcomeSize.width, height: welcomeSize.height)
        .background(Theme.surface)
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
        .padding(.horizontal, 24)
        .padding(.bottom, 20)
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
/// the place in the welcome, so VoiceOver reads them as one line.
private struct WelcomeDots: View {
    let page: WelcomePage
    let pages: [WelcomePage]

    var body: some View {
        let index = pages.firstIndex(of: page) ?? 0
        HStack(spacing: 6) {
            ForEach(pages.indices, id: \.self) { i in
                Circle()
                    .fill(i == index ? Theme.accent : Theme.faint.opacity(0.5))
                    .frame(width: 6, height: 6)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Page \(index + 1) of \(pages.count)")
    }
}

/// WelcomeTitle is the title of a page, with its lines under it.
private struct WelcomeTitle: View {
    let title: String
    let lines: [String]

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(title)
                .font(Theme.text(.title))
                .foregroundStyle(Theme.text)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
            ForEach(lines, id: \.self) { line in
                Text(line)
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.soft)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }
}

/// WelcomeTile is the glyph tile at the top of a page, as the tile of the
/// calm blocks of the popover (MessageBlock), so the window reads as part
/// of the same app.
private struct WelcomeTile: View {
    let symbol: String

    var body: some View {
        RoundedRectangle(cornerRadius: 9, style: .continuous)
            .fill(Theme.surface.mix(with: Theme.accent, by: 0.14))
            .frame(width: 36, height: 36)
            .overlay {
                Image(systemName: symbol)
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(Theme.accent)
            }
            .accessibilityHidden(true)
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
                    "The list of what you have never leaves this Mac. Flare downloads the vulnerability data and does the checks here.",
                ])
            Text("Flare is checking your Mac now.")
                .font(Theme.text(.small))
                .foregroundStyle(Theme.muted)
        }
    }
}

/// WelcomeCodePage is page 2 (spec 6.2): the folders that may hold code,
/// each with a checkbox, and the folder picker.
private struct WelcomeCodePage: View {
    @ObservedObject var model: WelcomeModel

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            WelcomeTile(symbol: "folder")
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
                .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                .background(Theme.ground, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(Theme.border))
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
                if index > 0 { Rule(color: Theme.border) }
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
                    Text((row.path as NSString).abbreviatingWithTildeInPath)
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.text)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Spacer(minLength: 0)
                    if let words = welcomeRepoWords(row.repoCount) {
                        Text(words)
                            .font(Theme.text(.caption))
                            .monospacedDigit()
                            .foregroundStyle(Theme.quiet)
                    }
                }
                if row.protected {
                    Text("macOS asks whether Flare may read this folder. Choose Allow, or Flare cannot check this code.")
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .toggleStyle(.checkbox)
        .tint(Theme.accent)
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
            WelcomeTile(symbol: "bell")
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
            WelcomeTile(symbol: "power")
            WelcomeTitle(
                title: "Start Flare when you log in?",
                lines: ["Flare checks in the background. If it does not run, it cannot tell you about a new problem."])
            VStack(alignment: .leading, spacing: 6) {
                // One labeled control, as the switches of Settings (R662), so
                // VoiceOver reads the label once, with the switch.
                LabeledContent {
                    Toggle("Start Flare at login", isOn: $model.startAtLogin)
                        .labelsHidden()
                        .toggleStyle(.switch)
                        .tint(Theme.accent)
                        .disabled(!model.loginAvailable)
                } label: {
                    Text("Start Flare at login")
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.text)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(Theme.ground, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(Theme.border))
                if !model.loginAvailable {
                    Text("Move Flare to the Applications folder and open it again. Flare can start at login only from there.")
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.horizontal, 12)
                }
            }
        }
    }
}

/// WelcomeDonePage is page 5 (spec 6.5). It alone reads the presenter, so
/// a scan result redraws only this page. Its lines say what the first scan
/// found and what happens to the code folders (`welcomeDoneLines`).
private struct WelcomeDonePage: View {
    @ObservedObject var model: WelcomeModel
    @ObservedObject var presenter: Presenter
    let openFolders: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            MenuBarPointer()
            VStack(alignment: .leading, spacing: 10) {
                Text("Flare is in the menu bar")
                    .font(Theme.text(.title))
                    .foregroundStyle(Theme.text)
                    .accessibilityAddTraits(.isHeader)
                ForEach(welcomeDoneLines(screen: presenter.screen, folders: model.folders), id: \.self) { line in
                    Text(line)
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.soft)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            if model.folders == .failed {
                Button("Open Settings", action: openFolders)
                    .buttonStyle(FlareButtonStyle(.neutral))
                    .help("Open the Folders tab of Settings")
            }
        }
    }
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
                    ForEach([18, 26, 14], id: \.self) { width in
                        Capsule().fill(Theme.faint.opacity(0.5)).frame(width: CGFloat(width), height: 6)
                    }
                    Image(nsImage: MenuIcon.image(for: .idle))
                        .renderingMode(.template)
                        .foregroundStyle(Theme.text)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 3)
                        .background(Theme.accent.opacity(0.22), in: RoundedRectangle(cornerRadius: 5, style: .continuous))
                    Text("9:41")
                        .font(Theme.text(.smallMedium))
                        .foregroundStyle(Theme.muted)
                }
                .padding(.horizontal, 12)
                .frame(height: 30)
                .background(Theme.ground, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(Theme.border))
                // The arrow sits below and left of the icon and points at it,
                // toward the top right of the screen, where the icon is.
                Image(systemName: "arrow.up.right")
                    .font(.system(size: 18, weight: .semibold))
                    .foregroundStyle(Theme.accent)
                    .padding(.trailing, 82)
            }
        }
        .accessibilityHidden(true)
    }
}
