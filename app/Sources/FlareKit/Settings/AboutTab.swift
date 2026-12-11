import AppKit
import SwiftUI

// The About tab of Settings (owner request of 2026-11-11), a
// form of groups (R699): the app name and its version, the group "Updates" of
// a release build (R678), and how to reach the author. It runs no engine
// command, so it shows in every build. It does not show the license:
// scripts/build-app.sh puts the MIT notice into the bundle, which is what the
// license asks, and the form stays short.

/// UpdatesGroup is the group "Updates" of the About form: the button that
/// checks now and the switch of the hourly probe (R678, R791). It observes the
/// model, so the button follows `canCheck` and the switch its state. Neither
/// change makes a row taller: the button only dims, and the switch only
/// moves.
struct UpdatesGroup: View {
    @ObservedObject var model: UpdateModel

    var body: some View {
        SettingsGroup {
            HStack {
                Button(UpdateWords.checkNow) { model.checkNow() }
                    .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                    .disabled(!model.canCheck)
                    .fixedSize()
                Spacer(minLength: 0)
            }
            // A labeled row and not a bare Toggle, as the login switch of
            // the General tab, so the row has one height on every layout pass
            // (R662).
            LabeledContent {
                Toggle(UpdateWords.automatic, isOn: $model.automaticallyChecks)
                    .labelsHidden()
            } label: {
                Text(UpdateWords.automatic)
                    .nameReadByTheControl()
            }
        } header: {
            FormHeader("Updates")
        }
    }
}

/// AboutTab is the last tab of Settings.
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
        // The form has the scroll of every tab, but the tab never grows
        // while it shows: its icon, version and address are fixed when the
        // tab is made, and the group "Updates" is there or not for the whole
        // life of the app (`isOn` comes from the bundle). A change of the
        // update state only dims the button or moves the switch (R738).
        SettingsForm {
            SettingsGroup {
                HStack(alignment: .center, spacing: 12) {
                    if let icon {
                        Image(nsImage: icon)
                            .resizable()
                            .interpolation(.high)
                            .frame(width: 48, height: 48)
                    }
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Flare")
                            .font(Theme.font(.body, .medium))
                            .foregroundStyle(Theme.t1)
                        Text(version)
                            .font(Theme.font(.label))
                            .foregroundStyle(Theme.t3)
                    }
                    Spacer(minLength: 0)
                }
            }
            // Under the version, because both are about the app itself.
            if let update, update.isOn {
                UpdatesGroup(model: update)
            }
            SettingsGroup {
                LabeledContent("Homepage") {
                    // The link opens the homepage in the person's browser;
                    // the app itself sends nothing. The help shows the
                    // address before the click.
                    Link(destination: Self.homepage) {
                        Text(Self.homepageWords)
                            .font(Theme.font(.label, .medium))
                            .foregroundStyle(Theme.accent)
                            .hoverFill(.link, outset: 6, outsetY: 3)
                    }
                    .buttonStyle(.plain)
                    .help(Self.homepage.absoluteString)
                    .fixedSize()
                }
                LabeledContent("Made by Andrei Sambra") {
                    // A mailto link opens the person's mail app; the app
                    // itself sends nothing. The help shows the address
                    // before the click.
                    Link(destination: Self.contact) {
                        Text(Self.address)
                            .font(Theme.font(.label, .medium))
                            .foregroundStyle(Theme.accent)
                            .hoverFill(.link, outset: 6, outsetY: 3)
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
        }
    }

    /// The words of the homepage link: the address with no scheme.
    static let homepageWords = "flarescan.dev"

    /// The homepage of Flare. It is a constant, so the force unwrap cannot
    /// fail.
    static let homepage = URL(string: "https://\(homepageWords)")!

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
