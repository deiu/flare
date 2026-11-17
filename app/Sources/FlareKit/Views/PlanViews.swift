import SwiftUI

// The fix plan of a repo in the detail view (repo fix plan design, sections
// 3 and 4.0): one plan for each project folder, the most urgent folder open
// and the others folded, each step with its commands, notes and packages.
// The app never runs a command (main design 6.1): each command block can be
// selected, and its "Copy" puts one full line on the clipboard,
// `cd '<folder>' && <command>`, that works in any terminal, and a line
// under the block says to paste it there. A direct package names its
// manifest line and can open the manifest in the chosen editor. A real step can
// hold 85 packages and many notes, and the engine joins all its packages into
// one command of about 1,200 characters. So a step shows the first few
// packages and notes, a long command or snippet shows its first four lines,
// and a button shows the rest in place; Copy always gives the full text. The
// rows are plain stacks, not lazy ones, because the popover measures the
// detail view to size its scroll view, and a lazy stack that never measured
// its rows draws nothing.

/// PlanFolding is which folders of a plan show and which one is open. Only
/// one folder is open at a time: the most urgent at first, then the one the
/// person clicks, so the plan of a monorepo with 24 lock folders never fills
/// the popover (design section 3, review focus 1).
struct PlanFolding: Equatable {
    /// The index of the folder whose steps show.
    private(set) var open = 0
    /// True once the person pressed "N more folders".
    private(set) var showsAll = false

    /// shown gives the folders whose header shows, in plan order: the first
    /// alone, or all once the person asked for them.
    func shown(count: Int) -> Range<Int> {
        showsAll ? 0..<count : 0..<min(count, 1)
    }

    /// moreWords gives the words of the button that shows the folded
    /// folders, or nil when no folder is folded.
    func moreWords(count: Int) -> String? {
        let folded = shown(count: count).count < count ? count - 1 : 0
        switch folded {
        case 0: return nil
        case 1: return "1 more folder"
        default: return "\(folded) more folders"
        }
    }

    mutating func showAll() {
        showsAll = true
    }

    /// select opens the folder at `index` and closes the one that was open.
    /// A folder after the first can be clicked only once all show, and they
    /// stay shown, so the open folder never hides.
    mutating func select(_ index: Int) {
        open = index
    }
}

/// PlanSection is the "Fix plan" part of the detail view of a repo with a
/// plan. It takes the place of the action block (design section 4.0). The
/// detail view keeps the folding, because its editor button opens the folder
/// that is open here.
struct PlanSection: View {
    let thing: Thing
    @Binding var folding: PlanFolding
    /// The editor that "Open the manifest" opens with; nil hides it.
    var editor: EditorApp?
    /// Opens every override snippet at first; only the render tests set it,
    /// so the picture shows the snippet block.
    var overridesOpen = false

