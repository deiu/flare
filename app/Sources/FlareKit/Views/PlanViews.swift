import SwiftUI

// The fix plan of a repo in the detail view (repo fix plan design, sections
// 3 and 4.0; redesign proposal 5.6 and mockup 4.1, R698): one plan for each
// project folder, the first folder with a remove step open (else the first
// folder) and the others folded. A real plan folder was 1,800 points high in
// a popover that shows about 600, so a step is one row until it opens, one
// step of a folder is open at a time, a package is one line, and the notes
// that the person needs only when a fix did not work fold under one row.
// The content does not change: every command, note and package is one click
// away, and "Copy prompt" copies the whole plan. The app never runs a command (main design 6.1): each command
// block can be selected, and its "Copy" puts one full line on the clipboard,
// `cd '<folder>' && <command>`, that works in any terminal. A real step can
// hold 85 packages, and the engine joins all its packages into one command of
// about 1,200 characters. So an open step shows its first few packages, a
// long command or snippet shows its first four lines, and a button shows the
// rest in place; Copy always gives the full text. The rows are plain stacks,
// not lazy ones, because the popover measures the detail view to size its
// scroll view, and a lazy stack that never measured its rows draws nothing.

/// PlanFolding is which folder of a plan is open. Only one folder is open at
/// a time: at first the first folder that has a remove step, else the first
/// folder (planStartFolder), then the one the person clicks. The open folder
/// heads the plan, and every other folder is one folded row with its count
/// of steps (mockup 4.1, controller ruling on Task 6), so the plan of a
/// monorepo with 24 lock folders shows one folder of steps (design section
/// 3, review focus 1).
struct PlanFolding: Equatable {
    /// The index of the folder that the person opened; nil until they click
    /// one, so the plan opens where planStartFolder says. The view that
    /// keeps the folding cannot read the plan when it makes its state, so
    /// the start folder comes from the plan each time it is asked for.
    private(set) var chosen: Int?

    /// openIndex gives the folder that is open in `plan`. A chosen index
    /// past the end, after a new scan, gives the start folder, as the editor
    /// button does (openPlanFolder).
    func openIndex(_ plan: [PlanFolder]) -> Int {
        if let chosen, plan.indices.contains(chosen) {
            return chosen
        }
        return planStartFolder(plan)
    }

    /// folded gives the folders that show as folded rows, in plan order:
    /// every folder but the open one.
    func folded(_ plan: [PlanFolder]) -> [Int] {
        let shown = openIndex(plan)
        return plan.indices.filter { $0 != shown }
    }

    /// select opens the folder at `index` and closes the one that was open.
    mutating func select(_ index: Int) {
        chosen = index
    }
}

/// planStartFolder gives the folder that a plan opens on: the first folder
/// that has a remove step, else the first folder (controller ruling of
/// 2026-11-16 on R698). A remove step holds a malicious package, and the
/// engine puts the main tree first, so a malicious package of a later
/// folder of a monorepo would else sit behind a folded row
/// (hide-only-on-evidence). Its remove step is the first step of that
/// folder, which PlanStepFolds opens.
func planStartFolder(_ plan: [PlanFolder]) -> Int {
    plan.firstIndex(where: planFolderHasRemove) ?? 0
}

/// PlanSection is the "Fix plan" part of the detail view of a repo with a
/// plan. It takes the place of the action block (design section 4.0). The
/// detail view keeps the folding of the folders, because its editor button
/// opens the folder that is open here; the section keeps which step of each
/// folder is open (R698), which starts again with a new plan, because the
/// detail view gives the section a new identity then.
struct PlanSection: View {
    let thing: Thing
    @Binding var folding: PlanFolding
    /// The editor that the manifest link opens with; nil makes the link
    /// plain words.
    var editor: EditorApp?
    /// Opens the folded notes and the override snippet of an open step at
    /// first; only the render tests set it, so the picture shows them.
    var foldsOpen = false
    /// Brings the view with this ID into sight: the row of a step that opens,
    /// which can move out of sight when a taller step above it closes.
    var reveal: (String) -> Void = { _ in }

    @State private var steps: PlanStepFolds

    init(
        thing: Thing, folding: Binding<PlanFolding>, editor: EditorApp? = nil, foldsOpen: Bool = false,
        steps: PlanStepFolds? = nil, reveal: @escaping (String) -> Void = { _ in }
    ) {
        self.thing = thing
        _folding = folding
        self.editor = editor
        self.foldsOpen = foldsOpen
        self.reveal = reveal
        _steps = State(initialValue: steps ?? PlanStepFolds(folders: thing.plan))
    }

