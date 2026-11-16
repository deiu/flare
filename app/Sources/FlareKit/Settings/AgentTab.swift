import AppKit
import SwiftUI

// The Agent access tab of the Settings window (app stages 3 and 4 plan,
// Task 17; ruling R191; engine design 12.2 to 12.6): a switch that turns
// access on after a dialog with the warning and off without one, the state
// with its date, and the lines of `flare-engine agent setup` with Copy. The
// model decides what each action runs; this view only shows it.

/// AgentTab is the third tab of the Settings window.
struct AgentTab: View {
    @ObservedObject var model: AgentModel

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center, spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Agent access")
                        .font(Theme.text(.bodyMedium))
                        .foregroundStyle(Theme.text)
                    Text(stateWords)
                        .font(Theme.text(.caption))
                        .foregroundStyle(model.on ? Theme.soft : Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
                Toggle("Agent access", isOn: isOn)
                    .labelsHidden()
                    .toggleStyle(.switch)
                    .disabled(model.busy)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
            // The Settings window takes the height of a tab when the tab
            // shows, and R296 saw it not grow when the tab grows later (on
            // macOS 15 it follows the tab, R676). The setup
            // lines come from the engine after the tab shows, and a problem
            // line with its command comes after an action, so the tab has
            // one fixed height, and the part below the switch scrolls when
            // it is taller than the rest of the tab (ruling R296).
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if let problem = model.problem {
                        AgentProblemLine(problem: problem)
                    }
                    SetupSection(model: model)
                }
            }
        }
        .padding(.vertical, 8)
        .frame(width: settingsWidth, height: Self.height, alignment: .topLeading)
        .background(Theme.surface)
        .foregroundStyle(Theme.text)
        // A terminal can turn access on or off, so the tab reads the state
        // each time it shows.
        .task { await model.load() }
    }

    /// The height of the tab in points: the switch row and the setup lines
    /// of an engine in /Applications show whole with a little room left,
    /// and the window stays on a 13 inch screen (rulings R296 and R676).
    static let height: CGFloat = 580

    /// stateWords says whether access is on, and since when. The date and
    /// time follow the Mac's language and time zone.
    private var stateWords: String {
        guard model.on else { return "Off. No agent can read what Flare found." }
        guard let since = model.since else { return "On" }
        return agentStateLine(isOn: true, since: since)
    }

    /// isOn turns access on only through the dialog: a switch to on asks
    /// the model to show it, and the switch stays off until the engine says
    /// that access is on. A switch to off turns access off at once.
    private var isOn: Binding<Bool> {
        Binding(
            get: { model.on },
            set: { wanted in
                if wanted {
                    Task { await model.turnOn() }
                } else {
                    Task { await model.turnOff() }
                }
            })
    }
}

/// AgentProblemLine says why the last action changed nothing. For an enable
/// that the engine refused, it also shows the terminal command that turns
/// access on after the engine's own warning and a typed yes, with Copy
/// (ruling R189); the app never runs it.
private struct AgentProblemLine: View {
    let problem: FoldersProblem

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Image(systemName: "exclamationmark.circle")
                    .font(.system(size: 11))
                    .foregroundStyle(Theme.apricot)
                Text(problem.sentence)
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.soft)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
            if case .refused(_, let command?) = problem {
                Text("To turn access on, run this in a terminal and type yes:")
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
                CodeBlock(
                    text: command, copyText: command, moreWords: "Show the whole command",
                    copiedWords: "Copied. Paste it in a terminal.")
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
    }
}

/// agentStateLine is the line under "Set up your agent". A fixed "no data
/// while access is off" under an on switch said something false, so the line
/// follows the access. The "On since" words are the ones of the switch row
/// (builder).
func agentStateLine(isOn: Bool, since: Date?) -> String {
    guard isOn else { return "Your agent gets no data while access is off." }
    guard let since else { return "Your agent can read what Flare found." }
    return "On since \(since.formatted(date: .long, time: .shortened))"
}

/// SetupSection shows the lines of `flare-engine agent setup`, which name
/// the engine in this app bundle. They show in both states, because the
/// person can set up the agent before access goes on; the MCP server
/// answers with no data until then.
private struct SetupSection: View {
    @ObservedObject var model: AgentModel

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text("Set up your agent")
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                Text(agentStateLine(isOn: model.on, since: model.since))
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            ClaudeDesktopRow(model: model)
            if let lines = model.setupLines {
                SetupBlock(lines: lines)
                if let words = model.chatGPTWords {
                    Text(words)
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
    }
}

/// ClaudeDesktopRow is the "Connect to Claude Desktop" button. It is off
/// with its reason when Claude Desktop or the extension file is missing.
private struct ClaudeDesktopRow: View {
    @ObservedObject var model: AgentModel

    var body: some View {
        HStack(alignment: .center, spacing: 10) {
            Button {
                model.connectClaudeDesktop()
            } label: {
                Text("Connect to Claude Desktop")
                    .font(Theme.text(.captionSemibold))
                    .foregroundStyle(enabled ? Theme.accent : Theme.muted)
                    .padding(.horizontal, 10)
                    .frame(minHeight: 28)
                    .background(RoundedRectangle(cornerRadius: 6, style: .continuous).fill(Theme.softFill))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(!enabled)
            if case .unavailable(let reason) = model.desktop {
                Text(reason)
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private var enabled: Bool { model.desktop == .ready }
}

/// SetupBlock is the engine's setup text in full, in a mono block with one
/// Copy button. It is not the capped CodeBlock of a plan: the text is about
/// 25 lines, and the first four hold no configuration.
private struct SetupBlock: View {
    let lines: String

    private var copied = CopiedFlag(for: .seconds(2))

    init(lines: String) {
        self.lines = lines
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .top, spacing: 8) {
                Text(lines)
                    .font(Theme.text(.code))
                    .foregroundStyle(Theme.text)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 4)
                CopyButton {
                    // The copy runs nothing; the person pastes the part for
                    // their agent.
                    Opener.copy(lines)
                    copied.show()
                }
            }
            .padding(.leading, 12)
            .padding(.trailing, 8)
            .padding(.vertical, 8)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.ground))
            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.border))
            if copied.isOn {
                CopiedLine(words: "Copied. Paste the part for your agent.")
            }
        }
    }
}

/// makeAccessAlert makes the dialog that asks before agent access goes on
/// (ruling R191). The app shows it as a sheet on the Settings window, so it
/// takes the window's dark look and never blocks the rest of the app.
///
/// "Cancel" is the first button and has Return as its key, and "Turn on"
/// has no key, so a stray Return never turns access on. The keys are set
/// here and not left to NSAlert, whose rules give the first button Return
/// only by default. Escape is not a key of a button: Cancel already has
/// Return, so the sheet's owner ends the sheet on Escape.
@MainActor
public func makeAccessAlert() -> NSAlert {
    let alert = NSAlert()
    alert.alertStyle = .warning
    alert.messageText = AgentModel.warningTitle
    alert.informativeText = AgentModel.warning
    alert.addButton(withTitle: "Cancel")
    alert.addButton(withTitle: "Turn on")
    alert.buttons[0].keyEquivalent = "\r"
    alert.buttons[1].keyEquivalent = ""
    return alert
}
