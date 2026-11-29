import SwiftUI

// The fix plan of a repo in the pane (plan of the two-part panel, Task 5;
// prototype `planHTML`, the states #repo and #mono; Part B rows 28 to 35). It
// takes the place of "How to fix" for a repo with a plan (`paneBody`). The
// folds are today's (R698, `Present/PlanFolds.swift`): one folder is open at a
// time, at first the most urgent one (`planStartFolder`, M9); a step is one
// row until it opens, and one step of a folder is open at a time
// (`PlanStepFolds`); a package is one line; the notes that the person needs
// only when a fix did not work, and the override snippet, fold under one row
// each (`planNoteSplit`). Which folders show, and in which order, is
// `shownPlanFolders`: the open folder heads the plan, as today, so its remove
// step is in view when the pane shows, also when it is the twelfth folder of
// a monorepo, and the others follow in plan order; after 6 folders a row
// "Show N more folders" shows the rest and then folds them again (M9,
// R802). The app runs no command: each Copy puts the `cd` line of the folder
// of the step on the clipboard (`planCopyLines`), and the "line N" link of a
// package only opens its manifest in the chosen editor. The pane has no
// "Copy prompt" here; the action bar has the one of the pane, which copies
// the plan prompt (R750, R802).
//
// A real plan is long: 24 lock folders, and a step of 85 packages. The
// folder rows are at most 24 light rows in a plain stack; a folded folder
// is one row and builds no step, a closed step builds no content, and the
// package lines are lazy.

/// PlanPaneStart is the state that a render test gives the plan at its first
/// draw: the open step of each folder, the folded notes and override
/// snippets of the open steps already open, and every folder and package
/// shown, so the picture shows them. The app never sets it; a press of the
/// person always wins over it.
struct PlanPaneStart {
    var steps: PlanStepFolds?
    var foldsOpen = false
    var showsAll = false
}

extension EnvironmentValues {
    /// The start of the plan of a render test, or nil in the app.
    @Entry var planPaneStart: PlanPaneStart? = nil
}

/// PaneStepFolds is the state of the folds of one step: its folded notes, its
/// override snippet and "Show all N packages". A value is nil until the
/// person presses its row, so the start of a render test shows.
struct PaneStepFolds: Equatable {
    var notesOpen: Bool?
    var overrideOpen: Bool?
    var showsAllPackages: Bool?
}

/// PlanStepKey names one step of the plan: its folder and its place in it.
private struct PlanStepKey: Hashable {
    let folder: Int
    let step: Int
}

/// PlanPane is the "Fix plan" section of the pane of a repo with a plan.
/// The open folder (`folding`) belongs to the pane, because the editor button
/// of the header opens that folder (`repoPlace`). The plan keeps which step of
/// each folder is open, the folds of each step and whether every folder
/// shows; all of it starts again with a new plan, because the pane gives the
/// plan a new identity then, and with a new selection.
struct PlanPane: View {
    let thing: Thing
    @Binding var folding: PlanFolding
    /// The editor that the "line N" links open with; nil makes them plain
    /// words.
    let editor: EditorApp?
    /// True when "Flare never runs a command." closes the plan (`paneBody`).
    let neverRuns: Bool
    /// Brings the view with this ID into sight: the row of a step that opens,
    /// which can move out of sight when a taller step above it closes.
    var reveal: (String) -> Void = { _ in }

    /// The open step of each folder once the person opened or closed one;
    /// nil until then, so the start (`planPaneStart`, else the first step of
    /// each folder) shows.
    @State private var chosenSteps: PlanStepFolds?
    /// The folds of each step, by folder and step. They live here and not in
    /// the step, because a closed step builds no content and a folded folder
    /// builds no step: a step keeps its open notes, its open override and
    /// "Show all N packages" when the person closes it, or its folder, and
    /// opens it again, as in the old plan view (review finding 6). The key
    /// holds the folder, so a step of another folder never takes them.
    @State private var stepFolds: [PlanStepKey: PaneStepFolds] = [:]
    /// The press of "Show N more folders", until "Show the first 6
    /// folders"; nil until the first press, so the start of a render test
    /// shows. A view state only (M9): it lives while this plan is the plan
    /// of the pane.
    @State private var showsAllFolders: Bool?
    @Environment(\.planPaneStart) private var start
    /// Makes the row of the pane the person's choice before a folder or a
    /// step opens (`PanePress`, R810).
    @Environment(\.panePress) private var press