    /// stepID names the row of a step, for `reveal`.
    static func stepID(folder: Int, step: Int) -> String {
        "plan-step-\(folder)-\(step)"
    }

    var body: some View {
        let plan = thing.plan
        let open = folding.openIndex(plan)
        VStack(alignment: .leading, spacing: 0) {
            if plan.indices.contains(open) {
                PlanFolderView(
                    folder: plan[open], repoName: thing.name, foldable: plan.count > 1, editor: editor,
                    foldsOpen: foldsOpen,
                    isStepOpen: { steps.isOpen(folder: open, step: $0) },
                    stepID: { Self.stepID(folder: open, step: $0) },
                    toggleStep: { toggle(folder: open, step: $0) }
                )
                // The open folder has one place in the view, so without its own
                // identity a folder that opens would take the "Show all"
                // packages, the open folds and the long commands of the folder
                // that closed, step by step. The settings of the agent tab do
                // the same with `.id(choice)`.
                .id(open)
            }
            ForEach(folding.folded(plan), id: \.self) { index in
                Rule()
                PlanFolderRow(folder: plan[index], repoName: thing.name) { folding.select(index) }
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 10)
        .padding(.bottom, 12)
    }

    /// toggle opens or closes a step. A fold changes in place with no
    /// animation, as the entries of the Docker group do: the popover's panel
    /// fits its height in the layout pass that changes the content (R665), and
    /// a growing fold would make it fit again on every frame. The row of a
    /// step that opens comes into sight after the change.
    private func toggle(folder: Int, step: Int) {
        steps.open(folder: folder, step: step)
        if steps.isOpen(folder: folder, step: step) {
            let id = Self.stepID(folder: folder, step: step)
            // The scroll moves after the layout of the change, so it brings
            // the row to where it is now and not to where it was.
            Task { @MainActor in reveal(id) }
        }
    }
}

/// PlanFolderView is the open folder of a plan: the heading of the plan,
/// which names the folder and its tool and counts its steps on one line
/// (mockup 4.1), then its step rows and its closing line.
struct PlanFolderView: View {
    let folder: PlanFolder
    let repoName: String
    /// True when the plan has other folders, which show as folded rows; the
    /// heading then tells VoiceOver that this folder is the open one.
    let foldable: Bool
    let editor: EditorApp?
    let foldsOpen: Bool
    let isStepOpen: (Int) -> Bool
    let stepID: (Int) -> String
    let toggleStep: (Int) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            heading
            if !folder.sameIn.isEmpty {
                // The worktrees that the engine folded into this folder.
                Text("Same steps in \(folder.sameIn.joined(separator: ", "))")
                    .font(Theme.text(.small))
                    .foregroundStyle(Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !folder.worktreeNote.isEmpty {
                // A folder of a linked Git worktree that did not fold.
                Text(folder.worktreeNote)
                    .font(Theme.text(.small))
                    .foregroundStyle(Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            let lines = planCopyLines(folder)
            let checkLines = planCopyLines(folder, of: \.checks)
            let cooldownLines = planCopyLines(folder, of: \.cooldownCommands)
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(folder.steps.enumerated()), id: \.offset) { index, step in
                    Rule()
                    PlanStepView(
                        number: index + 1, step: step, tool: folder.tool, isOpen: isStepOpen(index),
                        copyLines: lines[index], checkLines: checkLines[index],
                        cooldownLines: cooldownLines[index], editor: editor, foldsOpen: foldsOpen,
                        rowID: stepID(index), toggle: { toggleStep(index) })
                }
                if !folder.closing.isEmpty {
                    Rule()
                    Text(planClosingWords(folder.closing))
                        .font(Theme.text(.small))
                        .foregroundStyle(Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.vertical, 8)
                }
            }
        }
    }

    /// The heading names the folder relative to the repo, or the repo at its
    /// root, and the tool, so the person knows where the commands go; it
    /// wraps rather than cut a long folder name.
    private var heading: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(planHeadingWords(folder, repoName: repoName))
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.quiet)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(planFolderCountWords(folder))
                .font(Theme.text(.caption))
                .foregroundStyle(Theme.quiet)
                .monospacedDigit()
                .lineLimit(1)
                .fixedSize()
        }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
        .accessibilityValue(foldable ? "expanded" : "")
    }
}

