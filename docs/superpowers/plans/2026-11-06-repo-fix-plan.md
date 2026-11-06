# Repo fix plan Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give each repo a short fix plan for each project folder, and take the person to the right place with one click: the editor, a terminal, or their coding agent.

**Architecture:** The engine (Go) builds the plan from the findings of a repo thing and adds it to the scan output; a new agent read tool returns it. The app (Swift) shows the plan, finds the person's editors, terminals and agents on the Mac, guesses the right one, remembers the choice, and opens the place with the text on the clipboard.

**Tech Stack:** Go (engine), Swift 6 and SwiftUI (app, macOS 26), AppKit `NSWorkspace` and `NSPasteboard`.

**Spec:** `docs/superpowers/specs/2026-11-06-repo-fix-plan-design.md` (approved by the owner, "looks good", 2026-11-06).

## Global Constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs.
- The app never runs a command and never starts an agent. It opens a place and copies text; the person presses Return (main design 6.1).
- No package name, repo name or path leaves the Mac because of Flare (`inventory-stays-on-the-mac`). A link that the person clicks opens in their browser.
- A plan step never tells the person to add a package as a new direct dependency on doubt (`doubt-means-not-sure`). The per-package commands of R148 to R150 are the source of truth; the plan combines them and never invents a new form.
- No request to a package registry.
- Output schema stays 3; the plan is an added field. `flare_things` leaves out `plan` as it leaves out `flaw_list` (R147).
- Reading an agent's MCP config only checks for a Flare entry. Flare never prints, logs or stores the rest of that file.
- Choices (editor, terminal, agent) live in the app's `UserDefaults`.
- Never run the engine against `~/Library/Application Support/Flare/` with `--notify`, `summary --record`, `mark` or `tomorrow`. Never launch the app; the owner does.
- Gate before each commit: `make check`. Commits go to `main`, files added by path, simple English messages, no AI attribution line of any kind.

## Review Focus

1. A monorepo with 24 lock folders: only the most urgent folder is open; the others fold under "N more folders". Test in Task 2 (`aRepoWithManyFoldersOpensOnlyTheFirst`).
2. The same package in two folders shows in each folder's plan; the folders are never merged. Test in Task 1 (`TestAPackageInTwoFoldersShowsInBoth`).
3. A manifest line is never wrong: `react` must not match `react-dom`, and a name in a comment or in another section does not count; no line found means no "Open at the line". Test in Task 1 (`TestTheManifestLineMatchesTheWholeName`).
4. A remembered editor, terminal or agent that is no longer installed falls back to the next guess. Test in Task 3 (`aRememberedAppThatIsGoneFallsBack`).
5. A folder path or prompt with a space or a single quote (for example `~/dev/bob's app`) gives a copied line that the shell reads as one argument. Test in Task 3 (`theAgentLineQuotesAQuoteInThePath`).

## Task 1: The plan in the engine

**Files:**
- Create: `internal/things/plan.go`, `internal/things/plan_test.go`, `internal/things/manifest.go`, `internal/things/manifest_test.go`
- Modify: `internal/things/things.go` (the `Thing` fields, the repo effort), `internal/finding/actions.go` (export what the plan reuses, no change of command forms), `internal/agent/tools.go` and its test (`flare_repo_plan`; `flare_things` leaves out `plan`)

**Interfaces:**
- Consumes: `finding.Action` (`Type`, `Title`, `Command`, `Folder`, `Steps`), `inventory.DepInfo` (`LockFile`, `Direct`, `DirectKnown`, `Dev`, `Chain`, `Yarn`, `Workspace`, `DevSection`), the per-package command builders in `internal/finding/actions.go` (`depFix`, `directCommand`, `refreshCommand`, `safeForShell`, `toolOf`).
- Produces (JSON on a repo thing; the app and the agent tool rely on these names):