    /// stepID names the row of a step, for `reveal`.
    static func stepID(folder: Int, step: Int) -> String {
        "panel-plan-step-\(folder)-\(step)"
    }

    private var steps: PlanStepFolds {
        chosenSteps ?? start?.steps ?? PlanStepFolds(folders: thing.plan)
    }

    var body: some View {
        let plan = thing.plan
        let open = folding.openIndex(plan)
        let showsAll = showsAllFolders ?? start?.showsAll ?? false
        let shown = shownPlanFolders(plan, open: open, showAll: showsAll)
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .firstTextBaseline) {
                SectionHeading(words: "Fix plan")
                Spacer(minLength: 12)
                if let count = planHeadingCountWords(plan) {
                    // The count of the prototype's `h3 .right` is `t4`,
                    // which is for marks only in the panel (ThemeTests), so
                    // it is `t3`, as the other counts.
                    Text(count)
                        .font(PanelTheme.font(.label))
                        .foregroundStyle(PanelTheme.t3)
                        .monospacedDigit()
                        .lineBox(.label)
                        .padding(.bottom, 8)
                }
            }
            // A plain stack: a plan has at most a few dozen folder rows, and
            // only the open folder builds its steps. ForEach gives each
            // folder its own identity, and the open folder is another view
            // than a folded row, so a folder that opens never takes the
            // state of the folder that closed (a "Show the full command" of
            // its command boxes; the old plan view had this fault, review of
            // R742).
            VStack(alignment: .leading, spacing: 8) {
                ForEach(shown.indices, id: \.self) { index in
                    if index == open {
                        PaneOpenFolder(
                            folder: plan[index], repoName: thing.name, foldable: plan.count > 1, editor: editor,
                            isStepOpen: { steps.isOpen(folder: index, step: $0) },
                            stepID: { Self.stepID(folder: index, step: $0) },
                            toggleStep: { step in press { toggle(folder: index, step: step) } },
                            stepFolds: { stepFoldsBinding(folder: index, step: $0) }
                        )
                    } else {
                        PaneFolderRow(folder: plan[index], repoName: thing.name) { press { folding.select(index) } }
                    }
                }
            }
            if let words = shown.words {
                MoreLink(words: words) { showsAllFolders = !showsAll }
                    .padding(.top, 6)
            }
            if neverRuns {
                // `t3`, not the prototype's `t4`, which is for marks only in
                // the panel (ThemeTests), as in FixSection.
                Text("Flare never runs a command.")
                    .font(PanelTheme.font(.caption))
                    .foregroundStyle(PanelTheme.t3)
                    .lineBox(.caption)
                    .padding(.top, 8)
            }
        }
    }

    /// stepFoldsBinding gives the folds of one step, kept in `stepFolds`.
    private func stepFoldsBinding(folder: Int, step: Int) -> Binding<PaneStepFolds> {
        let key = PlanStepKey(folder: folder, step: step)
        return Binding(get: { stepFolds[key] ?? PaneStepFolds() }, set: { stepFolds[key] = $0 })
    }

    /// toggle opens or closes a step. A fold changes in place with no
    /// animation, as in the old plan view (R665, R698). The row of a step
    /// that opens comes into sight after the layout of the change.
    private func toggle(folder: Int, step: Int) {
        var next = steps
        next.open(folder: folder, step: step)
        chosenSteps = next
        if next.isOpen(folder: folder, step: step) {
            let id = Self.stepID(folder: folder, step: step)
            Task { @MainActor in reveal(id) }
        }
    }
}

/// PaneFolderBox is the box of one folder (the prototype's `.fold`): the calm
/// fill and a 1 point line, with corners of 10.
private struct PaneFolderBox<Content: View>: View {
    @ViewBuilder let content: () -> Content

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 10, style: .continuous)
        content()
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(shape.fill(PanelTheme.calmTint))
            .overlay(shape.strokeBorder(PanelTheme.line, lineWidth: 1))
            .clipShape(shape)
    }
}

/// PaneFolderHead is the head row of a folder: the folder glyph, the folder
/// and its tool (`planFolderWords`), its count, and the chevron.
private struct PaneFolderHead: View {
    let words: String
    let count: String
    let isOpen: Bool
    var hovered = false