/// PlanFolderRow is a folder of the plan that is not open: one row with the
/// folder, its tool and its count of steps (mockup 4.1). A click opens it
/// and folds the folder that was open.
struct PlanFolderRow: View {
    let folder: PlanFolder
    let repoName: String
    let open: () -> Void

    @State private var hovering = false

    var body: some View {
        Button(action: open) {
            HStack(alignment: .center, spacing: 10) {
                Image(systemName: "folder")
                    .font(.system(size: 10, weight: .medium))
                    .foregroundStyle(Theme.soft)
                    .frame(width: 22, height: 22)
                    .background(RoundedRectangle(cornerRadius: 6, style: .continuous).fill(Theme.softFill))
                Text(planFolderWords(folder, repoName: repoName))
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(planFoldedFolderWords(folder))
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.quiet)
                    .monospacedDigit()
                    .lineLimit(1)
                    .fixedSize()
                Image(systemName: "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(hovering ? Theme.muted : Theme.quiet)
                    .frame(width: 12)
            }
            .padding(.vertical, 7)
            .frame(minHeight: 36)
            .hoverFill(.row, outset: 6)
            .contentShape(Rectangle())
            .accessibilityElement(children: .combine)
            .accessibilityValue("collapsed")
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help("Show the steps of this folder")
    }
}

/// planFolderWords names a folder of the plan: the folder relative to the
/// repo, or the repo at its root, and its tool ("packages/api · npm").
func planFolderWords(_ folder: PlanFolder, repoName: String) -> String {
    let name = folder.relative.isEmpty ? repoName : folder.relative
    return folder.tool.isEmpty ? name : "\(name) · \(folder.tool)"
}

/// planHeadingWords is the heading of the open folder: "Fix plan · web ·
/// npm" (mockup 4.1).
func planHeadingWords(_ folder: PlanFolder, repoName: String) -> String {
    "Fix plan · \(planFolderWords(folder, repoName: repoName))"
}

/// PlanStepView is one step (R698). Closed, it is one row: its number, the
/// engine's title and how many packages it has. Open, it adds its commands,
/// the notes that stay open, its optional checks, its packages one line each,
/// then the folded notes and the override snippet, each under one row of its
/// own. A fold never holds another fold.
struct PlanStepView: View {
    let number: Int
    let step: PlanStep
    /// The tool of the folder, which names the file of the override snippet.
    let tool: String
    let isOpen: Bool
    /// The line that the Copy of each command gives, in command order
    /// (planCopyLines); nil gives no Copy.
    let copyLines: [String?]
    /// The line that the Copy of each check gives, in check order.
    let checkLines: [String?]
    /// The line that the Copy of each cooldown command gives, in order.
    let cooldownLines: [String?]
    let editor: EditorApp?
    /// The ID of the step's row, which the plan brings into sight when the
    /// step opens.
    let rowID: String
    let toggle: () -> Void

    @State private var showsOverride: Bool
    @State private var showsFoldedNotes: Bool
    @State private var showsAllPackages = false
    @State private var hovering = false

    init(
        number: Int, step: PlanStep, tool: String, isOpen: Bool, copyLines: [String?], checkLines: [String?],
        cooldownLines: [String?], editor: EditorApp?, foldsOpen: Bool = false, rowID: String,
        toggle: @escaping () -> Void
    ) {
        self.number = number
        self.step = step
        self.tool = tool
        self.isOpen = isOpen
        self.copyLines = copyLines
        self.checkLines = checkLines
        self.cooldownLines = cooldownLines
        self.editor = editor
        self.rowID = rowID
        self.toggle = toggle
        _showsOverride = State(initialValue: foldsOpen)
        _showsFoldedNotes = State(initialValue: foldsOpen)
    }

    /// How many packages an open step shows before its "Show all" button,
    /// as mockup 4.1 shows them (controller ruling on Task 6). With the four
    /// line cap of a long command (CodeBlock), a step with 85 packages stays
    /// short.
    static let packagesShown = 4