```go
type PlanFolder struct {
    Folder   string     `json:"folder"`    // absolute path of the lock file folder
    Relative string     `json:"relative"`  // to the repo; "" at the root
    Tool     string     `json:"tool"`      // npm, pnpm, yarn, uv, poetry, pipenv, pip, go, docker
    LockFile string     `json:"lock_file"` // base name, "" for a Dockerfile step
    Steps    []PlanStep `json:"steps"`
    Closing  string     `json:"closing"`   // "Then run your tests, commit <lock file>, and press Scan now."
}
type PlanStep struct {
    Kind     string        `json:"kind"`     // remove, update, refresh, major, other
    Title    string        `json:"title"`
    Commands []string      `json:"commands"` // combined; empty when the tool has no command
    Notes    []string      `json:"notes"`
    Override string        `json:"override,omitempty"` // refresh: the override snippet of the tool
    Packages []PlanPackage `json:"packages"`
}
type PlanPackage struct {
    Name       string `json:"name"`
    From       string `json:"from"`
    To         string `json:"to"`                    // "" when no fix
    Via        string `json:"via,omitempty"`         // top of the chain, npm only
    Dev        bool   `json:"dev,omitempty"`
    Malicious  bool   `json:"malicious,omitempty"`
    Manifest   string `json:"manifest,omitempty"`    // absolute path, direct packages only
    Line       int    `json:"line,omitempty"`        // 1-based; 0 when not found
    ReleaseURL string `json:"release_url,omitempty"` // major steps only
}
```

`Thing` gets `Plan []PlanFolder json:"plan,omitempty"` and `DependabotURL string json:"dependabot_url,omitempty"`.

Rules (spec section 3):
- One `PlanFolder` per lock file folder (or `go.mod` folder; a Dockerfile base image step goes in a folder with `Tool` "docker"). Folders in the order of their most urgent finding (the thing order rule).
- Steps in this order, empty ones left out: `remove` (malicious first, with the step "Rotate the secrets on this Mac, because install scripts can already have run."; then no fix: "Remove it or limit its use."), `update` (direct, same major), `refresh` (indirect or unknown), `major` (fix in another major), `other` (the Dockerfile and Go version actions as they are today: their title, command and steps).
- Combined commands: the per-package commands of one step that share everything before their first quoted argument become one command with all the arguments (`pnpm update 'a@1' 'b@2'`); uv repeats `--upgrade-package` for each; Go adds `go mod tidy` as a second command. A package whose per-package command is empty (unsafe name, Yarn 1 refresh, pipenv refresh) adds no argument, and its step keeps the note that `depFix` gives. Never a form that `depFix` does not give.
- `refresh` notes: the R148 to R150 step for a package that stays old, once per step, naming `Via` when it is set; `Override` is the snippet for the tool (`"overrides": {"x": "v"}` in package.json for npm; `overrides:` in pnpm-workspace.yaml for pnpm 10, `pnpm.overrides` in package.json before; `"resolutions"` for yarn; `override-dependencies` under `[tool.uv]` for uv; empty for the others), listing every package of the step with its fixed version.
- `major` packages get `ReleaseURL`: `https://www.npmjs.com/package/<name>?activeTab=versions`, `https://pypi.org/project/<name>/#history`, `https://pkg.go.dev/<module>?tab=versions`.
- Packages: one row per name and installed version in a folder, in urgency order, then name.
- Manifest line (`manifest.go`, `ManifestLine(folder, tool, name string) (path string, line int)`): the manifest next to the lock file (`package.json` for npm, pnpm and yarn; `pyproject.toml` for uv and poetry; `Pipfile`; the `requirements*.txt` that the lock file is; `go.mod`). Match the whole name as a dependency key or requirement, in the dependency sections only, PEP 503 normalized for Python; skip comments. Read at most 1 MB, never follow a link (the inventory walker rule). No match gives 0.
- `DependabotURL`: when `<repo>/.git/config` has a remote whose URL is a github.com repo (https or ssh form), `https://github.com/<owner>/<repo>/security/dependabot`; else empty. Read locally, no link followed.
- Repo effort: `one_command` ("One command") when the plan has only `update` and `refresh` steps and each has at least one command; else `code_change`.
- `flare_repo_plan`: input `thing_id`; output the thing's `plan`, `dependabot_url`, name and location from the saved output, with the privacy note like the other read tools; an unknown ID gives a clear error. `flare_things` drops `plan` (and keeps dropping `flaw_list`).

