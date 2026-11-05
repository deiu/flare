# The Flare app, built in stages

Date: 2026-11-05. State: approved by the owner ("ok", 2026-11-06).

Each decision has a mark that tells who made it: **(owner)**, **(my call)** or **(builder)**.

## 1. Intent

Flare's engine and pipeline are built. The owner sees the results only as JSON. The app is the part that the owner uses every day: a menu bar app that shows design D (`docs/design/ui/README.md`).

The owner wants the app in stages. Each stage is a working app that the owner can install and test, so the owner does not wait for the final version **(owner)**. The owner left the content and the order of the stages to me ("it doesn't matter that much"), and said "go" to the proposal below **(owner)**.

## 2. Goals, non-goals and anti-goals

### Goals

- Four stages. Each stage adds one kind of behavior and leaves a working app.
- The app shows what the engine says. It holds no security rule of its own. All rules stay in Go, where the tests and the harness are **(my call)**.
- Stage 1 is safe to test: it changes nothing on the Mac and sends no notification.

### Non-goals

- The App Store, notarization, auto-update and a download for other people.
- A Windows or Linux app.
- New engine rules. If a stage needs engine data that does not exist, the stage plan says so and adds it as an engine task.

### Anti-goals

- The app must never record a notification as sent that the person did not see. Until stage 3 shows notifications, the app scans without `--notify` (rulings R39 and R69).
- The main view must never show vulnerability IDs, tier names (`notify`, `top`, `list`, `hidden`), "KEV" or "CVE" (board D, owner).
- The app must never run a fix command. It shows commands only (main design 6.1).
- A scan must never make the Mac slow while the person works.

## 3. How the app is made

All of this section is **(my call)**; the owner did not object.