    /// The indent of the content of an open step: the number's width and
    /// its space, so the content lines up with the title (mockup 4.1).
    static let contentIndent: CGFloat = 30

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
            .onHover { hovering = $0 }
            .help(isOpen ? "Hide this step" : "Show this step")
            .id(rowID)
            if isOpen {
                content
                    .padding(.leading, Self.contentIndent)
                    .padding(.bottom, 12)
            }
        }
    }

    private var row: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text("\(number)")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.soft)
                .monospacedDigit()
                .frame(width: 20, height: 20)
                .background(Circle().fill(Theme.softFill))
                .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 }
            Text(step.title)
                .font(Theme.text(.bodyMedium))
                .foregroundStyle(Theme.text)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(planStepCountWords(step))
                .font(Theme.text(.caption))
                .foregroundStyle(Theme.quiet)
                .monospacedDigit()
                .lineLimit(1)
                .fixedSize()
            Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                .font(.system(size: 10, weight: .semibold))
                .foregroundStyle(hovering ? Theme.muted : Theme.quiet)
                .frame(width: 12)
        }
        .padding(.vertical, 8)
        .frame(minHeight: 36)
        .hoverFill(.row, outset: 6)
        .contentShape(Rectangle())
    }

    @ViewBuilder
    private var content: some View {
        let notes = planNoteSplit(step)
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(zip(step.commands, copyLines).enumerated()), id: \.offset) { _, pair in
                CodeBlock(text: pair.0, copyText: pair.1, moreWords: "Show the full command")
            }
            if !step.cooldownCommands.isEmpty {
                cooldown
            }
            ForEach(Array(notes.open.enumerated()), id: \.offset) { _, note in
                // The note to rotate the secrets has the warm color of the
                // mockup, because it asks for an act outside the project.
                Text(note)
                    .font(Theme.text(.body))
                    .foregroundStyle(note == rotateSecretsNote ? Theme.apricot : Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !step.checks.isEmpty {
                checks
            }
            packages
            if !notes.folded.isEmpty {
                FoldRow(words: planFoldedNotesWords(folded: notes.folded.count, open: notes.open.count), isOpen: $showsFoldedNotes)
                if showsFoldedNotes {
                    ForEach(Array(notes.folded.enumerated()), id: \.offset) { _, note in
                        Text(note)
                            .font(Theme.text(.body))
                            .foregroundStyle(Theme.muted)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
            if !step.override.isEmpty {
                overrideBlock
            }
        }
    }

    /// The commands in the form that keeps the cooldown of the repo come
    /// under the commands, with a label that says it is their other form:
    /// the person runs one form, not both (ruling R728).
    private var cooldown: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("To keep the cooldown of \(step.cooldownDays) days:")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.quiet)
            ForEach(Array(zip(step.cooldownCommands, cooldownLines).enumerated()), id: \.offset) { _, pair in
                CodeBlock(text: pair.0, copyText: pair.1, moreWords: "Show the full command")
            }
        }
    }

    /// The checks come after the notes and under their own label, never
    /// among the commands: the fix of a pip step is the pin change in its
    /// notes, and its check only installs the changed file (ruling R176).
    private var checks: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Optional check")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.quiet)
            ForEach(Array(zip(step.checks, checkLines).enumerated()), id: \.offset) { _, pair in
                CodeBlock(text: pair.0, copyText: pair.1, moreWords: "Show the full command")
            }
        }
    }

    @ViewBuilder
    private var packages: some View {
        if !step.packages.isEmpty {
            let shown = showsAllPackages ? step.packages : Array(step.packages.prefix(Self.packagesShown))
            VStack(alignment: .leading, spacing: 4) {
                ForEach(Array(shown.enumerated()), id: \.offset) { _, package in
                    PlanPackageRow(package: package, showsRelease: step.kind == "major", editor: editor)
                }
            }
            if !showsAllPackages, step.packages.count > Self.packagesShown {
                ShowMoreButton(words: "Show all \(step.packages.count) packages") { showsAllPackages = true }
            }
        }
    }

    /// The override pins each package of the step at its fixed version. It
    /// is folded, because the person needs it only when a refresh leaves a
    /// package old (design section 3). Its row names the file it goes in, as
    /// mockup 4.1 does, when the snippet says which one.
    private var overrideBlock: some View {
        VStack(alignment: .leading, spacing: 8) {
            FoldRow(words: Copied.overrideRowWords(tool: tool, snippet: step.override), isOpen: $showsOverride)
            if showsOverride {
                // The snippet goes into a file as it is, so Copy gives the
                // snippet alone, with no cd line.
                CodeBlock(text: step.override, copyText: step.override, moreWords: "Show the full snippet")
            }
        }
    }
}

/// planStepVoiceOverLabel is what VoiceOver says for the row of a step: its
/// number, title, how much it holds and whether it is open (R698).
func planStepVoiceOverLabel(number: Int, step: PlanStep, isOpen: Bool) -> String {
    let count = planStepCountWords(step)
    return "Step \(number), \(step.title)\(count.isEmpty ? "" : ", \(count)"), \(isOpen ? "expanded" : "collapsed")"
}

