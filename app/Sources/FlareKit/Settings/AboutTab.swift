import AppKit
import SwiftUI

// The About tab of the Settings window (owner request of 2026-11-11): the
// app name, its version, the update controls of a release build (R678) and
// how to reach the author. It runs no engine command, so it shows in every
// build. It says nothing about a license, because the owner has not chosen
// one yet.

/// UpdatesRows are the update controls of the About tab: the button that
/// checks now and the switch for the scheduled check (R678). They observe the
/// model, so the button follows `canCheck` and the switch its state. Neither
/// change makes a row taller: the button only dims, and the switch only
/// moves.
struct UpdatesRows: View {
    @ObservedObject var model: UpdateModel

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center, spacing: 12) {
                Text("Updates")
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                Spacer(minLength: 0)
                Button(UpdateWords.checkNow) { model.checkNow() }
                    .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                    .disabled(!model.canCheck)
                    .fixedSize()
            }
            .modifier(AboutRow())
            HStack(alignment: .center, spacing: 12) {
                Text(UpdateWords.automatic)
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                Spacer(minLength: 0)
                Toggle(UpdateWords.automatic, isOn: $model.automaticallyChecks)
                    .labelsHidden()
                    .toggleStyle(.switch)
            }
            .modifier(AboutRow())
        }
    }
}

/// AboutRow is the frame of a row of the About tab under the first one: the
/// padding of the rows of every other tab, and a rule on top (R731).
private struct AboutRow: ViewModifier {
    func body(content: Content) -> some View {
        content
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .overlay(alignment: .top) { Rule() }
    }
}

/// AboutTab is the last tab of the Settings window.
struct AboutTab: View {
    /// The icon of the app, or nil to show none.
    let icon: NSImage?
    /// The version line under the name, from `versionLine`.
    let version: String
    /// The update model, or nil. The update rows show only when its build
    /// has the update keys (`isOn`); a local build shows none (R677).
    let update: UpdateModel?

    /// Makes the tab. The defaults read the running app: the icon only in
    /// an app bundle, because elsewhere (a test, `swift run`) macOS gives
    /// the generic icon of a program, which is not Flare's. A test passes
    /// fixed values, so a render never depends on the test runner.
    init(
        icon: NSImage? = AboutTab.bundleIcon(), version: String = versionLine(Bundle.main.infoDictionary),
        update: UpdateModel? = nil
    ) {
        self.icon = icon
        self.version = version
        self.update = update
    }

    var body: some View {
        // The tab has no scroll: its icon, version and address are fixed
        // when the tab is made, and the update rows are there or not for the
        // whole life of the app (`isOn` comes from the bundle). A change of
        // the update state only dims the button or moves the switch, so no
        // row changes its height while the tab shows, and the tab never
        // grows in a window that does not follow it (R738).
        SettingsTabFrame {
            HStack(alignment: .center, spacing: 12) {
                if let icon {
                    Image(nsImage: icon)
                        .resizable()
                        .interpolation(.high)
                        .frame(width: 48, height: 48)
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text("Flare")
                        .font(Theme.text(.bodyMedium))
                        .foregroundStyle(Theme.text)
                    Text(version)
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.muted)
                }
                Spacer(minLength: 0)
            }
            // The same padding as the first row of every other tab, so the
            // row starts at the same place (R731).
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, alignment: .leading)
            // Under the version, because both are about the app itself.
            if let update, update.isOn {
                UpdatesRows(model: update)
            }
            VStack(alignment: .leading, spacing: 4) {
                Text("Made by Andrei Sambra")
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                // A mailto link opens the person's mail app; the app itself
                // sends nothing. The help shows the address before the click.
                Link(destination: Self.contact) {
                    Text(Self.address)
                        .font(Theme.text(.smallMedium))
                        .foregroundStyle(Theme.accent)
                        .hoverFill(outset: 6, outsetY: 3)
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
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
            .overlay(alignment: .top) { Rule() }
        }
        .background(Theme.surface)
        .foregroundStyle(Theme.text)
    }

    /// The contact address of the author.
    static let address = "andrei.sambra@gmail.com"

    /// The mailto link of the address. The address is a constant with no
    /// character that a URL must escape, so the force unwrap cannot fail.
    static let contact = URL(string: "mailto:\(address)")!

    /// The version line when the bundle has no version: only
    /// scripts/build-app.sh writes the version keys, so a build without
    /// them is a development build. It is also the line, with the build
    /// number, for 0.0.0, the version of a build with no release tag (R740).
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
/// never shows an empty line. The version 0.0.0 is what scripts/app-version.sh
/// gives a build when no release tag exists yet (R677), so it is no release:
/// the tab says "Development build" with the build number, because "Version
/// 0.0.0" looked like a defect to the owner (2026-11-18, R740).
func versionLine(_ info: [String: Any]?) -> String {
    let short = (info?["CFBundleShortVersionString"] as? String ?? "").trimmingCharacters(in: .whitespaces)
    let build = (info?["CFBundleVersion"] as? String ?? "").trimmingCharacters(in: .whitespaces)
    guard !short.isEmpty else { return AboutTab.noVersion }
    if short == "0.0.0" {
        return build.isEmpty ? AboutTab.noVersion : "\(AboutTab.noVersion) (\(build))"
    }
    guard !build.isEmpty, build != short else { return "Version \(short)" }
    return "Version \(short) (\(build))"
}
