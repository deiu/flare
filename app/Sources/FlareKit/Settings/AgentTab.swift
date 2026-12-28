import AppKit
import SwiftUI

// The Agent Access tab of Settings (app stages 3 and 4 plan, Task 17;
// ruling R191; engine design 12.2 to 12.6), a form of groups (R699, R700):
// one switch that turns access on after the question with the warning and
// off without one, with its state under it; then the group "Connect an agent"
// with a menu of the agents, and only the setup of the chosen agent, with one
// Copy. The model decides what each action runs; this view only shows it. On
// the panel and its window the question shows in the tab itself (R838, point
// 7), under the switch.

/// AgentTab is the third tab of Settings.
struct AgentTab: View {
    @ObservedObject var model: AgentModel
    /// The question before access goes on, which the tab draws while it
    /// waits (`PaneAccessQuestion`).
    @ObservedObject var question: PaneAccessQuestion

    var body: some View {
        // The question comes into sight when it shows, under a switch that
        // the person just pressed.
        SettingsForm(scrollTo: question.asking ? AnyHashable("question") : nil) {
            SettingsGroup {
                Toggle(isOn: isOn) {
                    Text("Let agents read what Flare found")
                    FormSubtitle(agentStateLine(isOn: model.on, since: model.since))
                    // A change of the welcome window that waits for a scan
                    // keeps this switch disabled too, so the tab says why
                    // (R778).
                    if let turningOn = model.waitingToTurn {
                        FormSubtitle(agentWaitLine(turningOn: turningOn))
                    }
                }
                .disabled(model.busy)
            }
            if question.asking {
                SettingsGroup {
                    AccessQuestionRows(question: question)
                        .settingsScrollTarget("question")
                }
            }
            if let problem = model.problem {
                SettingsGroup {
                    AgentProblemLine(problem: problem)
                }
            }
            SettingsGroup {
                // A menu and not the segments of the mockup: four equal
                // segments wide enough for "Codex / ChatGPT" need about 510
                // points, and a row of a group has about 410, so the
                // segments ran past the right edge of the window (builder,
                // at the port of 2026-11-18). The button has the look of the
                // soft buttons of the panel; the menu that opens is the
                // macOS menu, whose inline picker marks the chosen agent.
                LabeledContent {
                    Menu {
                        Picker("Agent", selection: $model.choice) {
                            ForEach(AgentChoice.allCases, id: \.self) { choice in
                                Text(choice.title).tag(choice)
                            }
                        }
                        .pickerStyle(.inline)
                        .labelsHidden()
                        // SettingsForm gives the whole tab FlareSwitchStyle, and
                        // SwiftUI builds an inline Picker inside a Menu from
                        // Toggles. Without the automatic style each choice turns
                        // into a FlareSwitch whose label labelsHidden() hides,
                        // leaving every menu item blank.
                        .toggleStyle(.automatic)
                    } label: {
                        MenuButtonLabel(words: model.choice.title)
                    }
                    .menuStyle(.button)
                    .buttonStyle(.plain)
                    .menuIndicator(.hidden)
                    .fixedSize()
                    .menuButtonLook()
                    // VoiceOver reads the group header's words for the menu,
                    // and the chosen agent as its value, as it read the
                    // pop-up button.
                    .accessibilityLabel("Connect an agent")
                    .accessibilityValue(model.choice.title)
                } label: {
                    Text("Agent")
                        .nameReadByTheControl()
                }
                if model.choice == .grokBuild {
                    GrokBuildRow(model: model)
                }
                SetupRows(model: model)
            } header: {
                FormHeader("Connect an agent")
            } footer: {
                // With access on, the first sentence says what the setup
                // gives (Task 0 review). With access off the switch row
                // already says so, so the footer is the mockup's line alone.
                FormFooter(
                    [agentSetupLine(isOn: model.on), "Flare does not edit the files of your agent."]
                        .compactMap { $0 }.joined(separator: " "))
            }
        }
        // A terminal can turn access on or off, so the tab reads the state
        // each time it shows. The setup texts come from the engine after the
        // tab shows, and on macOS 15 the window follows the pane when they
        // arrive (R676).
        .task { await model.load() }
    }