- [ ] **Step 1: Write the failing tests** (sentence names): `TestAPlanHasOneFolderPerLockFile`, `TestStepsComeInTheFixedOrder`, `TestCommandsOfAStepAreCombined` (npm, pnpm workspace, uv, go with `go mod tidy`), `TestAPackageWithNoCommandKeepsItsNote` (Yarn 1 refresh, unsafe name), `TestTheRefreshStepNamesTheParentAndTheOverride`, `TestAMajorPackageLinksToItsVersions`, `TestAPackageInTwoFoldersShowsInBoth`, `TestTheManifestLineMatchesTheWholeName` (rows: package.json `react` vs `react-dom`, a devDependencies key, pyproject `Foo_Bar` vs `foo-bar`, a commented requirement, go.mod require block), `TestDependabotURLFromTheRemote` (https, ssh, a non-GitHub remote, no .git), `TestARepoWithOnlyUpdatesIsOneCommand`, `TestFlareRepoPlanReturnsThePlan` and `TestFlareThingsLeavesOutThePlan`.
- [ ] **Step 2: Run** `go test ./internal/things/ ./internal/agent/` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `make check`; break each new test once.
- [ ] **Step 5: Commit** "Add the repo fix plan to the engine" (and "Add the flare_repo_plan tool" as a second commit if the agent part is separate).

## Task 2: The plan in the detail view

**Files:**
- Create: `app/Sources/FlareKit/Views/PlanViews.swift`
- Modify: `app/Sources/FlareKit/Model/ScanOutput.swift`, `app/Sources/FlareKit/Views/DetailView.swift`, `app/Tests/FlareKitTests/ScanOutputTests.swift`, `app/Tests/FlareKitTests/RenderTests.swift`, `app/Tests/FlareKitTests/Fixtures/output.json` (`make fixture`)

**Interfaces:**
- Consumes: the Task 1 JSON names exactly.
- Produces: `struct PlanFolder`, `PlanStep`, `PlanPackage` (Decodable, Sendable, Equatable) and `Thing.plan: [PlanFolder]` (empty when absent), `Thing.dependabotURL: URL?`; `func copyToClipboard(_ text: String)` in `app/Sources/FlareKit/Present/` (one place, so Task 4 reuses it).

Rules:
- A repo thing with a plan shows, under "What this fixes", a "Fix plan" section in place of the single action block. Folders: the first open, the others folded under "N more folders"; a folded folder opens on click. A folder header: the relative path (or the repo name at the root) and the tool.
- A step: its title; each command in a selectable mono block with a "Copy" button (it calls `copyToClipboard` and shows "Copied" for 2 seconds); the notes; the package rows (name, "from → to", "comes in through <via>", the "Only in development tools" tag, "Malicious package" tag in warm red); an "Override" disclosure with the snippet in a mono block and its own "Copy"; for a major package, "Release notes ↗" (http and https only, as `webLink` does).
- The closing line at the end of each folder.
- A thing with no plan (an older output, or a non-repo thing) keeps today's view.
- "Flare never runs a command." stays at the end.

- [ ] **Step 1:** Run `make fixture`. Write the failing tests: `readsThePlanOfARepo`, `readsAThingWithNoPlan`, `aRepoWithManyFoldersOpensOnlyTheFirst` (a view rule function with a table test), and renders `app-stage-1-repo-plan.png` (hand-made JSON: two folders, all step kinds, a major with a release link, a refresh with an override) and `app-stage-1-repo-plan-folded.png` (24 folders).
- [ ] **Step 2: Run** `(cd app && swift test)` and see them fail.
- [ ] **Step 3: Implement.** Read each render and fix what looks wrong against board D.
- [ ] **Step 4: Run** `make check`; break each new test once; copy the renders to `docs/design/ui/renders/`.
- [ ] **Step 5: Commit** "Show the repo fix plan in the detail view".

## Task 3: Finding the person's editor, terminal and agent