- SwiftUI, with `MenuBarExtra` in the window style, for macOS 26 (the owner's Mac runs 26.6). No Dock icon (`LSUIElement`).
- A Swift package in `app/` (no Xcode project file). A script, `scripts/build-app.sh`, builds the Swift app and `flare-engine`, puts both into `build/Flare.app`, and signs the bundle with the owner's personal "Apple Development" identity when the keychain has it, else ad hoc (`codesign -s -`). A stable identity keeps the macOS privacy answers across rebuilds; the company identity is never used. `build/` is git-ignored. The owner installs a stage by copying `build/Flare.app` to `/Applications`.
- The bundle ID is `dev.deiu.flare`.
- The build script also builds `bin/flare-engine` from the same commit, so the command line, the agent's MCP config and the app use the same engine build. The engine refuses a database whose schema version is newer than its own, with a clear error, so an old binary never writes to a newer database.
- The owner's code folders are under `~/dev`, which macOS privacy controls do not protect, so the app needs no folder access text in stage 1.
- The app runs the `flare-engine` binary from its own bundle as a child process, with the default data folder (`~/Library/Application Support/Flare/engine/`) and the default feed (the local pipeline folder). The command line and the app share one engine database.
- The app reads the JSON on standard output. It decodes only the fields that it uses and ignores the others, so a new engine field does not break it. When `schema` is not the version that the app knows, the app shows "Flare needs an update" and no list.
- Exit codes: 0 and 2 are results (2 means one area had errors; the owner's Mac always has one, R73). 3 means another engine process runs: the app waits 5 minutes and tries again. 1 and 4 are failures: the app keeps the last good result and shows the error in the footer.
- Unit tests use Swift Testing (`swift test` in `app/`). They test the decode, the view model and the exit codes. The look is checked by the owner, and by screenshots during the build.

## 4. The stages

### Stage 1: See

The menu bar icon, the popover and the detail view of board D, read only.

- **Icon:** the arc flare as a template image (owner). The spark is hollow when Today has no thing, and filled with the count of Today things when it has some. While a scan runs, the icon shows no other state (my call: a scan is short and needs no attention).
- **When it scans:** when the app starts, every 4 hours, and when the person clicks "Scan now" (my call). Each scan is `flare-engine scan --format json --background` with no `--notify`. `--background` uses 2 workers, so the Mac stays fast (my call).
- **Popover, top to bottom (board D):**
  - A header: "Flare", the time of the last scan, and "Scan now".
  - "Next up": the first Today thing, as a card: icon tile, reason label, name, effort. With no Today thing, the first This week thing. With no thing at all, the all-clear view.
  - "Today": the other Today things as rows, split into "On this Mac" and "In your code".
  - "This week" and "Later": one quiet row each, with the count. A click opens the list of that time word.
  - A footer of one line: the time of the last scan and, only when it changes the results, one warning: "Docker was not running: images not checked" (a `docker_not_running` entry), "The vulnerability data is N days old" (`feed_generated` more than 3 days ago, the same limit as the blind alert of R69), or "Part of the scan failed" (`failed_areas` is not empty). Error lines about one input do not give a footer warning (R73), because the owner's Mac always has one. The full list of errors and inputs that Flare did not check waits for the Health page (stage 4).
- **Detail view:** a click on a thing opens it, as on board D: the icon tile and name, the counts (flaws, critical), the reason with its plain sentence, the effort, the action title, the steps and the command in a mono block when the engine gives them, and the line "Flare never runs a command." A repo lists the commands of its other actions. A thing that Flare did not check shows the sentence of its `not_checked` code. Board D's step text for apps and macOS ("Open Chrome › About Google Chrome") does not exist in the engine yet; stage 1 shows only what the engine gives, and step text waits for a later stage.
- **Engine work in stage 1** (all my call; the owner reads the new sentences in the review, as for the reason codes):
  - A plain sentence for each thing reason code (`malicious`, `exploited`, `reachable`, `critical`, `may_be_behind`, `out_of_support`, `security_fix`), in `texts`. For `reachable`, the thing also gets a detail that says why, built from the exposure of its findings ("opens web pages", "listens on port 8080").
  - The output gets the time of the feed manifest (`feed_generated`) and the list of areas that failed as a whole (`failed_areas`).
  - The refusal of a newer database (section 3).
- **Not in stage 1:** no buttons that act ("Tomorrow", "Copy", "Not relevant…"), no progress line, no notification, no settings. The command text can be selected and copied by hand.
- **Icon tiles:** one generic stroke glyph per thing kind (laptop for macOS, compass for Safari, globe for browsers, app window for other apps, cup for Homebrew, terminal for runtimes, puzzle for extensions, box for images, folder for repos), in the pastel tints of board D (my call, from board D). No brand logos.

### Stage 2: Act

- The "Tomorrow" button on the Next up card and in the detail view. The app calls `flare-engine tomorrow --app --thing <id> --until <time>`. Until stage 3 has a summary time, the end time is 9:00 the next morning (my call).
- "Copy" next to each command.
- "Not relevant…" in the detail view, with a confirmation in the app. This needs an engine change: today `mark` takes one finding key and asks for a typed `yes` in a terminal. The stage 2 plan adds a mark for a whole thing that the app can call (the design of things left it to the app step).
- The progress line "1 of 4 done on this Mac" with its bar, from `progress`.
- From stage 2 on, the app's scans record the thing state, so that "done" works. Recording the thing state needs `--notify` today (R39). Because stage 2 has no notifications yet, the stage 2 plan must split the two: either the engine gets a flag that records thing state without recording notifications, or stage 2 and stage 3 ship together. The stage 2 plan decides (builder).

### Stage 3: Tell

- macOS notifications through `UNUserNotificationCenter`. Each recording scan shows the `banner` of its output. The scans now pass `--notify`.
- The daily summary at a time that the person chooses (default 9:00, my call): the app runs `flare-engine summary --record` at that time and shows the result as one notification.
- The "Flare cannot see" alert when no scan ran for 3 days, because the engine cannot see that (R69, `docs/DECISIONS.md` section 4 item 6).
- The Tomorrow end time becomes the next summary time.

### Stage 4: Settings

- Code folders (the app calls `flare-engine folders set`, with the app's own confirmation), agent access (`agent enable` and `agent disable`), the summary time, and start at login.
- The Health page: every error line and every input that Flare did not check, with its plain sentence.

## 5. Constraints

- The conventions in `docs/conventions/` hold for the Swift code too where their subject applies (comments say why, tests sit beside the code, tests check meaning, prove each new test, docs in simple English).
- Never run `flare-engine scan --notify`, `summary --record`, `mark` or `tomorrow` against the owner's real engine database during the build. Builds and tests use temporary data folders. The owner runs the installed app.
- The app needs no network access of its own. Only the engine reads the feed.

## 6. Left to the builder

- The file layout inside `app/`, the type names and the test fixtures.
- The exact sizes, spacing and colors, within board D and its README.
- How the app finds a fixture output for its tests (a JSON file made by the engine with the test feed is the default).