    /// isOn turns access on only through the question: a switch to on asks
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

/// AccessQuestionRows is the question before agent access goes on, as the
/// pane draws it (R838, point 7): the title and the four paragraphs of the
/// old dialog (`AgentModel.warningTitle`, `AgentModel.warning`), then
/// "Cancel" and "Turn On" at the right. Neither button has a key, so a stray
/// Return never turns access on, as in the dialog, where Return was
/// "Cancel"; Escape closes Settings, which answers no.
private struct AccessQuestionRows: View {
    let question: PaneAccessQuestion

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(AgentModel.warningTitle)
                .font(Theme.font(.body, .semibold))
                .foregroundStyle(Theme.t1)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
            ForEach(AgentModel.warning.components(separatedBy: "\n\n"), id: \.self) { paragraph in
                Text(paragraph)
                    .font(Theme.font(.body))
                    .foregroundStyle(Theme.t2)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack(spacing: 8) {
                Spacer(minLength: 0)
                Button("Cancel") { question.answer(false) }
                    .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                    .fixedSize()
                // Neutral as "Cancel": the pane has one main button, "Done"
                // in its bar (R838, point 6).
                Button("Turn On") { question.answer(true) }
                    .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                    .fixedSize()
            }
            .padding(.top, 4)
        }
    }
}

/// agentStateLine is the line under the switch: whether access is on, and
/// since when. The date and time follow the Mac's language and time zone.
func agentStateLine(isOn: Bool, since: Date?) -> String {
    guard isOn else { return "Off. No agent can read what Flare found." }
    guard let since else { return "On" }
    return "On since \(since.formatted(date: .long, time: .shortened))"
}

/// agentWaitLine is the line of a change of agent access that waits for
/// the running scan to end (R778). The welcome's Done page and the tab say
/// it in the same words.
func agentWaitLine(turningOn: Bool) -> String {
    turningOn
        ? "Flare turns access on when the running scan ends."
        : "Flare turns access off when the running scan ends."
}

/// agentSetupLine is the sentence under the group "Connect an agent" while
/// access is on; with access off it is nil, because the switch row says
/// "Off. No agent can read what Flare found." once. It never says "On since"
/// again: the switch row says that (Task 0 review).
func agentSetupLine(isOn: Bool) -> String? {
    isOn ? "Your agent can read what Flare found." : nil
}

/// AgentProblemLine says why the last action changed nothing. For an enable
/// that the engine refused, it also shows the terminal command that turns
/// access on after the engine's own warning and a typed yes, with Copy
/// (ruling R189); the app never runs it.
private struct AgentProblemLine: View {
    let problem: FoldersProblem

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                // The warning tone of the panel's status zone: a problem
                // to fix, not a threat.
                Image(systemName: "exclamationmark.triangle")
                    .font(Theme.font(.body))
                    .foregroundStyle(Theme.aging)
                Text(problem.sentence)
                    .font(Theme.font(.body))
                    .foregroundStyle(Theme.t2)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
            if case .refused(_, let command?) = problem {
                Text("To turn access on, run this in a terminal and type yes:")
                    .font(Theme.font(.body))
                    .foregroundStyle(Theme.t3)
                    .fixedSize(horizontal: false, vertical: true)
                CodeBlock(
                    text: command, copyText: command, moreWords: "Show the whole command")
            }
        }
    }
}

/// SetupRows are the rows under the menu of the agents: for Claude Desktop its words and
/// its button, for another agent the line that says where the text goes and
/// the text with one Copy. The setup shows in both states of the switch,
/// because the person can set up the agent before access goes on; the MCP
/// server answers with no data until then.
private struct SetupRows: View {
    @ObservedObject var model: AgentModel