**Files:**
- Create: `app/Sources/FlareKit/Places/Places.swift` (the catalog and the guess), `app/Sources/FlareKit/Places/PlaceEnvironment.swift` (the protocol and the real Mac implementation), `app/Sources/FlareKit/Places/Opener.swift` (open and copy), `app/Tests/FlareKitTests/PlacesTests.swift`
- Modify: nothing else.

**Interfaces:**
- Produces:

```swift
public enum PlaceKind: String, Sendable { case editor, terminal, agent }
public struct PlaceApp: Sendable, Equatable, Identifiable {
    public let id: String          // bundle ID, or "cli:claude" for a terminal agent
    public let name: String        // "Cursor", "Claude Code"
    public let kind: PlaceKind
    public let runsInTerminal: Bool // agents only
    public let hasFlare: Bool       // agents only: Flare is in its MCP config
}
public protocol PlaceEnvironment: Sendable {
    func installedApp(bundleID: String) -> URL?
    func isRunning(bundleID: String) -> Bool
    func lastUsed(_ app: URL) -> Date?
    func fileExists(_ path: String) -> Bool
    func readSmallFile(_ path: String) -> Data?   // at most 1 MB
    var home: String { get }
}
public struct PlaceChooser {
    public init(environment: PlaceEnvironment, defaults: UserDefaults)
    public func available(_ kind: PlaceKind) -> [PlaceApp]          // the guess first
    public func best(_ kind: PlaceKind, repo: String) -> PlaceApp?
    public func remember(_ app: PlaceApp, repo: String)
}
public enum Opener {
    public static func openFolder(_ folder: String, in app: PlaceApp) -> Bool
    public static func openFile(_ path: String, line: Int, in app: PlaceApp) -> Bool
    public static func openTerminal(_ folder: String, in app: PlaceApp, copying text: String) -> Bool
    public static func agentLine(_ agent: PlaceApp, prompt: String) -> String // "claude '<prompt>'"
    public static func agentPrompt(thingID: String, folder: String, plan: [PlanFolder], hasFlare: Bool) -> String
}
```

Rules (spec section 4):
- Catalog (bundle IDs verified by the builder, each with a source in a comment): editors Cursor, VS Code, VS Code Insiders, Windsurf, Zed, Sublime Text, GoLand, WebStorm, PyCharm, IntelliJ IDEA, Xcode; terminals Terminal, iTerm2, Ghostty, Warp, WezTerm, kitty; agents Claude Code (`claude` in `~/.local/bin`, `~/.claude/local`, `/opt/homebrew/bin`, `/usr/local/bin`, or `~/.claude` present), Codex (`codex` in the same bin folders, or `~/.codex`), Cursor (the app), Gemini CLI (`gemini`), Aider (`aider`), VS Code with Copilot (a `github.copilot-chat*` folder in `~/.vscode/extensions`).
- `hasFlare`: Claude Code: `~/.claude.json` has a `flare` key under a `mcpServers` object (top level or under any `projects` entry), or `<repo>/.mcp.json` has one; Cursor: `~/.cursor/mcp.json` `mcpServers.flare`; Codex: `~/.codex/config.toml` has a `[mcp_servers.flare]` table. Parse only to find the key; never keep, log or print the rest.
- Guess order: editor: remembered for the repo, repo marker (`.cursor` Cursor, `.vscode` VS Code, `.idea` the JetBrains IDE that is installed, `.zed` Zed), running now, last used, chosen most often; terminal: remembered for the repo, running now, last used, chosen most often; agent: remembered for the repo, `hasFlare` first, last chosen overall, then catalog order. A remembered app that is not installed is skipped.
- `openFolder`: `NSWorkspace.shared.open([folderURL], withApplicationAt:configuration:)`. `openFile` with a line: the editor's line link when it has one (`cursor://file/<path>:<line>`, `vscode://file/<path>:<line>`, `zed://file/<path>:<line>`, others verified by the builder), else open the file. `openTerminal`: copy the text, then open the folder with the terminal app; if a terminal does not open a folder that way, use what its docs give, verified, and say so.
- `agentLine`: the program name and the prompt in single quotes, with a single quote inside written as `'\''`.
- `agentPrompt` with Flare: "Fix the vulnerable packages that Flare found in <folder>. Read the plan with flare_repo_plan for the thing <id>. Do the same-major updates first and the new majors last. Run the tests after each step. Do not commit." Without Flare: the same first sentence, then the plan as plain text (each step title, its commands and its packages), then the same last three sentences.

