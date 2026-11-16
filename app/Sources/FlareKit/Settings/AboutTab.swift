import AppKit
import SwiftUI

// The About tab of the Settings window (owner request of 2026-11-11), a
// grouped form (R699, R702): the app name, its version and how to reach the
// author, then the data sources of the feed with their licenses (R420),
// which were the Sources tab before the redesign. It is static, needs no
// model and runs no command, so it shows in every build. It says nothing
// about a license of Flare, because the owner has not chosen one yet.

/// AboutSources is what the "Data sources" group shows: the first three
/// sources, one row for the rest, and which sources start open.
enum AboutSources {
    /// How many sources show before the fold.
    static let shownCount = 3

    /// The sources that show with no click.
    /// Every source whose license asks for credit shows, never behind the
    /// fold; the first `shownCount` sources are the floor, so the group never
    /// shows fewer. The order is that of `DataSources.all`.
    static var shown: [DataSource] {
        let floor = Set(DataSources.all.prefix(shownCount).map(\.name))
        return DataSources.all.filter { $0.creditInView || floor.contains($0.name) }
    }

    /// The sources under the row "N more sources": only those with no
    /// credit need.
    static var folded: [DataSource] {
        let shownNames = Set(shown.map(\.name))
        return DataSources.all.filter { !shownNames.contains($0.name) }
    }

    /// The words of the row that shows the folded sources, with their count
    /// so that a fold never hides how much it holds.
    static var moreWords: String { "\(folded.count) more sources" }

    /// secondLine is the second line of a closed row: the credit line with
    /// the address of the data, so the credit is in view with no click. The
    /// row opens for what Flare takes and the license.
    static func secondLine(_ source: DataSource) -> String { source.credit }
}

/// UpdatesGroup is the group "Updates" of the About form: the button that
/// checks now and the switch for the scheduled check. It observes the model,
/// so the button follows `canCheck` and the switch its state.
struct UpdatesGroup: View {
    @ObservedObject var model: UpdateModel

    var body: some View {
        Section {
            HStack {
                Button(UpdateWords.checkNow) { model.checkNow() }
                    .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                    .disabled(!model.canCheck)
                    .fixedSize()
                Spacer(minLength: 0)
            }
            Toggle(UpdateWords.automatic, isOn: $model.automaticallyChecks)
        } header: {
            FormHeader("Updates")
        }
    }
}

/// AboutTab is the last tab of the Settings window.
struct AboutTab: View {
    /// The icon of the app, or nil to show none.
    let icon: NSImage?
    /// The version line under the name, from `versionLine`.
    let version: String
    /// The update model, or nil. The group "Updates" shows only when its
    /// build has the update keys (`isOn`); a local build shows none (R677).
    let update: UpdateModel?
    /// Whether the folded sources show.
    @State private var showAll: Bool
    /// The names of the sources that show open.
    @State private var open: Set<String>

    /// Makes the tab. The defaults read the running app: the icon only in
    /// an app bundle, because elsewhere (a test, `swift run`) macOS gives
    /// the generic icon of a program, which is not Flare's. A test passes
    /// fixed values, so a render never depends on the test runner. `showAll`
    /// and `open` are the state of the folds: a render test shows the folded
    /// sources and an open one; the app starts with the folded ones hidden
    /// and every source closed.
    init(
        icon: NSImage? = AboutTab.bundleIcon(), version: String = versionLine(Bundle.main.infoDictionary),
        update: UpdateModel? = nil, showAll: Bool = false, open: Set<String>? = nil
    ) {
        self.icon = icon
        self.version = version
        self.update = update
        _showAll = State(initialValue: showAll)
        _open = State(
            initialValue: open ?? [])
    }

