import FlareNetwork
import ServiceManagement
import SwiftUI

/// Keep the actual filter state visible even when there are no events.
/// A count of zero cannot distinguish a quiet filter from one that stopped.
struct NetworkStatusRow: View {
    let state: ProtectionState
    let selected: Bool
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 7) {
                Image(systemName: state.needsAttention ? "exclamationmark.triangle" : "shield")
                    .accessibilityHidden(true)
                Text("Real-time")
                Spacer()
                Text(state.statusLabel)
                    .foregroundStyle(state.needsAttention ? Theme.aging : Theme.t2)
                Image(systemName: "chevron.right")
                    .foregroundStyle(Theme.t3)
                    .accessibilityHidden(true)
            }
            .font(Theme.font(.small, .medium))
            .padding(.horizontal, 8)
            .frame(height: 34)
            .background(selected ? Theme.accentTint : .clear, in: RoundedRectangle(cornerRadius: 8))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 10)
        .padding(.bottom, 5)
        .keyboardShortcut("n", modifiers: [.command, .shift])
        .help("Real-time network settings (⇧⌘N)")
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// The picker edits a draft. Selecting Protect or typing an address must
/// never change traffic until the person applies that exact choice.
struct NetworkSettingsPane: View {
    let state: ProtectionState
    let currentAddress: String
    let requestExtension: () -> Void
    let apply: (ProtectionMode, String) -> Void
    let close: () -> Void
    @State private var draft: ProtectionMode?
    @State private var editedAddress: String?

    private var mode: ProtectionMode {
        if state.setup != nil || (draft == .protect && !connected) { return .observe }
        return draft ?? (state == .protecting ? .protect : .observe)
    }

    private var connected: Bool {
        state == .observing || state == .protecting
    }