    var body: some View {
        HStack(alignment: .center, spacing: 10) {
            Image(systemName: "folder")
                .font(.system(size: 13))
                .foregroundStyle(PanelTheme.t2)
                .frame(width: 16)
                .accessibilityHidden(true)
            Text(words)
                .font(PanelTheme.font(.body, .semibold))
                .foregroundStyle(PanelTheme.t1)
                .lineBox(.body)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(count)
                .font(PanelTheme.font(.caption))
                .foregroundStyle(PanelTheme.t3)
                .monospacedDigit()
                .lineLimit(1)
                .fixedSize()
            Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                .font(.system(size: 10, weight: .semibold))
                .foregroundStyle(hovered ? PanelTheme.t2 : PanelTheme.t4)
                .frame(width: 12)
                .accessibilityHidden(true)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .frame(minHeight: 40)
        .contentShape(Rectangle())
    }
}

/// PaneFolderRow is a folder of the plan that is not open: one row with its
/// count of steps, and "remove" when it holds a remove step
/// (`planFoldedFolderWords`). A click opens it and folds the folder that was
/// open (M9).
private struct PaneFolderRow: View {
    let folder: PlanFolder
    let repoName: String
    let open: () -> Void
    @State private var hovered = false

    var body: some View {
        PaneFolderBox {
            Button(action: open) {
                PaneFolderHead(
                    words: planFolderWords(folder, repoName: repoName), count: planFoldedFolderWords(folder),
                    isOpen: false, hovered: hovered
                )
                .background(hovered ? PanelTheme.hover : .clear)
                .accessibilityElement(children: .combine)
                .accessibilityValue("collapsed")
            }
            .buttonStyle(.plain)
            .onHover { hovered = $0 }
            .help("Show the steps of this folder")
        }
    }
}

/// PaneOpenFolder is the open folder: its head, the worktrees that the
/// engine folded into it (`same_in`) or the note of a linked worktree, its
/// step rows and its closing line. Its head is no button: one folder is
/// always open (M9), and a click on another folder opens that one.
private struct PaneOpenFolder: View {
    let folder: PlanFolder
    let repoName: String
    /// True when the plan has other folders; the head then tells VoiceOver
    /// that this folder is the open one.
    let foldable: Bool
    let editor: EditorApp?
    let isStepOpen: (Int) -> Bool
    let stepID: (Int) -> String
    let toggleStep: (Int) -> Void
    /// The folds of each step of this folder, kept by the plan.
    let stepFolds: (Int) -> Binding<PaneStepFolds>

    var body: some View {
        // The lines of each Copy are made once for the folder, in step
        // order (planCopyLines): the cd line of this folder, never of the
        // repo root.
        let lines = planCopyLines(folder)
        let checkLines = planCopyLines(folder, of: \.checks)
        let cooldownLines = planCopyLines(folder, of: \.cooldownCommands)
        PaneFolderBox {
            VStack(alignment: .leading, spacing: 0) {
                PaneFolderHead(
                    words: planFolderWords(folder, repoName: repoName), count: planFolderCountWords(folder),
                    isOpen: true
                )
                .accessibilityElement(children: .combine)
                .accessibilityAddTraits(.isHeader)
                .accessibilityValue(foldable ? "expanded" : "")
                VStack(alignment: .leading, spacing: 0) {
                    if !folder.sameIn.isEmpty {
                        note("Same steps in \(folder.sameIn.joined(separator: ", "))")
                    }
                    if !folder.worktreeNote.isEmpty {
                        note(folder.worktreeNote)
                    }
                    ForEach(Array(folder.steps.enumerated()), id: \.offset) { index, step in
                        PaneStepView(
                            number: index + 1, step: step, tool: folder.tool, isOpen: isStepOpen(index),
                            copyLines: lines[index], checkLines: checkLines[index],
                            cooldownLines: cooldownLines[index], editor: editor, rowID: stepID(index),
                            folds: stepFolds(index), toggle: { toggleStep(index) })
                    }
                    if !folder.closing.isEmpty {
                        Text(planClosingWords(folder.closing))
                            .font(PanelTheme.font(.small))
                            .foregroundStyle(PanelTheme.t3)
                            .lineBox(.small)
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                            .padding(.top, 10)
                    }
                }
                .padding(.horizontal, 12)
                .padding(.top, 2)
                .padding(.bottom, 12)
            }
        }
    }

