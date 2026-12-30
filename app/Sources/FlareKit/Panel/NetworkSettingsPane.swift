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
    @State private var showSites = false
    @FocusState private var addressFocused: Bool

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
        let saveRule = address.isEmpty && !currentAddress.isEmpty ? "Remove IP rule" : "Save rule"
        return switch mode {
        case .off: "Turn off"
        case .observe: connected ? (state == .observing ? saveRule : "Start observing") : "Set up again"
        case .protect: state == .protecting ? saveRule : "Start protecting"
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
                        if setup.step == .contentFilter && setup.canStart { rules }
                    } else {
                        if !connected { Text(state.explanation) }
                        if state != .unavailable && state != .starting { controls }
                    }
                    if connected || state.setup?.canStart == true {
                        DisclosureGroup("Coverage and privacy") {
                            Text("Flare checks new connections, not individual requests. It can miss hidden server names. It never decrypts traffic or saves messages.")
                                .padding(.top, 4)
                        }
                        .help("What Flare can see")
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

    @ViewBuilder private func permissionGuide(_ setup: NetworkSetup) -> some View {
        switch setup.action {
        case .start:
            Text("Observe reports matching connections without blocking them.")
        case .retry:
            Text(state.explanation).foregroundStyle(Theme.aging)
        case .wait:
            Text(state.explanation)
        case .openSettings:
            Text("Turn on **Flare Network** in System Settings, then return here.")
        }
        VStack(alignment: .leading, spacing: 14) {
            let enabled = setup.step == .contentFilter
            HStack(alignment: setup.action == .openSettings ? .top : .center, spacing: 10) {
                Image(systemName: enabled ? "checkmark.circle.fill" : "1.circle")
                    .foregroundStyle(enabled ? Theme.ok : Theme.t1)
                    .accessibilityLabel("Step 1")
                VStack(alignment: .leading, spacing: 8) {
                    HStack {
                        Text(enabled ? "Network extension enabled" : "Network extension")
                            .font(Theme.font(.body, .semibold))
                            .foregroundStyle(Theme.t1)
                        Spacer()
                        if !enabled && setup.canStart {
                            PrimaryButton(
                                words: setup.action == .retry ? "Retry extension" : "Enable extension",
                                symbol: "puzzlepiece.extension", key: false, action: requestExtension)
                            .keyboardShortcut(.return, modifiers: .command)
                            .help("Request the Flare Network extension (⌘↩)")
                        }
                    }
                    if setup.action == .openSettings {
                        Text("In **Login Items & Extensions**, click ⓘ next to **Network Extensions**.")
                        PrimaryButton(words: "Open System Settings", symbol: "gearshape", key: false) {
                            SMAppService.openSystemSettingsLoginItems()
                        }
                        .keyboardShortcut(.return, modifiers: .command)
                        .help("Open Login Items & Extensions in System Settings (⌘↩)")
                    }
                }
            }
            .accessibilityElement(children: .contain)
            Rectangle().fill(Theme.line).frame(height: 1)
            HStack(spacing: 10) {
                Image(systemName: "2.circle")
                    .foregroundStyle(enabled ? Theme.t1 : Theme.t3)
                    .accessibilityLabel("Step 2")
                HStack {
                    Text("Content filter")
                        .font(Theme.font(.body, .semibold))
                        .foregroundStyle(enabled ? Theme.t1 : Theme.t2)
                    Spacer()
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
            Text("Switch locked on a managed Mac? Ask your administrator.")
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
            Text("Stop filtering. Regular scans continue.")
        } else {
            Text(mode == .protect
                ? "Blocks these connections even after you quit Flare. This can interrupt builds."
                : "Reports these connections without blocking them.")
            rules
        }
    }

    private var rules: some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHeading(words: "Connection rules")
            VStack(alignment: .leading, spacing: 12) {
                HStack(spacing: 12) {
                    source("Developer tools", symbol: "terminal")
                    Button { showSites.toggle() } label: {
                        HStack {
                            Text("\(CollectorDomains.domains.count) sites that capture requests")
                                .multilineTextAlignment(.leading)
                            Spacer(minLength: 0)
                            Image(systemName: showSites ? "chevron.up" : "chevron.down")
                                .font(Theme.font(.caption, .medium))
                                .accessibilityHidden(true)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(Theme.accent)
                    .accessibilityValue(showSites ? "Expanded" : "Collapsed")
                    .help(showSites ? "Hide sites" : "Show sites")
                }
                if showSites {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("Flare checks when tools like curl, npm and Python contact these sites or their subdomains:")
                        Text(CollectorDomains.domains.joined(separator: ", ")).textSelection(.enabled)
                    }
                }
                Rectangle().fill(Theme.line).frame(height: 1)
                HStack(spacing: 12) {
                    source("All apps", symbol: "square.grid.2x2")
                    ipDestination
                }
                if editedAddress != nil { ipEditor }
            }
            .padding(14)
            .background(Theme.ink2, in: RoundedRectangle(cornerRadius: 12))
        }
    }

    @ViewBuilder private func source(_ name: String, symbol: String) -> some View {
        Label(name, systemImage: symbol)
            .font(Theme.font(.small, .medium))
            .foregroundStyle(Theme.t1)
            .frame(width: 120, alignment: .leading)
        Image(systemName: "arrow.right")
            .foregroundStyle(Theme.t3)
            .accessibilityLabel("connecting to")
    }

    @ViewBuilder private var ipDestination: some View {
        if editedAddress != nil {
            HStack {
                Text("IP address · All ports")
                Spacer(minLength: 0)
                Button("Cancel") { editedAddress = nil }
                    .buttonStyle(.plain)
                    .foregroundStyle(Theme.accent)
                    .help("Discard IP rule changes")
            }
        } else if currentAddress.isEmpty {
            Button { editedAddress = "" } label: {
                Label("Add IP address", systemImage: "plus")
            }
            .buttonStyle(.plain)
            .foregroundStyle(Theme.accent)
            .help("Match one IP address across all apps in your account")
        } else {
            Button { editedAddress = currentAddress } label: {
                HStack {
                    Text(currentAddress).font(Theme.mono()).multilineTextAlignment(.leading)
                    Spacer(minLength: 0)
                    Image(systemName: "pencil").accessibilityHidden(true)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(Theme.accent)
            .accessibilityLabel("Edit IP address \(currentAddress), all ports")
            .help("Edit or clear the IP address")
        }
    }

    private var ipEditor: some View {
        VStack(alignment: .leading, spacing: 7) {
            TextField("IPv4 or IPv6 address", text: Binding(
                get: { editedAddress ?? "" }, set: { editedAddress = $0 }))
                .textFieldStyle(.roundedBorder)
                .font(Theme.mono())
                .focused($addressFocused)
                .onAppear { addressFocused = true }
                .help("Enter one address, or leave it empty to remove the rule")
            if !valid {
                Text("Enter a remote IP without a port. Loopback and unspecified addresses can’t be used.")
                    .foregroundStyle(Theme.aging)
            } else if address.isEmpty && !currentAddress.isEmpty {
                Text("Applying this change removes the IP rule.").foregroundStyle(Theme.aging)
            } else {
                Text("Applies to all apps in your account. Other sites may share this IP.")
            }
        }
    }
}