- [ ] **Step 1: Write the failing tests** with a fake `PlaceEnvironment` and a temp `UserDefaults` suite: `theRepoMarkerPicksTheEditor`, `aRunningEditorWinsOverTheLastUsed`, `theRememberedChoiceWins`, `aRememberedAppThatIsGoneFallsBack`, `anAgentWithFlareComesFirst`, `claudeCodeIsFoundFromItsFolder`, `theFlareKeyIsFoundInEachConfig` (the three formats, a config with no Flare, a broken file), `theAgentLineQuotesAQuoteInThePath`, `thePromptWithoutFlareHoldsThePlan`, `theLineLinkOfEachEditor`.
- [ ] **Step 2: Run** and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `make check`; break each new test once.
- [ ] **Step 5: Commit** "Find the editors, terminals and agents of the person".

## Task 4: The three buttons

**Files:**
- Modify: `app/Sources/FlareKit/Views/DetailView.swift`, `app/Sources/FlareKit/Views/PlanViews.swift`, `app/Sources/Flare/FlareApp.swift` (pass the real `PlaceChooser`), `app/Tests/FlareKitTests/RenderTests.swift`
- Create: `app/Sources/FlareKit/Views/PlaceButtons.swift`

**Interfaces:**
- Consumes: Task 2 (`Thing.plan`, `copyToClipboard`) and Task 3 (`PlaceChooser`, `Opener`).

Rules:
- Under the title of a repo thing: "Open in <Editor> ▾", "Terminal here ▾", "Ask <Agent> ▾" as split buttons (a main part and a menu of the other available apps of that kind). A choice in the menu runs the action and is remembered for the repo. A kind with no app found hides its button.
- "Open in" opens the folder of the open plan folder (the repo when there is no plan). "Terminal here" opens the folder of the open plan folder and copies the first command of its first step that has one; with no command it copies nothing and only opens. "Ask" builds the prompt: a terminal agent copies `agentLine` and opens the chosen terminal in the folder; an editor agent copies the prompt and opens the folder in that editor. After a copy, a short line: "Copied. Paste it and press Return." (terminal) or "Copied. Paste it in the agent panel." (editor agent), for 4 seconds.
- A package row with `line > 0` gets "Open at the line" (the chosen editor, `openFile`).
- "Dependabot ↗" next to the buttons when `dependabotURL` is set (opens in the browser).
- The open button of app things (stage 1 polish) does not change.

- [ ] **Step 1: Write the failing tests:** a pure function `placeActions(for: Thing, chooser:)` with a table test (repo with plan, repo without plan, no agents found, a step with no command), and the render `app-stage-1-repo-buttons.png` (with a fake chooser: Cursor, Ghostty, Claude Code).
- [ ] **Step 2: Run** and see them fail.
- [ ] **Step 3: Implement.** Read the render.
- [ ] **Step 4: Run** `make check`; break each new test once; copy the render.
- [ ] **Step 5: Commit** "Add the editor, terminal and agent buttons to a repo".

## Task 5: Docs and rulings

- `docs/superpowers/rulings.md`: the rulings of this plan's ledger after the last R number; say "This changes R<N>:" where one changes an earlier ruling (Copy moves from stage 2 to now: spec section 4).
- `docs/QA.md` section 4b: steps for the fix plan of a pnpm monorepo, a folded folder, Copy, the three buttons with two editors installed, an agent with Flare and one without, "Open at the line", Dependabot, and a check that no command ran by itself.
- `docs/DECISIONS.md`: the owner approval of the spec (2026-11-06), and the parked items of the ledger in section 6.
- `AGENTS.md`: rows for `internal/things` (the plan, the manifest line), `internal/agent` (`flare_repo_plan`), `app/` (Places); fix any other false line. `docs/design/ui/README.md`: the new renders.
- `make check`; commit "Add the repo fix plan rulings and QA steps".