    private var address: String {
        (editedAddress ?? currentAddress).trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var valid: Bool {
        mode == .off || address.isEmpty || NetworkProtection.validAddress(address)
    }

    private var changed: Bool {
        switch state {
        case .protecting: mode != .protect || address != currentAddress
        case .observing: mode != .observe || address != currentAddress
        case .failed, .interrupted: true
        default: false
        }
    }

    private var applyLabel: String {
        switch mode {
        case .off: "Turn off"
        case .observe: connected ? (state == .observing ? "Save rule" : "Start observing") : "Set up again"
        case .protect: state == .protecting ? "Save rule" : "Start protecting"
        }
    }

    var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    HStack {
                        Text("Real-time protection")
                            .font(Theme.font(.title, .semibold))
                            .foregroundStyle(Theme.t1)
                        Spacer()
                        Text(state.statusLabel)
                            .font(Theme.font(.caption, .medium))
                            .foregroundStyle(state.needsAttention ? Theme.aging : Theme.t2)
                    }
                    if let setup = state.setup {
                        permissionGuide(setup)
                        if setup.step == .contentFilter && setup.canStart { setupRules }
                    } else {
                        Text(state.explanation)
                        if state != .unavailable && state != .starting { controls }
                    }
                    if state != .unavailable && state != .approval {
                        Text(
                            "Flare checks new connections, not each request. It can use a public TLS server name, but may miss hidden names. It never decrypts traffic or saves messages."
                        )
                        .font(Theme.font(.caption))
                        .foregroundStyle(Theme.t3)
                    }
                }
                .fixedSize(horizontal: false, vertical: true)
                .font(Theme.font(.small))
                .foregroundStyle(Theme.t2)
                .padding(22)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollEdgeFade()
            HStack {
                Button("Done", action: close)
                    .buttonStyle(.plain)
                    .help("Close network settings (⎋)")
                Spacer()
                if changed && valid {
                    PrimaryButton(words: applyLabel, symbol: "shield", key: false) {
                        if !connected && mode == .observe {
                            requestExtension()
                        } else {
                            applyDraft()
                        }
                    }
                    .keyboardShortcut(.return, modifiers: .command)
                    .help("\(applyLabel) (⌘↩)")
                }
            }
            .padding(.horizontal, 16)
            .frame(height: ActionBar.height)
            .background(Theme.actionBarFill)
            .overlay(alignment: .top) { Rectangle().fill(Theme.line).frame(height: 1) }
        }
        .tint(Theme.accent)
    }

    private func applyDraft() {
        apply(mode, mode == .off ? "" : address)
        draft = nil
        editedAddress = nil
    }

    @ViewBuilder private var setupRules: some View {
        if currentAddress.isEmpty {
            DisclosureGroup {
                rules.padding(.top, 10)
            } label: {
                if !valid {
                    Text("Check the IP address").foregroundStyle(Theme.aging)
                } else {
                    Text(address.isEmpty ? "Review rules or add an IP address" : "Rules · \(address)")
                }
            }
            .help("Review the collector domains and optional IP rule")
        } else {
            rules
        }
    }

    @ViewBuilder private func permissionGuide(_ setup: NetworkSetup) -> some View {
        if state == .off {
            Text("Flare needs two permissions to watch connections in real time. It starts in Observe and won’t block anything unless you choose Protect.")
        } else if setup.action == .retry {
            Text(state.explanation).foregroundStyle(Theme.aging)
        } else {
            Text(state.explanation)
        }
        VStack(alignment: .leading, spacing: 14) {
            let enabled = setup.step == .contentFilter
            HStack(alignment: .top, spacing: 10) {
                Image(systemName: enabled ? "checkmark.circle.fill" : "1.circle")
                    .foregroundStyle(enabled ? Theme.ok : Theme.t1)
                    .accessibilityLabel("Step 1")
                VStack(alignment: .leading, spacing: 6) {
                    Text(enabled ? "Network extension enabled" : "Network extension")
                        .font(Theme.font(.body, .semibold))
                        .foregroundStyle(Theme.t1)
                    if setup.action == .openSettings {
                        Text("System Settings › General › Login Items & Extensions")
                            .font(Theme.font(.small))
                        Text("Click the info button ⓘ next to **Network Extensions**. Turn on **Flare Network** and authenticate if asked.")
                        PrimaryButton(words: "Open System Settings", symbol: "gearshape", key: false) {
                            SMAppService.openSystemSettingsLoginItems()
                        }
                        .keyboardShortcut(.return, modifiers: .command)
                        .help("Open Login Items & Extensions in System Settings (⌘↩)")
                    } else if !enabled && setup.canStart {
                        Text("Ask macOS to enable Flare Network on this Mac.")
                        PrimaryButton(
                            words: setup.action == .retry ? "Retry extension" : "Enable extension",
                            symbol: "puzzlepiece.extension", key: false, action: requestExtension)
                        .keyboardShortcut(.return, modifiers: .command)
                        .help("Request the Flare Network extension (⌘↩)")
                    }
                }
            }
            .accessibilityElement(children: .contain)
            Rectangle().fill(Theme.line).frame(height: 1)
            HStack(alignment: .top, spacing: 10) {
                Image(systemName: "2.circle")
                    .foregroundStyle(enabled ? Theme.t1 : Theme.t3)
                    .accessibilityLabel("Step 2")
                VStack(alignment: .leading, spacing: 6) {
                    Text("Content filter")
                        .font(Theme.font(.body, .semibold))
                        .foregroundStyle(enabled ? Theme.t1 : Theme.t2)
                    Text("Report connections from developer tools to known request collectors.")
                    if !enabled || !valid {
                        Label("Allow filter", systemImage: "lock")
                            .font(Theme.font(.small, .medium))
                            .foregroundStyle(Theme.t3)
                            .padding(.horizontal, 12)
                            .frame(height: 30)
                            .background(Theme.soft, in: RoundedRectangle(cornerRadius: 8))
                            .accessibilityValue(enabled ? "Check the IP address" : "Enable the network extension first")
                            .help(enabled ? "Check the IP address" : "Enable the network extension first")
                    } else if setup.canStart {
                        PrimaryButton(
                            words: setup.action == .retry ? "Retry filter" : "Allow filter",
                            symbol: "shield", key: false, action: applyDraft)
                        .keyboardShortcut(.return, modifiers: .command)
                        .help("Request the content filter and start observing (⌘↩)")
                    }
                }
            }
            .accessibilityElement(children: .contain)
        }
        .font(Theme.font(.body))
        .padding(16)
        .background(Theme.ink2, in: RoundedRectangle(cornerRadius: 12))
        if setup.action == .openSettings {
            Text("Then return to Flare from the menu bar and click **Allow filter**.")
            Text("If the switch is locked on a managed Mac, ask your administrator.")
        }
    }

    @ViewBuilder private var controls: some View {
        Picker("Mode", selection: Binding(get: { mode }, set: { draft = $0 })) {
            Text("Off").tag(ProtectionMode.off)
            Text("Observe").tag(ProtectionMode.observe)
            if connected {
                Text("Protect").tag(ProtectionMode.protect)
            }
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .help("Choose how to handle new matching connections")
        if mode == .off {
            Text("Stop filtering new connections. Regular scans will continue.")
        } else {
            rules
        }
    }

    private var rules: some View {
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 6) {
                SectionHeading(words: "Developer tools")
                Text("Match outgoing connections from developer tools to known request collectors.")
                DisclosureGroup("Collector domains and their subdomains") {
                    Text(CollectorDomains.domains.joined(separator: ", "))
                        .textSelection(.enabled)
                        .padding(.top, 4)
                }
            }
            VStack(alignment: .leading, spacing: 7) {
                SectionHeading(words: "Additional IP address")
                TextField(
                    "Optional IPv4 or IPv6 address",
                    text: Binding(
                        get: { editedAddress ?? currentAddress }, set: { editedAddress = $0 })
                )
                .textFieldStyle(.roundedBorder)
                .font(Theme.mono())
                .help("Enter one address, or leave it empty to remove the rule")
                if !valid {
                    Text("Enter one remote IP without a port. Loopback and unspecified addresses aren’t supported.")
                        .foregroundStyle(Theme.aging)
                }
                Text("This rule matches all apps in your account, on every port. Other sites can share the same IP.")
            }
            Text(
                mode == .protect
                    ? "Protect blocks both kinds of matches, even when Flare is closed. This can interrupt builds."
                    : "Observe reports both kinds of matches without blocking them."
            )
            .foregroundStyle(Theme.t1)
        }
    }
}