/// FoldRow is the row that opens a fold of an open step (the folded notes,
/// the override snippet): a chevron and words that say what it holds. It is
/// the second and last level of the plan's folds (mockup 4.1).
struct FoldRow: View {
    let words: String
    @Binding var isOpen: Bool

    var body: some View {
        Button { isOpen.toggle() } label: {
            HStack(spacing: 6) {
                Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .frame(width: 12)
                Text(words)
                    .font(Theme.text(.small))
                    .fixedSize(horizontal: false, vertical: true)
            }
            .foregroundStyle(Theme.muted)
            .frame(minHeight: 28)
            .hoverFill(outset: 6)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityValue(isOpen ? "expanded" : "collapsed")
    }
}

/// PlanPackageRow is one package of a step, on one line (R698): its name,
/// its versions, the tag of a malicious package, how it comes in ("dev",
/// "via <parent>"), the small link to its manifest line and, for a new
/// major, its release notes. When the line does not fit the width, the
/// parts after the versions go to a second line, so no word is cut and the
/// name keeps its room.
struct PlanPackageRow: View {
    let package: PlanPackage
    let showsRelease: Bool
    /// The editor that the manifest link opens with; nil makes the link
    /// plain words.
    let editor: EditorApp?

    var body: some View {
        let line = planPackageLine(package)
        ViewThatFits(in: .horizontal) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                name
                versions(line.versions)
                Spacer(minLength: 0)
                tail(via: line.via)
            }
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    name
                    versions(line.versions)
                    Spacer(minLength: 0)
                }
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    tail(via: line.via)
                    Spacer(minLength: 0)
                }
            }
            // A name and versions that do not fit one line together wrap,
            // as the last form, so nothing is cut.
            VStack(alignment: .leading, spacing: 2) {
                Text("\(Text(package.name).font(Theme.text(.code)).foregroundStyle(Theme.text))  \(Text(line.versions).font(Theme.text(.small)).foregroundStyle(Theme.muted))")
                    .fixedSize(horizontal: false, vertical: true)
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    tail(via: line.via)
                    Spacer(minLength: 0)
                }
            }
        }
    }

    private var name: some View {
        Text(package.name)
            .font(Theme.text(.code))
            .foregroundStyle(Theme.text)
            .lineLimit(1)
            .fixedSize()
    }

    private func versions(_ words: String) -> some View {
        Text(words)
            .font(Theme.text(.small))
            .foregroundStyle(Theme.muted)
            .monospacedDigit()
            .lineLimit(1)
            .fixedSize()
    }

    @ViewBuilder
    private func tail(via: String?) -> some View {
        if package.malicious {
            Text("Malicious")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.urgent)
                .lineLimit(1)
                .fixedSize()
        }
        if let via {
            Text(via)
                .font(Theme.text(.caption))
                .foregroundStyle(Theme.quiet)
                .lineLimit(1)
                .fixedSize()
        }
        if let words = manifestWords(package.manifest, line: package.line) {
            manifestLink(words)
        }
        if showsRelease, let url = webLink(package.releaseURL) {
            WebLinkLabel(words: "Release notes", url: url)
        }
    }

    /// The manifest link opens the file, not the line: an editor has no
    /// common way to open at a line, and Flare keeps no list of editors
    /// (design section 4.0). So its tooltip names the file and the line to
    /// look at, and never promises to open at the line. With no editor it is
    /// plain words.
    @ViewBuilder
    private func manifestLink(_ words: String) -> some View {
        let file = (package.manifest as NSString).lastPathComponent
        let help = package.line > 0 ? "Open \(file); the package is on line \(package.line)" : "Open \(file)"
        if let editor {
            Button { _ = Opener.open(package.manifest, with: editor) } label: {
                Text("\(words) ↗")
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.accent)
                    .lineLimit(1)
                    .fixedSize()
                    .hoverFill(outset: 6, outsetY: 3)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(help)
            .accessibilityLabel(help)
        } else {
            Text(words)
                .font(Theme.text(.caption))
                .foregroundStyle(Theme.quiet)
                .lineLimit(1)
                .fixedSize()
                .help(package.line > 0 ? "\(file), line \(package.line)" : file)
        }
    }
}

