import FlareNetwork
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
    let apply: (ProtectionMode, String) -> Void
    let close: () -> Void
    @State private var draft: ProtectionMode?
    @State private var editedAddress: String?

    private var mode: ProtectionMode {
        if state == .off || (draft == .protect && !connected) { return .observe }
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

    private var busy: Bool {
        state == .starting || state == .approval
    }

    private var changed: Bool {
        switch state {
        case .protecting: mode != .protect || address != currentAddress
        case .observing: mode != .observe || address != currentAddress
        case .off: mode == .observe
        case .failed, .interrupted: true
        default: false
        }
    }

    private var applyLabel: String {
        switch mode {
        case .off: "Turn off"
        case .observe: state == .observing ? "Save rule" : "Start observing"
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
                        Spacer()
                        Text(state.statusLabel)
                            .font(Theme.font(.caption, .medium))
                            .foregroundStyle(state.needsAttention ? Theme.aging : Theme.t2)
                    }
                    Text(state.explanation)
                    if state != .unavailable {
                        controls.disabled(busy)
                        if state == .off || state == .approval {
                            Text(
                                "macOS will ask you to approve Flare’s network extension and content filter. Start in Observe. You can choose Protect after the filter connects."
                            )
                        }
                        Text(
                            "Flare checks new connections, not each request. It can use a public TLS server name, but may miss hidden names. It never decrypts traffic or saves messages."
                        )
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
                        apply(mode, mode == .off ? "" : address)
                        draft = nil
                        editedAddress = nil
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

    @ViewBuilder private var controls: some View {
        if state != .off {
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
        }
        if mode == .off {
            Text("Stop filtering new connections. Regular scans will continue.")
        } else {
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