    private func note(_ words: String) -> some View {
        Text(words)
            .font(PanelTheme.font(.small))
            .foregroundStyle(PanelTheme.t3)
            .lineBox(.small)
            .fixedSize(horizontal: false, vertical: true)
            .textSelection(.enabled)
            .padding(.bottom, 8)
    }
}

/// PaneStepView is one step (R698), with a line above it (the prototype's
/// `.step`). Closed, it is one row: its number, the engine's title and how
/// much it holds. Open, it adds its commands, its cooldown commands, the
/// notes that stay open, its optional checks, its packages one line each,
/// then the folded notes and the override snippet, each under one row of its
/// own. A fold never holds another fold.
private struct PaneStepView: View {
    let number: Int
    let step: PlanStep
    /// The tool of the folder, which names the file of the override snippet.
    let tool: String
    let isOpen: Bool
    /// The line that the Copy of each command gives, in command order
    /// (planCopyLines); nil gives no Copy.
    let copyLines: [String?]
    let checkLines: [String?]
    let cooldownLines: [String?]
    let editor: EditorApp?
    /// The ID of the step's row, which the plan brings into sight when the
    /// step opens.
    let rowID: String
    /// The folds of the step, which outlive a close of the step.
    @Binding var folds: PaneStepFolds
    let toggle: () -> Void

    @State private var hovered = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            // The label is set on the content of the button, as the other
            // buttons of the app do, so the button keeps its trait and its
            // press for VoiceOver.
            Button(action: toggle) {
                row
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(planStepVoiceOverLabel(number: number, step: step, isOpen: isOpen))
            }
            .buttonStyle(.plain)
            .onHover { hovered = $0 }
            .help(isOpen ? "Hide this step" : "Show this step")
            .id(rowID)
            if isOpen {
                PaneStepBody(
                    step: step, tool: tool, copyLines: copyLines, checkLines: checkLines,
                    cooldownLines: cooldownLines, editor: editor, folds: $folds
                )
                .padding(.leading, 30)
                .padding(.bottom, 12)
            }
        }
        .overlay(alignment: .top) {
            Rectangle().fill(PanelTheme.line).frame(height: 1)
        }
    }

    private var row: some View {
        // The number of the remove step, the step of the malicious
        // packages, has the attack tone (`planStepRemoves`; the prototype's
        // `.step-head .no.attack`).
        let removes = planStepRemoves(step)
        return HStack(alignment: .center, spacing: 10) {
            Text("\(number)")
                .font(PanelTheme.font(.tiny, .semibold))
                .foregroundStyle(removes ? PanelTheme.attack : PanelTheme.t2)
                .monospacedDigit()
                .frame(width: 20, height: 20)
                .background(Circle().fill(removes ? PanelTheme.attackTint : PanelTheme.soft))
                .overlay {
                    if removes { Circle().strokeBorder(PanelTheme.attackLine, lineWidth: 1) }
                }
            Text(step.title)
                .font(PanelTheme.font(.body, .medium))
                .foregroundStyle(hovered ? PanelTheme.accentHi : PanelTheme.t1)
                .lineBox(18, size: .body)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(planStepCountWords(step))
                .font(PanelTheme.font(.caption))
                .foregroundStyle(PanelTheme.t3)
                .monospacedDigit()
                .lineLimit(1)
                .fixedSize()
            Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                .font(.system(size: 10, weight: .semibold))
                .foregroundStyle(hovered ? PanelTheme.t2 : PanelTheme.t4)
                .frame(width: 12)
        }
        .padding(.vertical, 8)
        .frame(minHeight: 40)
        .contentShape(Rectangle())
    }
}

/// PaneStepBody is the content of an open step. Its folds are kept by the
/// plan (`PaneStepFolds`), so they stay as they were when the step closes
/// and opens again.
private struct PaneStepBody: View {
    let step: PlanStep
    let tool: String
    let copyLines: [String?]
    let checkLines: [String?]
    let cooldownLines: [String?]
    let editor: EditorApp?
    @Binding var folds: PaneStepFolds
    @Environment(\.planPaneStart) private var start