    var body: some View {
        let plan = thing.plan
        VStack(alignment: .leading, spacing: 10) {
            Text("Fix plan")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.quiet)
            ForEach(Array(folding.shown(count: plan.count)), id: \.self) { index in
                PlanFolderView(
                    folder: plan[index], repoName: thing.name, isOpen: folding.open == index,
                    foldable: plan.count > 1, editor: editor, overridesOpen: overridesOpen,
                    open: { folding.select(index) })
            }
            if let words = folding.moreWords(count: plan.count) {
                Button { folding.showAll() } label: {
                    HStack(spacing: 6) {
                        Image(systemName: "chevron.down")
                            .font(.system(size: 10, weight: .semibold))
                        Text(words)
                            .font(Theme.text(.bodyMedium))
                    }
                    .foregroundStyle(Theme.accent)
                    .frame(minHeight: 32)
                    .hoverFill(outset: 6)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 10)
        .padding(.bottom, 12)
    }
}

/// PlanFolderView is one folder of a plan: its header, and when it is open,
/// its numbered steps and its closing line.
struct PlanFolderView: View {
    let folder: PlanFolder
    let repoName: String
    let isOpen: Bool
    /// False when the plan has one folder: its header then needs no chevron.
    let foldable: Bool
    let editor: EditorApp?
    let overridesOpen: Bool
    let open: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            header
            if isOpen {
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
                ForEach(Array(folder.steps.enumerated()), id: \.offset) { index, step in
                    PlanStepView(
                        number: index + 1, step: step, copyLines: lines[index], checkLines: checkLines[index],
                        cooldownLines: cooldownLines[index], editor: editor, overrideOpen: overridesOpen)
                }
                if !folder.closing.isEmpty {
                    Text(folder.closing)
                        .font(Theme.text(.small))
                        .foregroundStyle(Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }

    /// The header names the folder relative to the repo, or the repo at its
    /// root, and the tool, so the person knows where the commands go.
    private var header: some View {
        // An open header does nothing on a click, but it is not disabled,
        // because a disabled button dims the name of the open folder.
        Button { if !isOpen { open() } } label: {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                if foldable {
                    Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(Theme.quiet)
                        .frame(width: 12)
                }
                Image(systemName: "folder")
                    .font(.system(size: 11))
                    .foregroundStyle(Theme.muted)
                Text(folder.relative.isEmpty ? repoName : folder.relative)
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(isOpen ? Theme.text : Theme.soft)
                    .lineLimit(1)
                    .truncationMode(.middle)
                if !folder.tool.isEmpty {
                    Text("· \(folder.tool)")
                        .font(Theme.text(.small))
                        .foregroundStyle(Theme.quiet)
                        .lineLimit(1)
                }
                Spacer(minLength: 0)
            }
            .frame(minHeight: 28)
            // An open header does nothing on a click, so it does not light.
            .hoverFill(.row, outset: 6, active: !isOpen)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        // An open header gets no tooltip at all, not an empty one, because
        // `.help` is also the VoiceOver hint.
        .help(ifAny: isOpen ? nil : "Show the steps of this folder")
    }
}

/// PlanStepView is one step: its number and title, its commands, its notes,
/// its optional checks, its packages and, for a refresh step, the override
/// snippet on request.
struct PlanStepView: View {
    let number: Int
    let step: PlanStep
    /// The line that the Copy of each command gives, in command order
    /// (planCopyLines); nil gives no Copy.
    let copyLines: [String?]
    /// The line that the Copy of each check gives, in check order.
    let checkLines: [String?]
    /// The line that the Copy of each cooldown command gives, in order.
    let cooldownLines: [String?]
    let editor: EditorApp?

    @State private var showsOverride: Bool
    @State private var showsAllNotes = false
    @State private var showsAllPackages = false

    init(
        number: Int, step: PlanStep, copyLines: [String?], checkLines: [String?], cooldownLines: [String?],
        editor: EditorApp?, overrideOpen: Bool = false
    ) {
        self.number = number
        self.step = step
        self.copyLines = copyLines
        self.checkLines = checkLines
        self.cooldownLines = cooldownLines
        self.editor = editor
        _showsOverride = State(initialValue: overrideOpen)
    }

    /// How many notes and packages a step shows before its "Show all"
    /// button: enough for a usual step. With the four line cap of a long
    /// command (CodeBlock), a step with 85 packages stays under 1,000 points.
    static let notesShown = 3
    static let packagesShown = 5

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text("\(number)")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.soft)
                .frame(width: 20, height: 20)
                .background(Circle().fill(Theme.softFill))
                .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 }
            VStack(alignment: .leading, spacing: 8) {
                Text(step.title)
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
                ForEach(Array(zip(step.commands, copyLines).enumerated()), id: \.offset) { _, pair in
                    CodeBlock(
                        text: pair.0, copyText: pair.1, moreWords: "Show the full command")
                }
                if !step.cooldownCommands.isEmpty {
                    cooldown
                }
                notes
                if !step.checks.isEmpty {
                    checks
                }
                packages
                if !step.override.isEmpty {
                    overrideBlock
                }
            }
        }
    }

    @ViewBuilder
    private var notes: some View {
        let shown = showsAllNotes ? step.notes : Array(step.notes.prefix(Self.notesShown))
        ForEach(Array(shown.enumerated()), id: \.offset) { _, note in
            Text(note)
                .font(Theme.text(.body))
                .foregroundStyle(Theme.muted)
                .fixedSize(horizontal: false, vertical: true)
        }
        if !showsAllNotes, step.notes.count > Self.notesShown {
            ShowMoreButton(words: "Show all \(step.notes.count) notes") { showsAllNotes = true }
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
                CodeBlock(
                    text: pair.0, copyText: pair.1, moreWords: "Show the full command")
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
                CodeBlock(
                    text: pair.0, copyText: pair.1, moreWords: "Show the full command")
            }
        }
    }

    @ViewBuilder
    private var packages: some View {
        if !step.packages.isEmpty {
            let shown = showsAllPackages ? step.packages : Array(step.packages.prefix(Self.packagesShown))
            VStack(alignment: .leading, spacing: 8) {
                ForEach(Array(shown.enumerated()), id: \.offset) { _, package in
                    PlanPackageRow(package: package, showsRelease: step.kind == "major", editor: editor)
                }
            }
            .padding(.top, 2)
            if !showsAllPackages, step.packages.count > Self.packagesShown {
                ShowMoreButton(words: "Show all \(step.packages.count) packages") { showsAllPackages = true }
            }
        }
    }

    /// The override pins each package of the step at its fixed version. It
    /// is folded, because the person needs it only when a refresh leaves a
    /// package old (design section 3).
    private var overrideBlock: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button { showsOverride.toggle() } label: {
                HStack(spacing: 6) {
                    Image(systemName: showsOverride ? "chevron.down" : "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .frame(width: 12)
                    Text("Override")
                        .font(Theme.text(.smallMedium))
                }
                .foregroundStyle(Theme.soft)
                .frame(minHeight: 28)
                .hoverFill(outset: 6)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(showsOverride ? "Hide the override snippet" : "Show the override snippet")
            if showsOverride {
                // The snippet goes into a file as it is, so Copy gives the
                // snippet alone, with no cd line.
                CodeBlock(
                    text: step.override, copyText: step.override, moreWords: "Show the full snippet")
            }
        }
    }
}

