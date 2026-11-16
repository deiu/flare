import SwiftUI

// The Code folders tab of the Settings window (app stages 3 and 4 plan,
// Task 16; rulings R191, R195 and R199): the folders whose lock files Flare
// reads, with "Add folder…" (the macOS open panel) and a remove button on
// each folder, and under them the switch "Scan Git worktrees" (R660). The
// model decides what each action runs; this view only shows it.

/// FoldersTab is the second tab of the Settings window.
struct FoldersTab: View {
    @ObservedObject var model: FoldersModel

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center, spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Code folders")
                        .font(Theme.text(.bodyMedium))
                        .foregroundStyle(Theme.text)
                    Text("Flare reads the lock files in these folders to check your dependencies.")
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
                SettingsButton(words: "Add folder\u{2026}") {
                    Task { await model.add() }
                }
                .disabled(model.busy)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
            // The Settings window takes the height of a tab when the tab
            // shows, and R296 saw it not grow when the tab grows later (on
            // macOS 15 it follows the tab, R676). The folders
            // come from the engine after the tab shows, and an add or a
            // problem line comes after an action, so the tab has one fixed
            // height, and the list scrolls when it is taller than the rest
            // of the tab (ruling R296).
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if model.folders.isEmpty {
                        Text(FoldersModel.noFolders)
                            .font(Theme.text(.body))
                            .foregroundStyle(Theme.soft)
                            .fixedSize(horizontal: false, vertical: true)
                            .padding(.horizontal, 16)
                            .padding(.vertical, 10)
                            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                            .overlay(alignment: .top) { Rule() }
                    }
                    ForEach(model.folders, id: \.self) { folder in
                        FolderRow(folder: folder, busy: model.busy) {
                            Task { await model.remove(folder) }
                        }
                    }
                    if let problem = model.problem, !model.problemAtSwitch {
                        ProblemLine(problem: problem)
                    }
                }
            }
            // The switch sits under the list and not in it, so a long list
            // never scrolls it out of sight. Its own problem shows right
            // under it for the same reason; the list then takes less room
            // and scrolls.
            WorktreesRow(model: model)
            if let problem = model.problem, model.problemAtSwitch {
                ProblemLine(problem: problem)
            }
        }
        .padding(.vertical, 8)
        .frame(width: settingsWidth, height: Self.height, alignment: .topLeading)
        .background(Theme.surface)
        .foregroundStyle(Theme.text)
        // A terminal or another Flare can change the folders, so the tab
        // reads them each time it shows.
        .task { await model.load() }
    }

    /// The height of the tab in points: the add row, three folders and a
    /// refused change with its command show whole, or seven folders with no
    /// problem (rulings R296 and R676), and the worktree switch under them (R660). A
    /// problem of the switch shows under the switch, and the list above
    /// it scrolls.
    static let height: CGFloat = 470
}

/// WorktreesRow is the switch "Scan Git worktrees" (R660). The switch shows
/// the state that the engine stores and changes only when the engine
/// stored the change; a failure shows in the problem line of the list.
private struct WorktreesRow: View {
    @ObservedObject var model: FoldersModel

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text("Scan Git worktrees")
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                Text(
                    model.scanWorktrees
                        ? "Flare also scans each linked worktree of a repo."
                        : "Flare scans the main checkout of each repo, and lists its linked worktrees as not checked."
                )
                .font(Theme.text(.caption))
                .foregroundStyle(Theme.muted)
                .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
            Toggle("Scan Git worktrees", isOn: isOn)
                .labelsHidden()
                .toggleStyle(.switch)
                .disabled(model.busy)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 60, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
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

/// FolderRow is one code folder with its remove button. Removing needs no
/// dialog, because it narrows what Flare reads (ruling R191).
private struct FolderRow: View {
    let folder: String
    let busy: Bool
    let remove: () -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 10) {
            Image(systemName: "folder")
                .font(.system(size: 12))
                .foregroundStyle(Theme.quiet)
            // The home folder shows as ~, as in Finder's path bar, so a long
            // path keeps the part that tells the folders apart. The full
            // path is the help text.
            Text((folder as NSString).abbreviatingWithTildeInPath)
                .font(Theme.text(.body))
                .foregroundStyle(Theme.soft)
                .lineLimit(1)
                .truncationMode(.middle)
                .help(folder)
            Spacer(minLength: 0)
            Button(action: remove) {
                Image(systemName: "minus.circle")
                    .font(.system(size: 13))
                    .foregroundStyle(Theme.quiet)
                    .frame(width: 28, height: 28)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(busy)
            .help("Remove this folder")
            .accessibilityLabel("Remove \(folder)")
        }
        .padding(.leading, 16)
        .padding(.trailing, 10)
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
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
                Text("To make this change, run this in a terminal and type yes:")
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

/// SettingsButton is a soft button of the Settings window, as the button
/// of the notification line.
private struct SettingsButton: View {
    let words: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(words)
                .font(Theme.text(.smallMedium))
                .foregroundStyle(Theme.soft)
                .padding(.horizontal, 10)
                .frame(minHeight: 28)
                .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.softFill))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .fixedSize()
    }
}
