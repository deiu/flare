# Repo fix plan Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give each repo a short fix plan for each project folder, and take the person to the right place with one click: their editor, a copied line for any terminal, or a copied prompt for any agent.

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
- Flare reads no agent config file (spec section 4.0).
- The editor choice lives in the app's `UserDefaults`.
- Never run the engine against `~/Library/Application Support/Flare/` with `--notify`, `summary --record`, `mark` or `tomorrow`. Never launch the app; the owner does.
- Gate before each commit: `make check`. Commits go to `main`, files added by path, simple English messages, no AI attribution line of any kind.

## Review Focus

1. A monorepo with 24 lock folders: only the most urgent folder is open; the others fold under "N more folders". Test in Task 2 (`aRepoWithManyFoldersOpensOnlyTheFirst`).
2. The same package in two folders shows in each folder's plan; the folders are never merged. Test in Task 1 (`TestAPackageInTwoFoldersShowsInBoth`).
3. A manifest line is never wrong: `react` must not match `react-dom`, and a name in a comment or in another section does not count; no line found means no "Open at the line". Test in Task 1 (`TestTheManifestLineMatchesTheWholeName`).
4. A remembered editor that is no longer installed falls back to the next one. Test in Task 3 (`aRememberedAppThatIsGoneFallsBack`).
5. A folder path with a space or a single quote (for example `~/dev/bob's app`) gives a copied `cd` line that the shell reads as one argument. Test in Task 3 (`theCommandLineQuotesTheFolder`).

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

## Task 3: The editor list and the copied lines

The owner changed this task on 2026-11-06 (spec section 4.0): no editor, terminal or agent catalog. Commit 583d802 (the catalog design) is replaced.

**Files:**
- Replace: `app/Sources/FlareKit/Places/Places.swift`, `app/Sources/FlareKit/Places/PlaceEnvironment.swift`, `app/Sources/FlareKit/Places/Opener.swift`, `app/Tests/FlareKitTests/PlacesTests.swift` (delete what the new design does not use).

**Interfaces:**
- Produces:

```swift
public struct EditorApp: Sendable, Equatable, Identifiable {
    public let id: String      // the bundle ID, else the app path
    public let name: String    // the app's display name
    public let url: URL
}
public protocol EditorEnvironment: Sendable {
    func appsThatOpen(_ url: URL) -> [URL]       // NSWorkspace.urlsForApplications(toOpen:)
    func defaultApp(for url: URL) -> URL?        // NSWorkspace.urlForApplication(toOpen:)
    func displayName(of app: URL) -> String
    func bundleID(of app: URL) -> String?
}
public protocol ChoiceStore: Sendable {          // UserDefaults in the app, a dictionary in tests
    func string(forKey key: String) -> String?
    func set(_ value: String?, forKey key: String)
}
public struct EditorChooser {
    public init(environment: EditorEnvironment, store: ChoiceStore)
    public func editors(folder: String, manifest: String?) -> [EditorApp] // the best first
    public func remember(_ app: EditorApp, repo: String)
    public func best(folder: String, manifest: String?, repo: String) -> EditorApp?
}
public enum Copied {
    public static func commandLine(folder: String, command: String) -> String   // "cd '<folder>' && <command>"
    public static func agentPrompt<F: PromptPlanFolder>(thingID: String, repoName: String, plan: [F]) -> String
    public static func shellQuote(_ s: String) -> String
}
public enum Opener {
    public static func open(_ path: String, with app: EditorApp) -> Bool
    public static func copy(_ text: String)
}
```

Keep the three `PromptPlan*` protocols of 583d802 (`PromptPlanFolder`: `folder`, `steps`; `PromptPlanStep`: `title`, `commands`, `packages`; `PromptPlanPackage`: `name`, `from`, `to`) for Task 2's conformance.