    var body: some View {
        let notes = planNoteSplit(step)
        let foldsOpen = start?.foldsOpen ?? false
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(zip(step.commands, copyLines).enumerated()), id: \.offset) { _, pair in
                CommandBox(command: pair.0, copy: pair.1, lineChars: planCommandLineChars)
            }
            if !step.cooldownCommands.isEmpty {
                // The commands in the form that keeps the cooldown of the
                // repo come under the commands, with a label that says that
                // they are the other form: the person runs one form, not
                // both (R728).
                label("To keep the cooldown of \(step.cooldownDays) days:")
                ForEach(Array(zip(step.cooldownCommands, cooldownLines).enumerated()), id: \.offset) { _, pair in
                    CommandBox(command: pair.0, copy: pair.1, lineChars: planCommandLineChars)
                }
            }
            ForEach(Array(notes.open.enumerated()), id: \.offset) { _, note in
                // The note to rotate the secrets has the warm color of the
                // prototype's `.warnline`, because it asks for an act
                // outside the project.
                noteText(note, color: note == rotateSecretsNote ? PanelTheme.critical : PanelTheme.t2)
            }
            if !step.checks.isEmpty {
                // The checks come after the notes and under their own label,
                // never among the commands: the fix of a pip step is the pin
                // change in its notes, and its check only installs the
                // changed file (R176).
                label("Optional check")
                ForEach(Array(zip(step.checks, checkLines).enumerated()), id: \.offset) { _, pair in
                    CommandBox(command: pair.0, copy: pair.1, lineChars: planCommandLineChars)
                }
            }
            packages
            if !notes.folded.isEmpty {
                let open = folds.notesOpen ?? foldsOpen
                PaneFoldRow(
                    words: planFoldedNotesWords(folded: notes.folded.count, open: notes.open.count), isOpen: open
                ) { folds.notesOpen = !open }
                if open {
                    ForEach(Array(notes.folded.enumerated()), id: \.offset) { _, note in
                        noteText(note, color: PanelTheme.t2)
                    }
                }
            }
            if !step.override.isEmpty {
                // The override pins each package of the step at its fixed
                // version. It folds, because the person needs it only when a
                // refresh leaves a package old (repo fix plan design,
                // section 3). The snippet goes into a file as it is, so Copy
                // gives the snippet alone, with no cd line and no "$".
                let open = folds.overrideOpen ?? foldsOpen
                PaneFoldRow(words: Copied.overrideRowWords(tool: tool, snippet: step.override), isOpen: open) {
                    folds.overrideOpen = !open
                }
                if open {
                    CommandBox(
                        command: step.override, copy: step.override, moreWords: "Show the full snippet", prompt: false,
                        lineChars: planSnippetLineChars)
                }
            }
        }
    }

    /// The packages of the step, one line each: the first few, and at least
    /// up to the last malicious package (planMaliciousEnd), then "Show all
    /// N packages" (planPackagesShown). The rows are lazy, because a real
    /// step can hold 85 packages.
    @ViewBuilder private var packages: some View {
        if !step.packages.isEmpty {
            let showsAll = folds.showsAllPackages ?? start?.showsAll ?? false
            let shown = planPackagesShown(
                total: step.packages.count, malicious: planMaliciousEnd(step.packages.map(\.malicious)),
                showAll: showsAll)
            LazyVStack(alignment: .leading, spacing: 5) {
                ForEach(Array(step.packages.prefix(shown.count).enumerated()), id: \.offset) { _, package in
                    PanePackageRow(package: package, showsRelease: step.kind == "major", editor: editor)
                }
            }
            if let words = shown.moreWords {
                MoreLink(words: words) { folds.showsAllPackages = true }
            }
        }
    }

    private func label(_ words: String) -> some View {
        Text(words)
            .font(PanelTheme.font(.caption, .semibold))
            .foregroundStyle(PanelTheme.t3)
            .lineBox(.caption)
    }

    private func noteText(_ words: String, color: Color) -> some View {
        Text(words)
            .font(PanelTheme.font(.small))
            .foregroundStyle(color)
            .lineBox(.small)
            .fixedSize(horizontal: false, vertical: true)
            .textSelection(.enabled)
    }
}

/// PaneFoldRow is the row that opens a fold of an open step (the folded
/// notes, the override snippet): a chevron and words that say what it holds.
/// It is the second and last level of the plan's folds (R698).
private struct PaneFoldRow: View {
    let words: String
    let isOpen: Bool
    let toggle: () -> Void
    @State private var hovered = false
    /// Makes the row of the pane the person's choice before the fold
    /// changes (`PanePress`, R810, each press claims its row).
    @Environment(\.panePress) private var press

