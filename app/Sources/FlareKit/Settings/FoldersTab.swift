import SwiftUI

// The Code Folders tab of the Settings window (app stages 3 and 4 plan,
// Task 16; rulings R191, R195 and R199), a grouped form since the redesign
// (R699): the folders whose lock files Flare reads, as a list with a plus
// (the macOS open panel) and a minus (the selected folder) under it, the
// standard empty view with no folder, and the next group with the switch
// "Scan Git worktrees" (R660). The model decides what each action runs;
// this view only shows it.

/// FoldersTab is the second tab of the Settings window.
struct FoldersTab: View {
    @ObservedObject var model: FoldersModel
    /// The folder that the minus removes, or nil.
    @State private var selected: String?

    /// Makes the tab with `selected` as the selected folder (a render test
    /// shows the selection; the app starts with none).
    init(model: FoldersModel, selected: String? = nil) {
        self.model = model
        _selected = State(initialValue: selected)
    }

    var body: some View {
        // A problem comes into view when it shows: the switch sits under a
        // list that can be taller than the pane, so its problem could be
        // below the edge of the window (R660).
        SettingsForm(scrollTo: problemShown) {
            Section {
                if Self.content(of: model) == .empty {
                    emptyView
                } else {
                    ForEach(model.folders, id: \.self) { folder in
                        FolderRow(folder: folder, selected: selected == folder) {
                            selected = folder
                        }
                    }
                    listBar
                }
                // A folder problem stays at the end of the list, under the
                // plus that made it, and a problem of the switch under the
                // switch (R660).
                if let problem = model.problem, !model.problemAtSwitch {
                    ProblemLine(problem: problem)
                        .id("problem-list")
                }
            } footer: {
                // The first group has no name, so it starts at the same
                // place as the first group of every tab (R731); the footer
                // says what the folders are for.
                FormFooter("Flare reads the lock files in these folders to check your dependencies.")
            }
            Section {
                WorktreesRow(model: model)
                if let problem = model.problem, model.problemAtSwitch {
                    ProblemLine(problem: problem)
                        .id("problem-switch")
                }
            }
        }
        // A terminal or another Flare can change the folders, so the tab
        // reads them each time it shows. On macOS 15 the window follows the
        // pane when the list arrives or grows (R676).
        .task { await model.load() }
    }

    /// emptyView is the standard empty view of a list with no folder, with
    /// its one next step. It is the one main button of the pane.
    private var emptyView: some View {
        // The fonts are the panel's title and help sizes, not the large
        // title of the standard view, which would be too big for a group of
        // the form. The glyph is a mark, so it takes the color of marks.
        ContentUnavailableView {
            Label {
                Text("No code folders")
                    .font(PanelTheme.font(.title, .semibold))
                    .foregroundStyle(PanelTheme.t1)
            } icon: {
                Image(systemName: "folder")
                    .foregroundStyle(PanelTheme.t4)
            }
        } description: {
            Text("Add the folders where you keep your projects.")
                .font(PanelTheme.font(.label))
                .foregroundStyle(PanelTheme.t3)
        } actions: {
            Button("Add Folder\u{2026}") { Task { await model.add() } }
                .buttonStyle(FlareButtonStyle(.main))
                .disabled(model.busy)
        }
    }

    /// listBar is the plus and the minus under the list, as in System
    /// Settings. Removing needs no dialog, because it narrows what Flare
    /// reads (ruling R191).
    private var listBar: some View {
        HStack(spacing: 4) {
            ListBarButton(symbol: "plus", help: "Add a folder", enabled: !model.busy) {
                Task { await model.add() }
            }
            ListBarButton(symbol: "minus", help: "Remove the selected folder", enabled: !model.busy && removable != nil) {
                guard let folder = removable else { return }
                selected = nil
                Task { await model.remove(folder) }
            }
            Spacer(minLength: 0)
        }
    }

    /// Content is what the group of the folders shows.
    enum Content: Equatable {
        /// The rows of the folders, with the plus and the minus under them.
        case list
        /// The standard empty view with "Add Folder…".
        case empty
    }

    /// content gives what the group of the folders shows for `model`: the
    /// empty view only after a read found no folder, so it never shows with
    /// its main button before the first read ends or after a read failed,
    /// when an empty list says nothing.
    static func content(of model: FoldersModel) -> Content {
        model.hasRead && model.folders.isEmpty ? .empty : .list
    }

    /// problemShown is the ID of the problem row that shows, which the form
    /// scrolls to, or nil.
    private var problemShown: String? {
        guard model.problem != nil else { return nil }
        return model.problemAtSwitch ? "problem-switch" : "problem-list"
    }