/// PlanPackageRow is one package of a step: its name and versions, the
/// package that brings it in, its manifest line, its tags and, for a new
/// major, its release notes.
struct PlanPackageRow: View {
    let package: PlanPackage
    let showsRelease: Bool
    /// The editor that "Open the manifest" opens with; nil hides the button.
    let editor: EditorApp?

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                let versions = planVersionWords(from: package.from, to: package.to, malicious: package.malicious)
                Text("\(Text(package.name).font(Theme.text(.code)).foregroundStyle(Theme.text))  \(Text(versions).font(Theme.text(.small)).foregroundStyle(Theme.muted))")
                    .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 0)
                if showsRelease, let url = webLink(package.releaseURL) {
                    WebLinkLabel(words: "Release notes", url: url)
                }
            }
            if !package.via.isEmpty {
                Text("comes in through \(package.via)")
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.quiet)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if package.malicious || package.dev {
                HStack(spacing: 8) {
                    if package.malicious {
                        TagPill(words: "Malicious package", color: Theme.urgent)
                    }
                    if package.dev {
                        TagPill(words: "Only in development tools", color: Theme.muted)
                    }
                }
            }
            // The manifest line comes last, under the tags of the package, so
            // its button sits on a line of its own at the edge.
            if let words = manifestWords(package.manifest, line: package.line) {
                manifestLine(words)
            }
        }
    }

    /// The manifest line names the file and the line of the package. The
    /// button opens the file, not the line: an editor has no common way to
    /// open at a line, and Flare keeps no list of editors (design section
    /// 4.0).
    private func manifestLine(_ words: String) -> some View {
        HStack(spacing: 8) {
            Text(words)
                .font(Theme.text(.caption))
                .foregroundStyle(Theme.quiet)
                .lineLimit(1)
                .truncationMode(.middle)
            Spacer(minLength: 0)
            if let editor {
                Button { _ = Opener.open(package.manifest, with: editor) } label: {
                    Text("Open the manifest")
                        .font(Theme.text(.captionSemibold))
                        .foregroundStyle(Theme.accent)
                        .frame(minHeight: 28)
                        .hoverFill(outset: 6)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help("Open the file in \(editor.name)")
            }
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