Rules (spec section 4.0):
- Editor order: the choice remembered for this repo, then the last choice overall, then the default app of the manifest file, then the default app of the folder, then the rest of the apps that open the folder in name order. Leave out Finder and any app whose bundle ID is `com.apple.finder`. A remembered app that is no longer in the list is skipped. One entry per bundle ID.
- `commandLine`: the folder in single quotes (a single quote inside written as `'\''`); the command as the engine gives it (already quoted).
- `agentPrompt`: "Fix the vulnerable packages that Flare found in <repoName> (<folder of the first plan folder>). If you have the Flare tools, read the plan with flare_repo_plan for the thing <thingID>. If not, here is the plan:" then for each folder its relative path and tool, each step title, its commands as `cd`-lines, and its packages ("name from → to"), then "Do the same-major updates first and the new majors last. Run the tests after each step. Do not commit."
- `open`: `NSWorkspace.shared.open([url], withApplicationAt: app.url, configuration:)`.
- Unit tests read nothing of this Mac and write nothing to it (fake environment, dictionary store).

- [ ] **Step 1: Write the failing tests:** `theRememberedEditorForTheRepoComesFirst`, `theDefaultAppOfTheManifestComesNext`, `finderIsNeverAnEditor`, `aRememberedAppThatIsGoneFallsBack`, `oneEntryPerBundleID`, `theCommandLineQuotesTheFolder` (a space, a single quote, `$`, a backtick; checked with `/bin/sh -c` as one argument), `thePromptWorksWithAndWithoutFlare` (it names `flare_repo_plan` and holds the plan text).
- [ ] **Step 2: Run** and see them fail.
- [ ] **Step 3: Implement**, deleting the catalog code.
- [ ] **Step 4: Run** `make check`; break each new test once.
- [ ] **Step 5: Commit** "Replace the app catalogs with the macOS editor list and copied lines".

## Task 4: The buttons

**Files:**
- Modify: `app/Sources/FlareKit/Views/DetailView.swift`, `app/Sources/FlareKit/Views/PlanViews.swift`, `app/Sources/Flare/FlareApp.swift` (pass the real `EditorChooser`), `app/Tests/FlareKitTests/RenderTests.swift`
- Create: `app/Sources/FlareKit/Views/RepoButtons.swift`

**Interfaces:**
- Consumes: Task 2 (`Thing.plan`, the plan types, `copyToClipboard`) and Task 3 (`EditorChooser`, `Copied`, `Opener`).

Rules:
- Under the title of a repo thing: "Open in <Editor> ▾" (a split button: the main part opens the folder of the open plan folder, or the repo when there is no plan; the menu lists the other editors; a choice is remembered for the repo) and "Copy prompt" (copies `agentPrompt`; a short line "Copied. Paste it into your agent." for 4 seconds). With no editor found, the editor button hides.
- Every "Copy" of a plan command copies `commandLine(folder:command:)` of its folder, with the line "Copied. Paste it into a terminal."
- A package row with a manifest: "Open the manifest" opens it with the chosen editor; the row text has "line N" when `line > 0`.
- "Dependabot ↗" next to the buttons when `dependabotURL` is set.
- Compute the editor list once each time the detail view appears, not on each render.
- The open button of app things (stage 1 polish) does not change.

- [ ] **Step 1: Write the failing tests:** a pure function `repoActions(for: Thing, editors: [EditorApp])` with a table test (repo with plan, without plan, no editor, a step with no command), and the render `app-stage-1-repo-buttons.png` (fake editors: Cursor, Zed).
- [ ] **Step 2: Run** and see them fail.
- [ ] **Step 3: Implement.** Read the render.
- [ ] **Step 4: Run** `make check`; break each new test once; copy the render.
- [ ] **Step 5: Commit** "Add the editor and prompt buttons to a repo".

## Task 5: Docs and rulings

- `docs/superpowers/rulings.md`: the rulings of this plan's ledger after the last R number; say "This changes R<N>:" where one changes an earlier ruling (Copy moves from stage 2 to now: spec section 4).
- `docs/QA.md` section 4b: steps for the fix plan of a pnpm monorepo, a folded folder, Copy (the `cd` line pasted in a terminal), "Open in" with two editors installed and the remembered choice, "Copy prompt" pasted into an agent with Flare and into one without, "Open the manifest", Dependabot, and a check that no command ran by itself.
- `docs/DECISIONS.md`: the owner approval of the spec (2026-11-06), and the parked items of the ledger in section 6.
- `AGENTS.md`: rows for `internal/things` (the plan, the manifest line), `internal/agent` (`flare_repo_plan`), `app/` (Places); fix any other false line. `docs/design/ui/README.md`: the new renders.
- `make check`; commit "Add the repo fix plan rulings and QA steps".