    /// removable is the selected folder while it is still in the list.
    private var removable: String? {
        guard let selected, model.folders.contains(selected) else { return nil }
        return selected
    }
}

/// WorktreesRow is the switch "Scan Git worktrees" (R660). The switch shows
/// the state that the engine stores and changes only when the engine
/// stored the change; a failure shows in the problem row under it. Its line
/// says what each state does (the Off words are the mockup's, the On words
/// the builder's).
private struct WorktreesRow: View {
    @ObservedObject var model: FoldersModel

    var body: some View {
        Toggle(isOn: isOn) {
            Text("Scan Git worktrees")
            FormSubtitle(
                model.scanWorktrees
                    ? "On: Flare also scans each linked worktree of a repo."
                    : "Off: Flare scans the main checkout of each repo and lists its linked worktrees as not checked.")
        }
        .disabled(model.busy)
    }

    /// isOn asks the model for the change and does not set the state
    /// itself, so the switch goes back when the engine does not store it.
    private var isOn: Binding<Bool> {
        Binding(
            get: { model.scanWorktrees },
            set: { wanted in
                guard wanted != model.scanWorktrees else { return }
                Task { await model.setWorktrees(wanted) }
            })
    }
}

/// FolderRow is one code folder of the list. A press selects it for the
/// minus under the list. It is a button and not a tap gesture, so the
/// keyboard (with keyboard navigation on) and VoiceOver reach it and a folder
/// can be removed with no mouse, as the remove button of each row allowed
/// before the form.
struct FolderRow: View {
    let folder: String
    let selected: Bool
    let select: () -> Void

    var body: some View {
        Button(action: select) {
            HStack(alignment: .center, spacing: 8) {
                Image(systemName: "folder")
                    .font(PanelTheme.font(.body))
                    .foregroundStyle(PanelTheme.t3)
                // The home folder shows as ~, as in Finder's path bar, so a
                // long path keeps the part that tells the folders apart. The
                // full path is the help text and what VoiceOver says.
                // A path is body text, not the name of a setting, so it
                // has the regular weight and not the medium of a label.
                Text((folder as NSString).abbreviatingWithTildeInPath)
                    .font(PanelTheme.font(.body))
                    .foregroundStyle(PanelTheme.t2)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer(minLength: 0)
            }
            // The fill of R733 under the pointer has the shape of the
            // selection below, so a row shows where a click selects.
            .hoverFill(.plain, radius: 5, outset: 6, outsetY: 4)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(folder)
        // A grouped form on macOS draws no row background of its own, so the
        // selection is a rounded fill of the accent tint (the panel's fill
        // of a pressed or selected part), a little wider than the row's
        // words, as System Settings draws a selected row.
        .background {
            if selected {
                RoundedRectangle(cornerRadius: 5, style: .continuous)
                    .fill(PanelTheme.accentTint)
                    .padding(.horizontal, -6)
                    .padding(.vertical, -4)
            }
        }
        .accessibilityValue(folder)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// ListBarButton is the plus or the minus under the list of folders: one
/// glyph in a neutral button of the row size, 24 by 24 points (redesign
/// proposal 4.3), with its tooltip, which VoiceOver also reads.
private struct ListBarButton: View {
    let symbol: String
    let help: String
    let enabled: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 12, weight: .medium))
                .frame(minWidth: FlareButtonStyle.Size.inRow.height)
        }
        .buttonStyle(FlareButtonStyle(.neutral, size: .inRow, iconOnly: true))
        .disabled(!enabled)
        .help(help)
        .accessibilityLabel(help)
    }
}

/// ProblemLine says why the last action changed nothing. For a change that
/// the engine refused, it also shows the terminal command that makes the
/// same change after a typed yes, with Copy (ruling R189); the app never
/// runs it.
private struct ProblemLine: View {
    let problem: FoldersProblem

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                // The warning tone of the panel's status zone: a problem
                // to fix, not a threat.
                Image(systemName: "exclamationmark.triangle")
                    .font(PanelTheme.font(.body))
                    .foregroundStyle(PanelTheme.aging)
                Text(problem.sentence)
                    .font(PanelTheme.font(.body))
                    .foregroundStyle(PanelTheme.t2)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
            if case .refused(_, let command?) = problem {
                Text("To make this change, run this in a terminal and type yes:")
                    .font(PanelTheme.font(.body))
                    .foregroundStyle(PanelTheme.t3)
                    .fixedSize(horizontal: false, vertical: true)
                CodeBlock(
                    text: command, copyText: command, moreWords: "Show the whole command")
            }
        }
    }
}