/// CodeBlock is a command or a snippet in a mono block whose text can be
/// selected (except on one line), with a "Copy" button. The block shows `text`; Copy puts
/// `copyText` on the clipboard, which for a command is the full cd line, and
/// shows "Copied" in its Copy button for 2 seconds. A long text shows its
/// first `lines` lines and a button with `moreWords` that shows it all; Copy
/// gives the full text in both states.
struct CodeBlock: View {
    let text: String
    /// The text that Copy gives. nil hides the Copy button: the text still
    /// shows and can be selected, but Flare does not offer a line that is
    /// not safe to paste (ruling R291).
    let copyText: String?
    let moreWords: String
    /// With `oneLine` the block shows one line with no button that shows
    /// more, as on the card of the main view (ruling R544), where the whole
    /// command is one click away in the detail view. Copy still gives the
    /// full text. Its text cannot be selected: on the card, Copy, ⌘C and
    /// "Details" give the text, and a selection there would take ⌘C from
    /// the card (ruling of the Task 3 review). Selectable text stays in the
    /// views opened on top.
    let oneLine: Bool
    /// A count that the popover raises when ⌘C copies this block's text, so
    /// the block shows "Copied" as after a click (ruling of the Task 3
    /// review); nil for a block that no key copies.
    let copySignal: Int?

    @State private var showsAll = false
    private var copied = CopiedFlag(for: .seconds(2))

    /// `moreWords` is the button of a long text; a one-line block never
    /// shows that button, so it leaves the words out.
    init(text: String, copyText: String?, moreWords: String = "", oneLine: Bool = false, copySignal: Int? = nil) {
        self.text = text
        self.copyText = copyText
        self.moreWords = moreWords
        self.oneLine = oneLine
        self.copySignal = copySignal
    }

    /// selectsText says whether the text of the block can be selected: not
    /// on one line, the card's block.
    var selectsText: Bool { !oneLine }

    /// The lines that a long text shows before its button.
    static let lines = 4

    /// isLong says whether `text` takes more than four lines in the block.
    /// It counts characters and line ends and does not measure the drawn
    /// text, so the cap is the same in the popover and in ImageRenderer,
    /// which draws once and never sees a measured state. The block is about
    /// 29 mono characters wide in the 360 point popover, so 120 characters
    /// always wrap to more than four lines; a shorter text that wraps to five
    /// shows in full, which costs a line and never hides text without a
    /// button.
    static func isLong(_ text: String) -> Bool {
        text.split(separator: "\n", omittingEmptySubsequences: false).count > lines || text.count > 120
    }

    var body: some View {
        let capped = !oneLine && Self.isLong(text) && !showsAll
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .top, spacing: 8) {
                Text(text)
                    .font(Theme.text(.code))
                    .foregroundStyle(Theme.text)
                    .lineLimit(oneLine ? 1 : capped ? Self.lines : nil)
                    .truncationMode(.tail)
                    .textSelectable(selectsText)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 4)
                if let copyText {
                    CopyButton(isOn: copied.isOn) { copy(copyText) }
                }
            }
            .padding(.leading, 12)
            .padding(.trailing, 8)
            .padding(.vertical, 8)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.ground))
            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.border))
            if capped {
                ShowMoreButton(words: moreWords) { showsAll = true }
            }
        }
        .onChange(of: copySignal) { _, _ in copied.show() }
    }

    /// copy fills the clipboard and shows the copied line, so the person
    /// sees that the click worked and where the text goes. It runs nothing.
    private func copy(_ copyText: String) {
        Opener.copy(copyText)
        copied.show()
    }
}

extension View {
    /// textSelectable lets the text be selected or not. The two choices of
    /// SwiftUI are two types, so a choice made at run time needs a branch.
    @ViewBuilder func textSelectable(_ on: Bool) -> some View {
        if on {
            textSelection(.enabled)
        } else {
            textSelection(.disabled)
        }
    }
}

/// CopyButton is the "Copy" button of a code block; the block says what was
/// copied by its words, which become "Copied" for a moment (R691). It is a
/// neutral button of the row size (24 points high), as it sits inside a
/// command block.
struct CopyButton: View {
    var isOn = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            CopyLabel(words: "Copy", isOn: isOn)
                .frame(minWidth: 52)
        }
        .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
        .help("Copy to the clipboard")
    }
}

/// ShowMoreButton shows the rest of a capped list in place.
struct ShowMoreButton: View {
    let words: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(words)
                .font(Theme.text(.smallMedium))
                .foregroundStyle(Theme.accent)
                .frame(minHeight: 28)
                .hoverFill(outset: 6)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}