    var body: some View {
        switch model.choice {
        case .claudeDesktop:
            ClaudeDesktopRow(model: model)
        case let choice:
            if let lead = model.setupLead(choice), let text = model.setupText(choice) {
                SetupBlock(lead: lead, text: text)
                    // A new choice is a new block, so "Copied" never stays
                    // on the block of another agent.
                    .id(choice)
                if choice == .codex, let words = model.chatGPTWords {
                    Text(words)
                        .font(Theme.font(.body))
                        .foregroundStyle(Theme.t3)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                }
            } else if model.isBlocked(choice) {
                Text(AgentModel.controlWords)
                    .font(Theme.font(.body))
                    .foregroundStyle(Theme.t3)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }
}

/// ClaudeDesktopRow is the words of the extension and its button. The
/// button is off with its reason when Claude Desktop or the extension file
/// is missing. Its words are the owner's, "Connect to Claude Desktop"
/// (owner, 2026-11-09), where the mockup says "Connect…".
private struct ClaudeDesktopRow: View {
    @ObservedObject var model: AgentModel

    var body: some View {
        LabeledContent {
            Button("Connect to Claude Desktop") { model.connectClaudeDesktop() }
                .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                .disabled(model.desktop != .ready)
                .fixedSize()
                .help("Add Flare to Claude Desktop as an extension")
        } label: {
            VStack(alignment: .leading, spacing: 2) {
                // A sentence and not the name of a setting, so it has the
                // regular weight of body text, not the medium of a label.
                Text("Flare installs as an extension of Claude Desktop.")
                    .font(Theme.font(.body))
                    .fixedSize(horizontal: false, vertical: true)
                if case .unavailable(let reason) = model.desktop {
                    FormSubtitle(reason)
                }
            }
        }
    }
}

/// GrokBuildRow is the one-click install link row for Grok Build. Clicking
/// the button opens the `cursor://` MCP install deeplink in Grok Build,
/// which shows its own confirmation prompt and writes `~/.cursor/mcp.json`
/// (read by both the Agents Window and the Terminal UI).
private struct GrokBuildRow: View {
    @ObservedObject var model: AgentModel

    var body: some View {
        LabeledContent {
            Button("Connect to Grok Build") { model.connectGrokBuild() }
                .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                .disabled(model.grokBuild != .ready)
                .fixedSize()
                .help("Open Grok Build to add Flare as an MCP server")
        } label: {
            VStack(alignment: .leading, spacing: 2) {
                Text("Flare connects to Grok Build through an install link.")
                    .font(Theme.font(.body))
                    .fixedSize(horizontal: false, vertical: true)
                switch model.grokBuild {
                case .ready:
                    FormSubtitle(
                        "Adds Flare to ~/.cursor/mcp.json, read by both the Agents Window and Terminal UI.")
                case .unavailable(let reason):
                    FormSubtitle(reason)
                }
            }
        }
    }
}

/// SetupBlock is the text of one agent in a mono block with one Copy button,
/// under the line that says where it goes. It is not the capped CodeBlock of
/// a plan: the text is at most 8 lines.
private struct SetupBlock: View {
    let lead: String
    let text: String

    private var copied = CopiedFlag(for: .seconds(2))

    init(lead: String, text: String) {
        self.lead = lead
        self.text = text
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(lead)
                .font(Theme.font(.label))
                .foregroundStyle(Theme.t3)
                .fixedSize(horizontal: false, vertical: true)
            HStack(alignment: .top, spacing: 8) {
                Text(text)
                    .font(Theme.mono())
                    .foregroundStyle(Theme.t1)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 4)
                CopyButton(isOn: copied.isOn) {
                    // The copy runs nothing; the person pastes the text for
                    // their agent.
                    Opener.copy(text)
                    copied.show()
                }
            }
            .padding(.leading, 12)
            .padding(.trailing, 6)
            .padding(.vertical, 6)
            // The well and the hairline of the panel's command box.
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.well))
            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.line))
        }
    }
}

/// makeAccessAlert makes the dialog that asks before agent access goes on
/// (ruling R191). The app shows it as a sheet on the welcome window (R779),
/// so it takes the window's look and never blocks the rest of the app; the
/// panel and its window draw the question in the pane instead (R838).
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
