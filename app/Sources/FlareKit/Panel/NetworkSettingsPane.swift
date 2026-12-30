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

/// The native macOS disclosure leaves the text outside the click target.
/// The details can contain their own buttons, so only the header toggles.
struct NetworkDisclosure<Label: View, Details: View>: View {
    let label: () -> Label
    let details: () -> Details
    @State private var expanded: Bool

    init(
        initiallyExpanded: Bool = false,
        @ViewBuilder label: @escaping () -> Label, @ViewBuilder details: @escaping () -> Details
    ) {
        _expanded = State(initialValue: initiallyExpanded)
        self.label = label
        self.details = details
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button { expanded.toggle() } label: {
                HStack(spacing: 8) {
                    label()
                    Spacer(minLength: 0)
                    Image(systemName: expanded ? "chevron.up" : "chevron.down")
                        .font(Theme.font(.caption, .medium))
                        .accessibilityHidden(true)
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, minHeight: 28, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(Theme.accent)
            .accessibilityValue(expanded ? "Expanded" : "Collapsed")
            .help(expanded ? "Hide details" : "Show details")
            if expanded { details() }
        }
    }
}

/// A mode change needs a separate press. Choosing a destination in the
/// inbox must never turn on blocking for the rest of the account.
struct NetworkSettingsPane: View {
    let state: ProtectionState
    let rules: [DestinationRule]
    let requestExtension: () -> Void
    let apply: (ProtectionMode) -> Void
    let remove: (DestinationRule) -> Void
    let close: () -> Void
    var showExceptions = false
    @State private var draft: ProtectionMode?
    @State private var pendingRemoval: DestinationRule?

    private var mode: ProtectionMode {
        if state.setup != nil || (draft == .protect && !connected) { return .observe }
        return draft ?? (state == .protecting ? .protect : .observe)
    }

    private var connected: Bool {
        state == .observing || state == .protecting
    }

    private var changed: Bool {
        switch state {
        case .protecting: mode != .protect
        case .observing: mode != .observe
        case .failed, .interrupted: true
        default: false
        }
    }

    private var applyLabel: String {
        switch mode {
        case .off: "Turn off"
        case .observe: connected ? "Start observing" : "Set up again"
        case .protect: "Start protecting"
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
                    } else {
                        if !connected { Text(state.explanation) }
                        if state != .unavailable && state != .starting { controls }
                    }
                    if connected || !rules.isEmpty && state != .unavailable {
                        exceptions
                    }
                    if connected || state.setup?.canStart == true {
                        NetworkDisclosure {
                            Text("Coverage and privacy")
                        } details: {
                            Text("Flare flags destinations it hasn’t seen recently for a developer tool. It can’t tell which package made the connection.")
                            Text("Protect can block a package or build tool that contacts a service where others can read its requests. A new destination alone won’t trigger a block.")
                            Text("Flare checks connections, not individual requests. It doesn’t decrypt traffic and can miss hidden names. History stays in memory on this Mac. Your exceptions are saved with the filter.")
                        }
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
                if changed {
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
        .onChange(of: state) { pendingRemoval = nil }
        .onChange(of: draft) { pendingRemoval = nil }
        .onPanelLeave { pendingRemoval = nil }
    }

    private func applyDraft() {
        apply(mode)
        draft = nil
    }

    @ViewBuilder private func permissionGuide(_ setup: NetworkSetup) -> some View {
        switch setup.action {
        case .start:
            Text("Observe flags unusual connections from developer tools without blocking them.")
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
                    if !enabled {
                        Label("Allow filter", systemImage: "lock")
                            .font(Theme.font(.small, .medium))
                            .foregroundStyle(Theme.t3)
                            .padding(.horizontal, 12)
                            .frame(height: 30)
                            .background(Theme.soft, in: RoundedRectangle(cornerRadius: 8))
                            .accessibilityValue("Enable the network extension first")
                            .help("Enable the network extension first")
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
            Text("Stop filtering. Scans continue and your exceptions stay saved.")
        } else {
            Text(mode == .protect
                ? "Blocks high-risk connections and destinations you choose, even after you quit Flare. This can interrupt builds."
                : "Reports unusual connections from developer tools. Nothing is blocked.")
        }
    }

    private var exceptions: some View {
        NetworkDisclosure(initiallyExpanded: showExceptions) {
            Label("Manage exceptions", systemImage: "list.bullet")
            if !rules.isEmpty {
                Text("\(rules.count)").foregroundStyle(Theme.t2)
            }
        } details: {
            if rules.isEmpty {
                Text("Choose Allow or Block on a connection in Network. Block takes effect only in Protect.")
            } else {
                Text("Exact destinations for all apps in your account. Block takes effect only in Protect.")
                    .onDisappear { pendingRemoval = nil }
                if !connected { Text("Reconnect the filter to change exceptions.") }
                ForEach(rules, id: \.destination) { rule in
                    Rectangle().fill(Theme.line).frame(height: 1)
                    exceptionRow(rule)
                }
            }
        }
        .padding(14)
        .background(Theme.ink2, in: RoundedRectangle(cornerRadius: 12))
    }

    @ViewBuilder private func exceptionRow(_ rule: DestinationRule) -> some View {
        HStack {
            Text(rule.action == .allow ? "Allow" : "Block")
                .font(Theme.font(.small, .medium))
                .foregroundStyle(Theme.t1)
            Text(rule.destination).font(Theme.mono()).textSelection(.enabled)
            Spacer(minLength: 0)
            if connected && !changed {
                Button(pendingRemoval == rule ? "Cancel" : "Remove") {
                    pendingRemoval = pendingRemoval == rule ? nil : rule
                }
                .buttonStyle(.plain)
                .foregroundStyle(Theme.accent)
                .help("Review removal of this exception")
            }
        }
        if pendingRemoval == rule && connected && !changed {
            Text("Use automatic checks for future connections to this destination?")
            PrimaryButton(words: "Remove exception", symbol: "minus.circle", key: false) {
                pendingRemoval = nil
                remove(rule)
            }
            .keyboardShortcut(.return, modifiers: .command)
            .help("Remove this exception (⌘↩)")
        }
    }
}
