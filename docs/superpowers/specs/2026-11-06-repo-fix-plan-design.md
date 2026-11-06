# Repo fix plan: the right place and the right next steps for code dependencies

Date: 2026-11-06. State: approved by the owner ("looks good", 2026-11-06); section 4 changed by the owner the same day (section 4.0).

Each decision has a mark that tells who made it: **(owner)**, **(my call)** or **(builder)**.

## 1. Intent

The owner asked: "now that we can launch apps directly from Flare, what can we do about the packages (in the dev repos)? Ultrathink how to take the user to the right place and give them the right next steps" **(owner)**.

The owner's last scan (2026-11-06) shows why a list of commands is not enough:

- 26 repos have 1,724 package findings.
- 1,027 (60%) are indirect: another package brings them in. 348 are direct. 349 are unknown.
- 344 need a new major version. 565 are in dev dependencies only.
- One repo has 24 lock files. "Monorepo" has 193 actions.

A fix of the commands is on `main` (commits 0b2ea1d, d767d2e, e965a62; rulings R148 to R150): the tool comes from the lock file, an indirect package gets a refresh and never a new direct entry, and each action names its folder. This design builds on that fix.

## 2. Goals, non-goals and anti-goals

### Goals

- For each repo, a short plan for each project folder, in place of one action for each package.
- One click takes the person to the right place: the folder in their editor, the manifest at the line of the package, a terminal in the folder, or their coding agent with a ready prompt.
- After the change, "Scan now" shows which steps are done.

### Non-goals

- Flare does not change code, open pull requests or run a package manager.
- No request to a package registry. Flare does not learn which parent version brings a fix.
- No new matching rules. Findings, tiers and alerts do not change.

### Anti-goals

- The app never runs a command and never starts an agent. It opens a place and copies text; the person presses Return (main design 6.1).
- No package name, repo name or path leaves the Mac because of Flare (`inventory-stays-on-the-mac`). A link that the person clicks opens in their browser.
- A plan step never tells the person to add a package as a new direct dependency on doubt (`doubt-means-not-sure`).

## 3. The plan (engine)

All rules are in Go **(my call)**.

- **One plan for each project folder** (one lock file, or one `go.mod`). The folders are in order of their most urgent finding. The most urgent folder opens; the others fold under "N more folders" **(my call)**.
- **Steps in each folder, most urgent first, empty steps left out:**
  1. **Remove.** Malicious packages (with "rotate your secrets"), then packages with no fix ("remove it or limit its use").
  2. **Update direct packages** in the same major. One command for all of them, with the tool of the folder, when the tool allows it.
  3. **Refresh indirect packages.** One refresh command for all of them, when the tool has one. Each package shows its chain when the lock file gives it ("comes in through @aws-sdk/client-s3"). A step tells the person what to do when a package stays old: update the package at the top of the chain, or add an override. The override snippet for the tool shows on request (`overrides`, `pnpm.overrides` or `pnpm-workspace.yaml`, `resolutions`, `[tool.uv] override-dependencies`).
  4. **New major versions.** One row for each package, with "Release notes ↗" (the advisory or the package page) and "Run your tests after this".
  5. The Dockerfile base image steps and the Go version step stay as they are today.
- **Closing line** of each folder: "Then run your tests, commit <lock file>, and press Scan now."
- **Dev tag:** a package in dev dependencies only gets "Only in development tools". It stays in the plan, because build tools also run on the Mac **(my call)**.
- **Manifest line:** for a direct package, the engine finds the line of the package in the manifest next to the lock file (`package.json`, `pyproject.toml`, `Pipfile`, `requirements*.txt`, `go.mod`), on the Mac. The editor link uses it **(my call)**.
- **Effort of a repo:** "One command" when the plan has only steps 2 and 3; "Code change" when it has a remove step or a new major **(my call)**.
- **Data:** `Thing.Plan` for repo things, in the scan output. The exact shape is **(builder)**. The agent gets a new read tool, `flare_repo_plan` (thing ID in, plan out), because `flare_things` must stay small (R147).
- **Done:** a step goes away when a scan no longer finds its packages. The existing "done" rules decide when the repo is done.

## 4. The places (app)

### 4.0 Change of 2026-11-06 (owner)

The owner asked: "Can't we find a better solution that doesn't involve keeping track of all possible terminals and editors?" and said "go" to this change **(owner)**. It replaces sections 4.1 to 4.3 below, which stay as the record of the first design:

- **Editor:** no catalog. Since 2026-11-06, after the owner saw "Open in VLC" on a Go repo, an editor is an app that macOS lists both for the folder and for plain text (Launch Services). Finder stays out. The order is the choice for the repo, the last choice overall, then the app used last (the last used date that Spotlight keeps for each app; an app with no date comes after the apps with one), then the name **(my call after the owner saw VLC, ruling R173)**. The default app of the manifest no longer leads, because macOS opens `go.mod` with VLC. Before that change, the app that macOS opens the manifest file with came first, and only when it was in the list for the folder **(owner, final review)**. Flare remembers the last choice, for each repo and overall. No repo markers. A row of a direct package says "line N"; "Open the manifest" opens the file with the chosen app. A line link is not used **(my call)**.
- **Terminal:** no button and no catalog. "Copy" on a command copies one full line that works in any terminal: `cd '<folder>' && <command>` **(owner)**.
- **Agent:** no catalog and no reading of agent config files. One "Copy prompt" button copies a prompt that works for every agent: "If you have the Flare tools, read the plan with flare_repo_plan for the thing <id>. If not, here is the plan: <plan as text>." followed by the order and test rules **(owner)**.
- The anti-goals hold: Flare runs no command and starts no agent.

The detail view of a repo gets three buttons under the title, and a copy button on each command **(my call)**. "Copy" was planned for stage 2; it comes now because the plan needs it.

```
[folder] Monorepo · ~/dev/monorepo/apps/web (pnpm)
[ Open in Cursor ▾ ]
[ Copy prompt ]                    Dependabot ↗
```

### 4.1 Editor

- **Find:** known editors by bundle ID, on the Mac: Cursor, VS Code, VS Code Insiders, Windsurf, Zed, Sublime Text, the JetBrains IDEs (GoLand, WebStorm, PyCharm, IntelliJ IDEA) and Xcode **(my call; the builder may add more)**.
- **Guess, strongest sign first** **(my call, answer to the owner's question 1)**:
  1. The person's earlier choice for this repo.
  2. A marker in the repo: `.cursor/` gives Cursor, `.vscode/` gives VS Code, `.idea/` gives a JetBrains IDE, `.zed/` gives Zed.
  3. An editor that runs now.
  4. The editor that the person used last (the "last used" date that macOS keeps for each app).
  5. The editor that the person chose most often.
- **Split button:** "Open in Cursor" opens the folder. The arrow lists the other editors that are installed. A choice there is remembered for this repo.
- **Line:** a row of a direct package has "Open at the line", which opens the manifest at that line (for example `cursor://file/<path>:23`, `vscode://file/<path>:23`; the link form of each editor is **(builder)**; an editor with no line link opens the file).

### 4.2 Terminal

- **Find:** Terminal, iTerm2, Ghostty, Warp, WezTerm and kitty **(my call)**.
- **Guess:** the earlier choice, then a terminal that runs now, then the one used last.
- **Click:** opens the terminal in the folder of the step and copies the command. A short line says "Copied. Paste it and press Return."

### 4.3 Agent

- **Find, on the Mac, with no program run** **(my call, answer to the owner's question 2)**:
  - Claude Code: the `claude` program in its usual install folders, and `~/.claude`.
  - Codex: the `codex` program and `~/.codex`.
  - Cursor: the app; its agent is built in.
  - Others when present: Gemini CLI, Aider, and VS Code with Copilot (from its extensions folder) **(builder: the exact list)**.
- **Order:** agents that have Flare in their MCP config first, because they can read `flare_repo_plan`. Flare already writes these configs for Claude Code, Cursor and Codex, so it knows where to look. Then the others **(my call)**.
- **Prompt:** for an agent with Flare: "Fix the vulnerable packages that Flare found in <folder>. Read the plan with flare_repo_plan for the thing <id>. Do the same-major updates first and the new majors last. Run the tests after each step. Do not commit." For an agent without Flare, the prompt holds the plan as text **(my call; the words are builder)**.
- **Click:** a terminal agent (Claude Code, Codex, Gemini CLI, Aider): opens the chosen terminal in the folder and copies the full line, for example `claude '<prompt>'`. An editor agent (Cursor, VS Code with Copilot): opens the folder in that editor and copies the prompt, to paste in its agent panel.
- **Remember:** the last choice, for each repo and for all repos.
- The button shows only when at least one agent is found.

### 4.4 GitHub

When `.git/config` has a GitHub remote, a quiet link "Dependabot ↗" opens `https://github.com/<owner>/<repo>/security/dependabot` in the browser, because pull requests may already exist **(my call)**.

### 4.5 Memory

The choices (editor, terminal, agent; per repo and overall) are app settings in `UserDefaults`, not engine data, because only the app uses them **(my call)**. Stage 4 settings can show and reset them.

## 5. Constraints

- The conventions in `docs/conventions/` hold, for Go and Swift.
- The output schema stays 3; the plan is an added field.
- Builds and tests use temporary data folders. Never run the engine against the owner's database with `--notify`, `summary --record`, `mark` or `tomorrow`.
- Reading an agent's MCP config only checks for a Flare entry. Flare never prints or stores the rest of that file, because it can hold secrets.

## 6. Left to the builder

- The JSON shape of the plan and of `flare_repo_plan`.
- The editor and terminal lists, their bundle IDs and their link forms.
- The prompt words.
- The layout of the plan in the detail view, within board D.