    var body: some View {
        SettingsForm {
            Section {
                HStack(alignment: .center, spacing: 12) {
                    if let icon {
                        Image(nsImage: icon)
                            .resizable()
                            .interpolation(.high)
                            .frame(width: 48, height: 48)
                    }
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Flare")
                            .font(Theme.text(.title))
                            .foregroundStyle(Theme.text)
                        Text(version)
                            .font(Theme.text(.small))
                            .foregroundStyle(Theme.muted)
                    }
                    Spacer(minLength: 0)
                }
                LabeledContent("Made by Andrei Sambra") {
                    // A mailto link opens the person's mail app; the app
                    // itself sends nothing. The help shows the address
                    // before the click.
                    Link(destination: Self.contact) {
                        Text(Self.address)
                            .font(Theme.text(.smallMedium))
                            .foregroundStyle(Theme.accent)
                    }
                    .buttonStyle(.plain)
                    .help(Self.contact.absoluteString)
                    // Text in a link cannot be selected, and with no mail
                    // account the link opens the Mail setup, so the address
                    // must be copyable another way.
                    .contextMenu {
                        Button("Copy address") {
                            NSPasteboard.general.clearContents()
                            NSPasteboard.general.setString(Self.address, forType: .string)
                        }
                    }
                    .fixedSize()
                }
            }
            // Under the version and above the data sources (R702).
            if let update, update.isOn {
                UpdatesGroup(model: update)
            }
            Section {
                ForEach(AboutSources.shown, id: \.name) { sourceRow($0) }
                // The row says how many sources it holds, so a person sees
                // how much is folded.
                Button {
                    showAll.toggle()
                } label: {
                    HStack {
                        Text(AboutSources.moreWords)
                            .foregroundStyle(Theme.muted)
                        Spacer(minLength: 0)
                        Image(systemName: showAll ? "chevron.up" : "chevron.down")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(Theme.faint)
                            .frame(width: 14)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityValue(showAll ? "expanded" : "collapsed")
                if showAll {
                    ForEach(AboutSources.folded, id: \.name) { sourceRow($0) }
                }
            } header: {
                // The NVD asks for its sentence word for word, and the line
                // under it holds the notice that every source shares. Both
                // stand above the list, so they are in view with no scroll
                // (R702), and not in a row that folds.
                VStack(alignment: .leading, spacing: 6) {
                    FormHeader("Data sources")
                    Text(DataSources.nvdNotice)
                        .font(Theme.text(.small))
                        .foregroundStyle(Theme.soft)
                        .fixedSize(horizontal: false, vertical: true)
                    FormFooter(DataSources.changed + " " + DataSources.fullNotice)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .textSelection(.enabled)
            }
        }
    }

    /// One source: its name and its credit line, and under them, when it is
    /// open, what Flare takes and the license.
    private func sourceRow(_ source: DataSource) -> some View {
        HealthFoldRow(
            words: source.name, note: AboutSources.secondLine(source), count: nil, hasDetail: true,
            isOpen: Binding(
                get: { open.contains(source.name) },
                set: { if $0 { open.insert(source.name) } else { open.remove(source.name) } })
        ) {
            VStack(alignment: .leading, spacing: 3) {
                detailLine(source.takes, color: Theme.soft)
                if let license = source.license {
                    detailLine("License: \(license)", color: Theme.soft)
                }
            }
            .textSelection(.enabled)
        }
    }

    private func detailLine(_ words: String, color: Color) -> some View {
        Text(words)
            .font(Theme.text(.caption))
            .foregroundStyle(color)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// The contact address of the author.
    static let address = "andrei.sambra@gmail.com"

    /// The mailto link of the address. The address is a constant with no
    /// character that a URL must escape, so the force unwrap cannot fail.
    static let contact = URL(string: "mailto:\(address)")!

    /// The version line when the bundle has no version: only
    /// scripts/build-app.sh writes the version keys, so a build without
    /// them is a development build.
    nonisolated static let noVersion = "Development build"

    /// bundleIcon gives the icon of the running app, or nil when the program
    /// does not run from an app bundle.
    @MainActor
    static func bundleIcon() -> NSImage? {
        guard Bundle.main.bundleURL.pathExtension == "app" else { return nil }
        return NSApplication.shared.applicationIconImage
    }
}

/// versionLine gives the version that the About tab shows, from the keys of
/// an Info.plist: `CFBundleShortVersionString`, with `CFBundleVersion` in
/// parentheses when it differs (scripts/build-app.sh writes the commit count
/// there). With no short version it gives `AboutTab.noVersion`, so the tab
/// never shows an empty line.
func versionLine(_ info: [String: Any]?) -> String {
    let short = (info?["CFBundleShortVersionString"] as? String ?? "").trimmingCharacters(in: .whitespaces)
    let build = (info?["CFBundleVersion"] as? String ?? "").trimmingCharacters(in: .whitespaces)
    guard !short.isEmpty else { return AboutTab.noVersion }
    guard !build.isEmpty, build != short else { return "Version \(short)" }
    return "Version \(short) (\(build))"
}