    var body: some View {
        Button {
            press(toggle)
        } label: {
            HStack(spacing: 6) {
                Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .frame(width: 12)
                    .accessibilityHidden(true)
                Text(words)
                    .font(PanelTheme.font(.small, .medium))
                    .lineBox(.small)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .foregroundStyle(hovered ? PanelTheme.t1 : PanelTheme.t2)
            .frame(minHeight: 26)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .accessibilityValue(isOpen ? "expanded" : "collapsed")
    }
}

/// PanePackageRow is one package of a step, on one line (R698; the
/// prototype's `.pkgs`): its name and versions at the left, and at the right
/// the tag of a malicious package, how it comes in ("dev", "via <parent>",
/// `planPackageLine`), the small link to its manifest line and, for a new
/// major, its release notes. When the line does not fit the width, the parts
/// at the right go to a second line, so no word is cut and the name keeps its
/// room.
private struct PanePackageRow: View {
    let package: PlanPackage
    let showsRelease: Bool
    /// The editor that the manifest link opens with; nil makes the link
    /// plain words.
    let editor: EditorApp?

    var body: some View {
        let line = planPackageLine(package)
        ViewThatFits(in: .horizontal) {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                nameAndVersions(line.versions)
                Spacer(minLength: 0)
                tail(via: line.via)
            }
            VStack(alignment: .leading, spacing: 2) {
                nameAndVersions(line.versions)
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    tail(via: line.via)
                }
            }
            // A name and versions that do not fit one line together wrap,
            // as the last form, so nothing is cut.
            VStack(alignment: .leading, spacing: 2) {
                Text("\(Text(package.name).foregroundStyle(PanelTheme.t1)) \(Text(line.versions).foregroundStyle(PanelTheme.t3))")
                    .font(PanelTheme.mono())
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    tail(via: line.via)
                }
            }
        }
    }

    private func nameAndVersions(_ versions: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 7) {
            Text(package.name)
                .foregroundStyle(PanelTheme.t1)
            Text(versions)
                .foregroundStyle(PanelTheme.t3)
        }
        .font(PanelTheme.mono())
        .lineLimit(1)
        .fixedSize()
        .textSelection(.enabled)
    }

    @ViewBuilder private func tail(via: String?) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            if package.malicious {
                Text("Malicious")
                    .font(PanelTheme.font(.caption, .semibold))
                    .foregroundStyle(PanelTheme.attack)
            }
            if let via {
                Text(via)
                    .font(PanelTheme.font(.caption))
                    .foregroundStyle(PanelTheme.t3)
            }
            if let words = manifestWords(package.manifest, line: package.line) {
                manifestLink(words)
            }
            if showsRelease, let url = webLink(package.releaseURL) {
                PaneWebLink(words: "Release notes", url: url)
            }
        }
        .lineLimit(1)
        .fixedSize()
    }

    /// The manifest link opens the file with the editor of the editor
    /// button, as today (`Opener.open`, the path that the engine gives); it
    /// does not open at the line, and its tooltip says so (`manifestHelp`).
    /// With no editor it is plain words.
    @ViewBuilder private func manifestLink(_ words: String) -> some View {
        if let editor {
            let help = manifestHelp(package, opens: true)
            PaneSmallLink(words: words, help: help) { _ = Opener.open(package.manifest, with: editor) }
                .accessibilityLabel(help)
        } else {
            Text(words)
                .font(PanelTheme.font(.caption))
                .foregroundStyle(PanelTheme.t3)
                .help(manifestHelp(package, opens: false))
        }
    }
}

/// PaneSmallLink is a small link of a package line: accent words, underlined
/// while the pointer is over them, as the links of the header.
private struct PaneSmallLink: View {
    let words: String
    let help: String
    let action: () -> Void
    @State private var hovered = false
    /// Makes the row of the pane the person's choice before the open
    /// (`PanePress`, R810, each press claims its row).
    @Environment(\.panePress) private var press

    var body: some View {
        Button {
            press(action)
        } label: {
            Text(words)
                .font(PanelTheme.font(.caption, .medium))
                .foregroundStyle(PanelTheme.accent)
                .underline(hovered)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .help(help)
    }
}

/// PaneWebLink is the "Release notes" link of a package of a major step: it
/// opens only a web page that `webLink` let through, in the default browser.
/// It is a button that opens the page through `openURL`, as a `Link` does,
/// so its press makes the row of the pane the person's choice first
/// (`PanePress`, R810, each press claims its row); it keeps the look and,
/// for VoiceOver, the trait of a link.
private struct PaneWebLink: View {
    let words: String
    let url: URL
    @State private var hovered = false
    @Environment(\.panePress) private var press
    @Environment(\.openURL) private var openURL

    var body: some View {
        Button {
            press { openURL(url) }
        } label: {
            Text(words)
                .font(PanelTheme.font(.caption, .medium))
                .foregroundStyle(PanelTheme.accent)
                .underline(hovered)
        }
        .buttonStyle(.plain)
        .accessibilityRemoveTraits(.isButton)
        .accessibilityAddTraits(.isLink)
        .onHover { hovered = $0 }
        .help(url.absoluteString)
    }
}
