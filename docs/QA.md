# Flare: QA plans

A pointer in a section below to a numbered section or item of `docs/DECISIONS.md` names that file as it was before 2026-12-02, when it was cut to high-level decisions. The old text is in `git log` of that file.

This file holds the live checks on the owner's Mac. Sections 1 to 6 are the check of the engine. Section 4b is the check of stage 1 of the app, section 4c is the check of app stages 3 and 4, section 4d is the check of phase 1 of the feed hosting (the feed decoupling), section 4e is the check of the Docker feed service, section 4f is the check of phases 2 and 3 of the feed hosting, and section 4g is the check of the fixes of the two agent dry runs.

The engine check is Task 23 of `docs/superpowers/plans/2026-11-04-flare-engine.md`. Tasks 1 to 22 are done, reviewed and on `main`.

Status (2026-11-05): steps 1 to 6 are done, and both layers pass with no open difference. The owner's QA decisions are built and checked live (rulings R56 to R65). Step 7 is done except the container exposure check. Step 8 waits for the owner. The numbers are in `docs/superpowers/reports/2026-11-engine-first-run.md`.

Read this file, then `docs/DECISIONS.md`, before you start. An agent can run most steps. The owner must do the steps marked **(owner)**.

## 1. What the QA must show

The success test of the main design: correct findings on the owner's Mac and repos, with no false alarms (main design section 9, engine design section 1).

The QA passes when all of these are true:

- `flare-harness report --layer 2` and `--layer 3` both show `Pass: true`. That means no unreviewed "Flare only, certain" difference and no open `flare_wrong` verdict (engine design 4.5).
- The owner has checked every "Flare only, certain" difference of both layers (engine design 4.4).
- No error of level E1 (a wrong notification) is left open.
- A second scan with no changes takes less than 10 seconds (main design 11.1).
- Peak memory of a scan is below 300 MB, and the engine data folder is below 500 MB (main design 11.1).

Missed findings (a reference tool finds something, Flare does not) are reviewed one by one, but zero missed findings is not a gate (main design section 9).

## 2. Before you start

### 2.1 Tools

| Tool | Check | Install if missing |
|---|---|---|
| Go 1.26.3 or later | `go version` | Homebrew or go.dev |
| npm | `npm --version` | comes with Node.js |
| osv-scanner | `osv-scanner --version` | `brew install osv-scanner` |
| govulncheck | `govulncheck -version` | `go install golang.org/x/vuln/cmd/govulncheck@v1.9.0` |
| brew vulns | `brew vulns --help` | a Homebrew command; if it is missing, run `brew update` |
| Docker Scout | `docker scout version` | comes with Docker Desktop; it may need `docker login` **(owner)** |

A missing tool is skipped, and the report lists it. The QA can go on without it.

### 2.2 Decisions the owner makes first **(owner)**

1. **Code folders for layer 3.** Pick 2 or 3 folders you know well (personal and work repos are both allowed). Their results stay on this Mac and never go into Git.
2. **Docker.** To check the Docker scan, start Docker Desktop yourself before step 4. The engine and the agent never start it. Without Docker, the image part is skipped and the report says so.
3. **Agent check.** Decide if you want to check agent access (step 8) in this session.

### 2.3 Fresh feed

Since 2026-11-12, `feed_url` of `internal/feedtrust/trust.json` is `https://feed.flarescan.dev/`. The `bin/flare-engine` and `bin/flare-harness` of step 1 have no override, so these steps read the CDN: step 3 (`scan`), step 4 (`flare-harness run --layer 2`), step 5 (`flare-harness run --layer 3`) and step 8 (the MCP server). This is correct for the owner. An agent never sends a request to the feed domain (`AGENTS.md`, "Cloudflare is the owner's"), so an agent that does these steps uses the local feed of the pipeline:

- The engine: give `--feed "$HOME/Library/Application Support/flare-pipeline/feed"` to `sync`, `scan` and `mcp`, with `--pubkey <the feed.key.pub of that feed>` when its key is not in `trust.json`.
- The harness has no `--feed` flag. Build it with the address: `go build -ldflags "-X github.com/deiu/flare/internal/feedtrust.buildURL=file:///Users/<you>/Library/Application%20Support/flare-pipeline/feed" -o bin/flare-harness ./cmd/flare-harness`. The key of that feed must be in `trust.json`, because the harness has no `--pubkey` flag. Layer 3 uses the real engine database, which stores the feed of the app: a feed with another key makes the sync fail with "the feed has another key than the stored feed", so an agent does not do step 5 against another feed.

Only when the steps read the local feed, bring it up to date first:

```sh
go build -o bin/flare-pipeline ./cmd/flare-pipeline
bin/flare-pipeline run --config pipeline.local.yaml
```

This publishes the owner's real local feed. It takes a few minutes. If it fails with "this run would be seq N", read `deploy/README.md`.

The first time after the build that keeps Go imports and symbols in the feed (commit fad0999), use `run --full` instead (`deploy/README.md`). An incremental run does not parse the old Go records again, so they stay without import paths, and the Go call check then checks no module: every critical Go finding stays at `notify`. Check it after the next engine sync: `sqlite3 ~/Library/Application\ Support/Flare/engine/engine.db "select count(*) from records where id like 'GO-%' and json like '%\"imports\"%'"` must not be 0. The full run on 2026-11-04 was done for this reason.

## 3. Steps

### Step 1: Build

```sh
go vet ./... && go test -race ./...
node scripts/check-agent-docs.mjs
go build -o bin/flare-engine ./cmd/flare-engine
go build -o bin/flare-harness ./cmd/flare-harness
```

All tests must pass before the live steps.

### Step 2: Store the code folders **(owner)**

```sh
bin/flare-engine folders set "$HOME/dev/repo-a,$HOME/dev/repo-b"
```

It asks for a typed `yes` in the terminal, because it acts for the owner.

### Step 3: First and second scan

These scans read the CDN (section 2.3). An agent adds `--feed "$HOME/Library/Application Support/flare-pipeline/feed"` to each scan, with `--pubkey` when the key of that feed is not in `trust.json`.

```sh
/usr/bin/time -l bin/flare-engine scan --format text
/usr/bin/time -l bin/flare-engine scan --format text
du -sh ~/Library/Application\ Support/Flare/engine
```

Record for the report: the time of each scan, peak memory (`maximum resident set size`), the data folder size, the number of findings in each tier (`notify`, `top`, `list`), the not-checked list, and the stale shards.

What to look at:

- Every `notify` finding: is it real, and is it urgent? A wrong `notify` is the worst error.
- The not-checked list: every app, extension, lock file or image that Flare could not check must be there, with a reason.
- The second scan must reuse almost everything (the text output shows the counts). The first scan after a new build reads every input except the images again and matches every component again, because the build stamp changed.
- The `missing` list names feed shards that do not exist (for example Cargo, Ruby or Ubuntu data). That is a known gap of the feed, not a broken scan. The `stale` list names shards that exist but could not be updated; that is a problem to look at.

The scan does not record notifications as sent unless `--notify` is given. Leave it out during QA.

### Step 4: Layer 2 (public projects and old images)

```sh
bin/flare-harness run --layer 2
bin/flare-harness report --layer 2
```

It clones the pinned public projects from `harness/layer2/targets.yaml` into `~/Library/Caches/flare-harness/layer2/` and, when Docker runs, pulls the two pinned old images. It then runs the engine and every reference tool, and compares. At the end it removes the images it pulled (only those that were not on the Mac before) and prints what it removed. Check that list: the removal has never run against a real Docker.

For each difference, the agent (the builder) writes a verdict with the reason and links to the source records:

```sh
bin/flare-harness review --layer 2 --scope key --value '<finding key>' --verdict tool_wrong --reason '<why, with links>'
```

Verdicts: `flare_wrong` (then fix the rule, the mapping or the matcher, add a layer 1 golden case for it, and run again), `tool_wrong`, or `accepted`. Scopes: `key`, `vuln`, `component`, `image`. A broad scope covers many differences; the command prints how many.

Layer 2 reviews go to `harness/layer2/reviews.json`, which is in Git. They must hold public names only; the command refuses a path from the home folder.

Run again until only "Flare only, certain" differences wait for the owner.

### Step 5: Layer 3 (the owner's Mac and repos)

```sh
bin/flare-harness run --layer 3 --folders "$HOME/dev/repo-a,$HOME/dev/repo-b"
bin/flare-harness report --layer 3
```

Layer 3 uses the real engine data folder, so the owner's marks and the layer 3 reviews are one store. Its reports go to `~/Library/Application Support/flare-harness/layer3/runs/`, never into the repo. Do not paste layer 3 names into Git, commit messages or the QA report.

The `--folders` must be the folders stored with `flare-engine folders set`: the next whole scan deletes the code findings of any other folder, and an irrelevant mark on such a finding is deleted 90 days later.

Same review loop as step 4, with `--layer 3`.

### Step 6: Owner checkpoint **(owner)**

Print both reports. For each "Flare only, certain" difference, look at the finding, the reason Flare gives, and the proof links, then record your verdict:

```sh
bin/flare-harness review --layer 3 --scope key --value '<finding key>' --verdict accepted --reason '<why>' --who owner
```

`--who owner` asks for a typed `yes`. Then run both layers again. Both reports must show `Pass: true`.

### Step 7: Docker check (only if Docker runs)

These parts have never run against a real Docker daemon:

- The image export by image ID, and multi-platform images in the newer containerd image store.
- That the image ID from `/containers/json` equals the one from `/images/json` (if not, exposure is never set).
- Peak memory while a large image is scanned.
- The image scan has a time budget (5 minutes for a manual scan, 2 minutes in the background). Images it did not reach are listed as not checked with reason `scan_budget` and are read in the next scan.

Run `bin/flare-engine scan --areas docker --format text` with Docker running and at least one local image. Record what happens.

### Step 8: Agent check **(owner)**

```sh
bin/flare-engine agent setup
```

Add the printed Claude Code line (`claude mcp add --scope user flare -- <path> mcp`), then:

```sh
bin/flare-engine agent enable
```

It shows the privacy warning (three short paragraphs: an agent can read Flare's results, the agent sends what it reads to its AI provider, and the agent can start a scan and hide a finding; then "Turn it off at any time with: flare-engine agent disable", R782) and asks for a typed `yes`. Then ask the agent: "What does Flare say I should fix first?" Check that the answer carries `privacy_note`, `complete` and `errors`, and that it matches the scan. Turn access off again with `bin/flare-engine agent disable` if you want.

### Step 9: Report and decisions

- Write a new report, 2026-11-engine-first-run.md, in `docs/superpowers/reports/`, with the numbers of steps 3 to 7, the error counts per level, the missed findings per tool with the reason for each, and the `not_sure` rate. Use counts, not private names.
- Update `docs/DECISIONS.md` section 1.
- Commit and push.

## 4. Owner "please verify" list

**Order for every step that builds the app (4b to 4f).** An app built from `main` after 2026-11-07 reads only the `kev`, `epss` and `severity` shards. A feed from an older pipeline does not have them, so the app then has no KEV data and no "attackers use this flaw" alert (R386). Update the pipeline of the feed that the app reads first: do steps 1 to 4 of section 4f, part A (`make docker-rebuild`, one run, the manifest lists `kev`, `epss` and `severity`). Only then run `make app` and `make install`.

These came up in the reviews. Tests cannot settle them; look at them during the QA:

1. The Apple Command Line Tools Python 3.9 gets a `certain` end-of-life finding, with an action the owner cannot do.
2. A Homebrew runtime (node, python) gets an "update" title, not a `brew upgrade` step.
3. The end-of-life advice can name a Node.js line that never gets long-term support, and an Ubuntu interim release.
4. Real Chrome `KSChannelID` values (Extended Stable may carry a prefix); a Chrome on a non-stable channel is `not_sure`.
5. The Go call check sees only the Mac's GOOS and GOARCH and non-test files. A vulnerable call only in `_linux.go` code reads as "not called".
6. A macOS release that becomes "exploited" by Apple without a KEV entry counts like KEV (R69): it alerts when it has a fix.
7. A Homebrew formula that runs under the Homebrew Python gives its listening port to Python, not to the formula.
8. `/Applications/Safari.app` is a system link; the Mac app scan skips it on purpose, and the macOS scan reads Safari.
9. A lock file package from a private registry (not registry.npmjs.org, registry.yarnpkg.com, pypi.org or files.pythonhosted.org) is not checked, with reason `not_from_registry`. Check that your internal packages land there and that no public package does.
10. A scheduled scan (launchd, the app) may have a short PATH. The engine looks for `go` in the usual install folders too. Check that the Go call check still runs in such a scan.
11. Once after this build, a macOS release with no fix that was notified before can be told one more time (an alert only if R69 says so), because the notification group ID changed.
12. Once after this build, a runtime (node, python, Go) that was notified before can be told one more time (an alert only if R69 says so), because its group ID now has the release line (R59).
13. Homebrew openssl 3.6.4 no longer gets the 27 `not_sure` findings of ranges it is outside (R65). Check the list after the next scan, and that harfbuzz has no finding of CVE-2024-56732 after the next `run --full` of the pipeline.
14. After the next scan, the Arc engine group is due (R66). Under R69 as R788 changes it, it alerts like any Urgent finding with a fix, marked not sure; otherwise it is an item of `flare-engine summary`. Only `scan --notify` or `summary --record` records it (R39). Check that its title names Chromium 154 and the highest Chrome fix of the group (157.0.8103.38 on 2026-11-05). After an Arc update whose Chromium is at or above that fix, the Arc engine findings leave the list and no new notification comes.
15. A reminder (`reminder: true`, R67) is an item of the summary (`flare-engine summary`), not an alert (R69). It can come 30 days after the Arc group was told, if Arc's Chromium stays 154.0.8037.98 and new findings come. It can also come after an Arc update whose Chromium is still behind, once that version is 30 days old. Check that its title says how many days the engine has not changed and how many majors it is behind, and that no reminder comes within 30 days of an Arc update or of the last notification.
16. No false "Flare cannot see" alert comes 3 days after this build. A whole-Mac scan can have an error line (for example a lock file that Flare cannot read). Such a line must not stop the scan from counting as finished (R73). Check that `flare-engine scan --notify` gives no alert with the title "Flare has not finished a scan" in the 4 days after the upgrade. (Since R703 (section 4ah) the title of this alert is "No scan has finished for N days" or "No new security data for N days", with the body "Flare can miss new problems." (R820), and a click on it opens the status view of the panel (section 4bt).)
17. The engine gives no "Flare cannot see" alert when it cannot read the feed manifest at all: a scan whose sync fails stops before the blind check. The app gives that alert now (stage 3, `BlindWatch`). A scan that ends with no output (exit 1 or 4, a timeout, an engine that does not start) or meets the lock counts as failed. When the last scan output that the app saw is 72 hours old or more, the first such failure starts a wait of 12 hours. A failed or locked scan after that wait posts "Flare has not finished a scan for N days.", once for each such period (R186, as changed in the build). An alert that macOS did not show is not counted, and the next failed scan tries again (R219). The app alert (ID `blind`) and the engine alert (`alert.flare:blind`) stay apart, so one long problem can give both (R220). Two limits: with no scan output ever seen, the app never alerts; and with notifications off, the line "Notifications are off" is the only message. Tests with fakes cover these rules; a live check needs 3 days of failed scans. (Since R703 (section 4ah) the title of this alert is "No scan has finished for N days" or "No new security data for N days", with the body "Flare can miss new problems." (R820), and a click on it opens the status view of the panel (section 4bt).)
18. After you update an app, the next recording scan lists it in `done` and the progress counts it. Check that a scan that could not look again (Docker off, scan budget ended, a broken lock file) never lists a thing as done.
19. With Docker off, the things of images show "not checked" with the reason `docker_not_running`, and keep their last counts. Check that they come back as normal when Docker runs.
20. Press "Tomorrow" on a thing that alerted. The next scan after its end time alerts again, with the same reason and urgency. Check that a worse finding, or a fix that comes, ends the mark at once, and that the other things of the same notification still get it.
21. Make a VS Code extensions folder unreadable (`chmod 000 ~/.vscode/extensions`) and run a recording scan. Check that the things of its extensions show "not checked" and are not in `done`. Then give the folder its rights back (`chmod 755 ~/.vscode/extensions`).
22. Two known paths can still give a false "done". The Chrome scan skips the folder of one extension (`Extensions/<id>`) with no word when it cannot read it. The Firefox scan skips a profile folder or `profiles.ini` with no word when it cannot read it. In both cases the things of those extensions can show as done. If a done extension is still installed, check the rights of these folders.

## 4b. Stage 1, please verify

Stage 1 is the menu bar app (`docs/superpowers/specs/2026-11-05-app-stages-design.md`, section 4). An agent built it and cannot open it. Do these steps **(owner)**.

After the popover redesign (section 4o) the sections Today, This week and Later, "In your code" and the progress line of stage 2 are gone. Steps 5, 6 and 30 were written for the stage 1 popover: read them with section 4o (the tabs Urgent, High and Low, the card, "Then" and the whole list).

1. Run `make app` (or `scripts/build-app.sh`). It prints the bundle path, the version (the newest tag `v<x.y.z>`, else 0.0.0), the build number, the commit, the signing identity, the feed (`feed:`: the feed URL and where it came from; with no override it is `https://feed.flarescan.dev/ (from trust.json)`; "development fallback: the local feed folder" shows only when `trust.json` has no URL; section 4d) and the notarization result. It signs with your "Apple Development" identity, or ad hoc when it finds none. Every build signs the app and the engine with the hardened runtime (ruling R236), so after the first such build check that one scan and the Go call check still work. The app's `--app` path trusts a program that your "Apple Development" identity signs (ruling R236). In Keychain Access, open the private key of that identity, and on the Access Control tab check that codesign asks before it uses the key; if it does not ask, any program that runs as you can sign itself as Flare. For a notarized build, store the notary credentials once with `xcrun notarytool store-credentials flare-notary --apple-id <apple id> --team-id 9NH9RD9DM5`, then run `make notarize`. It uploads the app to Apple and uses your personal Developer ID only.
2. After `make app`, run `make install`. It quits Flare, removes `/Applications/Flare.app`, copies `build/Flare.app` there with `ditto` and opens it. It does not build. The same steps by hand: quit Flare (press the power button at the right of the popover header, or run `killall Flare`), then `rm -rf /Applications/Flare.app`, then `ditto build/Flare.app /Applications/Flare.app`, and open it. Do not copy it over the old app: macOS then stops the engine with "Code Signature Invalid" (the app says that the scan stopped on signal 9). If macOS blocks it, open it from System Settings, Privacy & Security.
3. Look at the menu bar icon. It is a sharp 4-point spark with a solid trail that falls to the bottom left and fades toward its tail (R423, R425). Before the first result it is dim (R424). With nothing due today it is the plain glyph. With things due today it has an orange dot at the top right of the spark, and no count: VoiceOver reads the count. Check that the glyph takes the menu bar color, in a light menu bar and in a dark menu bar (ruling R126); section 4c, step 31, has the full list.
4. Click the icon. The popover opens. Check its height in the real menu bar window.
5. Read the "Next up" card. It must name the thing that matters most today, with the reason and the effort.
6. Read the four sections: Today, This week, Later and the footer. Today shows 3 rows per section, then "N more" (R117). Open "This week" and "Later". Long lists must scroll and stop at about 560 points (R128).
7. Hover over a row. It must show a fill.
8. Click a row. The detail view opens. Check that the command of the action shows in a block with a "Copy" button, and that Copy puts exactly that command on the clipboard (no `cd` line). The app never runs a command.
9. Find a "May be behind on security fixes" row. Its effort text may be cut ("Relaun..."); the detail view shows it whole (R130).
10. Read the header. The time of the last scan sits next to "Scan now" ("Checked 5 min ago"). The footer no longer shows it. A warning, for example a stale feed, sits in the footer on its own line (R116, R141).
11. Click the arrow next to the gear ("Scan now", R713). A small ring takes the place of the arrow while the scan runs. After about 10 to 30 seconds the header says "Checked just now". Check the arrow on a light appearance.
12. Check the text font. If Inter is not installed, the app uses the system font.
13. Check that no notification came during all of this. A stage 1 build runs `flare-engine scan --format json --background` with no `--notify`, so its scans never send a notification and never record one (R39). From app stage 3 on, a scan adds `--notify` only when macOS allows Flare's notifications with a style other than None (R180). With notifications off, this step holds as written; with them on, section 4c says what comes.
14. Open a detail view and press Command-Q. Flare must quit and its icon must leave the menu bar. Open Flare again, and quit it with the power button in the popover header (R132).
15. First notarized build: run `make notarize`. Watch it end with "Accepted" and the `spctl` line `source=Notarized Developer ID`. Then open the notarized app and check that one scan and the Go call check work (the hardened runtime may block something).
16. The header time turns warm when the last scan is more than 24 hours 30 minutes old (R141, R594). To see it, leave the Mac asleep for that time, then open the popover before the next scan ends.
17. Open the detail view of an app. The button under the title says "Open <App>", or "Switch to <App>" when the app runs with its update waiting. Press it: the app opens or comes to the front. For macOS or Safari the button says "Open Software Update" and opens System Settings (R142).
18. In the detail view, read "What this fixes". It lists the worst flaws, each with its level, its title and its fix. Press "Show all N flaws": the full list opens. Press "Details ↗" and, on a flaw used in real attacks, "Attack report ↗": each opens the default browser on a page about that flaw. Scroll the detail view of a thing with many flaws or a long plan: the back button, the icon, the title, the open button, the reason and the effort stay in place, and only "How to fix" (or the fix plan) and "What this fixes" under it scroll, with a line between them (owner, 2026-11-10 and 2026-11-12). The popover keeps its height (it grows only when the top is so tall that less than 120 points are left to scroll, R532). The first open of the detail view must not jump in height (R662).
19. Arc after an Arc update: quit Arc and open it again, read the version in About Arc, then press "Scan now". If Arc is still 1.169.0, the thing stays, with the action "Check Arc for an update" and the Chromium note (R140). If Arc is newer, check that the thing is gone or changed.
20. Fix plan of a repo (spec `docs/superpowers/specs/2026-11-06-repo-fix-plan-design.md`). Open the detail view of a pnpm monorepo. Read the plan: the steps (remove, update, refresh, new major versions) come in order, each package of a refresh step shows its chain, and the closing line says to run your tests, commit the lock file and press "Scan now". When a folder has an update, a new major or a remove step, the closing line names `package.json` too (the `Pipfile` for pipenv), because those steps change it. Check that a package in dev dependencies only has the tag "Only in development tools".
21. In a repo with many lock files, only the first folder is open. The others are folded under "N more folders". Open one, and check that the first folder keeps its state.
22. Press "Copy" on a command. The button says "Copied" for about 2 seconds and no line is added under the block. Paste in any terminal: the line is `cd '<folder>' && <command>` and runs only when you press Return. For a command of about 4 lines or more, "Show the full command" opens it, and Copy copies the full text (R159).
23. Press the editor button. Check that it lists only editors: the apps that macOS says can open both a folder and plain text, with two editors installed (for example Cursor and VS Code). VLC, QuickTime Player, Books, Archive Utility, iTerm and Finder must not be in the list. The editor that you used last leads, and an editor that you never opened comes after the others (R173). Pick the second one: the folder opens in it, and the button leads with it the next time you open this repo. Quit that editor and delete or rename it, then open the detail view again: the button must fall back to another app and not fail.
24. The first frame of a repo detail may show no editor button for a moment. Check that the view does not jump badly in height when the button appears.
25. Press "Open the manifest" on a row of a direct package. The manifest opens in the chosen app. The text "package.json, line N" in the row is not a button. Check that the file is the right one and that the line number in that text is true.
26. Press "Copy prompt" and paste it into an agent that has Flare set up (`flare-engine agent setup`): it must call `flare_repo_plan` with the update ID and follow the plan. Paste it into an agent without Flare: the prompt holds the plan as text, with the notes of each step and the override snippet, and the agent can follow it. For a pip folder, check that the prompt has no "Run:" line, that it holds the note that tells the agent to change the pin, and that the optional check `pip install -r '<file>'` comes after the notes, with the note to run it in the virtual environment of the project (R176). In the detail view, the pip step has the title "Change the pins in <file>", no command, and the check under "Optional check" with its Copy button. The button says "Copied" for about 2 seconds. A repo with no plan has no "Copy prompt" under the title; it has the generic "Copy prompt" under its fix (R666, section 4x).
27. Press "Dependabot" on a repo that has a Dependabot link (changed by R742, 2026-11-18: open the menu of the editor button and pick "Open Dependabot on GitHub"; only a repo with no editor keeps a "Dependabot" link in the button row, R698). The default browser opens the link. Flare itself sends nothing.
28. Check that no command ran by itself during steps 20 to 27: no terminal opened, no package changed, and no agent started. Flare only opens a place or copies text.
29. Quit Flare and open it again. The last result shows at once, with its time in the header ("Checked 3 hours ago"), and a ring shows in the place of the header arrow. When the scan ends, the screen updates and the header says "Checked just now". On a Mac where Flare has never finished a scan, the text says "Flare is checking your Mac for the first time." (R169 to R171).
30. Read the rows of the repos in "In your code", in This week and in Later, and the Next up card when it is a repo. Each repo shows its name as the title, not "Update the dependencies of <repo>". Open one: the title is the repo name, and the line under it is the path only (R172).
31. Open the detail view of a Go repo (a folder with `go.mod`). The editor button must not say "Open in VLC"; it names your remembered pick (step 23), or else the editor that you used last (R173).
32. Press Scan now, then open the flare repo (or any repo with a `testdata` folder). No package from a `testdata` folder shows (no "Malicious package" for `evil-pkg`, no plan folder under `testdata`). A repo whose only findings were in `testdata` moves to the done things, although nothing was fixed: that is expected.
33. Open the fix plan of a repo with Go modules and npm lock files, and "Copy prompt" (rulings R174 to R179). A Go module that moves inside v0 (for example golang.org/x/net 0.61.0 to 0.62.0) is in the update step with the v0 note, not under "Move to a new major version". A malicious npm package whose `node_modules` folder does not exist says that it is not installed, with no "Rotate the secrets". An npm package that its parent holds at an old version has a note that names the parent and the override, and no `npm update` for it. An indirect package with no fix names what brings it in; an indirect Go module names `go mod why -m`.

Tell the agent what looks wrong. The views in `docs/design/ui/renders/app-stage-1-*.png` show what the tests draw.

## 4c. Stages 3 and 4, please verify

Stage 3 ("Tell") gives macOS notifications, the daily summary and the app's own "Flare cannot see" alert. Stage 4 ("Settings") gives the Settings window: the summary time, start at login, the code folders, agent access and the Health tab (`docs/superpowers/specs/2026-11-05-app-stages-design.md`, section 4; plan `docs/superpowers/plans/2026-11-06-app-stages-3-4.md`). An agent built them and cannot open the app, click a notification or use the Settings window. Do these steps **(owner)**.

After the popover redesign (section 4o), step 11 reads "Today" as the Urgent tab, and the thing leaves the Urgent tab.

Steps 6 to 8 and 14 to 16 each use one Flare notification, and a click removes it. You cannot make a notification when you want one: a summary comes once a day, and only when something is new or a week has passed (R69). An alert comes for each new Urgent finding with a fix (R788, section 4bp). So do these steps over several days, or when an alert comes.

Stage 3:

1. Build and install as in section 4b, steps 1 and 2.
2. No launch asks about notifications (R745). On a new Mac, macOS asks on the Notifications page of the welcome window, when you press "Turn On Notifications" (section 4az). On a Mac that ran an older build of Flare, macOS asked already, and your answer of that time stays. Choose "Don't Allow" in the dialog, or turn Flare's notifications off in System Settings, Notifications, first. The popover shows "Notifications are off. Flare cannot tell you about urgent problems." with "Turn on" (R198, R226). Press "Scan now": no notification comes (the scan does not record). Press "Turn on": System Settings opens on Flare's own row in Notifications. Apple does not document this URL (R227): if only the Notifications pane opens, or nothing opens, tell the agent. Allow the notifications, with the style "Banners".
3. The line in the popover goes away the next time the popover opens (R225).
4. If you never ran `flare-engine scan --notify` on this Mac, press "Scan now". The first scan that records is the engine's first scan on your database (R70, R74): no notification comes. This is correct. If you ran it before, an alert can come at once.
5. At 9:00 (the default time; the General tab of the Settings window changes it), one notification "<N> new high items" comes when the summary is due (R69, as R789 changes it: the title is "<N> new items" when the news holds an Urgent finding with no fix; section 4bp). The first summary after you install comes at the next 9:00, not at once (R184). When step 4 was the engine's first scan, it lists every due problem that this scan saw, so N can be about 16.
6. Click the summary notification. Flare's popover opens on the thing when the summary has one new item with a thing (R182). With more news, it opens the main view on the Urgent tab when the news holds an Urgent item, else on the High tab (R788). The weekly reminder, which has no new item, opens the main view.
7. Open the popover a minute before the summary time (9:00), and keep it open. When the summary comes, it still shows as a banner. It can come a little later when a scan runs first (R214). Keep this banner for step 14.
8. Quit Flare. Click a Flare notification in Notification Center. Flare starts and opens the popover. If Flare starts but the popover does not open, the next click on the icon must show the thing (R183, R221); tell the agent.
9. Put the Mac to sleep before 9:00 and wake it after: at most one summary comes after wake, and only when it is due (R69). `/Applications/Flare.app/Contents/MacOS/flare-engine summary` in a terminal (without `--record`) shows `"due": false` otherwise.
10. In Notification Center, Flare's notifications are grouped. When a scan gives one alert, a later scan with one alert about the same update replaces it. A banner of several alerts is a new item each time (R204). A new daily summary replaces the old one (R181).
11. Update one app that is in Today, and press "Scan now". The thing leaves Today. The scan now records the thing state, so the engine lists the thing as done: `/Applications/Flare.app/Contents/MacOS/flare-engine last` shows it under `done`. The popover shows the progress only from stage 2.
12. In System Settings, turn Flare's notifications off. Open the popover: the line "Notifications are off" is back. Press "Scan now": no notification comes. Turn them on again.
13. Open a detail view, close the popover, and open it again: the detail view still shows. A notification click (R183) needs this.
14. Use the banner of step 7, while the popover is open: click it. The popover shows the thing of that notification, or the main view, and stays open. Do not use Notification Center for this step: a click on the menu bar clock closes the popover.
15. With a fullscreen app in front, click a Flare notification: the popover opens, and the next click on the icon closes it (R222).
16. Close the popover with a click outside it, then do step 15 again: the result must be the same.
17. In System Settings, set the alert style of Flare to "None", and keep the notifications on. Open the popover: the line "Notifications are off" shows, with "Turn on" (R180, R226). Set the style to "Banners" again.
18. No Flare notification plays a sound, a proven threat included (owner, 2026-11-25, R788; it replaces the default sound of R208). Section 4bp checks it.
19. The footer may say "Flare could not show a notification. Open Flare to see what is new." (R187) or "Flare may have missed a notification." (R209, R213). Each means that a run recorded and macOS may not have shown it. If you see one, tell the agent what came before it.

Stage 4:

20. (Since R765, section 4bj, Flare shows its Dock icon while Settings is open and brings the window to the front on every open.) Press the gear in the popover header. The Settings window opens in front of other windows (R193). Click a window of another app, then open the popover and press the gear again: the Settings window comes to the front again. If it stays behind, tell the agent.
21. General: the switch row "Notifications" at the top of the tab says whether macOS allows Flare's notifications (R669, section 4ab). Set the summary time a few minutes ahead, on a day when the daily summary has not run yet (before the summary time). At that time the summary runs when it is due (R69). After the day's summary has run, a new time starts on the next day (R237). On the day of the first launch of stage 3, a new time also starts on the next day (R184, R237). If nothing is new and no week has passed, no notification comes; `/Applications/Flare.app/Contents/MacOS/flare-engine summary` in a terminal shows `"due": false` then.
22. Read the popover header at different ages of the last scan: it says "Checked 45 min ago", "Checked 3 hours ago", and so on, next to "Scan now", the gear and the power button (R238).
23. General: turn on "Start at login" (R197). Check that Flare is in System Settings, General, Login Items. Log out and log in: Flare starts. Turn it off: Flare leaves Login Items. If macOS asks for approval, the tab says "macOS needs your approval in Login Items." with "Open Login Items": press it, allow Flare, and come back to Flare; the line goes away (R241, R243). If the switch goes back to off with "Start at login works when Flare is in the Applications folder." or "Flare could not change this setting.", although Flare is in `/Applications`, tell the agent (R245).
24. Code folders: the list shows your folders. The first time that the tab shows after Flare starts, the window fits the whole tab, up to 580 points, and a long list scrolls inside the tab (R296, R738). `/Applications/Flare.app/Contents/MacOS/flare-engine folders show` in a terminal shows the same. Press "Add folder…": the open panel shows as a sheet on the Settings window. If it opens as a separate window, tell the agent. Choose a folder under `~/Documents`. No second dialog comes (R191). If macOS asks for access to the Documents folder, it asks in Flare's name, and the text is "Flare reads the lock files in the code folders that you chose, to check your dependencies." (R199). macOS may not ask: a folder that you choose in the open panel can count as your permission, or Flare may have the access already. A scan starts, and the repos of that folder show in the popover (R195). Press the remove button of that folder: it leaves the list at once, with no dialog, and a scan starts. If the tab says "Flare could not confirm this change: …", tell the agent the reason; the tab then shows a terminal command with "Copy" that makes the same change after a typed yes (R247).
25. In a terminal, run `/Applications/Flare.app/Contents/MacOS/flare-engine folders set --app -- /tmp` and `/Applications/Flare.app/Contents/MacOS/flare-engine agent enable --app`. Each must exit with code 5 (`echo $?`). `folders show` must show the same list as before, and `/Applications/Flare.app/Contents/MacOS/flare-engine settings` must show the same `agent_access` as before (R189).
26. Agent access: quit Flare and start it again. Press the gear and go straight to the Agent access tab: the whole tab shows at once, with the end of the setup lines and the bottom of their block, without a switch to another tab and back (R296). If the bottom is cut off, tell the agent. Then turn the switch on. A dialog shows the warning as a sheet on the Settings window (R191, R256). Press Return: the dialog closes and access stays off, because Return is the key of "Cancel" and "Turn on" has no key (R256). Turn the switch on again and press Escape: the same. If Return turns access on, tell the agent at once and turn access off. Turn the switch on and press "Turn on": the tab says "On since <date>". Copy the setup lines, paste the part for your agent into its configuration, and ask the agent for Flare's things. Turn the switch off: no dialog shows, and the agent's next call is refused. If the tab says "Flare could not confirm this change: …", tell the agent the reason; the tab then shows the terminal command with "Copy" (R255).
27. Health: press the gear and open the Health tab. It shows when the last scan ran and the age of the vulnerability data, the parts that failed if any, the feed shards that the sync could not update if any, every error line as the engine wrote it, if any, and the inputs that Flare did not check, one group for each reason with a plain sentence. A group of more than 5 items shows "N more". A reason that the app does not know shows "Flare could not check these." with its code (R266). The tab says "Flare checked everything that it can check." only when nothing of this shows, no scan failed after it, and the data is not old (R196, R262). Under the age line, a line names where the data comes from: "Feed: a folder on this Mac", or "Feed: <host>" for a feed on a web server (R317). An output of an older engine has no such line. When the data is old, the age line is warm and a sentence below it says why (R297, R318). The data is old when it is more than 3 days old, or when its feed has expired: the manifest has a signed end time, 48 hours after the publish by default (R315). Before 3 days, the age line of an expired feed says "The vulnerability data is outdated." (R358). On your Mac the feed is old when the pipeline has not published for more than 48 hours (more than 3 days for a feed from an older pipeline binary, which signs no end time; `deploy/README.md`). The sentences come in this order (R356). When the engine last read the feed more than 24 hours 30 minutes ago, the tab says "Flare last read the feed <age>. Press Scan now to read it again." Else, when the last scan that finished is more than 24 hours 30 minutes old, or a later scan failed or met the lock, the tab says when that scan was, with "Scan now"; press it: the button shows "Scanning…" until the scan ends. Else the last scan read the feed and found no newer one. For an expired feed the tab then says "This data became outdated on <date>. The last scan, <age>, read the feed and found no newer one. The publisher of the feed has not published since <date>. Until it does, Flare keeps using this data." For other old data it says when the feed was published and that its publisher has to publish a new one. Neither has "Scan now". A feed shard under "Data not updated" adds "Flare could not update some of this data." with "Scan now". If the tab blames the publisher while the feed folder has a `manifest.json` that is newer than the date and older than the last scan (`ls -l`), tell the agent. A light shows before the title "Last scan" (R309). It is a green check after a scan in time on data less than a day old. It is a yellow triangle with an exclamation mark when the data is 1 day old or more, the last scan is more than 24 hours 30 minutes old, the engine last read the feed more than 24 hours 30 minutes ago, a later scan failed or met the lock, or a feed shard shows under "Data not updated". It is a red cross when the data is old (more than 3 days old, or the feed has expired), together with the warm age line and its cause. Before the first scan, and when the tab says that Flare does not know the age of the data, no light shows. Point at the light: the help text says "Data is up to date", "Data is getting old" or "Data is old". With VoiceOver on, the title and the light read as one heading, for example "Last scan. Data is old". If the light and the age line do not agree, tell the agent. When the popover footer shows a warning or an error, press "Details" next to it: the popover closes and the Settings window is in front at the Health tab (R193). If it opens on another tab or behind other windows, tell the agent. The tab is one scroll (R380). Open the Health tab with "Details", and also from the General tab: each time the window has the height of the page, up to 580 points (R738), not a thin strip, and you cannot make it shorter with the mouse. When a scan adds a line while the tab shows (for example the feed line or "Scan now"), no line is cut or drawn over, and the tab scrolls to show the lines below.
28. During steps 20 to 27, check that no notification came, no scan ran and no setting changed that you did not start. The exceptions are the scan after each folder change (R195), the summary of step 21, the scans of the app's schedule (at launch, after an event of section 4q, and the daily scan), and the notifications that these scans and the summary give. If something else happened, tell the agent what and when.
29. Code folders and cloud folders: if you choose your home folder as a code folder, a scan must not show macOS privacy prompts for the data of other apps (R293). Each cloud folder that you did not choose (iCloud Drive, a folder in `~/Library/CloudStorage`) shows once on the Health page with the sentence "This is a cloud folder. ..." (R293). A folder that Flare may not read (Documents, Desktop, Downloads without access) shows with the access sentence (R290, R292). If a privacy prompt shows when Flare looks for iCloud Drive or lists CloudStorage, tell the agent.

App icon:

30. After `make app` and `make install`, look for the app icon (R422, which replaces the arc flare of R295). It is your design of 2026-11-08: a dark rounded tile with an orange glowing 4-point spark at the top right and a smoky white trail that falls to the bottom left. Please verify:
    - It shows in Finder (`/Applications`, and Get Info), in the title bar of the Settings window, in System Settings, General, Login Items, and in the Flare notification banners. Flare is a menu bar app (`LSUIElement`), so it has no Dock icon and no About box. The exceptions (R765, section 4bj, and R775, section 4az): while the Settings window or the welcome window is open, Flare shows its Dock icon, and that icon is this app icon. If a Dock icon shows at another time, or an About box shows, tell the agent what it shows.
    - It looks right at small sizes (Finder list view, Login Items, the banner) and at large sizes (Finder icon view at the largest size, Quick Look). Below 32 pixels the smoke is lost and only the spark and the tile show; that is expected (R422). Tell the agent if the edge of the tile shows a dark or light rim, or if the icon looks soft.
    - Whether macOS 26 draws a second frame around it (a gray rounded square or a glass effect around the tile).

    If the old icon shows, macOS may keep an old icon in its cache: run `killall Dock`, or log out and log in, and look again. macOS 26 can show an icon of the older `.icns` kind inside a gray rounded square or with a glass effect. That is macOS and not a bad file; if you do not like it, tell the agent, because an Icon Composer `.icon` file is the native fix.

Menu bar icon (R423 to R425):

31. Look at the menu bar icon of your design of 2026-11-08. Please verify:
    - At the first launch on a Mac with no saved scan, and while Flare shows "needs an update", the glyph is dim (R424). It must still be visible, in a light and a dark menu bar.
    - With nothing due today, the glyph is plain: white in a dark menu bar, black in a light one, like the other icons there.
    - With things due today, the glyph has an orange dot at the top right of the spark. The glyph is white in a dark menu bar and black in a light one; if it is black on a dark menu bar or white on a light one, tell the agent (R423).
    - Do these checks in light mode and in dark mode, each with a light and with a dark wallpaper, because the menu bar color follows the wallpaper too.
    - The glyph reads as a spark with a trail at a glance, in a light and in a dark menu bar (R425). If it is hard to read, tell the agent.
    - The icon does not change its width between the three states, so the icons next to it do not move.
    - Open the popover (the icon is pressed): the dim and the plain glyph take the pressed color; the glyph with the dot keeps its colors. Tell the agent if it is hard to see then.
    - With VoiceOver on, move to the icon. It reads "Flare" with nothing due, "Flare, 1 urgent thing" or "Flare, N urgent things" with Urgent things shown (R551, section 4o), and "Flare, no scan result yet" before the first result. Before the popover redesign it read "Flare, N things today".

Sources tab (R420):

32. Press the gear and open the Sources tab. It must show this sentence word for word, near the top: "This product uses the NVD API but is not endorsed or certified by the NVD." Under it is the line that the full notice is NOTICE.md in the feed, and then the list of sources: each with what Flare takes, its license (none for Debian, EPSS and the Chrome Releases blog) and its credit line. The list scrolls inside the tab, and the whole tab shows on a 13 inch screen.

## 4d. Feed decoupling, please verify

Phase 1 of the feed hosting decouples the app from the pipeline (spec `docs/superpowers/specs/2026-11-07-feed-hosting-design.md`, sections 3 and 5.1 to 5.6; plan `docs/superpowers/plans/2026-11-07-feed-decoupling.md`; rulings R310 to R360). The engine takes its trusted keys and its feed address from its build, not from `~/Library/Application Support/flare-pipeline/`. A signed manifest can say until when it is valid (`expires`), announce the next key (`next_key`) and move the feed (`moved_to`). The engine asks for the manifest with conditional requests, and the Health tab names the feed and says when its data is outdated. An agent built it and cannot run the app or your pipeline. Do these steps **(owner)**.

Agent run, 2026-11-07 (report `docs/superpowers/reports/2026-11-07-feed-decoupling-agent-qa.md`): an agent ran the engine part of these steps in isolation, with test keys, a scratch feed, `serve` on test ports and a scratch engine database. All checks passed, and it found no bug. Proved by the agent: the `feed:` line of step 1, the key from the build (step 4), the output fields (steps 3 and 5, without the app), the 304 (step 6), the move, "already here", the refusal to go back and `sync --reset` (step 7), the engine part of the expired feed (step 8) and of the late read (step 9), step 11, and a key rotation with `next_key` (not a step here). Still for you: everything that the app shows (the Health tab, its light and the popover footer in steps 2, 3, 6 to 10), step 2 with your real engine database, and step 10.

Before you start:

- Build and install the pipeline binary of the launchd job again (`deploy/README.md`, section 1). An older binary signs no `expires`, and its hourly runs would publish over what `make feed` publishes in the steps below.
- `make feed` reads `pipeline.local.yaml`; the job reads its own `pipeline.yaml`. Steps 7 and 8 add keys to `pipeline.local.yaml`, so the next run of the job publishes a manifest without them. Do steps 6 to 8 between two runs of the job (it runs once an hour), or stop the job for the test (`deploy/README.md`, "Stop the job") and start it again at the end (step 10).
- The engine database is `~/Library/Application Support/Flare/engine/engine.db`. The `sqlite3` commands below only read it. Step 7.3 resets its feed data, and the next scan downloads the feed again.

Steps:

1. Since 2026-11-12, `feed_url` of `internal/feedtrust/trust.json` holds the public feed, so a build with no override reads the CDN and not the local folder. For these steps, build with the local folder: run `FLARE_FEED_URL=file:///Users/<you>/Library/Application%20Support/flare-pipeline/feed scripts/build-app.sh` (the script refuses a space in the URL, R339). Before the build and in the summary at the end, the script prints `feed: file:///Users/<you>/Library/Application%20Support/flare-pipeline/feed (from FLARE_FEED_URL)`. The line `feed: development fallback: the local feed folder` (R311) shows only when `trust.json` has no URL. Run `make install` (section 4b, step 2).
2. No reset after the update. Open Flare and press "Scan now" once. Do not run `flare-engine sync --reset` before this scan. The scan must finish with no error about the feed: no signature error and no "the feed has another key than the stored feed". The key that the build embeds is the key of your feed, so your engine database keeps its data (R313). If this scan fails, tell the agent before you reset anything.
3. After that scan, the Health tab says "Feed: a folder on this Mac" under the age line (R317). The output that Flare shows at launch, before its first scan, comes from the older engine and has no feed line.
4. The key comes from the build. Rename `~/Library/Application Support/flare-pipeline/feed.key.pub` (for example to `feed.key.pub.off`), press "Scan now", and rename it back. The scan works. The pipeline does not read this file when it runs.
5. Run `/Applications/Flare.app/Contents/MacOS/flare-engine last | jq '{feed_generated, feed_expires, feed_checked, feed_source}'`. After a publish of the new pipeline binary, `feed_expires` is 48 hours after `feed_generated` (R315), `feed_checked` is the time of your last scan, and `feed_source` is `folder`. A feed that an older binary published has no `feed_expires`.
6. Conditional requests. Run `make pipeline`, then start `bin/flare-pipeline serve --config pipeline.local.yaml` in a terminal (it serves the feed folder on `http://127.0.0.1:8787/`). Build with `FLARE_FEED_URL=http://127.0.0.1:8787/ scripts/build-app.sh`: the `feed:` line says `http://127.0.0.1:8787/ (from FLARE_FEED_URL)`. Run `make install`. Press "Scan now" twice, with no publish of the pipeline between the two scans. The Health tab says "Feed: 127.0.0.1:8787", and `/Applications/Flare.app/Contents/MacOS/flare-engine last | jq '{feed_generated, feed_expires, feed_checked, feed_source}'` shows `feed_checked` with the time of the second scan. `serve` writes no line for each request, so check the 304 like this:

   ```sh
   db=~/Library/Application\ Support/Flare/engine/engine.db
   sqlite3 -readonly "$db" "select key, value from feed_meta where key in ('manifest_url', 'manifest_last_modified')"
   lm="$(sqlite3 -readonly "$db" "select value from feed_meta where key = 'manifest_last_modified'")"
   curl -s -o /dev/null -w '%{http_code}\n' -H "If-Modified-Since: $lm" http://127.0.0.1:8787/manifest.json
   ```

   The first command shows the address of `serve` and a time. The last command prints `304`: the engine keeps the time that `serve` sent, and with it `serve` answers that the manifest did not change (R316). It prints `200` after a new publish.
7. The move. Start a second `serve` in another terminal: `bin/flare-pipeline serve --config pipeline.local.yaml --addr 127.0.0.1:8788`.
   1. Add `moved_to: http://127.0.0.1:8788/` to `pipeline.local.yaml`, run `make feed`, and press "Scan now". The Health tab says "Feed: 127.0.0.1:8788" (R314). Press "Scan now" again: the tab shows no error line about the move, because the feed is already at that address (R349).
   2. Change it to `moved_to: http://127.0.0.1:8787/`, run `make feed`, and press "Scan now". Flare left that address, so it refuses to go back. The Health tab still says "Feed: 127.0.0.1:8788" and shows the error line "The feed says that it moved to http://127.0.0.1:8787/, but Flare refused the address: the feed would move back to an address that it left." (R348). The light does not change for this line.
   3. Remove `moved_to` from `pipeline.local.yaml` and run `make feed`. Wait until the arrow of the popover header stops, then run `/Applications/Flare.app/Contents/MacOS/flare-engine sync --reset`. If it exits with code 3, a scan holds the lock: wait and run it again. Press "Scan now": the Health tab says "Feed: 127.0.0.1:8787" again, with no error line. The reset deletes the stored feed data and the matches, so this sync downloads the feed data again and the next scan takes longer.
8. Expired feed. Add `manifest_valid_for: 1m` to `pipeline.local.yaml`, run `make feed`, wait 2 minutes, and press "Scan now". Start Docker before this scan. When Docker is not running, the footer shows the Docker warning instead. In the Health tab, the light is a red cross, the age line is warm and says "The vulnerability data is outdated.", and the sentence below it says "This data became outdated on <date>. The last scan, <age>, read the feed and found no newer one. The publisher of the feed has not published since <date>. Until it does, Flare keeps using this data.", with no "Scan now" (R318, R356). The popover footer says "The vulnerability data is outdated" (R358). Keep this state for step 9.
9. Late read (this takes more than 24 hours 30 minutes). Stop the `serve` on port 8787 (Control-C) and press "Scan now": the scan fails, because Flare cannot read the feed. Until 24 hours 30 minutes after the last read, the Health tab says when the last scan that finished was, with "Scan now". After that, it says "Flare last read the feed <age>. Press Scan now to read it again." with "Scan now", and the light stays red (R356). These words show only for old data. On data that is not old, a late read only makes the light yellow, with no sentence (R355).
10. Clean up. Stop both `serve` processes. Remove `manifest_valid_for` from `pipeline.local.yaml`; it must set only `osv_ecosystems` again. Run `make feed`. If you stopped the job, start it again (`deploy/README.md`, section 5). Build again with the `file://` URL of step 1, so that the app reads the local folder again, run `make install`, and press "Scan now". The Health tab says "Feed: a folder on this Mac", the light is green, and no sentence says that the data is outdated. This change of address needs no reset, because it is the same feed with the same key.
11. Notarize refuses the fallback. Run `FLARE_FEED_URL=http://127.0.0.1:8787/ scripts/build-app.sh --notarize`. It stops at once with a line that starts with `error: --notarize needs an https:// feed URL`, before the search for the signing identity, before any build and before any upload (R311). Do not run `FLARE_FEED_URL= scripts/build-app.sh --notarize`. A set but empty `FLARE_FEED_URL` wins over `feed-url.local` (R338), but not over `trust.json` (R397). Since 2026-11-12, `trust.json` holds `https://feed.flarescan.dev/`, so that command builds the app and uploads it to Apple.

Tell the agent what looks wrong.

## 4e. Docker feed service, please verify

The feed service runs in Docker: `Dockerfile`, `docker-compose.yml` and `deploy/docker/` (rulings R361 to R379). An agent built the image and tested it with a test key and test volumes only. It never ran it with your key or your data. Do these steps **(owner)**. The commands are in `deploy/docker/README.md`.

1. Build: `make docker-build`. It ends with no error.
2. If the launchd job is loaded, `make docker-start` stops with `error: the launchd job com.flare.pipeline is loaded` and starts nothing. Stop and disable the launchd job: `launchctl bootout gui/$(id -u)/com.flare.pipeline`, then `launchctl disable gui/$(id -u)/com.flare.pipeline`. Make sure that no `make feed` runs.
3. When the volume `flare_feed-data` is missing or empty, `make docker-start` stops with `error: the volume flare_feed-data holds no pipeline.db and no feed folder` and prints the import command. Import: run the `flare-import` command of `deploy/docker/README.md`, step 4. It prints `flare-import: copied pipeline.db and the feed folder into /data` and your last run, with its seq.
4. Start: `make docker-start`. The first Docker run starts at once.
5. The first run after the import: `docker compose logs -f pipeline` shows one line per source with no `error:`, a `manifest seq=` one higher than the seq of step 3, and `flare-hourly: run ended with exit code 0`. The cache was not imported, so `sofa` and `cvelist` download again in this run; they must still end with no error.
6. `docker compose exec pipeline flare-pipeline runs` shows this run as `published`, on top of your imported runs.
7. `curl -I http://127.0.0.1:8787/manifest.json` gives `200`. The same request with `-H "If-Modified-Since: <the Last-Modified value>"` gives `304`. `docker compose ps` shows `feed` as healthy.
8. After a few minutes, run `make docker-rebuild`. It builds the image with `--pull` and makes new containers; the next run continues at the next seq. The app: build with `FLARE_FEED_URL=http://127.0.0.1:8787/ make app`, run `make install`, and press "Scan now". The scan needs no `flare-engine sync --reset`. The Health tab says "Feed: 127.0.0.1:8787".
9. Rename the old database on the Mac as in `deploy/docker/README.md`, step 4. Then `make feed` stops at once with exit code 1 and "this run would be seq N", and downloads nothing.
10. Restart the Mac, with Docker Desktop set to start at login. After the login, `docker compose ps` shows both services running, and `launchctl print gui/$(id -u)/com.flare.pipeline` says that the job is not loaded.
11. The config folder (R419). After the `git pull` that brings this change, run `make docker-rebuild` at once (the running service still has the old file mount). Compose now mounts the folder of the config, not the file, so a new file in its place reaches the container. Replace the config file with a new file with the same content, as `git pull` does. Use the file that the service reads. For `deploy/docker/pipeline.yaml` in the repo:

    ```sh
    ls -i deploy/docker/pipeline.yaml
    cp deploy/docker/pipeline.yaml deploy/docker/pipeline.yaml.new && mv deploy/docker/pipeline.yaml.new deploy/docker/pipeline.yaml
    ls -i deploy/docker/pipeline.yaml
    docker compose exec pipeline flare-pipeline runs --limit 1
    ```

    For a copy in your `FLARE_PIPELINE_CONFIG_DIR` (change the path when your folder is another one):

    ```sh
    f="$HOME/Library/Application Support/flare-pipeline/docker/pipeline.yaml"
    ls -i "$f"
    cp "$f" "$f.new" && mv "$f.new" "$f"
    ls -i "$f"
    docker compose exec pipeline flare-pipeline runs --limit 1
    ```

    The two `ls -i` lines show two different numbers: the file is a new file. For the file in the repo, `git status` shows no change. `runs` prints your last run, not `read config: open /etc/flare-pipeline/pipeline.yaml: no such file or directory`. If the first `runs` fails, run it again after a few seconds. The next hourly run ends with no `read config` error.
12. The `feed` service has no config folder (R421). Use your port (8787 unless `.env` sets `FLARE_FEED_PORT`):

    ```sh
    docker compose exec feed ls /etc/flare-pipeline
    curl -sI http://127.0.0.1:8787/manifest.json
    ```

    `ls` shows only `pipeline.yaml` (the copy in the image), not `hourly.sh`, `import.sh` or `README.md`. `curl` gives `200`.

Tell the agent what looks wrong.

## 4f. Feed hosting phases 2 and 3, please verify

Phase 2 of the feed hosting splits the `signals` shard into `kev`, `epss` and `severity`, and writes an Atom changelog, `changes.atom`, next to the manifest (spec `docs/superpowers/specs/2026-11-07-feed-hosting-design.md`, sections 5.7 and 5.8; plan `docs/superpowers/plans/2026-11-07-feed-hosting-phases-2-3.md`, Tasks 1 to 8; rulings R381 to R386 and R398 to R406). The pipeline still publishes the old `signals` shard for apps of an older build while `legacy_signals` is true (the default). The new engine reads only the three new shards, and its database goes to schema 6. Phase 3 uploads the feed to Cloudflare R2 after each publish, when `upload.enabled` is true, and the engine treats an older manifest of the same feed as "not newer" (spec sections 5.9 to 5.15; plan Tasks 9 to 20; rulings R387 to R397 and R407 to R417). An agent built both phases with tests only. It cannot run the app, your Docker feed service, Wrangler or a real upload. Do these steps **(owner)**.

State (2026-11-09): you have not run part A. It no longer comes before part B, because the bucket gets the new feed of the second Mac, which never had the old shard (part B, state line). Part A still checks the split on the Docker feed of the other Mac and an app with real marks.

### Part A: the signals split and the changelog (phase 2)

Spec 5.7 sets the order: the pipeline with the split runs first, and keeps `signals`; then the new app is built. The steps are for the Docker feed service, which runs the owner's feed (2026-11-07). Run them in the repo folder. `<port>` is `FLARE_FEED_PORT` of `.env` (9787 on the owner's Mac; 8787 when `.env` does not set it).

Use one terminal for all the steps. The commands of step 1 set `eng`, `db` and `port`, and the later steps use them.

1. Before the update, save what the installed app sees, the number of marks, and the signal shards of the manifest. Put your port in place of `<port>`:

   ```sh
   eng=/Applications/Flare.app/Contents/MacOS/flare-engine
   db=~/Library/Application\ Support/Flare/engine/engine.db
   port=<port>
   "$eng" last | jq -S '{feed_seq, findings: ([.findings[], .marked[] | {key, severity: .severity.level, kev: (.kev != null), apple_exploited, google_exploited, epss, percentile, tier}] | sort_by(.key))}' > ~/flare-before.json
   sqlite3 -readonly "$db" "select count(*) from marks"
   curl -s "http://127.0.0.1:$port/manifest.json" | jq -r .body | base64 -d | jq '{seq, shards: (.shards | with_entries(select(.key == "kev" or .key == "epss" or .key == "severity" or .key == "signals")) | map_values(.records))}' > ~/flare-shards-before.json
   cat ~/flare-shards-before.json
   ```

   The last command shows only `signals`. On 2026-11-07, the Docker feed had 107,283 records in `signals` at seq 14. `~/flare-before.json` is only for reference: the update brings new data, for example new EPSS scores, so step 10 compares two other files.
2. Update the pipeline first: `git pull`, then `make docker-rebuild`. It builds the image with the new code and makes new containers; the first run starts at once. Follow it with `docker compose logs -f pipeline` until the line `flare-hourly: run ended with exit code`. Exit code 0 means that every source worked. When one source fails, the run ends with exit code 2 and the feed is still published; that is not a failure of this check.
3. `docker compose exec pipeline flare-pipeline runs --limit 1` shows that run as `published`, or as `partial` after exit code 2 (the feed was published). The first run with the split adds the three new shards; that is not a drop.
4. The manifest lists the three new shards and the old one. Run the `curl` command of step 1 again into `~/flare-shards-after.json`, then compare the two files:

   ```sh
   curl -s "http://127.0.0.1:$port/manifest.json" | jq -r .body | base64 -d | jq '{seq, shards: (.shards | with_entries(select(.key == "kev" or .key == "epss" or .key == "severity" or .key == "signals")) | map_values(.records))}' > ~/flare-shards-after.json
   diff ~/flare-shards-before.json ~/flare-shards-after.json
   ```

   The seq is higher. `signals` has about as many records as in `~/flare-shards-before.json`; a small change comes from new data. `kev` has about the number of CVEs with a KEV entry, an Apple note or a Google note (about 1,800 in the store of the Docker feed on 2026-11-07). `epss` and `severity` each have fewer records than `signals`.
5. The old app still works. Press "Scan now" with the installed app, before you build the new one. The Health tab shows no missing shard. When the scan is done, save what the old app sees of the new feed:

   ```sh
   "$eng" last | jq -S '{feed_seq, findings: ([.findings[], .marked[] | {key, severity: .severity.level, kev: (.kev != null), apple_exploited, google_exploited, epss, percentile, tier}] | sort_by(.key))}' > ~/flare-old-app.json
   ```

6. `curl -s "http://127.0.0.1:$port/changes.atom" | xmllint --noout -` prints nothing. `curl -s "http://127.0.0.1:$port/changes.atom" | head -40`: the newest entry names the seq of step 3 and has the lines "kev: new snapshot, … records", "epss: new snapshot, …" and "severity: new snapshot, …".
7. Build the new app with the address of the Docker feed: `FLARE_FEED_URL="http://127.0.0.1:$port/" make app`, then `make install`. Press "Scan now" once. Do not run `flare-engine sync --reset`. The scan finishes with no error about the feed.

For steps 8 to 10, use the same terminal, or set `eng` and `db` again as in step 1.

8. The database was upgraded and kept its marks: `sqlite3 -readonly "$db" "pragma user_version"` prints 6, and `sqlite3 -readonly "$db" "select count(*) from marks"` gives the number of step 1.
9. `"$eng" last | jq '{missing, stale, errors}'` shows no `kev`, `epss`, `severity` or `signals`.
10. Run the command of step 5 again into `~/flare-new-app.json`, and `diff ~/flare-old-app.json ~/flare-new-app.json`. Look at `feed_seq` first. When it is the same in both files, both scans used the same feed, and there is no difference: the split changed no finding. When it is not the same, a publish came between the two scans, and a changed record or signal can explain a difference. Tell the agent about any difference that you cannot explain from the feed.
11. Your other Mac: when it runs a Flare app, update that app too. Build it with the address of the feed that this Mac reads, as in step 7, and only after the pipeline of that feed has the split (steps 2 to 4). The new app reads only the three new shards, so an app that reads the feed of an old pipeline gets no KEV data until that pipeline has the split (R386). Then answer item 3 of "Open questions for the owner" in the plan `docs/superpowers/plans/2026-11-07-feed-hosting-phases-2-3.md` (also `docs/DECISIONS.md` section 4, item 11): when does the `signals` overlap end (`legacy_signals: false` in your configs)?

Tell the agent what looks wrong.

### Part B: Cloudflare R2 (phase 3)

State (2026-11-09): steps 1 to 7 are done, and steps 9 to 11 passed (seq 2: 48 files, none missing or wrong, 0 files with no `x-amz-meta-sha256`; the `curl` checks and the engine sync of step 11 gave the expected answers). The setup is for `feed.flarescan.dev` and the bucket `flare-feed`. The bucket gets the new feed of the second Mac, not the Docker feed of the other Mac (`docs/DECISIONS.md`, section 3, 2026-11-09), so part A does not come first. Step 8 is done on the second Mac. On that Mac, the Docker feed service publishes and uploads it since seq 3 (config folder `~/Library/Application Support/flare-pipeline/docker`, port 9787), so the `docker compose` commands of part B apply as written. Seq 1 and 2 were published and uploaded with `bin/flare-pipeline` before the import.

These steps need your Cloudflare account. Do them in this order. Two commits of the agents come between steps 14 and 15. Both are done (the second on 2026-11-12). The Wrangler commands are from the Cloudflare docs of 2026-11-07 (`developers.cloudflare.com/workers/wrangler/commands/r2/`). Run the `docker compose` and `make` commands in the repo folder, as in part A. `<port>` is `FLARE_FEED_PORT` of `.env` (9787 on your Mac; 8787 when `.env` does not set it).

1. **Decide first.** Choose the domain and the host name of the feed (`docs/DECISIONS.md` section 4, item 10). The domain must be a zone in the same Cloudflare account as the bucket.
   - **The feed is public from the first upload.** Step 4 links the bucket to `feed.<your domain>`. That address has no login and no access check. From the first upload (step 9), anyone who finds the address can download the feed. The address is not a secret.
   - The feed holds data of outside sources (OSV, NVD, KEV, EPSS and others). The licenses are decided (owner, 2026-11-07; `docs/DECISIONS.md` section 3): each publish writes `NOTICE.md` next to the manifest, with each source, its license, its credit line and the license of each shard, and the upload sends it (R420). Step 10 checks that the CDN serves it.
2. **Log in:** `npx wrangler login`, then `npx wrangler whoami`. Note the account ID that it prints.
3. **Bucket:** `npx wrangler r2 bucket create flare-feed`. An optional location hint (`--location <hint>`) works only when the bucket is first made.
4. **Custom domain:** in the dashboard, open the zone of your domain and copy its Zone ID from the Overview page. Then run `npx wrangler r2 bucket domain add flare-feed --domain feed.<your domain> --zone-id <zone id> --min-tls 1.2`. It asks you to confirm. `npx wrangler r2 bucket domain list flare-feed` shows the domain; its status goes from Initializing to Active within a few minutes.
5. **No r2.dev address:** `npx wrangler r2 bucket dev-url get flare-feed` says that the r2.dev URL is disabled. If it is enabled, run `npx wrangler r2 bucket dev-url disable flare-feed` (it asks you to confirm).
6. **Cache Rule** (dashboard, the zone of the domain, Caching, Cache Rules, Create rule): the field Hostname equals `feed.<your domain>`; Cache eligibility "Eligible for cache"; Edge TTL "Use cache-control header if present, use default Cloudflare caching behavior if not"; Browser TTL "Respect origin TTL". Without the Browser TTL setting, the zone's Browser Cache TTL (4 hours by default) replaces the `max-age=300` of the manifest, `changes.atom` and `NOTICE.md` (seen on 2026-11-09). Without this rule, the CDN does not cache `.json`, `.atom` and `.md` (it caches `.zst` by extension), so every manifest request reaches R2 (spec 5.14).
7. **Token** (dashboard, R2 object storage, API Tokens, Manage, Create Account API token): permission "Object Read & Write", for the bucket `flare-feed` only. Copy the Access Key ID and the Secret Access Key; the dashboard shows the secret only once. Write them into the credentials file:

   ```sh
   cd ~/Library/Application\ Support/flare-pipeline
   (umask 077; printf 'access_key_id=%s\nsecret_access_key=%s\n' '<id>' '<secret>' > r2.credentials)
   ls -l r2.credentials
   ```

   `ls` shows `-rw-------`. Keep the file out of the repo, and never paste its values into a chat with an agent.
8. **Config of the Docker service:** follow `deploy/docker/README.md`, "Upload to Cloudflare R2", "Turn the upload on". These are the main points:
   - Add the line `COMPOSE_FILE=docker-compose.yml:docker-compose.upload.yml` to `.env`.
   - Make a folder of its own outside the repo, for example `~/Library/Application Support/flare-pipeline/docker`, and copy `deploy/docker/pipeline.yaml` into it with the name `pipeline.yaml`. Keep no other file in that folder (the `pipeline` service can read it), and never use `~/Library/Application Support/flare-pipeline` itself (it holds `feed.key` and `r2.credentials`). In the copy, set the `upload` block: `enabled: true`, `account_id`, `bucket: flare-feed`, `public_url: https://feed.<your domain>/` and `credentials_file: /run/secrets/r2_credentials`.
   - Set `FLARE_PIPELINE_CONFIG_DIR` in `.env` to the full path of that folder. `.env` does not expand `~`. The older `FLARE_PIPELINE_CONFIG` (a file) is gone; the guard of `make docker-rebuild` refuses while it is set (R419).
   - Set `FLARE_R2_CREDENTIALS` in `.env` only when the credentials file is not at the path of step 7.
   - Do not add the block to `pipeline.local.yaml` (R389): `make feed` must not upload.

   Then run `make docker-rebuild`. The first run after the rebuild uploads the feed.
9. **The first upload:** `docker compose logs -f pipeline` shows the run. After `manifest seq=<n>` comes the line `upload files=<n> bytes=<b> deleted=0 duration=<t>`. The log then has the line `flare-hourly: run ended with exit code 0 (the run is complete); next run at <time>`. Exit code 2 means that a source failed; the feed was still published and uploaded. Exit code 5 means that the upload failed: read the `upload error:` line, and the hint line under it when there is one. Then check the bucket:

   ```sh
   docker compose exec pipeline flare-pipeline upload --check; echo "exit $?"
   ```

   It prints these lines and `exit 0`:

   ```text
   checked manifest seq=<n> files=<n> missing=0 wrong_bytes=0
   files with no x-amz-meta-sha256: <n>
   curl -sI https://feed.<your domain>/manifest.json
   curl -s -o /dev/null -w '%{http_code}\n' -H 'If-None-Match: <etag from the first call>' https://feed.<your domain>/manifest.json
   curl -sI https://feed.<your domain>/shards/mapping/snapshot-<seq>.jsonl.zst
   ```

   A missing file gives a `missing: <path>` line and a file with other bytes a `wrong bytes: <path>` line, both before the `checked` line, and then the exit code is 1. Tell the agent the number on the line `files with no x-amz-meta-sha256:`. 0 means that R2 keeps the metadata. When the number equals `files=`, R2 drops it, and the upload compares the ETag with the MD5 of the bytes instead (R390).
10. **Check with curl.** Run the three `curl` lines that step 9 printed. In the second line, put the `etag` value of the first answer, with its quotes, in place of `<etag from the first call>`.
    - The first line: `200`, `cache-control: public, max-age=300, stale-if-error=86400`, an `etag` and a `cf-cache-status` line.
    - The second line prints `304`.
    - The third line (a snapshot of the `mapping` shard, or of the first shard by name when the bucket has no `mapping` snapshot): `cache-control: public, max-age=31536000, immutable`, `content-type: application/zstd`, and no `content-encoding` line. Run it a second time: it shows `cf-cache-status: HIT`.
    - Then run `curl -sI https://feed.<your domain>/NOTICE.md` by hand (`upload --check` does not print it): `200`, `cache-control: public, max-age=300` and `content-type: text/markdown; charset=utf-8`. `curl -s https://feed.<your domain>/NOTICE.md | head -20` shows the title "Flare feed: data sources and licenses" and the license of each shard (R420).
11. **Engine check with a temporary data folder** (never the real engine database): `make engine`, then `bin/flare-engine sync --feed https://feed.<your domain>/ --data "$(mktemp -d)"`. `make engine` builds in the keys of `internal/feedtrust/trust.json`, so no `--pubkey` is needed. It prints `feed seq <n>: <k> shards updated`, where `<n>` is the seq of step 9, with no error.
12. **The hourly run uploads.** After the next run, `docker compose exec pipeline flare-pipeline runs --limit 1` shows the run as `published` (or `partial`, when a source failed), with `upload_files=<n> upload_bytes=<size, for example 1.2MB> upload_deleted=<n>` at the end of the line. Then `curl -s https://feed.<your domain>/manifest.json | jq -r .body | base64 -d | jq .seq` shows the new seq within 5 minutes.
13. **A failed upload:** set `bucket: flare-feed-wrong` in your config copy and run `make docker-rebuild`. The log of the run that starts may show a warning that the manifest of the bucket could not be read before the sources run. The run publishes, then shows an `upload error:` line, and the hint line under it when there is one. The log then has the line `flare-hourly: run ended with exit code 5 (the feed was published in the local folder, but the upload failed); next run at <time>`. `docker compose exec pipeline flare-pipeline runs --limit 1 --sources` shows `not_uploaded` and an `upload error:` line. `curl -s "http://127.0.0.1:<port>/manifest.json" | jq -r .body | base64 -d | jq .seq` shows the new seq: the local feed was published. The CDN still serves the seq of step 12. The failed run records no uploaded file, so the records of `flare-feed` stay as they were. Set the bucket back to `flare-feed` and run `make docker-rebuild`. That run finds its last manifest in `flare-feed` and uploads only what is missing: `upload files=` counts the files of the new seqs, not every file of the feed. `upload --check` (step 9) then exits 0.
14. **Cleanup after 48 hours:** at least 50 hours after the first upload, `docker compose exec pipeline flare-pipeline runs --limit 30` shows runs with `upload_deleted=` above 0, and `upload --check` still exits 0.
Between steps 14 and 15, the agents did two commits. Both are done:

- Done: the commit "Keep the tests off the feed URL of trust.json" (R418). The tests no longer read the `feed_url` of `trust.json`.
- Done (2026-11-12): the commit "Embed the feed URL of the CDN" (plan `docs/superpowers/plans/2026-11-07-feed-hosting-phases-2-3.md`, "Execution notes"). `feed_url` of `internal/feedtrust/trust.json` is `https://feed.flarescan.dev/`, and `make check` passes with the URL in place.

Since the embed commit, a build with no `FLARE_FEED_URL` and no `feed-url.local` reads the CDN, and so does `bin/flare-engine`. The embed commit fixed the lines that this made false: section 2.3 and section 4b, step 1 of this file, section 4d, steps 1, 10 and 11, `deploy/docker/README.md` section 7, and `README.md`.

A build that reads the local folder now needs `FLARE_FEED_URL=file:///Users/<you>/Library/Application%20Support/flare-pipeline/feed`. The script refuses a space in the URL (R339).

15. **Embed the address:** do this now. The embed commit is done.
    1. Remove `feed-url.local` from the repo folder of the main checkout. On 2026-11-12 it holds `http://127.0.0.1:9787/`, a local test address. That file wins over `trust.json`, so until you remove it, `make app` builds an app that reads that test address and not the CDN.
    2. Run `make app` with no `FLARE_FEED_URL`. The script prints `feed: https://feed.<your domain>/ (from trust.json)`.
    3. Run `make install` and press "Scan now". The Health tab says "Feed: feed.<your domain>". The change of address needs no reset, because it is the same feed with the same key.
    4. Another way, for an app that still reads `127.0.0.1:<port>`: set `moved_to: https://feed.<your domain>/` in your config copy and run `make docker-rebuild`. That app moves at its next scan. Keep `moved_to` set until no app reads the old address (`deploy/README.md`, "Rotate the key or move the feed").
16. **An older seq is not newer.** This needs the app of step 15, which reads the CDN. Press "Scan now" twice within 5 minutes after a publish. No scan fails with an error about the feed. When the CDN serves the manifest before the last one, the Health tab shows one error line: "The feed host served an older feed (seq X); Flare kept the data of seq Y." That scan is not a failure: the engine exits 2, and the app reads that output as normal (R348, R394). The things do not show "scan incomplete", and the light does not change for this line, as in section 4d, step 7.2. The next scan that gets the new manifest has no such line. A CDN may never serve an older manifest; then no line shows, and that is correct too. If a scan fails with "the feed has another key than the stored feed", tell the agent.
17. **Cost:** after a week, compare the R2 usage page (Class A and Class B operations, storage) with spec 5.14. Check the R2 prices of that day.

Tests could not settle these. Look at them during part B:

- Docker Desktop shows the mounted secret `/run/secrets/r2_credentials` to the container with mode 600. If it shows a wider mode, every run exits 1 with `upload: the credentials file may be read by other users`. The fix is in `deploy/docker/README.md`, "Upload to Cloudflare R2", step 1.
- A missing credentials file stops `docker compose up` and the one-off container of the guard (`make docker-rebuild` then stops with "could not look into the volume"). The agent checked only `docker compose config`, and `config --quiet` exits 0 when the file is missing. To check it, rename `r2.credentials` for a moment and run `make docker-rebuild`: it must stop before it makes new containers. Rename the file back and run `make docker-rebuild` again.
- Compose reads `COMPOSE_FILE` and a path with spaces without quotes from `.env`. `docker compose config | grep -E 'source:|file:'` reads the files and starts nothing. It must show the full path of the folder of your config copy and of `r2.credentials`.
- The number of files with no `x-amz-meta-sha256` that `upload --check` prints (step 9). Tell the agent.

Tell the agent what looks wrong.

## 4g. Agent dry run fixes, please verify

On 2026-11-08 an agent read your real data through the Flare MCP server, with the read tools only. It found false alarms, actions that nobody can do, and answers too big for an MCP client. The fixes are built (plan `docs/superpowers/plans/2026-11-08-agent-dry-run-fixes.md`, rulings R426 to R476). A second dry run on the same day, with the installed engine and a build of the new one on a copy of your engine database, found four more problems; their fixes are built too (plan `docs/superpowers/plans/2026-11-08-agent-dry-run-2-fixes.md`, rulings R477 to R491, steps 9 to 13). An agent built them with tests only. It did not run the pipeline, scan your Mac with the new engine or run the app. Do these steps **(owner)**.

1. **Pipeline.** Build the pipeline again (`make pipeline`, or `make docker-rebuild` for the Docker service) and let the launchd job or the service do its next run. That run converts every cvelist record again, once, because the converter version changed (R427). It takes longer than an hourly run and publishes one large delta, because many summaries now end at a word with `…` (R428). OSV and Node.js summaries change only when their records change (R429). The run must exit 0 (or 5 when only the upload failed).
2. **App.** Build the app (`scripts/build-app.sh`), install it (`make install`) and press "Scan now". The first scan reads every input and matches every component again, because the cache version changed (R433, R439, R470). It can take longer than usual. No thing that leaves at this first scan shows as done, also one that you fixed in the meantime (R471).
3. **Apps with no range.** VS Code (CVE-2020-0604 and the others), iTerm (CVE-2024-38395, CVE-2024-38396) and the OpenSSL flaws of Homebrew are no longer near the top with "remove the app". Each of these flaws shows "Flare cannot tell which versions of <name> have this flaw: check the advisory" and is in the list, not near the top, so VS Code and iTerm move to "later" (R450 to R452). Homebrew keeps its time word from its other flaws. This is the change to the tier table that you must approve (`docs/DECISIONS.md`, section 4, item 13).
4. **Zoom and Cursor.** The Zoom flaws that were fixed in 5.2.0 and earlier are gone, because `7.1.9 (88375)` now compares as `7.1.9` (R432). Cursor CVE-2025-54133 is no longer a certain flaw with no fix: it is not sure, with "check the advisory" (R430, R470).
5. **Runtimes.** Python 3.9 of the Command Line Tools has one action, "Update the Command Line Tools", with the effort "Update", not "Restart" (R454). The Go toolchains in `~/go/pkg/mod/golang.org/toolchain@...` show "Raise the Go toolchain line to <version>" (R455), as `runtime|gotoolchain|stdlib|1.25` and `1.26`. (R664 later changed this card; section 4v has its check.)
6. **Repos.** A repo with linked worktrees is one thing, and its worktrees are folders of its plan, not things of their own (R458). A worktree whose main repo folder is gone stays a thing of its own (R436). A project with no `.git` of its own in a folder under your home folder repo is a thing of its own, not a thing named after your home folder (R436). No thing of this change shows as done (R458, R471). A "Tomorrow" mark on the home folder repo thing or on a goroot toolchain thing moves to the new project or toolchain thing; a mark on a worktree thing does not move (R474). In the plan of a pnpm workspace, the packages that a member `package.json` lists are direct packages with a manifest line, and the note "Flare cannot tell whether package.json lists" is gone for them (R435, R459). Each row of the override snippet has a version range in its key, for example `"uuid@>=11.1.0 <11.1.1": "11.1.1"` (R460). An npm refresh step no longer says that a parent holds a package when an earlier update step moves that parent (R465).
7. **Not checked.** The `Cargo.lock` files of a `.cargo` folder inside a project and the `managed_components` entries are gone (R434). `gcr.io/distroless/static-debian12:nonroot` is checked as Debian 12, and `nginx:alpine` and `rust:latest` show "no exact version" (R437).
8. **Reasons.** Docker no longer says "Reachable from the internet" while it is in "later" (R462).
9. **MCP.** In Claude Code with the Flare MCP server (`README.md`, section 3), ask the agent to review the fixes of your Mac again. The agent must read `flare_updates` and `flare_actions` with no error about the size. Each answer must stay under 24,000 bytes of text, also with `limit: 100`; a page that the size cut makes shorter says so in `page_note`, and its `next_cursor` gives the rest (R479, R480). Only a page of one entry can go over, when that entry together with the part that is not a list (the update of `flare_update`) is bigger than that, as with a big plan folder (R490). Check the answers that the test could not size: `flare_repo_plan` of your biggest pnpm workspace, and `flare_findings` with 50 keys, which gives the findings that fit and the other keys in `not_given` (R481). If a client rejects an answer because of its output schema, tell the agent: the schema is loose on purpose (R476).

10. **MCP setup.** The second dry run found that `flare` was not in `claude mcp list`. If it is not there, add it as `README.md`, section 3, says. Then restart Claude Code, so that it reads the new engine of step 2 (the old engine has 11 tools, the new one 13).
11. **Not checked.** Ask the agent to call `flare_not_checked` with a reason that does not exist, for example `cargo_lock`. It must get an error that names the reasons of your scan, not an empty list (R477).
12. **Last affected version.** The flaws whose data names only the last version with the flaw, and no fixed version (on your Mac: harfbuzz, sqlite, dompurify, node-forge, deepmerge, extract-zip), no longer say "No fix exists: remove <name>". Each says "No fixed version of <name> is known: check the advisory", with the step "Versions up to <version> have this flaw" (R483, R484). The fix plan of a repo with dompurify has no step that removes it. When two of these flaws of one package have two different last versions, each has its own action (R489). These flaws keep their time word (R485), and no new notification comes (R486). A Homebrew formula whose record has no end at all (azure-cli) still says "No fix exists" (R487).
13. **Held packages.** In a repo update with a held npm package (glob or minimatch under a parent that holds them), the actions of `flare_update` and the actions of `flare_actions` with the same `update_id` are the same, with the same `finding_count` (R482). The dry run saw them differ in a scan of the old build.

Tell the agent what looks wrong.

## 4h. macOS 15 support, please verify

On 2026-11-09 the app was changed to build and run on macOS 15 with Swift 6.1 (`docs/DECISIONS.md`, section 3; rulings R492 to R494). An agent built it and ran the tests on macOS 15.5 with Xcode 16.4. It did not build the bundle, install the app or run it. Do these steps **(owner)**.

1. **Build on macOS 15.** On the macOS 15 Mac, run `make app`, then `make install`. Flare must open with no message that it needs a newer macOS.
2. **Menu bar icon.** The Flare icon shows in the menu bar, dim before the first scan and plain or with the orange dot after it.
3. **Popover.** Click the icon. The popover opens with the header, "Scan now" and the lists. Press "Scan now" and wait for the result. The things show, with the time of the last scan. If the popover says that it cannot read the output, tell the agent (R493).
4. **Start at login.** Open Settings (the gear), General. Turn on "Start at login", and look in System Settings, General, Login Items: Flare is there. Turn it off again if you do not want it.
5. **Notifications link.** In Settings, General, turn off Flare's notifications in System Settings first, then click the button next to the notification state. System Settings must open at Notifications, with Flare selected or in the list.
6. **A notification.** Turn the notifications on again. Wait for the daily summary, or a scan with a due thing. A Flare notification shows, and a click on it opens the popover.
7. **Build on macOS 26.** On the macOS 26 Mac, pull and run `make app`. It must build. Swift 6.2 can warn that the `@preconcurrency` attribute of `SystemNotifier.swift` has no effect. That warning does no harm (R492); an error does.

Tell the agent what looks wrong.

## 4i. Feed workflow handover, please verify

On 2026-11-09 the feed workflow was built (`.github/workflows/feed.yml`, `deploy/ci/`, spec `docs/superpowers/specs/2026-11-09-feed-pipeline-in-ci-design.md`, section 5.8). An agent tested `flare-export` with a test project and a test key only, and the scripts with a fake `aws`. It did not start the workflow, set a secret or touch a bucket. Do these steps **(owner)**. The commands are in `deploy/ci/README.md`.

1. **Set up.** Make the bucket `flare-state` and its token, write `state.credentials`, and set the four secrets (`deploy/ci/README.md`, sections 1 and 2). `gh secret list` shows four names.
2. **The handover run.** After a Docker run reports fewer NVD lookups than 1,000, stop the Docker service with `make docker-stop` once a run has ended. Run `flare-export` into a new empty folder, then `deploy/ci/state.sh put <folder>` (section 3 of the README). Both end with exit code 0, and the folder holds `pipeline.db`, `feed/manifest.json` and `cache/`.
3. **The first run by hand.** Start `gh workflow run feed` (or the Actions tab) with `new_store` off. The run must pass every step: the tests, the restore, the pipeline, the save after the publish, the upload, "Check the bucket" and the last save of the state. Its summary shows the lines of the sources and `manifest seq=` with the next seq after the last Docker publish. `feed.flarescan.dev/manifest.json` shows that seq (look at it in a browser or with `curl`; agents never do this).
4. **The time.** Read the time of the restore and of the two saves in the run log. The rules: each save stays well under its limit of 10 minutes, and the steps before the run step (the tests, the build and the restore) stay well under 20 minutes (`deploy/ci/README.md`, section 3, step 7). Read the Actions minutes of the run, and check that 60 runs of that length stay under 2,000 minutes (README, section 4).
5. **Check the key.** After the run of step 3, sync an engine or the app. There must be no key error.
6. **A failed upload keeps the state.** Make a branch of your own, and in `deploy/ci/pipeline.yaml` on it set `bucket: flare-feed-wrong`. Start it with `gh workflow run feed --ref <branch>` (a workflow file that exists only on a branch is started with `--ref`). The run reads the seq of that bucket before it uses a seq. One of two things happens, and both are correct. (a) R2 answers that no manifest is there: the run publishes in its local folder, the state is saved, the upload step fails with exit code 5, the state is saved again, and the job fails with GitHub's email. The object list of `flare-state` in the R2 dashboard holds two more archives than before, and `current` names the newer one. The published seq is in the saved state but not in the bucket; the next good run uploads what is missing (`deploy/ci/README.md`, section 5, "The upload ended with exit code 5"). (b) R2 answers with an error: the run ends with exit code 1 and `the bucket could not be read`, publishes nothing and uses no seq, the last save runs, and the job fails with GitHub's email. Tell the agent which of the two you saw. Either way, the public feed is unchanged. Do not merge the branch; delete it after.
7. **A wrong state bucket.** On a branch like that, set `FLARE_STATE_BUCKET: flare-state-wrong` in the env of the "Restore the state" step of `feed.yml`. The step fails before the run (`state.sh get` exits 1, "cannot read the bucket"), GitHub sends the email, and nothing in `flare-state` changes. Do not merge the branch; delete it after.
8. **Then Task 5.** When steps 2 to 5 pass, tell the agent to prepare the commit with the `schedule`. After you commit it, the Docker service stays stopped. No writer runs between the hand run and that commit, and the feed expires 48 hours after its last publish: commit within about 36 hours, or start one hand run every 12 hours until then.
9. **The fallback once (optional, last).** Only if you want to prove it. Disable the workflow and follow `deploy/ci/README.md` section 6 (restore the state with `state.sh get`, remove the volume, `flare-import`, `make docker-start`). The feed must continue at the next seq and the apps must still sync. The cost: Docker is the writer until the next handover, and the handover steps run again to go back to CI.

Tell the agent what looks wrong.

## 4j. Claude Desktop button, Claude Code scope and ChatGPT desktop, please verify

On 2026-11-09 the owner decided that the app connects Claude Desktop with one button, that the Claude Code line works in every project, and that ChatGPT desktop is supported (`docs/DECISIONS.md` section 3). An agent tested the model with fakes only. It opened nothing in Claude Desktop or ChatGPT. Do these steps **(owner)** with the installed app, after `make app` and `make install`.

1. **The button.** Open Settings, Agent access. Click "Connect to Claude Desktop". Claude Desktop opens with its own install dialog for Flare. Install it, then check that Claude Desktop lists Flare under Settings, Extensions (remove an old `flare` entry in `claude_desktop_config.json` first, or you get two servers).
2. **The button when it cannot work.** Quit Claude Desktop and move it out of Applications for a minute: the button is off and says "Claude Desktop is not installed." Put it back and open the tab again: the button is on.
3. **Claude Code.** First remove the older entry of this repo folder, which was added without a scope and would win over the new one there: `claude mcp remove flare --scope local` in the repo folder. Then run the line from the tab (it has `--scope user`) in one folder, then run `claude mcp list` in a different folder. Flare shows in both.
4. **ChatGPT desktop.** The Codex block is named "Codex and ChatGPT desktop". Add it to `~/.codex/config.toml`, or follow the line under the block (Settings, MCP servers, Add server, STDIO, the engine path, argument `mcp`). Restart ChatGPT. Turn agent access on, and ask ChatGPT what Flare says to fix first. If the ChatGPT app has no such menu in your version, tell the agent.

Tell the agent what looks wrong.

## 4k. Kernel headers of an image, please verify

On 2026-11-09 the owner decided that Flare skips the kernel header packages of an image (`docs/DECISIONS.md` section 3, ruling R517). An agent tested it with fake image files only. Do these steps **(owner)** with Docker running, after `make app` and `make install`.

1. **The false findings are gone.** Scan, then look at the images `golang:1.26` and `golang:1.25`. They no longer show 325 findings on `linux`.
2. **The list.** Open the "not checked" list. Each of these images has one line with the reason "Kernel headers: a container uses the host's kernel", and the package names (`linux-libc-dev`) in its name.
3. **Other findings stay.** The other packages of those images (for example `openssl`) still show their findings.

Tell the agent what looks wrong.

## 4l. App guidance, please verify

On 2026-11-09 the owner decided that the signed feed carries the update steps, a description and links of each known app (`docs/DECISIONS.md` section 3). An agent tested it with fakes and the test feed only. It ran no live feed. Do these steps **(owner)**. Rulings R503 to R516 are in `docs/superpowers/rulings.md`.

1. **The test feed, with no live feed.** Make a temp folder `<tmp>` and `mkdir -p <tmp>/home`, and give every path below as an absolute path, as `scripts/app-fixture.sh` does. `--data` in `<tmp>` keeps the scan off `~/Library/Application Support/Flare/`, and `--feed` with `--pubkey` keep it off the real feed. Run `make engine`, then `go run ./scripts/build-test-feed <tmp>/feed`, then `bin/flare-engine scan --format json --areas mac --data <tmp>/data --feed <tmp>/feed --pubkey <repo>/testdata/golden/feed/test.key.pub --root <repo>/testdata/golden/layer1/mac-apps/input/root --home <tmp>/home`. The Google Chrome thing has the steps of the test entry, its description and both links. Run it again with the root of `mac-firefox-channels`: Firefox, which the test file does not name, has the three default steps.
2. **The first publish.** The Docker service must be rebuilt first (`make docker-rebuild`; see `deploy/docker/README.md`), or an older pipeline either keeps publishing the stored `apps` rows unchanged or, on a store without them, publishes a manifest without the shard. The feed then loses the app steps with no warning (the shard is too small for the drop check), and engines fall back to the general steps. After the commits reach the writer of the feed (the CI workflow or `make docker-rebuild`), the run summary has the source `apps` with 13 puts (the 11 apps and the two defaults), and `flare-pipeline runs --sources` shows it.
3. **The app.** Build and install the app (`make app`, `make install`), so that its engine reads the new shard. After a scan, the detail view of Chrome and of Arc shows numbered steps and the description under the name; Chrome also shows "Release notes" (Arc has no release notes link). The link opens in the default browser. An app that Homebrew installed shows the `brew upgrade --cask` command as the last way; an app with an update that waits shows only the relaunch step.
4. **The agent.** `flare_updates` gives the description of the app updates; `flare_update` on Chrome gives the steps, the description and both links; `flare_actions` gives the steps.
5. **A change with no new build.** Change one step of the Chrome entry in `mapping/apps.yaml`, run `go test ./internal/appguide/`, commit and push. After the next publish and one scan, the app shows the new step; the app was not built again. Then undo the change the same way.
6. **An older feed.** Nothing to do: Task 5 and Task 6 test it. Tell the agent if an app update ever shows no steps.
7. **The entries that nobody verified.** The comments in `mapping/apps.yaml` mark the steps of these entries UNVERIFIED: Firefox, Zen, Zoom and iTerm2 (their help pages did not load, or the app is not on the Mac that wrote the file). For each app that you have, open its menu and check that the steps name the real menu item. Tell the agent each step that is wrong.
8. **The Arc menu item.** Open Arc, open the Arc menu and read the name of the update item. The entry says "Check for Updates". The nib of the app may say "Check for Updates..." with an ellipsis (three dots). Tell the agent which one you see, and it changes the entry.

Tell the agent what looks wrong.

## 4m. Next up card steps, please verify

On 2026-11-10 the owner asked for "Previous" and "Next" links in the Next up card, to step through the most urgent things. An agent tested the stepping rule and drew the card with fakes. It did not open the installed app. Do these steps **(owner)** after `make app` and `make install`, with at least 3 Urgent things. The popover redesign (section 4o) changed this card: "How to fix" is now "View finding", the card steps through the things of its own tab (R543), and "Then" shows the next 3 things. Section 4o checks the new card; read the steps below with these words.

1. **The links.** Open the popover. The card shows the most urgent thing, and under "View finding" the words "Previous", "1 of N" and "Next". "Previous" is grey.
2. **Stepping.** Click "Next". The card shows the second thing, and "Then" shows the 3 things after it. Press the right and left arrow keys: the card steps the same way. At the last thing "Next" is grey and does nothing (no wrap-around).
3. **View finding.** On the second thing, click "View finding". The detail view is the one of the second thing.
4. **Keep the place only if you moved.** Step to the second thing, close the popover and open it again: the card still shows the second thing. Click "Scan now" and wait: the card keeps that thing while it is in the new list, and shows the first thing when it is not. With the card on the first thing, a new more urgent thing after a scan shows at once.
5. **One thing.** With only one thing in the tab, the card has no links.
6. **No Urgent thing.** With no Urgent thing and one High thing, the Urgent tab is empty and the High tab shows its card with no step buttons.

Tell the agent what looks wrong.

## 4n. Feed noise filters, please verify

On 2026-11-09 and 2026-11-10 the owner decided that the feed carries no data that a person cannot act on, and approved the design (`docs/DECISIONS.md` section 3). An agent tested it with golden cases, the sample and the test feed only. It ran no live feed and did not touch Docker. The sizes it measured are in `docs/superpowers/reports/2026-11-10-feed-noise-filters-sizes.md`; rulings R519 to R530 are in `docs/superpowers/rulings.md`. Do these steps **(owner)**, in this order. The order matters: an engine built before this change reads a compact malicious record with an empty title and no link (R529), and keeps that until the record changes or you run `flare-engine sync --reset`.

1. **Note the shard sizes now,** with the port of your `.env` (`FLARE_FEED_PORT`, 8787 by default): `curl -s http://127.0.0.1:8787/manifest.json | python3 -c 'import sys,json,base64; m=json.loads(base64.b64decode(json.load(sys.stdin)["body"])); [print(k, v["snapshot"]["size"]) for k,v in sorted(m["shards"].items())]'`.
2. **Rebuild and install the app first** on each Mac that runs Flare on this feed (`make app`, `make install`): its engine must know the new shards and the compact form. A Mac rebuilt after the first filtered publish runs `flare-engine sync --reset` once, because its older engine stored the compact records without the flag (R529). Until the first filtered publish, the health view may list `epss-debian` and the other new shards as missing; that is expected (R525).
3. **Rebuild the Docker service:** `make docker-rebuild`. The next run converts every OSV record again (it downloads each `all.zip`, R519), so it is long and its delta is large, and the drop check refuses it (exit code 4; `docker compose logs pipeline` shows "refused: shard ... has N records") on the Debian shards and on `epss` and `severity`.
4. **Run once:** `docker compose exec pipeline flare-pipeline run --accept-drops`. It is a run, not an upload: the publish check refuses before it writes. Exit code 3 means the hourly run holds the lock: run it again after that run ends. The run summary shows the publish and the upload.
5. **Run the command of step 1 again.** `debian-*`, `npm`, `pypi`, `epss` and `severity` have fewer `records`, and the four new shards (`epss-debian`, `severity-debian`, `epss-alpine`, `severity-alpine`) are listed. Compare with the report. A shard whose snapshot is older keeps it and gets one large delta, so its `snapshot` size drops only at its next snapshot: when its deltas are more than half the snapshot, or after 7 days (`needSnapshot` in `internal/publish/publish.go`). Seq 33 of 2026-11-10 wrote new snapshots for `npm` and the distro signal shards; `debian-12` to `debian-14` and `epss` kept the snapshot of seq 1.
6. **Scan.** `golang:1.26` and `golang:1.25` show no kernel findings and no Debian `unimportant` glibc findings; their real `glibc` and `openssl` findings stay. An image with `linux-perf` or `bpftool` has one "not checked" line with the reason "Kernel and firmware packages...".
7. **The progress of the day** does not count the things that left in step 6 as done (R521).
8. **A malicious package.** If an npm package of a code folder is malicious, its finding still has its title and the osv.dev link (`flare_finding` shows `summary` and `proof`). If the title is empty or the link is gone, the engine stored the record before step 2 (R529): run `flare-engine sync --reset` with the new engine, then scan again.
9. **The harness.** Layer 2 (`debian:11.0`, `alpine:3.12.0`) now shows new "missed" differences for the filtered CVEs (kernel, firmware, `unimportant` and `0-r0`). They are expected, because Flare hides only on evidence; review them by hand once, and tell the agent if one is not a filtered CVE.
10. **Only after this,** do the CI handover (section 4i).

Tell the agent what looks wrong.

## 4o. Popover redesign, please verify

On 2026-11-10 the owner approved the redesign of the popover (`docs/superpowers/specs/2026-11-10-popover-redesign-design.md`) and an agent built it (plan `docs/superpowers/plans/2026-11-10-popover-redesign.md`, rulings R534 to R552). The agent tested it with fakes, a test engine database and drawn views (`docs/design/ui/renders/app-redesign-*.png`). It did not open the installed app. The words changed too: "How to fix" is "View finding", "Today", "This week" and "Later" are "Urgent", "High" and "Low", and the VoiceOver label of the menu bar icon is "Flare, N urgent things" (it was "Flare, N things today"; section 4c, step 31 has the old words). Do these steps **(owner)** after `make app` and `make install`, with some Urgent, High and Low things, and with a Mac that has Docker, VS Code or Cursor, Homebrew and a code folder if you can. Since 2026-11-12, a sign in the steps below is its words only, in the color of the reason, with no glyph (section 4z).

1. **The first scan is slow.** The engine cache version went from 24 to 25 (R541), so the first scan after the update reads every input again and records no done things. The progress line shows no done things after it. That is expected.
2. **The tabs.** Open the popover. The tabs "Urgent", "High" and "Low" show their counts. A small red dot shows next to "Urgent" while it has things. The popover opens on the most urgent tab with things.
3. **The tab rule.** Choose "High", then click "Scan now". The popover stays on "High". When a scan finds a new Urgent thing, the popover goes to the most urgent tab with things (R542; the design said "that tab", and the rule shows the most urgent tab with things). Choose "High" and fix or ignore every High thing: the tab stays and shows "No updates in High." with a link to the next tab.
4. **The card.** The card shows "Do this first", the icon, the name, the sign with its words, the effort, the steps and a command with "Copy". A repo shows its plan steps and its first commands. An advisory card ("Check the advisory") has no step lines and shows no vulnerability ID. "View finding" opens the detail view. Check that no step line shows an ID or a link.
5. **Previous and Next.** Each tab steps through its own things. The links stop at the first and the last thing. The arrow keys step the same way. "1 of N" shows the place.
6. **Then.** "Then" shows the next 3 things, each with its icon, name, sign and short effort. "N more after these ›" and "See the whole list ›" open the whole list. With nothing after the card, "Then" is not shown.
7. **The whole list.** It has groups by sign with the sign, the reason words and a count. The group of not sure things is titled "Not sure". Each row has the icon, the name, the action, the short effort and a chevron. The thing on the card has a thin accent bar. Click a row: the card moves to that thing. The back arrow returns to the main view.
8. **Ignore.** Click "Ignore" on the card. The thing leaves at once, and a note "<name> ignored" with "Undo" shows for 5 seconds. Click "Undo" within 5 seconds: the thing is back. Do it again and wait: the note goes. Scan: the thing stays out. Run `/Applications/Flare.app/Contents/MacOS/flare-engine last` and check that the thing is in `ignored` and not in `things`.
9. **Ignore during a scan.** Click "Scan now" (the arrow next to the gear), and while the ring shows, ignore a thing. The note shows. When the scan ends, the thing is still out, and after one more scan `/Applications/Flare.app/Contents/MacOS/flare-engine last` lists it in `ignored`.
10. **Ignore during a scan that finds a new flaw.** Press Ignore on a thing while a scan runs, when that scan finds a new flaw in the same thing (this needs a feed change that reaches the thing; if you cannot make one, skip this step). When the scan ends, the thing shows again and the ignore is dropped, with no note (R547). Tell the agent if the thing stays hidden.
11. **Show again.** Open the whole list. At its end, "Ignored" lists the thing with "Show again" (and "by your agent" when your agent marked it). Click "Show again": the thing comes back after a short scan.
12. **Ignore holds.** Ignore a thing, then run a new scan: it stays out. A new version of the app or package with the same flaw stays ignored. A new flaw in the thing, a new package or a new lock file with the same flaw brings it back (R535).
13. **One icon for each kind.** Check the icon of an app (its own icon), macOS, Safari, a Docker image (the Docker icon), a VS Code or Cursor extension (the icon of its editor), a Homebrew formula and a runtime (the terminal glyph), and a repo (the folder glyph). Check that no row shows a severity square.
14. **The empty tab.** On an empty tab the block shows the sentence, "A new update shows here after a scan finds it.", a link to the next tab and "Ignored · N ›" when something is ignored. The link opens one list of every ignored thing. When nothing is left anywhere and you have ignored things, the view says "Nothing to fix" and shows "Ignored · N ›".
15. **The progress line.** On "Urgent" the line says "N of M fixed" and "· K ignored" when you ignored something today. It shows only on "Urgent".
16. **VoiceOver.** With VoiceOver on, move to the menu bar icon. It reads "Flare, N urgent things" ("Flare, 1 urgent thing"), where N counts the Urgent things shown.
17. **Words.** The app has no "Tomorrow" button. "Skip this version" is not there either. The engine still has "Tomorrow" (`flare-engine tomorrow`).
18. **Ignore after an agent scan changed the thing** (R538, `--seen`). This needs agent access. Open the popover on a repo thing. In your agent, add a vulnerable dependency to that repo's lock file and ask the agent to run `flare_scan`. Do not let the app scan in between. Then press "Ignore" on the repo in the popover, which still shows the old flaws. The note says "<name> changed since you looked. Flare did not ignore it." with no Undo, and the repo stays. After the next scan, the repo shows with the new flaw. Tell the agent if the repo was ignored.

The engine texts say "today" in a place or two (the banner of a scan, the MCP `when` words): `docs/DECISIONS.md` section 4, item 19, lists them, and no text changed.

Tell the agent what looks wrong.

## 4p. Docker images group, please verify

On 2026-11-10 the owner approved the design of the Docker images group (`docs/superpowers/specs/2026-11-10-docker-group-design.md`, section 6, points 1 to 9) and an agent built it (plan `docs/superpowers/plans/2026-11-10-docker-group.md`, Tasks 1 to 11, rulings R553 to R577 and R579 to R583). The agent tested it with fake Docker answers, temporary Dockerfiles and Compose files, a test engine database and drawn views (the render tests write them to the temporary folder; no Docker render is committed). It never talked to the Docker of a Mac and did not open the installed app. Do these steps **(owner)** after `make app` and `make install` (both build from `main`, which holds the redesign and the Docker group), with Docker running, at least one repo with a Dockerfile in a chosen code folder, and a few images and containers on the Mac. The rulings that change a rule that you approved are in `docs/DECISIONS.md` section 4, item 20.

1. **The first scan is slow.** The engine cache version went from 25 to 26 (R471), so the first scan after the update reads every input again and records no done things. The progress line shows no done things after it. The output `schema` is 4, so an app that is older than this build shows "needs update". That is expected. An image that an earlier build of the group showed as unused can count as used now (step 11), and its exploited flaw can then alert once.
2. **One row.** With Docker running, the list has one row "Docker images", with its summary line (for example the number of Dockerfiles, containers and unused images) and its sign. When no count applies (a group of only "No fix yet" or other images), the second line of the row in the whole list is the title of the main entry. The row sits in the tab of its most urgent entry. The tab count and the menu bar count count the group once.
3. **The card.** When the group is the first thing of a tab, its card shows the summary line, the commands and then the steps of its main entry. "View finding" opens the group view. The card has no "Ignore" button (R571).
4. **The group view and its order.** The sections come in this order (R569): "Dockerfiles" (each repo by name, each `FROM` line by Dockerfile and ref, and the build stages after the shipped lines), "Containers", "Built on this Mac", "No fix yet", "Other images", "Unused images", then "Flare cannot check these". A section with no entry is not shown.
5. **A `FROM` line.** A `FROM` line whose image has a fix in a newer build shows "Pull <ref> again and rebuild" (short word "Pull") with the build command (`docker compose -f '<file>' build --pull '<service>'`, in the folder of the Compose file) when a Compose service builds that Dockerfile, else the step "Rebuild the image ... with docker build --pull" and no command (R562). A `FROM` line of a release that is at its end of life shows the rebuild on a newer tag. Check that no command names a folder that did not build the image.
6. **A build stage.** A stage that no later stage copies from, in a Dockerfile with more than one stage, shows "Build stage, not shipped" in its repo after the shipped lines, and is never urgent. A test or build stage whose role Flare cannot prove shows as shipped (R559).
7. **A running container.** A running container shows `docker pull <image>` and, for a Compose project whose folder exists, `docker compose -p '<project>' -f '<file>' up -d` with "In <folder>". Copy gives the whole `cd '<folder>' && <command>` line. A container that was not started by Compose shows the step "Stop <name> and start it again from the new image." (R562, R583).
8. **A stopped container.** Stop a container that uses an image with findings (do not remove it). The next scan keeps the entry; a stopped container counts as use, so its image is not "Unused" (R556).
9. **A built image and its repo.** An image that you built with Compose, from a repo in a chosen folder, shows under that repo's line "Built on this Mac" with the rebuild command. An image that you built with `docker build` and that has no Compose file and no source label shows under "Built on this Mac" with no repo and the step "Rebuild <ref> with docker build --pull --no-cache in the folder that builds it." (R561, R751). The rebuild command of a built image is `docker compose -f '<file>' build --pull --no-cache '<service>'` (R751). No built image shows `docker pull`.
10. **"No fix yet".** A flaw that has no fix in the image appears once for each package (for example one entry for `libc6`) with the images that hold it, never urgent and with no command. Check that it shows with a "Fix" sign (an owner question, item 20).
11. **"Unused images".** Pull an image that nothing uses (no container in any state, no Compose `image:` line, no shipped `FROM` line) and that has findings (an unused image with no findings is not listed, R565). You need at least one chosen code folder, and the scan must read each chosen code folder in full, else Flare cannot prove the image unused and shows it as used (R556, R573, R574). A chosen folder that is gone or cannot be read, a `FROM` reference with a variable (`FROM node:${V}`), and a file with a Dockerfile or Compose name in a folder that the walk skips (`build`, `vendor`, `node_modules`, `testdata` and the others; for example a package in `node_modules` that ships a Dockerfile) each keep every image used. If no image shows as unused, check these first, and tell the agent which one it was. The next scan lists it in "Unused images" with the reason "Not used on this Mac", the command `docker rmi <refs>` and the note "If you still need one, pull a new copy: docker pull <ref>". It is not in the Urgent tab, and the detail view shows no "Used in real attacks" pill (R563).
12. **A `FROM` image that is not pulled.** A `FROM` line whose image is not on this Mac shows under "Flare cannot check these" with `docker pull <ref>` (R565), once, also when two stages of the Dockerfile start from it. Pull it, scan again: the line leaves that list and its image is checked.
13. **Copy.** Every command has a "Copy" button. Paste each kind (a `docker pull`, a `docker rmi`, a Compose command with its folder) into a terminal editor (do not run them) and check the text and the folder.
14. **Ignore on one entry.** Open an entry of the group view and press "Ignore". The entry leaves at once, the note "<name> ignored" shows with "Undo", and the other entries stay (R577). Scan: it stays out. Check that `/Applications/Flare.app/Contents/MacOS/flare-engine last` lists it in `ignored` with the kind `docker_entry`. In the whole list, "Show again" brings it back. Ignore a `FROM` line entry, then change that `FROM` line to a new tag (or pull the same tag again, so it gets a new digest) and scan: that entry stays ignored (R553, R567). Only a `FROM` entry keeps its ID across tags: a container, Compose, built or image entry has the full image ref in its ID, so a new tag that nothing uses goes to "Unused images", a new entry, and its flaw shows again. This is by design. For an image that has both fixed and no-fix packages, ignoring its pull entry hides only the flaws of that entry; the "No fix yet" entry stays.
15. **No notification for an unused image.** This needs the conditions of step 11: else the image counts as used and can alert. An unused image with an exploited flaw (KEV) and a fix gives no notification and no summary item (R558). Start a container from that image: the next recording scan can alert once. Tell the agent if the unused image alerted.
16. **Docker Desktop quit.** Quit Docker Desktop, then click "Scan now". The group stays with the container, pull and unused entries and shows the line "Docker is not running". The containers show the state of the last scan in the past ("api was running"), and the summary line counts them with no state ("2 containers"). The `FROM` tag entries come from the Dockerfiles and stay. Nothing counts as done and no entry is lost. Start Docker again and scan: no done row and no new notification comes for what you had.
17. **A repo with only Dockerfiles.** A repo that had only Dockerfile findings no longer has its own row (R566). A repo with code findings keeps its row without the Dockerfile parts. The ignores of old image things and of a repo's Dockerfile findings show again once (R566, R567).
18. **Words.** Check the words and say which you want changed (they are the owner questions of item 20): "Not used on this Mac", "Used only to build", "Build only", "Unused", "Pull", "Remove", the "Fix" sign next to "No fix yet", the title of the group card, and that the Then row shows no count.
19. **The agent agrees with the app.** In your agent, call `flare_updates` (the Docker images appear as one update of kind `docker`, with its entry count and summary), `flare_update` with `docker` (the entries, 5 at a time, each with its section, its commands with the folder to run them in, and its 3 most urgent findings) and `flare_actions`. The entries, their order and their commands match the group view. `flare_update` with an entry ID gives that entry with its findings.
20. **A malicious package in a build stage** (owner question). Flare caps a malicious package in a build-only image at the list tier and sends no alert; a malicious package in a used image still alerts (R558). Tell the agent if a build stage should alert.

Tell the agent what looks wrong.

## 4q. Scans that follow events, please verify

On 2026-11-10 the owner approved the design of the scans that follow events (`docs/superpowers/specs/2026-11-10-event-scans-design.md`) and an agent built it (plan `docs/superpowers/plans/2026-11-11-event-scans.md`, Tasks 1 to 9, rulings R584 to R602). The agent tested it with a fake engine, fake event sources, a test feed, test socket servers for Docker and one real FSEvents stream on a temporary folder. It never talked to the Docker of a Mac, never read the owner's engine database and did not open the installed app. Do these steps **(owner)** after `make app` and `make install`, with Docker running and at least one chosen code folder. The rulings that change a rule that you approved are in `docs/DECISIONS.md` section 4, item 21. The Health tab shows "Reason: <words>" for the last scan (changed by R742, 2026-11-18: the row "Why the last scan ran" gives the words, with a capital first letter, for example "An app changed"); wait about a minute after each action, because a burst of events waits for 60 seconds of quiet.

1. **An app is installed or updated.** Install or update an app in `/Applications`. One scan starts about a minute later, and the Health tab says "Reason: an app changed" (R588, R592; changed by R742, 2026-11-18: the row "Why the last scan ran" says "An app changed").
2. **Using an app starts no scan.** Open an app, use it and quit it, with no update. No scan starts (macOS writes only metadata on the bundle, R588). If a scan starts, tell the agent which app.
3. **Finder in `/Applications`.** Open `/Applications` in Finder, so that it writes `.DS_Store`, and change the view. Tell the agent whether a scan starts (the review of Task 6 expects one "an app changed" scan; R588 keeps it until you say).
4. **Homebrew.** `brew upgrade` of one formula gives one scan (the Cellar changes).
5. **A clone.** `git clone` of a repo into a chosen code folder gives one scan that lists the lock files of the repo.
6. **A burst.** `npm install` in a project of a chosen folder gives one scan, not many (R590). A change of `README.md` gives none. A change of a source file (`.go`, `.js`) gives none (R587). Run the test suite of a project with coverage (for example Vitest or nyc, which remove `coverage/` or `.nyc_output` on each run) twice: no scan starts (R588 as narrowed by the final review). Delete a project folder that holds a lock file: one scan starts.
7. **The home folder.** With the home folder as a chosen folder, work in `~/Library` or `~/.Trash` (open an app, empty the Trash): no scan starts (R586, R596).
8. **Docker.** With Docker running, each of `docker pull <image>`, `docker build -t <name> .`, `docker run` (a new container), `docker rm` and `docker rmi` gives one scan with the reason "Docker". `docker start` and `docker stop` of a container give none (R589; owner question in item 21).
9. **A scan does not start the next one.** Press "Scan now" while a Docker image is on the Mac, and watch with `/Applications/Flare.app/Contents/MacOS/flare-engine docker-events` in a terminal (it prints a `ready` line, then one line for each event) while the scan runs: no line comes during the scan. The scan exports images with the Docker call that gives the event `save`, which the engine leaves out. With Docker Desktop's containerd image store, tell the agent if a `create` or `load` line comes while a scan runs, because scans could then follow each other.
10. **Docker Desktop.** Quit Docker Desktop: no scan. Start it: one scan, with the reason "Docker" (R597). At the start of Flare with Docker running, no extra Docker scan comes after the launch scan.
11. **New feed data.** After a new feed publish (twice a day), a scan with the reason "new feed data" comes within 30 minutes (R595). A feed with the same seq starts none. While the last scan failed (the popover footer shows its error), a new feed starts no scan of its own: the retry 30 minutes after the failure comes with the reason "daily" (R593, R595 as narrowed by the final review).
12. **The switch.** In Settings, General, turn off "Scan when something changes". The line says "Flare scans once a day and when you press Scan now." Install an app update or `docker pull` something: no scan starts. "Scan now" still works. In Activity Monitor, `flare-engine docker-events` is gone while the switch is off. Turn it on again: the line says "Flare scans when the feed has new data, or when an app, a repo or Docker changes." and the process comes back.
13. **Sleep and wake.** After a night of sleep, one scan comes at wake when a day has passed, about a minute after the Mac wakes (R593). Tell the agent if two scans come at wake (the feed check and the moved daily scan can overlap, item 21).
14. **A quiet day.** On a day with no change, the header time is muted and never turns warm (R594). It can say "Checked 20 hours ago" (owner question in item 21).
15. **The cost.** Activity Monitor shows `flare-engine docker-events` only while Flare runs, and Flare uses no CPU while nothing changes. After you quit Flare, the process is gone.
16. **The Health words.** The Health tab shows "Reason: ..." with the words of the last scan (R592; changed by R742, 2026-11-18: the row "Why the last scan ran" shows the words, and with no reason the row does not show). To see that a scan from a terminal shows no reason: quit Flare, run `/Applications/Flare.app/Contents/MacOS/flare-engine scan`, open Flare and look at the Health tab before the launch scan ends (the app reads the saved scan only at launch).
17. **The engine commands.** In a terminal, `/Applications/Flare.app/Contents/MacOS/flare-engine feed-check` exits 0 (new data) or 8 (not newer; check with `echo $?`); `/Applications/Flare.app/Contents/MacOS/flare-engine watchlist --format json` prints the folders and names that the app watches. No folder in `app_folders`, `code_folders` or `exclude` lies outside the chosen code folders and the app and Homebrew folders; `data_folder` is the one exception (the engine data folder, which is never watched). Read the list.

Tell the agent what looks wrong.

## 4r. Agent dry run 3 fixes, please verify

On 2026-11-11 an agent fixed real repos with the Flare MCP tools (the third dry run), and the owner asked to fix Flare from its report. An agent built the fixes (plan `docs/superpowers/plans/2026-11-11-agent-dry-run-3-fixes.md`, rulings R603 to R622) and tested them with test lock files, a test feed and a probe of pnpm in a scratch folder. It never read or wrote the owner's engine database for the build. Do these steps **(owner)** after `make app` and `make install`. The rulings that change a rule that you approved are in `docs/DECISIONS.md` section 4, item 22. The engine cache version is 28, so the first scan after the update reads every input again.

1. **A dry run again.** Ask an agent (Claude Code with the `flare` MCP server) to fix the urgent updates of one npm repo and one pnpm repo, with only the MCP tools, and to commit nothing. A `flare_scan` from Claude Code says `complete: false` with "Chrome: operation not permitted": Claude Code has no access to Chrome's folder, which is macOS privacy, not a Flare error. The scan of the Flare app is complete.
2. **Two majors** (R608). In a repo with a package whose flaws have a fix in its own major and in a new major, `flare_repo_plan` lists the package in the update or refresh step (with a command) and in the major step. Each step and package has a `tier`.
3. **The fix target** (R614). When a fixed version of a package has a later flaw of its own in the feed, the plan names the higher version, and the action has a step "<name> X fixes this flaw, but X has <ID>; ...". `flare_finding` gives `lowest`. A target is never a version that a malicious record names, and when the walk cannot clear a version it stays at the lowest fix and says "Flare did not move to <V>, which has <IDs>.".
4. **pnpm commands** (R616). In a pnpm repo, a refresh step with names that are direct in the repo and names that are not gives two `pnpm update` commands. Run them: each named indirect package moves inside its parent's range.
5. **A held pnpm package** (R617, R618). In a pnpm repo with `node_modules`, a package that its parent pins to an exact version (for example `playwright` under `@playwright/test`) has no command, and its note names the parent and the override. Without `node_modules` the command stays, with the note.
6. **The override file** (R609, R620). In a pnpm project that is not a workspace, the snippet is `"pnpm": {"overrides": {…}}` for `package.json`, and "Copy prompt" in the app names `package.json`.
7. **Worktrees** (R611). In a repo with linked worktrees, the main tree comes first in `flare_repo_plan`, and a worktree with the same steps is in `same_in` of the main folder. In the app, the plan of that repo says "Same steps in …", and "Copy prompt" names the worktree folders.
8. **Done** (R603, R612). Fix a repo whose remaining flaws are only hidden ones: after the next scan of the app, it is in the done list. `flare_updates` with `kind` or `when` gives only the done updates of that filter, and only on the first page.
9. **Words** (R604 to R607). A fix in a new major says "Update <name> to X (a new major version)". The macOS update has three steps. A Go fix says "Commit go.mod and go.sum." and warns that `go get` can raise the go line. A held npm package whose parent is a direct dependency says "Run npm update '<parent>' first" (R646 changed the words of R605). In the MCP answers, an action with `folder` has no "Run this in" step; the app still shows it.

Tell the agent what looks wrong.

## 4s. Dry run 2 fixes, please verify

On 2026-11-11 the second dry run of the harness (run 20261111T143001Z) found problems in Flare's commands and plans, and the owner asked to fix them, the most important first. Agents built the fixes of P1 to P5, P7, P14 and P17 (rulings R641 to R649), and then of P6, P10 to P13, P15, P16, P18 and P19 (rulings R650 to R658), each with test lock files, a fake module cache, golden conversion cases or a probe of Go and pnpm in a scratch folder; a fresh review agent checked each one, and its findings were fixed. No fix read or wrote the owner's engine database.

1. **A dry run again.** `make dry-run` (it costs tokens). Then compare its `work/report.md` with the one of run 20261111T143001Z: P1, P2, P3, P4, P5, P7, P14 and P17 should not come back, and `summary.json` should have done rows (R640).
2. **Go** (R641, R642). In a Go repo with several flawed `golang.org/x` modules, `flare_repo_plan` gives one `go get` command that Go accepts. When the module cache has the go.mod of a fix target, the plan names the raised version and says why ("... needs ... , so Flare moves ..."). Every go get action of such a go.mod says that go get sets the exact version.
3. **A pnpm override** (R643). In a pnpm workspace whose `pnpm-workspace.yaml` overrides pin a package below its fix, the package has no command, and its note says to change the override first. `first_command` of `flare_updates` never runs past the override.
4. **A pnpm major step** (R644). A major step with an urgent and a list package gives two commands, the urgent one first. An npm major step stays one command.
5. **vitest** (R645). In a repo with vitest below its fix and `@vitest/mocker` held at vitest's own version, the plan moves vitest to the version of the mocker fix, lists mocker in the same step, and keeps the mocker override as the fallback.
6. **A held package** (R646, R647). A refresh step of a held package gives `npm update '<parent>'` (or the pnpm form) as a command before the override. A major step of an indirect package that only an override can move gives the range-key override snippet and the note to check its parents.
7. **A short plan** (R648). `flare_repo_plan` of the biggest repo gives all folders in few pages, each step with only its urgent packages and a `list_packages` count; the pip and Go checks and notes are still there; `detail: "full"` gives every package and note.
8. **Old browser flaws** (R649). After the next run of the feed workflow (converter version 3), Chrome and Arc no longer have the action "Flare cannot tell which versions ... CVE-2016-5194". CVE-2011-2335 ("before Blink M12") leaves Chrome and Arc after the run of converter version 4 (R708, section 4aj).
9. **Homebrew formulas** (R650). A Homebrew formula with a flaw, for example `node` or `brotli`, has the command `brew upgrade <name>` on its card and in the thing.
10. **The Go of a go.mod** (R651, R653). A repo whose Go version has a flaw says "Update Go to X", with the command `go mod edit -toolchain=goX` and steps; when the repo has a Dockerfile with a golang image, the steps name it. A go get step names those Dockerfiles in its go line note.
11. **A Go commit fix** (R652). A Go fix that is a pseudo-version (an untagged commit) says that it has no release tag and names its records.
12. **Worktrees** (R654). A repo with a linked worktree on another branch, whose steps differ from the main tree, shows that folder with its branch and a note with no command, in `flare_repo_plan` and in the plan view of the app.
13. **pnpm notes** (R655, R656). A pnpm update step says that pnpm also rewrites the ranges of package.json. A package that pnpm installed only as a peer says that an override may not move it.
14. **Agent words and counts** (R657, R658). The closing line of a plan in `flare_repo_plan` says "call flare_scan". `not_checked` of `flare_status` equals the sum of the groups of `flare_not_checked`.

Tell the agent what looks wrong.

## 4t. Worktree switch, please verify

On 2026-11-11 the owner asked to leave linked Git worktrees out of the code scan by default, with a switch in Settings. Agents built it (rulings R659 to R661) with made-up repos and worktrees in temporary folders; a fresh review agent checked it. No test read or wrote the owner's engine database.

1. **The default.** After `make app` and your install, open the popover and let a scan finish. The repos with linked worktrees have fewer findings, the plan of a repo shows no worktree folder, and the Health tab lists each worktree once under "Not checked" with the sentence that names "Scan Git worktrees". No repo update becomes "done" only because its worktree findings left.
2. **The switch.** Settings, Code folders: the switch "Scan Git worktrees" is off, with its help line under the folder list. Turn it on: a scan starts, the Health tab says "Reason: the code folders changed" (changed by R742, 2026-11-18: the row "Why the last scan ran" says "The code folders changed"), the worktree folders come back in the plans with their branch labels (R654), and the "Not checked" entries go. Turn it off again: they leave, and still no update becomes "done".
3. **A terminal.** `flare-engine worktrees on` asks you to type yes; `flare-engine settings` shows `"scan_worktrees": true`. Set it back with `flare-engine worktrees off`.
4. **A chosen worktree.** A worktree folder that you add as a code folder of its own is scanned with the switch off.

Tell the agent what looks wrong.

## 4u. Window heights, please verify

On 2026-11-11 the owner saw the popover panel keep its old height after its content got shorter, and the Settings window open once as a strip as tall as its tab bar. An agent built the fixes (rulings R662 and R663), tested with views in test windows and test panels; three fresh review agents checked them. No test could open the real MenuBarExtra panel, so these steps are the only check of R663. On 2026-11-11 the owner still saw the gap after a tab change; ruling R665 fixed it, and on 2026-11-12 the owner checked the fix on macOS 27.2 with a probe app that shows the real popover with the test fixture (no gap, no flicker). Do the steps with the installed app on macOS 26 and on the macOS 15 Mac. In step 3, also change between the Urgent, High and Low tabs: the panel follows each tab with no flicker and no content cut off.

1. **Settings.** Open Settings straight on Health with the footer's "Learn more" link, and then each tab (General, Code folders, Agent access, Health, Sources, About). No tab is a strip with only the tab bar. Each tab has its own height, up to 580 points, and a long Health page scrolls inside it (R738).
2. **A shorter popover.** Open a long detail view (many flaws), then go back. The panel takes the height of the main view, with its top under the menu bar, no empty band above or below the content, and the top row fully visible.
3. **A fix while it shows.** With the popover open, fix or ignore a thing so that "Then" gets shorter. The panel gets shorter at once.
4. **A scan while it is closed.** Close the popover, let a scan remove things, and open it again. The panel opens at the new height.
5. **No fight.** Open the whole list, then go back, several times. The panel does not jump or flicker on open, and Activity Monitor shows Flare idle while the popover is open.

Tell the agent what looks wrong, with a screenshot.

## 4v. Go toolchain card, please verify

On 2026-11-11 the owner saw that the card of a Go toolchain in the module cache never closed. The agent named two choices, a command that removes the toolchain folder and a "Show in Finder" step; the owner said "do it", and the agent chose the command. An agent built the new card (ruling R664) with made-up folders in temporary folders. No test read or wrote the owner's engine database or module cache.

1. **The card.** After `make app` and your install, let a scan finish. A Go toolchain from `~/go/pkg/mod/golang.org` shows as "Go toolchain 1.25" (not "go 1.25"), with the title "Remove the old Go toolchain <version>". The first step says that Go downloaded this copy by itself.
2. **A go.mod that asks for it.** With a go.mod in your code folders that has `toolchain go<that version>` (or that go line and no toolchain line; a go line `go 1.25` with no patch release asks for `go1.25.0` only), the first step names that go.mod file, not only its repo, and the fixed Go version. Without such a go.mod, it says that Flare saw no go.mod in your code folders that asks for it, but only when Flare read every go.mod: with "Scan Git worktrees" off and a linked worktree in your folders, a code folder or a go.mod listed as not checked, or a code error on the Health tab, it says only that a go.mod, a go.work, the GOTOOLCHAIN setting, or a go install or go run of a tool asked for it. The card shows three steps and then the command, also with the longer words.
3. **The command.** The card has one command: `chmod -R u+w '<folder>' && rm -rf '<folder>'`, with the folder of that toolchain only. Before you run it, check that the folder is the one under `~/go/pkg/mod/golang.org`. Raise the go.mod lines first, as the steps say, then run it in a terminal. Only that toolchain folder goes; the other folders of the module cache stay.
4. **The card goes.** After the next scan, the toolchain update is gone from the list. Two toolchains of one line (for example 1.25.3 and 1.25.11) are one update with one action for each: run the command of each action, then the update goes. If a go.mod or `GOTOOLCHAIN` still asks for that version, Go downloads it again at the next build, and the card comes back at the next scan.

Tell the agent what looks wrong.

## 4w. Fix first in the detail view, please verify

On 2026-11-12 the owner asked that the detail view show "How to fix" before "What this fixes". The agent moved the fix (the action, the other fixes of a repo, or the fix plan) to the top of the part that scrolls, with the line "Flare never runs a command." right under it, and "What this fixes" after it. The order of the other parts did not change.

1. **An app or a tool.** After `make app` and your install, open the detail view of an app and of a Homebrew tool. Under the reason and the effort, "How to fix" comes first, with its steps and its command, then "Flare never runs a command.", then a line and "What this fixes".
2. **A repo.** Open the detail view of a repo with a fix plan. "Fix plan" comes first, then "What this fixes". "Copy prompt" and "Dependabot" stay under the title (changed by R742, 2026-11-18: "Dependabot" is in the menu of the editor button, "Open Dependabot on GitHub", R698; only a repo with no editor keeps a "Dependabot" link in the button row).
3. **Scroll.** Open a thing with many flaws. The top stays in place, and the fix and the flaws scroll together.

Tell the agent what looks wrong.

## 4x. Copy prompt for every fix, please verify

On 2026-11-12 the owner asked for a generic prompt. The agent added "Copy prompt" under the fix of every detail view, except the Docker group, which has its own view (R666). The prompt names the thing and its update ID for an agent with the Flare tools. For any other agent it gives the action title, the steps, a "Run:" line for each command that has a Copy button, and at most 10 flaw IDs. It ends with "Show me each command, and run it only when I agree." A repo with a fix plan keeps its own prompt under the title. Later on the same day, the owner asked for the same button on the card of the main view, at the right.

Since 2026-11-18 an app, macOS and Safari have no "Copy prompt", in the detail view and on the card (R736, section 4au). Steps 1 and 2 and the app part of step 6 no longer apply to them, and step 7 no longer applies to their cards, which have an open button at the right; do step 1 with a Homebrew tool or a runtime instead.

1. **An app.** After `make app` and your install, open the detail view of an app. "Copy prompt" is under the steps of "How to fix" and above "Flare never runs a command.". Press it: the button says "Copied" for about 2 seconds, and no line is added under it. Paste the text into a text editor. It names the app and its place, the update ID, the action title, the numbered steps and the flaw IDs.
2. **A thing with no command.** Open macOS, Safari or the Command Line Tools. The prompt has the steps and no "Run:" line, or only the `softwareupdate --list` line for the Command Line Tools.
3. **A Homebrew tool.** Open a Homebrew formula or cask with a `brew upgrade` command. The prompt has one "Run:" line with the same text as the Copy button of the command.
4. **A Docker entry.** Open the Docker images group, then one entry with a Compose command. The prompt gives the "Run:" lines first, the Compose line as `cd '<folder>' && docker compose ...`, then the steps. The group view itself has no "Copy prompt".
5. **A repo with a plan.** Open a repo with a fix plan. "Copy prompt" is under the title only, and there is no second button under the plan.
6. **An agent.** Paste the prompt of step 1 or 3 into an agent with the Flare tools, and into one without them. The first calls `flare_update` with the update ID. Both show the command and ask before they run it.
7. **The card.** (Since R750, section 4bb, a repo card has "Open in Claude" when Claude Desktop is installed, with "Copy prompt" in its menu. Since R760, section 4bh, the card of a Homebrew tool and of a runtime has it too. Since R787, section 4bo, the card of an extension, an image and the Docker images group has it too.) On the main view, the card has "Copy prompt" at the right of the button row ("Details", the Ignore icon and the Check again icon). It copies the same prompt as the detail view of that thing: the plan prompt for a repo with a plan, the generic prompt for the others. The card of the Docker images group copies the prompt of the entry that the card shows (section 4as). The button says "Copied" for 2 seconds.

Tell the agent what looks wrong.

## 4y. Command Line Tools Python, please verify

On 2026-11-12 the owner saw that the Python of the Command Line Tools stayed in the High tab with "May be behind on security fixes", and that its card could never close when Software Update has no update. The owner chose the Low list and new steps, with a check for another Python on this Mac (ruling R667). An agent built it with made-up components and the golden test feed. No test read or wrote the owner's engine database.

1. **The tab.** After `make app` and your install, let a scan finish. "python 3.9" (the Command Line Tools) is in the Low tab, not in the High tab. If a high or critical flaw of it is on the KEV list, it keeps its tier and stays in the High tab, as before, and the card has no Low step. It gives no notification and is not in the daily summary, as before.
2. **Another Python.** If this Mac has a Python from Homebrew, pyenv, asdf or the python.org installer on a line that is still supported, the second step names it, for example "use Python 3.13.1 from Homebrew, which is on this Mac, for your work.". It never names a Python that is older than Apple's, a pre-release, a line that is out of support, or a Python that Flare shows with a flaw of its own.
3. **No other Python.** Without such a Python, the second step says to install a current Python (brew install python, python.org or pyenv) and use it for your work.
4. **The card.** The card shows three short steps and then `softwareupdate --list`. The last step says that Flare keeps this in the Low list, because only an update from Apple can fix this copy of Python. The title is still "Update the Command Line Tools".

Tell the agent what looks wrong.

## 4z. Row signs with no marks, please verify

On 2026-11-12 the owner asked to remove the marks before the reason words of a row, such as "? Not sure" and "! Critical", and to keep only the words. The rows of "Then" and of the Docker images group now show only the words, in the color of the reason. A thing used in real attacks had only a bolt and no words, so it now shows "Exploited". Later the same day the owner saw that the card still had a mark, so the card and the headings of the whole list also show only the words; a heading of the whole list now has the color of its reason. The detail view keeps the small glyph in its column of icons.

1. **Then.** After `make app` and your install, look at the rows under "Then". Each row shows its reason as words only ("Critical", "Not sure", "Internet", "Malicious", "Exploited"), with no mark in front, and the words still fit next to the effort.
2. **Docker images.** Open the Docker images group. Each entry shows its reason as words only.
3. **The card and the whole list.** The reason line of the card shows its words with no mark, for example "Critical flaw · One command". Press "See the whole list": each heading shows its words in the color of the reason, with no mark.

Tell the agent what looks wrong.

## 4aa. Critical flaws of dev dependencies, please verify

On 2026-11-12 the owner saw a repo with "Critical flaw" in the Low tab, while all its critical flaws were in npm dev dependencies (rollup, flatted, shell-quote). The owner chose the High tab for a certain critical flaw of a dev dependency, and the row words "Critical (deps)" (ruling R668). An agent built it with made-up components and the golden test feed. No test read or wrote the owner's engine database.

1. **The tab.** After `make app` and your install, let a scan finish. A repo whose only critical flaws are in dev dependencies is in the High tab, not in the Low tab. It gives no notification and is not in the daily summary. A repo with a critical flaw in a runtime dependency stays in the Urgent tab.
2. **The words.** The row of such a repo shows "Critical (deps)" in the critical color. The detail view shows the label "Critical flaw in a dev dependency" with the critical glyph, and the sentence "A critical flaw is in a package that builds or tests the code. It runs on this Mac when you build or test. Update it soon.". Check that the label and the sentence are the words you want. A repo with a runtime critical flaw still shows "Critical" and "Critical flaw".
3. **The whole list.** In the whole list of the High tab, the repos with "Critical flaw in a dev dependency" are a group of their own, apart from "Critical flaw".
4. **Marks.** A dev flaw that you or your agent marked irrelevant, or a repo that you ignored, while it was in the Low tab, comes back once after the first scan, because its tier went up. Ignore it again if it still does not matter; it then stays hidden. A "Tomorrow" mark on such a repo ends at that scan.
5. **Go.** A Go module whose flaw the call check proves not called stays in the Low tab, as before.

Tell the agent what looks wrong.

## 4ab. Notifications switch, please verify

On 2026-11-12 the owner asked for a switch "Notifications" in the General tab of the Settings window, and for a line that says whether macOS allows Flare's notifications. Off acts as a macOS "no": Flare records no notification as sent, so nothing is lost (ruling R669). An agent built it with fake notifiers and render tests. No test read or wrote the owner's engine database.

1. **The row.** After `make app` and your install, open the Settings window. The first row of the General tab is "Notifications", on by default. With macOS allowing Flare, the line under it says "macOS allows Flare's notifications.". The separate line "Notifications are on." is gone.
2. **macOS says no.** In System Settings, Notifications, Flare, turn "Allow notifications" off, or set the alert style to None. Come back to the General tab. The line is in the warning color: "macOS does not show Flare's notifications. Turn them on in System Settings.", with "Turn on". "Turn on" opens Flare's notification settings. Turn them on again and come back: the line is quiet again.
3. **Turn the switch off.** Turn "Notifications" off. The help line says "Flare sends no notifications. The menu bar icon and the list still show every flaw.". The macOS line goes away, and the daily summary time is dimmed and cannot change. The row and the window keep their height (changed by R742, 2026-11-18: the tab no longer keeps hidden copies of its tallest states, so the window follows the height of the tab when the macOS line goes, with its top edge in place, so only its bottom edge moves), and the switch stays in the same place: click it again at once, and it goes on again. Nothing is cut and the window does not jump (since R742: the top edge does not move).
4. **The popover.** With the switch off and macOS saying no, open the popover. The line "Notifications are off" does not show. Turn the switch on again: the line shows. Since the UI redesign (R693) the popover has one line at the bottom: a scan error or old data takes it first, so check this step when the popover has neither.
5. **No notification while off.** With the switch off, let a scan finish and pass the daily summary time. No banner shows. The Health tab shows no error for it.
6. **On again.** Turn the switch on. When macOS has never asked about Flare's notifications, its dialog shows at once; when macOS already has an answer, no dialog shows. At the next scan, the urgent flaws that came while it was off give their notifications, and the daily summary of that day comes at the next check (within 15 minutes).
7. **A relaunch.** Quit Flare with the switch off and open it again. The switch is still off, and macOS does not ask for permission at launch.
8. **What off still stops.** (Changed by R670; section 4ac has the check.) While the switch is off, scans keep the done things and the progress, but Flare records no notification, and an agent still cannot mark a new urgent finding as not relevant (R44).

Tell the agent what looks wrong.

## 4ac. Progress while notifications are off, please verify

On 2026-11-12 the owner decided: "Keep the progress when notifs are off." While the switch "Notifications" is off, or macOS does not allow Flare's notifications, each scan of the app now runs with `flare-engine scan --keep-state`. It saves the things, the done things and the progress, and it records and shows no notification. The first scan after notifications are on again still gives the alerts that were due (ruling R670). An agent built it with test feeds and fake notifiers. No test read or wrote the owner's engine database.

1. **Done while off.** After `make app` and your install, turn the switch "Notifications" off. The thing must come while the switch is off: in a test repo in one of your code folders, add a package version with a known flaw (for example `pillow==9.5.0` in a `requirements.txt`), then press "Scan now". The repo shows in the Urgent tab. Fix it (remove the line or change it to a fixed version), then press "Scan now" again. The repo leaves the list, the progress line counts it as done, and it shows in the done things. Press "Scan now" once more: it is still done, with the same time. Before this change, a thing that came while the switch was off was never stored, so it could not be done.
2. **No notification while off.** During step 1 no banner shows, and the Health tab shows no error for it.
3. **On again.** Keep one urgent thing that alerts (attackers use the flaw, or a malicious package) that came while the switch was off. Turn the switch on and press "Scan now". Its notification comes once. The next scan does not give it again.
4. **No false "Flare has not finished a scan".** Leave the switch off for more than 3 days with scans that finish. Turn it on and let a scan run. The alert "Flare has not finished a scan" does not come. (The alert "Flare has had no new security data" can still come when the feed is old; that is correct.) (Since R703 (section 4ah) the title of this alert is "No scan has finished for N days" or "No new security data for N days", with the body "Flare can miss new problems." (R820), and a click on it opens the status view of the panel (section 4bt).)
5. **A new install with the switch off.** Only when you test on a new engine database: turn the switch off before the first scan, let some scans run, then turn it on. The first scan after that gives no notification about a flaw, and the next daily summary lists what Flare found. This is the first scan rule (R69), and it is correct. When the feed was 3 days old or more, or no scan finished for 3 days, for 12 hours or more of that time, this first scan can give one alert "Flare has had no new security data" or "Flare has not finished a scan". That alert is correct too: Flare could not see during that time. (Since R703 (section 4ah) the title of this alert is "No scan has finished for N days" or "No new security data for N days", with the body "Flare can miss new problems." (R820), and a click on it opens the status view of the panel (section 4bt).)
6. **The progress after days off.** The progress counts the done things since the last daily summary that was recorded, and no summary is recorded while the switch is off. When a summary was recorded before you turned the switch off, the progress line can count the done things of all the days off, up to 7 days. When no summary was ever recorded, the count starts again at each local midnight. Tell the agent if this is wrong for you.
7. **The agent.** With the switch off, an agent still cannot mark a new urgent finding as not relevant (R44), because no notification told you about it. Tell the agent if you want this changed.

Tell the agent what looks wrong.

## 4ad. Check again, please verify

On 2026-11-16 the owner asked for a "Check again" button on the card, so that a fixed thing can be checked at once and not at the next scan of the whole Mac. The button scans only the area of the thing (the Mac, the code or Docker) and merges that area into the saved scan (rulings R671 to R675, spec `docs/superpowers/specs/2026-11-16-check-again-design.md`). The card's main button is now "Details" (tooltip "View finding"), followed by the icon buttons "Ignore" and "Check again". An agent built it with test feeds, a fake Docker and a scripted engine. No test read or wrote your engine database, talked to your Docker or used the network.

1. **Fixed.** Fix a thing, for example `docker pull` of an image of the Docker group, or an update of a package in a repo. Press "Check again" on its card. The card shows "Checking <name>…", then "Fixed. <name> has no known flaws now." The progress line counts it, and the button "Next" shows the next card.
2. **Not fixed.** Press "Check again" on a thing that you did not fix. A box names the flaws that are still there (at most 5, then "and N more"). With a part fixed, the box says, for example, "3 of 5 flaws fixed. 2 are still there:". With nothing fixed and every remaining flaw sure, it says "None of the 5 flaws is fixed yet." and lists the flaws in the same way, also a new flaw that the check found. When a remaining flaw is in doubt, the box is grey and says, for example, "7 flaws may still be open:" (section 4bg).
3. **Docker off.** Quit Docker, then press "Check again" on a Docker thing. The card says "Flare could not check this: Docker is not running. Start Docker, then check again." Nothing in the list changes and nothing shows as fixed. The Docker group still names the images.
4. **A restart.** Fix and check a thing, then quit and start Flare. The thing stays fixed, and the Urgent tab does not show it again. The time in the header and the "Reason" line of the Health tab still show the last scan of the whole Mac, not the check. The not checked list of the checked area on the Health tab and the Docker line of the footer follow the check.
5. **Ignore after a check.** Press "Check again" on a thing, then at once press "Ignore" on another thing of the same area, and then on the checked one. No error note "exit 7" shows. An ignore of a thing in another area, pressed before a check, stays hidden after the check.
6. **The row.** Hover over the buttons: "View finding" on "Details", "Ignore" on the eye icon and "Check again" on the arrow icon. With VoiceOver, the two icons read "Ignore" and "Check again". A fixed card shows neither icon. The arrow of the header shows no ring during a check. "Scan now" during a check runs a scan of the whole Mac after it.
7. **Closing the popover.** Press "Check again", then close the popover (click outside it) while the check runs. After you open it again, the card is the normal card of the tab, not the held card, and the detail view of the thing shows the result. A result that you already saw is cleared when the popover closes.
8. **The time of a check of the code area** (spec 7). Press "Check again" on a repo with your usual code folders. Tell the agent when it takes much longer than a few seconds, and from which folder.

Tell the agent what looks wrong, with a screenshot.

## 4ae. Releases, please verify

On 2026-11-16 the owner asked for a homepage, a download and updates in the app (spec `docs/superpowers/specs/2026-11-16-releases-design.md`, rulings R677 to R683 and R741 (R708 on the branch), procedure `docs/RELEASES.md`). An agent built the release tool, the skill `/release`, the homepage and Sparkle in the app with fake S3 servers, test keys and fake tools. It never ran the app, notarized, uploaded or sent a request to Cloudflare or Apple. Everything below is yours.

### Part A. Once, before the first release

1. **The bucket.** In the Cloudflare dashboard make the R2 bucket `flare-downloads` and connect the domain `downloads.flarescan.dev`.
2. **The token.** Make an API token for that bucket only. Put it in the key file with the mode 600, and keep the secret out of the shell history and the process list: `cd ~/Library/Application\ Support && mkdir -p flare-release && cd flare-release && read -r "id?id: " && read -rs "secret?secret: " && (umask 077; printf 'access_key_id=%s\nsecret_access_key=%s\n' "$id" "$secret" > r2.credentials); unset id secret` (zsh; `printf` is a shell builtin, so its arguments are not in the process list). Never use the key file of the feed.
3. **The Cache Rule.** Make a Cache Rule for `downloads.flarescan.dev` that keeps the cache headers of the bucket, as in section 4f, step 6: Eligible for cache; Edge TTL "Use cache-control header if present, use default Cloudflare caching behavior if not"; Browser TTL "Respect origin TTL".
4. **The Sparkle key.** Run `generate_keys` once (`app/.build/artifacts/sparkle/Sparkle/bin/generate_keys`; run `swift build --package-path app` first if the tool is missing). Give the public key to the agent, who puts it in `release/config.json` and commits it. Then run `generate_keys -x ~/Desktop/flare-sparkle-ed25519.key` (never in the repo folder; use the full path), keep the file in your password manager, run `generate_keys -f <file>` on the backup Mac, and then delete the file.
5. **Apple.** Check that "Developer ID Application" of team `9NH9RD9DM5` is in the keychain (`security find-identity -v -p codesigning`), and run `xcrun notarytool store-credentials flare-notary` once.
6. **The account ID.** Check that `account_id` in `release/config.json` is the one of your Cloudflare account.
7. **The tool.** Run `make release-tool` and `bin/flare-release check`. It sends no request and says what is missing.
8. **Email obfuscation.** In the Cloudflare dashboard, for the zone `flarescan.dev`, turn off Email Address Obfuscation (Scrape Shield). The homepage has a `mailto:` link, and the feature would rewrite it and add a script from `/cdn-cgi/` that is not Flare's (the page allows only its own `motion.js`).

### Part B. The first release

The order matters (final review I2): the first update path runs for real only when a second release goes to the people who have the first one. If it is broken in 0.1.0, no update can reach those people. So release 0.1.0, install it yourself, release 0.1.1 at once, prove the update, and only then create the Pages project (the public link). The `.dmg` files are public in the bucket from the first upload, but nothing links to them until the Pages project exists.

1. **Run `/release`.** It checks this Mac, proposes `0.1.0`, shows the notes and waits for your "go". After the "go" it builds, notarizes, uploads and checks each address. It must name the step that stopped when one fails, and, for a failed upload, which files are in the bucket. Run `/release` again after a failure: nothing is built again, and the files that are there are skipped.
2. **Install 0.1.0.** Download `https://downloads.flarescan.dev/Flare-0.1.0.dmg` (the homepage does not exist yet), and install by drag to Applications. Gatekeeper opens it with no warning.
3. **The notarization of the `.dmg`.** `spctl -a -t open --context context:primary-signature -v build/release/<version>/Flare-<version>.dmg` says `source=Notarized Developer ID`.
4. **The certificate.** The leaf certificate that `codesign -d --extract-certificates` writes parses in `prepare` (the release does not stop at that step).
5. **A local build.** `make app` makes an app that starts and has no update line and no controls in About (it also proves that the hardened runtime loads Sparkle). On a Mac with no signing identity, the ad hoc build also starts (R741).
6. **Release 0.1.1 at once.** Run `/release` again (a small real change, or only new notes). It proposes `0.1.1`.
7. **An update.** The installed 0.1.0 sees the new appcast ("Check for updates" in About, or wait for the hourly probe of the app, R791), the line at the top of the main view says "Flare 0.1.1 is available" with "Update", a notification says the same (section 4bp), and Flare updates itself only after you press "Install Update". The app that starts again is 0.1.1 and its engine runs.
8. **The windows.** A probe shows the line at the top of the main view and a notification, and no window. "Update" (the line under the header), the gear item and "Check for updates" in About bring Sparkle's window in front of other apps. The About button is dimmed while a check runs.
9. **An update while a scan runs.** Start a scan, then install an update (release a 0.1.2 for this, or repeat step 7 with a build made for it). Flare starts again and the next scan works (the engine database stays).
10. **The headers.** `curl -sI https://downloads.flarescan.dev/Flare-<version>.dmg`, `.../Flare.dmg`, `.../appcast.xml` and `.../notes/<version>.html` show the cache headers of `docs/RELEASES.md` section 4: `max-age=31536000, immutable`, `max-age=300`, `max-age=300` and `max-age=3600`. The browser cache of the zone must not replace them. Look at the notes page for a `Content-Length`: Cloudflare may serve HTML with none, and the upload then checks the status only for that page (a missing header is fine, a wrong one is not).
11. **Create the Pages project** only now, after the update works (the skill tells you): folder `site/`, branch `main`, domain `flarescan.dev`.
12. **The homepage.** It loads with no third-party request: the network panel of the browser shows only `flarescan.dev` and `downloads.flarescan.dev`, and no script from a `/cdn-cgi/` address (Cloudflare's Email Address Obfuscation adds one, part A step 8). With "Reduce motion" on in macOS, nothing moves. With JavaScript off, everything shows. Check its words and spacing, which are a draft for you. Since 2026-11-18 the page says "Apple silicon" in the line under the top download button, in the download line at the bottom and in the FAQ answer "Which Macs does Flare run on?", and it shows no version (owner). Until the Intel build, Task 10, ships, a release has only the architecture of the Mac that builds it (final review I1): check that the page says "Apple silicon" in the line under the top download button, in the download line at the bottom and in the FAQ answer.
13. **The download.** The button opens `Flare.dmg`, and the app installs by drag to Applications.

Tell the agent what looks wrong.

## 4af. Settings window on macOS 15, please verify

On 2026-11-16 the owner saw the Settings window open on the Health tab at about 336 points in all, with the tab scrolled inside it, on macOS 15.5. macOS restored a short saved frame, and the Health tab accepted any height. The owner also asked that the footer link be named "Learn more" and open the tab at the part that the footer line names. An agent built both (ruling R676) and checked it with a probe app that has a real Settings scene on macOS 15.5, and with a test window. On 2026-11-17 the owner saw the content of a tab land at another place when the window resized at a tab change; an agent gave every tab one fixed height (ruling R731, which replaces the height rule of R676). On 2026-11-18 the owner said that one height for every tab is poor UX, and an agent gave each tab its own height, up to 580 points, with the first row still pinned to the top (ruling R738, which changes the height rule of R731), checked with test windows only. Steps 1 to 3 check R738. Do steps 1 to 5 with the installed app on the macOS 15 Mac, and then steps 1 to 5 again on the other Mac (macOS 27.2, where the owner checked R665). On the macOS 15 Mac, also do section 4u, steps 3 and 5: they check the popover panel and its flicker there (R684).

1. **Health opens at its own height.** With a footer line in the popover (for example "Docker was not running: images not checked"), click the footer link. The Settings window opens on Health at the height of its page, up to 580 points of content (R738). It is not a short strip, and it has no empty space under the page. A page that is taller than 580 points scrolls inside the window. Close the window and click the link again: the same height.
2. **Each tab has its own height.** Open Settings with the gear on General, then click each tab in turn: Code Folders, Agent Access, Health, Sources, About, and back to General. At each tab change, the window changes its height to fit the tab: About and a clear Health are short, and Agent Access and Sources are tall. The top edge of the window and the toolbar stay in place; only the bottom edge moves. The first row of each tab starts at the same distance from the toolbar and from the left edge (R731). About is the one exception for its text: the name "Flare" is centered beside the icon, so it sits about 8 points lower than the first line of the other tabs. Agent Access and Code Folders read the engine after they show, so the window can grow once more right after it shows them (Agent Access from about 168 to 580 points; changed by R742, 2026-11-18: from about 208 to about 315 points). No tab has a large empty part under its content. If the top edge moves, if the first row lands at another place in a tab, or if a tab keeps empty space under its content or is cut at the bottom, tell the agent with a screenshot of two tabs.
3. **A scan while it shows.** Keep Health open and press "Scan now" in it. When a line comes or goes, the window follows the page: it grows or gets shorter up to 580 points, and its top edge stays in place. A page that is taller than 580 points scrolls inside the window, and no line is cut. If the window does not follow, the page scrolls in the window, and no line is cut.
4. **Learn more opens at the part.** (Since R761, section 4bi, this line has "Launch Docker" and no "Learn more" when Docker.app is installed; "Learn more" stays only on a Mac with no Docker.app.) With Docker stopped and a scan done, the popover footer says "Docker was not running: images not checked". Scroll the Health tab to its end first, close Settings, then click "Learn more". The Docker group of the not checked list shows first, at the top of the window or as far down as the page goes. Close Settings and open it with the gear: Health opens at its top.
5. **While Health shows.** Keep Health open at its top and click "Learn more" in the popover. The tab scrolls to the Docker group.

Tell the agent what looks wrong, with a screenshot.

## 4ag. Docker pull advice, please verify

On 2026-11-16 the owner ran `docker pull 'golang:1.25'`, pressed "Check again", and the card still said "Pull a new copy of golang:1.25" with the same command. Go 1.25 is out of support, so a pull cannot fix it. An agent built two rules (rulings R686 to R689, spec `docs/superpowers/specs/2026-11-16-docker-pull-advice-design.md`): a tag of a release out of support gets "Move to a supported tag", and a tag that was pulled after Flare showed its flaws gets a step with no command and goes to the Low tab. The build used test feeds, a fake Docker and test data folders. No test read your Docker or your engine database, and no request went to a registry. On 2026-11-16 the agent read, on your Mac, that the containerd store fills the tag time (`golang:1.25` has the time of your pull), so that part is checked.

Before the steps, install the new build and let one scan of it finish that saves its state ("Scan now", or the scan at start). That scan stores when Flare first showed each flaw of each image. A pull before it starts no clock, so rule 2 cannot apply to that pull.

The Docker group is one row, and its tab is the tab of its most urgent entry. So the row moves to the Low tab only when no other Docker entry is more urgent. To see one entry move, remove the more urgent images first (for example `golang:1.25` after step 1), or ask the agent to read the `when` of the entry in the saved scan (`flare-engine last`, which only reads).

1. **Your case, rule 1.** Scan with `golang:1.25` on the Mac. Its entry says "Move golang:1.25 to golang:1.27" (Go 1.27 is out, so Go 1.25 is out of support). It names the release as out of support, has no `docker pull` command, and its row in the Docker group says "Move tag". Tell the agent if the named tag is not `golang:1.27`.
2. **Does a pull move the tag time?** For a supported tag that has flaws, run `docker image inspect --format '{{.Metadata.LastTagTime}}' <tag>` before and after `docker pull <tag>`. Do it again when the pull says "Image is up to date". Tell the agent whether the time moved in each case (R688 depends on it). Also tell it if `docker tag <image> <other tag>` moves the time of the first tag.
3. **Rule 2 after a pull.** After a pull of a supported tag whose flaws Flare showed before, press "Check again" or "Scan now". The entry of the image says "You pulled <tag> on <date>. The flaws are still in that copy, so a new pull helps only after the image is rebuilt.", gives no command, and its row in the Docker group says "Wait". Its `when` is Low; the Docker row is in the Low tab only when no other Docker entry is more urgent.
4. **A restart.** Quit and start Flare. The image stays so.
5. **A running container under attack.** An image that a running container uses, with a flaw that attackers use, keeps its `when` after a pull, so the Docker row stays in its tab. Only its step changes. An alert about it says "Wait for a new copy of <tag>", never "Pull a new copy".
6. **The reason sign.** An image that waits in the Low tab keeps the reason sign of its flaws (R687). Tell the agent if the sign reads wrong there.
7. **A new flaw in the pulled copy.** If a pull brings a flaw that Flare did not show before, the entry of the image keeps its `when` and "Pull".

Tell the agent what looks wrong, with a screenshot.

## 4ah. Notifications and the Docker line, please verify

On 2026-11-18 the branch `ui-redesign-and-releases` was merged into `main`. The owner kept main's UI, and the merge took only a few parts of the branch's UI redesign: the notifications of R703 and "Docker was not running" as its own message of the bottom line (a controller ruling of 2026-11-16 on R693). On the branch, section 4ah was the check of the whole redesign. Here it keeps only its parts 16 (step 1 below) and 5 (step 2), adapted to main. The agent tested these with fakes. It did not open the installed app and it never saw a real notification. Do these steps **(owner)** after `make app` and `make install`.

1. **Notifications (R703).** Since 2026-11-25 (R788, section 4bp) no notification plays a sound, an alert included. Before that, only an alert played one. The daily summary and the weekly reminder never did: wait for the summary time, or set it a few minutes ahead in General. `flare-engine summary` in a terminal posts no notification, so it does not show this. While the popover is open, a summary shows no banner, only in the notification list; an alert still shows its banner. The words: "<N> problems need action now", "Weekly reminder: <N> problems are still open" with "The most urgent: <title>.", "No scan has finished for <N> days" and "No new security data for <N> days". A click on "No scan has finished" (or on "Flare cannot see") opens the Settings window on Health. R735 still holds a notification while the display sleeps (section 4at); a held one keeps these rules when it posts. Tell the agent whether you want the summary `passive` (a banner that macOS may keep in the list only): the agent did not build that, because it could not see whether macOS 15 shows the banner.
2. **Docker off in the bottom line.** (Since R761, section 4bi, this line has "Launch Docker" and no "Learn more" when Docker.app is installed; "Learn more" stays only on a Mac with no Docker.app.) Stop Docker and press "Scan now". With notifications denied in System Settings, the bottom line of the main view says "Notifications are off", not the Docker line. Allow notifications again: the line says "Docker was not running: images not checked", and its "Learn more" opens the Docker group of "Not checked" in Health. The Docker line shows in a list and a detail view too. Old data or a failed part of the scan still takes the line before it. A ready update is not in the bottom line since 2026-11-25 (R791): it is the line at the top of the main view, so it shows with the Docker line. When Flare also cannot read the Chrome data folder (R712), the Chrome note shows only when Docker runs again. Start Docker and scan: the Docker line goes.

Tell the agent what looks wrong, with a screenshot.

## 4ai. Compose base files, please verify

On 2026-11-16 a card of the Docker group gave a `docker compose -f '<base file>' build --pull '<service>'` command, and Docker refused it ("refers to undefined volume ... invalid compose project"). The file is a base file: other Compose files reuse its service through `extends: file:`, and only they declare the volume. An agent built ruling R707: for a service that another file extends, Flare gives no command built from the base file, and gives one command for each project file that extends it, in the folder of that file. The build used test folders with generic names and a fake Docker. No test read your folders, ran `docker compose` or read your engine database.

Before the steps, install the new build and let one scan finish ("Scan now", or the scan at start).

1. **Your case.** Open the Docker entry that gave the refused command. It gives one `docker compose -f '<project file>' build --pull '<service>'` command for each Compose file at the repo root that extends the base file, in the repo folder, and no command names the base file. Tell the agent if a project file is missing or if one is named that does not extend it.
2. **Run each command.** Copy each command (with its `cd` line) into a terminal and run it. Each one must build with no "invalid compose project" error. Flare now checks that each project file declares the volumes, networks, secrets and configs that it uses or inherits, so it gives no command for one that does not. Tell the agent the error only if Docker still refuses a command that Flare gave.
3. **The service of each file.** Each command names the first service of its file that extends the base service. Tell the agent if you want another service.
4. **Other Compose cards.** A Compose service that no other file extends keeps its command as before (`docker compose -f '<file>' build --pull '<service>'` or `up -d`), also when another service of the same file is extended, unless the file uses a named volume, network, secret or config that it does not declare (a volume name with a variable counts as not declared; a path with a variable is a bind mount): then the card gives no command, and its step names the file, the service and what is missing. A project file that extends a base service is checked with the volumes of that service too: in your case the root files must declare the base's volume, else their card gives a step and no command. Tell the agent if Docker refuses a command that Flare gave, with the error.
5. **After the rebuild.** Press "Check again" or "Scan now". The entry is done, or it says which flaws are still there.

Tell the agent what looks wrong, with a screenshot.

## 4aj. Chrome milestone, please verify

On 2026-11-17 Chrome 157 had a card "Flare cannot tell which versions of Google Chrome have this flaw" for CVE-2011-2335. The record says only "before Blink M12", and a Chrome milestone is the major version. Ruling R708 reads this text as the bound 12 for Chrome, and `converterVersion` of the cvelist source is 4. A feed that the new converter made is needed, so this check waits for the next run of the feed workflow.

1. **After the run.** Install the build, let the engine sync the new feed, and let one scan finish.
2. **The old card.** Chrome and Arc have no finding for CVE-2011-2335, and no card says "Flare cannot tell which versions of Google Chrome have this flaw" for it. Arc gets the range through its Chromium engine version (R708).
3. **Other Chrome findings.** Tell the agent if a Chrome flaw of an old release shows with a wrong fix version, or if Chrome lost a flaw that you know applies.

Tell the agent what looks wrong, with a screenshot.

## 4ak. Chrome data folder, please verify

On 2026-11-17, on macOS 27.2, every scan gave the error line "mac: <home>/Library/Application Support/Google/Chrome: open ...: operation not permitted". macOS keeps every process that has no Full Disk Access out of the Chrome folder. Ruling R709 lists the folder as not checked with the reason `browser_data_not_readable` and gives no error line. The stored findings of the Chrome extensions stay, and their things are never done, until Flare can read the folder. The build used temporary folders only. No test read your Chrome folder or your engine database.

Before the steps, install the new build. Do not give Flare Full Disk Access yet. Let one scan finish ("Scan now", or the scan at start).

1. **No error line.** Open Settings, Health. The Last scan section has no error line about the Chrome folder.
2. **The not checked group.** Health lists "Chrome extensions" under the sentence "Flare has no permission to read the Chrome data folder or the extensions folder of a Chrome profile, so Flare did not check the Chrome extensions there. Give Flare Full Disk Access in System Settings, Privacy & Security, or check the permissions of the folder, then scan again. Flare keeps its last problems until it can read the folder." Health does not say "Flare checked everything that it can check."
3. **The bottom line.** (Since R766, section 4bk, this note says "Flare cannot read Chrome's data: extensions not checked" and has "Open Settings" in place of "Learn more".) Open the popover. When no other message shows, the bottom line of the main view says "Flare cannot read Chrome's data, so it did not check the Chrome extensions." with "Learn more" (R712, at your request after R709). Click "Learn more": Settings opens at Health, at the group "Chrome extensions" of step 2. Open a list or a detail view: the line does not show there. If "Notifications are off" or a ready update shows, the Chrome line does not show; that is the order of R712. Ignore a thing: the note of the Ignore takes the line for 5 seconds, and the popover can be a little shorter until the Chrome line comes back. Tell the agent if that jump disturbs you.
4. **Full Disk Access.** In System Settings, Privacy & Security, Full Disk Access, turn on Flare. Then press "Scan now". Health no longer lists "Chrome extensions" as not checked, no error line about the Chrome folder shows, and the bottom line of the popover no longer says that Flare cannot read Chrome's data. Your Chrome extensions that Flare does not know are listed as "N Chrome extensions" under the reason that Flare does not know them, as before macOS 27.2.
5. **An agent's scan.** Full Disk Access goes to the app that starts a process. Ask your agent to call `flare_scan`, then call `flare_not_checked`. Tell the agent whether "Chrome extensions" is still listed as not checked after step 4. If it is, the sentence names the wrong app for scans that an agent starts.
6. **No Chrome extension card from this build alone.** R709 named two gaps: the product list had no Chrome extension, and the engine did not download the Chrome extension data. R710 and R711 fix both, and section 4al checks them after the next run of the feed workflow. Before that run, a card of a Chrome extension is not expected. Tell the agent if you see one.

Tell the agent what looks wrong, with a screenshot.

## 4al. Browser extension data, please verify

R709 found that no Chrome extension or Firefox add-on could give a finding. Ruling R710 makes a scan download the shard `flare-browser-extension` when the Mac has a Chrome extension or a Firefox add-on. Ruling R711 adds 16 browser extensions to the product list (`mapping/products.yaml`), with the source of each ID. The pipeline converts every record again at its next run (R427), so this check waits for the next run of the feed workflow and a new app build. The build used temporary folders and the frozen test feed only. No test read your browser folders or your engine database.

1. **The feed lists the shard.** After the run, run `curl -s https://feed.flarescan.dev/manifest.json | jq -r .body | base64 -d | jq '.shards["flare-browser-extension"]'`. It prints the shard, not `null`. The manifest is an envelope: its `body` is base64.
2. **Install the build.** `make app`, then `make install`. Give Flare Full Disk Access (section 4ak, step 4), because Flare cannot read the Chrome folder without it on macOS 27.2. Let one scan finish.
3. **The scan syncs the shard.** Ask your agent to call `flare_status`. `missing_shards` does not name `flare-browser-extension`, and `complete` is true. Before the feed run, `missing_shards` names it and `complete` is still true (R710).
4. **A mapped extension.** If you have one of the extensions of R711 (Adblock Plus, Adobe Acrobat, Authenticator, Codeium, Dark Reader, Freighter, Hoppscotch, Livemarks, McAfee WebAdvisor, Mouse Tooltip Translator, Private Internet Access for Firefox, Proctorio, React Developer Tools, Securly for Chromebooks, uBlock Origin, Vue.js devtools), Health no longer counts it among the Chrome extensions that Flare does not know. A card shows only when its version is in a record that is not Low: for example, Authenticator before 8.0.0, Hoppscotch 0.28 to 0.34, or Freighter before 5.3.1. Securly for Chromebooks 3.0.7 is in the Low tab. A Low record gives no card (the records of Dark Reader, uBlock Origin, Livemarks and Proctorio are Low). The card names the extension by its product ID, such as "hoppscotch-extension" (a gap that R711 names).
5. **Other extensions.** Your other Chrome extensions and Firefox add-ons are still listed in Health as not known to Flare, as before.
6. **No other change.** The cards of your apps, code and images are the same as before the build.

Tell the agent what looks wrong, with a screenshot.

## 4am. Scan now icon, please verify

At your request of 2026-11-17, "Scan now" in the header of the popover is the arrow icon, as the gear is an icon (R713). Before the steps, install the new build (`make app`, then `make install`).

1. **The tooltip.** Open the popover and hold the pointer on the arrow next to the gear. The tooltip says "Scan now". The arrow has the color and size of the gear, with no fill until the pointer is on it (R733). Hold the pointer on the arrow of the card's "Check again": its tooltip says "Check again".
2. **A scan.** Click the arrow. A small ring takes the place of the arrow while the scan runs, and a second click does nothing. The time words and the gear do not move. When the scan ends, the arrow comes back and the header says "Checked just now".
3. **Reduce motion.** In System Settings, Accessibility, Display, turn on "Reduce motion", and click the arrow. No ring shows, the arrow stays, and the button says "Scanning…" in words until the scan ends. The time words move to the left while it shows, and must not be cut. Turn "Reduce motion" off again.
4. **Health.** Open Settings, Health. When the tab offers a scan, its "Scan now" button still has words, and shows a ring and "Scanning…" while a scan runs.

Tell the agent what looks wrong, with a screenshot.

## 4an. Cooldown commands, please verify

At your decision of 2026-11-17 ("go with your recommendation, add the --before command"), an npm step of a repo whose Dependabot file asks for a cooldown gives its commands a second time, with `--before=<date>` (R728). Before the steps, install the new build (`make app`, then `make install`). You need an npm repo in a code folder of Flare, with a Dependabot file (`dependabot.yml` in its `.github` folder) that has `cooldown: default-days: 14` in its npm entry, no `min-release-age` or `before` in its `.npmrc`, and a flaw that Flare shows.

1. **The view.** Open the repo in the popover. Under the commands of its update or refresh step, the line "To keep the cooldown of 14 days:" shows the same command with `--before=` and the UTC date of the last scan minus 14 days, with a Copy button. The commands above it do not change.
2. **The command.** Copy the cooldown command, and run it in a copy of the repo (never in your only copy). It installs no version younger than 14 days. An install or an update stops with "No matching version found" when no version that it needs is old enough, and an update can also keep the old version with no error. In both cases the plain command is the one to use, and you check the release dates on the npm page of each package; after a cooldown command, scan again to see whether the flaw is gone.
3. **Copy prompt.** Press "Copy prompt" of the repo and paste it into a note. The step has the line "To keep the cooldown of 14 days, run instead:" after its "Run:" line.
4. **An agent.** Ask your agent for `flare_update` of the repo. The step gives `cooldown_commands` and `cooldown_days`.

Tell the agent what looks wrong, with a screenshot.

## 4ao. Built image, please verify

After the dry run of 2026-11-17 (P3), Flare no longer says to `docker pull` an image that Compose built on this Mac (R729). Before the steps, install the new build (`make app`, then `make install`). You need the Flare Docker services (`flare-feed` and `flare-pipeline`, built by `docker-compose.yml` in the repo) as local images, with their containers (running or stopped), and the repo folder as a code folder of Flare.

1. **The command.** Open the Docker images group in the popover. The entries of `flare-feed` and `flare-pipeline` give no `docker pull`. When they have a command, it is `docker compose -p 'flare' -f 'docker-compose.yml' build --pull --no-cache 'feed'` (or `'pipeline'`) in the repo folder, then the `up -d` command with the same `-p`; else the step "Rebuild <image> with docker build --pull --no-cache in the folder that builds it." (Since 2026-11-19, ruling R751 added `--no-cache`, section 4bc.)
2. **A pulled image.** An image that you pulled from a registry (for example `node:24-alpine`) still gives `docker pull` with its tag.
3. **An agent.** Ask your agent for `flare_update` of the Docker group, then `flare_repo_plan` of a repo whose Dockerfile names an image that is not on this Mac. The plan gives `images_not_checked` with that Dockerfile (R730).

Tell the agent what looks wrong, with a screenshot.

## 4ap. Open in Claude prompt, please verify

Since 2026-11-19, ruling R750 changed this section: agent access no longer decides anything, the link holds the full prompt of "Copy prompt" (the short prompt only when the full one is too long for the link), and the card of a repo has "Open in Claude" (section 4bb). The steps below are the R750 form of the check.

With Claude Desktop as the editor, the editor button of a repo opens Claude Desktop's Code tab in the repo folder, with the prompt of "Copy prompt" in the composer, or, for a very big plan, a short prompt that asks Claude to read the fix plan with the Flare tools (R732, R750). No test and no agent opened Claude Desktop or a `claude://` link, so the link itself is not tested. Before the steps, install the new build (`make app`, then `make install`). You need Claude Desktop installed and a repo with a fix plan in the popover; the Flare MCP server set up for Claude is needed only to check the Flare tools in step 3. Flare has two ways to set up the server: the "Connect to Claude Desktop" button (Settings, Agent access), and the Claude Code line of that tab (`claude mcp add ... --scope user`). It is not known which one the Code tab of Claude Desktop reads. Set up both, or tell the agent which one gave the Flare tools in step 3.

1. **The button.** Open the detail view of the repo. If the main part of the editor button is not "Open in Claude", pick Claude in its menu once, then open the view again. Hold the pointer over the main part: the tooltip says that the repo opens in Claude Code with a prompt about the fix plan.
2. **The press.** Press "Open in Claude". Claude Desktop opens the Code tab. The session is in the repo folder (the root of the repo, also when another plan folder is open in the plan). The composer holds the full prompt of "Copy prompt": "Fix the vulnerable packages that Flare found in …", the plan, and at the end "Show me each command, and run it only when I agree."
3. **Not sent.** The prompt waits in the composer. Claude does nothing until you press Return. Press Return, and check that Claude reads the plan (with `flare_repo_plan` when it has the Flare tools, else from the prompt) and shows each command before it runs it. For a very big plan the composer holds the short prompt, which says to call `flare_update` and `flare_repo_plan`; if Claude then says that it has no Flare tools, it tells you to turn on agent access and to set up the Flare server for Claude: tell the agent which setup way you used.
4. **Access off.** Replaced by section 4bb, step 3 (R750): with access off the button now fills the full prompt.
5. **A change from a terminal.** Gone (R750): Flare no longer reads the agent access for this button.
6. **Copy prompt.** Replaced by section 4bb, step 6: the link now holds the same full prompt.
7. **Another editor.** Pick another editor in the menu. It opens the open plan folder, with no prompt.

Tell the agent what looks wrong, with a screenshot. If Claude Desktop shows an error or opens with no prompt in step 2, tell the agent the version of Claude Desktop (Claude, About Claude).

## 4aq. Gear menu, hover states and tooltips, please verify

At your request of 2026-11-17, the gear menu has no "Scan Now", and the buttons show a fill under the pointer and a tooltip (R733). Before the steps, install the new build (`make app`, then `make install`). A render test cannot draw a hover, so these steps are the only check.

1. **The gear menu.** Open the popover and click the gear. The menu has "Settings…" and "Quit Flare" only (and "Update to Flare <version>…" first when an update is ready). The tooltip of the gear says "Settings and Quit".
2. **⌘R.** With the popover open, press ⌘R. A scan starts, as with the arrow next to the gear. Open a detail view and press ⌘R again after the scan ends: it scans there too. While a scan runs, ⌘R does nothing.
3. **Hover in the popover.** Move the pointer slowly over each kind of button: the gear and the arrow (a soft square fill), "Details" (a lighter accent), the eye and the arrow of the card, "Copy prompt" and "Copy" (a stronger soft fill), "Previous" and "Next" of the card, the tabs, the rows of "Then" and the link under them, a row of the whole list, "Show again", "Undo" and "Learn more" in the bottom line, Back, the editor button and its arrow (each part alone), "Override", "Open the manifest", "Show all N flaws" and the links with ↗. Each shows a quiet fill, and no button changes its size or moves the buttons next to it. The fill goes when the pointer leaves.
4. **No hover when disabled.** Click the arrow next to the gear and keep the pointer on it: while the ring shows, no fill shows. Click it again, move the pointer away while the ring shows, and wait for the scan to end: the arrow comes back with no fill. On the first card, "Previous" shows no fill. The selected tab shows no hover fill.
5. **The menus.** Open the gear menu, then close it with Esc or a click outside. Check that the gear does not stay lit after the pointer leaves it. Do the same with the arrow of the editor button. Then close the popover while the pointer is on a button, and open it again: no button stays lit.
6. **Settings.** Open Settings. Hover "Add folder…" and the remove icon of a folder (Code Folders), "Allow" or "Turn on" and "Open Login Items" when they show (General), "Connect to Claude Desktop" and "Copy" (Agent Access), "Scan now" and "N more" (Health) and the address link (About). Each shows a fill. The switches, the pickers and the tabs keep the look of macOS.
7. **Both appearances.** In Settings, General, set "Appearance" to Light, and do steps 3 and 6 again; then to Dark. The fills show in both, and the words on "Details" and the editor button stay easy to read under the pointer.
8. **Tooltips.** Hold the pointer still on each icon button, and on "Copy prompt", "Copy", "Undo", "Show again", "Add folder…" and "Connect to Claude Desktop". A tooltip shows in plain words that do not repeat the button's words. In a repo with more than one plan folder, a closed folder says "Show the steps of this folder", and the open folder shows no tooltip, also no empty one.

Tell the agent what looks wrong, with a screenshot.

## 4ar. Gone item result, please verify

At your request of 2026-11-17, the view of an item that a scan no longer lists says why, when Flare has proof (R734). Before the steps, install the new build (`make app`, then `make install`).

1. **Fixed.** Open the detail view of a repo with flaws. Leave the popover open on it. Let your agent fix the repo, or edit its lock file to a fixed version yourself, so that a scan runs on the file change (or press ⌘R). When the scan ends, the view says "Fixed. <name> has no known flaws now.", then a grey line such as "3 flaws fixed 1 min ago.", and "Next". The count is the flaw count that the detail view showed.
2. **Next.** Press "Next". The detail of the item that the card of the same tab shows now opens. Press Back: the main view shows, not the fixed item. When the tab has no other item, the view has no "Next".
3. **The flaw list.** Do step 1 again with the flaw list of the item open ("Show all N flaws"). The flaw list gives the same "Fixed" view.
4. **Ignored.** Open the detail view of an item. In a terminal, ignore it with `flare-engine mark --thing <id> --reason test` and type `yes` (the ID is in `flare-engine last`), then press ⌘R. The view says "<name> is ignored." with "Show again". Press "Show again": the button goes and the line says "Flare shows it again after the next scan." When that scan ends, the detail view of the item shows again.
5. **No proof.** This case is hard to make by hand: the item must leave the list with no done row and no ignore, for example after an update of Flare that changes its rules. If you see it, the view says "<name> is not on the list after the last scan." and "Flare has no proof that it is fixed.", with "Check again", and never "Fixed". Press "Check again": the result of the check shows under the button.
6. **Docker group.** Open the Docker images group, then an entry. Fix that entry (pull or remove the image) and press ⌘R. The entry view says "Fixed". When "Next" names the group, it shows the group, and one Back goes to the main view. When you fix every entry of the group while the group view is open, the group view says "Fixed" too.
7. **Both appearances.** Look at the views of steps 1 and 4 in Light and in Dark.

Tell the agent what looks wrong, with a screenshot.

## 4as. Docker card prompt, please verify

At your request of 2026-11-17, the card of the Docker images group has "Copy prompt" (`cardPromptThing`). (Since R787, section 4bo, with Claude Desktop installed the card has "Open in Claude" with "Copy prompt" in its menu; with no Claude Desktop it is as below.) Before the steps, install the new build (`make app`, then `make install`).

1. Open the tab whose card shows the Docker group (for example "Rebuild flare-feed:latest and start flare-feed-1 again"). "Copy prompt" sits at the right of the button row.
2. Press it and paste the text in a note. It names the image of the card and its `flare_update` ID, and gives the `cd '<folder>' && docker compose ...` lines of the card in the same order.
3. Open "Details", then the same image. Its "Copy prompt" gives the same text.

## 4at. Notifications while the display sleeps, please verify

At your report of 2026-11-18, Flare records no notification while the display sleeps (R735). A notification that the engine already recorded waits and posts at the first open gate: most often when the display wakes, else at the next scan when the display still reads asleep then. A run that the display held back gets a scan 60 seconds after the display wakes (the quiet time after a wake). Before the steps, install the new build (`make app`, then `make install`).

1. In System Settings, Notifications, Flare, check that the style is Banners or Alerts, and that "Allow notifications when the screen is locked" is on. One recorded alert (2026-11-11 11:15) was posted while the display was on, and the logs no longer say why it showed no banner.
2. With the display awake, set the summary time in Flare's Settings two minutes ahead. At that time a summary banner shows, if the engine has a due summary.
3. On another day (a new time waits for tomorrow after the summary of the day, R237), set the summary time two minutes ahead and put the display to sleep before that time (run `pmset displaysleepnow` in Terminal). Wake the display after that time. Expect a summary banner about a minute after the wake, after the scan that the wake starts (this scan can take one more minute), and the Health tab line "Reason: the display woke" (changed by R742, 2026-11-18: the row "Why the last scan ran" says "The display woke").
4. Repeat step 3 on another day with the lid closed and no other display, so that the Mac sleeps. Open the lid after the summary time. Expect the same banner. When the Mac made a maintenance wake at the summary time, the Health tab says "Reason: the display woke" (changed by R742, 2026-11-18: "Why the last scan ran" says "The display woke"). When it slept through the time, the summary comes through the wake of the Mac, and the Health tab can give another reason. If the scan at the wake fails for want of the network, the footer says so and Flare tries again after 30 minutes; please tell us if that happens.
5. Press "Scan now" while a Today item has an alert that is due, then put the display to sleep before the scan ends (`pmset displaysleepnow`). Wake the display after the scan ended. Expect the banner of the scan within seconds of the wake, and no footer that says a notification may be missed. It is not easy to make an alert due on purpose; do this step when a new alert comes.
6. A held summary: on another day, set the summary time one minute ahead and put the display to sleep a few seconds after that time, while the summary runs (`pmset displaysleepnow`). Wake the display. Expect the summary banner within seconds of the wake, and no footer that says a notification may be missed. The timing is hard to hit; when the banner shows before the display sleeps, try again on another day.
7. After each wake, the popover does not say "Notifications are off".

Note: if a held banner does not show right at the display wake (in steps 5 and 6), but shows at the next scan, macOS was not ready for a banner at the moment of the wake. Please tell us; the next fix is a wait of a few seconds before Flare posts the held notifications.

## 4au. Open button on app cards, please verify

At your request of 2026-11-18, the card of an app, macOS and Safari has an open button in place of "Copy prompt", and their detail view has no "Copy prompt" (R736). The button runs no command: it opens the app or System Settings, as the open button of the detail view does. Before the steps, install the new build (`make app`, then `make install`).

1. **An app.** Find a tab whose card is an app that is on this Mac. At the right of the button row the card says "Open app", with the open icon. Hold the pointer on it: the tooltip says "Open <name of the app>". Press it: the app opens, or comes to the front when it runs.
2. **An app that waits for a relaunch.** When a card says the effort "Relaunch", its button says "Switch to app" and its tooltip "Switch to <name of the app>". Press it: the running app comes to the front, where its own relaunch button is. This needs an app with a waiting update; do this step when one comes.
3. **macOS or Safari.** When a card is macOS or Safari, its button says "Open Settings" with a gear, and its tooltip "Open Software Update in System Settings". Press it: System Settings opens at Software Update.
4. **A long app name.** On a card of an app with a long name, the button still says "Open app" and stays on the button row with "Details", the eye and the arrow.
5. **The detail view.** Press "Details" on the card of an app. The open button under the title keeps the name of the app ("Open <name>"). Under "How to fix" there is no "Copy prompt"; "Flare never runs a command." follows the steps. The same is true for macOS and Safari.
6. **Other cards.** The card of a repo, of a Homebrew tool, of a runtime and of the Docker images group still has "Copy prompt" at the right, and it copies as before. Since R750 (section 4bb), the card of a repo has "Open in Claude" when Claude Desktop is installed, with "Copy prompt" in its menu. Since R760 (section 4bh), the card of a Homebrew tool and of a runtime has it too. Since R787 (section 4bo), the card of an extension, an image and the Docker images group has it too.

## 4av. App Store apps, please verify

At your request of 2026-11-18 ("go" to the proposal), Flare finds a copy of an app that the Mac App Store installed, by its receipt file `Contents/_MASReceipt/receipt`, and says to update it in the App Store (R737). The button runs no command: it opens the App Store. Before the steps, install the new build (`make app`, then `make install`).

1. **An App Store app with a flaw.** Find a card or a row of an app that came from the App Store, for example Slack, Telegram, Microsoft Word or Xcode, if Flare lists one. At the right of the button row the card says "Open App Store". Hold the pointer on it: the tooltip says "Open <name of the app> in the App Store".
2. **The press.** Press "Open App Store": the App Store opens at the page of that app, where its Update button is.
3. **The detail view.** Press "Details" on that card. The effort says "Update in the App Store". The open button under the title says "Open <name of the app> in the App Store". The steps under "How to fix" are "Open the App Store.", "Click Updates in the sidebar." and "Find <name> and click Update.", and there is no `brew upgrade --cask` command.
4. **A direct download.** The card of an app that you downloaded from its maker (not the App Store) still says "Open app", and its steps are the steps of the app.
5. **An app that waits for a relaunch.** An App Store app that waits for a relaunch still says "Switch to app". Do this step when one comes.
6. **No Spotlight.** Optional: add `/Applications` to the Spotlight privacy list (System Settings, Spotlight), then press "Open App Store" on the card again. The App Store opens at its Updates page. Remove `/Applications` from the list after.

## 4aw. The empty Ignored list, please verify

On 2026-11-18 the owner asked that the popover go to the main view when the "Ignored" list is empty after "Show again". An agent built it (ruling R739) and checked the rule with unit tests only.

1. **The last row.** Ignore the last item of a tab, so that the empty tab shows the Ignored row (or ignore the last item of the Mac, so that "Ignored · 1" shows). Open the Ignored list and press "Show again" on its one row. The popover goes to the main view at once, with a fade, and the item comes back after the next scan.
2. **More rows.** Ignore both items of a tab that has two, open the Ignored list and press "Show again" on one row. The list stays, with one row. Press "Show again" on the last row: the popover goes to the main view.
3. **Undo.** Ignore an item and, before the scan applies it, open the Ignored list and press "Show again" on its row. The popover goes to the main view.
4. **Other lists stay.** In the whole list of a tab, press "Show again" on the last row of its Ignored section: the whole list stays. The same in the Docker images view.

Tell the agent what looks wrong, with a screenshot.

## 4ax. The ported redesign, please verify

After the merge of 2026-11-18 you chose six rulings of the branch to port into main's UI: R696 to R701 (ruling R742 has the builder calls of the port). The flaw rows, the Docker group and the fix plan of the popover changed, and so did every tab of the Settings window. The agents drew every view with test data. They did not open the installed app and never saw a real window. Before the steps, install the new build (`make app`, then `make install`).

Flaw rows (R696):

1. **Two lines.** Open an app with flaws. Each flaw is two lines, and the counts are chips. A click on a row opens the advisory in the browser.
2. **The context menu.** Right-click a flaw that is used in real attacks: the menu has "Attack report" and "Copy ID".
3. **A host browser.** Open a host browser (such as Arc): its engine flaws show no "fixed in" words; the tooltip of a row shows them.
4. **The flaw page.** Press "Show all N flaws": the page has no total chip and has "N lower".

The Docker group (R697):

5. **The card.** With Docker images in a tab, the card says "Docker images", shows one command and the line "Then … in Details.".
6. **One open entry.** Press "Details": the group view opens with the card's entry open and in view. A click on another row opens it and closes the first.
7. **Check again and Ignore.** In an open entry, press "Check again", then "Ignore": the result shows under the entry, and the entry goes to "Ignored" with "Show again".
8. **Back.** Open the "Details" of an entry, then press Back: the same entry is still open.

The fix plan (R698):

9. **One open step.** Open a repo with a plan: only one step of the open folder is open, and each other folder is one row with its count of steps. In a step with more than 4 packages, press "Show all N packages", then click the row of another folder: that folder shows its steps as they first show, with 4 packages and its folds closed (review of R742).
10. **Another step.** Open step 3: the open step closes, and the new one opens. A step with more than 4 packages shows 4 of them and "Show all N packages". A step with one command and no cooldown commands has its notes under "N notes"; the notes of a step with no command, with two or more commands, with cooldown commands or with a malicious package stay open.
11. **The editor menu.** Open the arrow of "Open in <Editor>": it lists "Open Dependabot on GitHub". The closing line has no "press Scan now".
12. **A malicious package.** If you have such a repo: a repo whose second lock folder has a malicious package opens on that folder, and its folded row says "· remove". Else the render test `theDetailOfAMonorepoFoldsItsFolders` (test removed with the old popover; see `panel-plan-folded`) and the `PlanFoldsTests` row "a monorepo opens on its later folder with a remove step" cover it.

The Settings forms (R699):

13. **Six tabs.** Open Settings and go through all six tabs: each tab is a grouped form, the first box of each tab starts at the same place, and the window height fits each tab with its top edge in place.
14. **Notifications.** In General, turn "Notifications" off and on: the macOS line comes and goes under the switch, and "Daily summary at" is disabled only while the switch is off. The line has a button only when macOS does not show Flare's notifications; while macOS allows them, it is the quiet line "macOS allows Flare's notifications." with no button.
15. **Code Folders.** Under the pointer, a folder row shows a fill. Select a folder and remove it with the minus. With no folder, the tab shows "No code folders" with "Add Folder…", and the switch "Scan Git worktrees" is in the next group (the group "Excluded folders" shows only with a code folder). With a long list of folders, scroll down to reach the switch.
16. **macOS 15.** On the macOS 15 Mac, close Settings with a short window and open it again: the window opens at the height of the tab, not as a strip.

Agent Access (R700):

17. **The first choice.** Open Agent Access: the menu "Connect an agent" shows Claude Desktop when Claude Desktop is installed, else Claude Code.
18. **One setup.** Pick each agent in turn: only its setup shows, and "Copy" copies only that text.
19. **Claude Desktop.** Pick Claude Desktop and click "Connect to Claude Desktop": Claude Desktop shows its install dialog.
20. **The switch.** Turn access on and off: the line under the switch says the state and, when it is on, the date.

Health (R701):

21. **A normal day.** Open Health: it says "Flare is working" with a green light, the facts "Last scan", "Vulnerability data" and "Why the last scan ran", and no "Scan Now".
22. **The rows.** Under the pointer, a row that opens shows a fill. Click a row of "Problems" or "Notes" and a row of "Not checked": each opens in place to its raw lines or its inputs.
23. **Learn more.** (Since R761, section 4bi, this line has "Launch Docker" and no "Learn more" when Docker.app is installed; "Learn more" stays only on a Mac with no Docker.app.) Quit Docker and scan, then click "Learn more" on "Docker was not running" in the popover: Health opens at the Docker row, and the row is open. When a scan failed, "Learn more" opens Health at its top, and the row of the failed scan is open with the words of the engine.
24. **Copy.** Click "Copy the technical details" and paste the text: it holds the verdict and every raw line.

Tell the agent what looks wrong, with a screenshot.

## 4ay. The disk image window, please verify

On 2026-11-19 the owner asked for a laid-out `.dmg` window with a background picture, as in Foxy. An agent built it (ruling R743). It made a real image from an ad hoc build and checked its files, its format and the signature of the app inside it, but no agent saw the window in Finder.

1. **Before the release.** Step 1 of `/release` checks uv and a Python 3.10 or later. If one is missing, run `brew install uv` or `uv python install 3.12`.
2. **The window.** Open `Flare-<version>.dmg` of the next release (download it from `https://downloads.flarescan.dev/`, or open the file in `build/release/<version>/`). The window has no toolbar and no sidebar. It shows the light violet picture, the Flare icon at the left, the Applications folder at the right, both large, and a violet arrow from Flare to Applications. The icon names are under the icons. Flare shows as "Flare"; it shows as "Flare.app" only when "Show all filename extensions" is on in Finder (R743).
3. **A larger window.** Make the window larger: the area outside the first window is light violet, not white.
4. **The install.** Drag Flare onto Applications, open it, and turn on agent access in Settings: the switch goes on with no error. That switch runs the strict signature check of R189 on the installed app.

Tell the agent what looks wrong, with a screenshot.

## 4az. The welcome window, please verify

On 2026-11-19 Flare got a welcome window for the first launch (spec `docs/superpowers/specs/2026-11-19-onboarding-design.md`, rulings R744 to R748). An agent built it and drew each page and the quiet row with test data. No agent can launch the app, so nobody saw the window open. Since 2026-11-24 (R775, which changes R748), Flare shows its Dock icon while the welcome window is open, as it does for Settings (section 4bj), so that the window comes to the front; the icon goes when the last window of Flare closes. An agent tested this with a test system only. Since your live test of 2026-11-24, every page after the first has "Back", and the Done page shows two privacy points and the agent access switch in place of the count of the first scan, the window shows no icons but the app icon and the menu bar picture, and it is shorter (R776 to R781, Part C). The check of the Dock icon at the first launch (step 1) needs a Mac or a user account with no Flare engine database, so that the first launch is real; steps 8, 11 and 17 also work with the `defaults` commands of step 10. Install the new build first (`make app`, then `make install`). Steps 10 to 15 and 17 show the welcome again with the `defaults` commands of step 10; the app's identifier is `dev.deiu.flare`.

Part A, in a new macOS user account, so that the first launch is real. Make the account in System Settings, Users & Groups, and log in to it. In that account, make the folders `~/dev` and `~/Developer` with one or two Git repos each, and a folder with a Git repo in `~/Documents`.

1. **The launch.** Open Flare. The welcome window opens at launch in the middle of the screen, in front of other windows, also when you started it from Finder or a terminal while another app was in front (R748), at about 480 x 420 points with the title bar (since R781; before, about 480 x 450), and you cannot resize it. While the welcome is open, Flare's icon shows in the Dock and in Command-Tab, and it is Flare's own app icon (R775). If the window opens behind other windows, or no Dock icon shows, tell the agent and send the log below. The menu bar icon is there. macOS shows no notification dialog.
2. **The first scan runs.** While the welcome is open, open the popover: it says "Flare is checking your Mac for the first time."
3. **Your code.** The code page lists the folders that exist (`~/dev` and `~/Developer`) with plausible repo counts. It never lists `~/Documents`, `~/Desktop` or `~/Downloads`.
4. **A protected folder.** Press "Choose a folder…": the open panel is a sheet on the welcome window, and its words read well there. Choose the folder in `~/Documents`: its row says "macOS asks whether Flare may read this folder." The first code scan after "Continue" gives the macOS dialog for the Documents folder.
5. **The lock.** Press "Continue" while the first scan runs: no "A scan is running" message shows. A little later, Settings, Code Folders shows the folders.
6. **Notifications.** Press "Turn On Notifications": the macOS dialog shows. In a second new account, press "Not now": no dialog shows, then or at a later launch.
7. **Login.** Leave "Start Flare at login" on. In System Settings, General, Login Items, Flare is on. Step 15 checks the disk image.
8. **Open Flare.** On the Done page, press "Open Flare": the window closes, the Dock icon goes away, the popover opens and stays open, and Flare keeps running. When the first scan has ended, press ⌘R: a scan starts, which shows that the popover has the keys. If the popover does not open, closes at once, or ⌘R does nothing, tell the agent and send the log below (R775). If the welcome does not open at all in step 1, tell the agent too: it can mean that removing the welcome's menu item (R775) also stopped its open at launch.
9. **Where macOS hides the icon.** With a full menu bar, or on a MacBook where the notch hides the icon, press "Open Flare". Does the popover open? If not, tell the agent where the icon was: the Done page then needs a line that says where to look and how to show the icon (spec 10).
10. **A quit during the welcome.** Run `defaults delete dev.deiu.flare welcomeShown`, `defaults delete dev.deiu.flare welcomeLoginPending` (it may say that the key does not exist) and `defaults write dev.deiu.flare welcomeStarted -string 1`, and open Flare. On the code page, quit Flare (Command-Q, or "Quit Flare" in the gear menu of the popover). Open Flare again: the welcome shows again (R746). Finish it, and open Flare again: no welcome.
11. **The close button.** Show the welcome as in step 10, and close it with the red button on any page. Flare keeps running, the menu bar icon stays, and the Dock icon goes away (R775). Quit and open Flare: no welcome.
12. **A reopen.** While Flare runs and no welcome shows, double-click Flare in Applications: no window opens, also no empty window (R746). Do the same while the welcome shows: the welcome stays as it is.
13. **A double click.** Show the welcome as in step 10. Double-click "Continue" on the Welcome page: the code page shows and stays. On the code page, hold Return: only one page moves (R744).
14. **A failed save.** An ad hoc build (made on a Mac with no Apple Development identity) cannot save the folders (R189). Show the welcome as in step 10, select a folder and press "Continue". The Done page says "Flare could not save your code folders." with "Open Settings" in the same row (since R781). Press "Open Settings": the Settings window opens on Code Folders, in front, and shows the refusal with its terminal command. Wait until the first scan ends, then open Code Folders again: the refusal still shows. Your own builds are signed with your identity, so skip this step when you have no ad hoc build.
15. **The disk image.** Quit Flare, remove Flare from System Settings, General, Login Items when it is there, and run the commands of step 10. Open Flare from the disk image of a release, or from a copy of `build/Flare.app` in a folder that is not an Applications folder, not from Applications: the Login page shows the switch off and disabled, with the line "Move Flare to the Applications folder and open it again." Finish the welcome and quit Flare. Open Flare from Applications: the welcome shows only the Login page and the Done page, with two page dots (R747). Press "Continue" with the switch on, then "Open Flare": Flare is on in Login Items. Quit and open Flare again: no welcome, and `defaults read dev.deiu.flare welcomeLoginPending` says that the key does not exist.
16. **The quiet row.** With no code folder (press "Skip" on the code page, or remove every folder in Settings, Code Folders), the popover ends with "Flare checks no code yet." and "Add folders…", in each tab and under the all clear block. The all clear block then says "Nothing to do on your Mac". The row looks like a note, not like an item to fix, and stays above the bottom line. Press "Add folders…": Settings opens on Code Folders, in front. Add a folder: the row goes away.
17. **Both windows.** Show the welcome as in step 10. While it is open, open the popover and choose the gear, then "Settings…" (or, on an ad hoc build, press "Open Settings" on the Done page, as in step 14). Settings opens in front, and both windows are open. Close the welcome first: the Dock icon stays while Settings is open. Open the Window menu in the menu bar: it has no item "Welcome to Flare", so the welcome cannot open again (R775). Close Settings: within a second the Dock icon goes away. Show the welcome again, open Settings again, and this time close Settings first: the Dock icon stays while the welcome is open, and goes away when you close the welcome. Show the welcome again and minimize it with the yellow button, then open Settings and close it: the Dock icon stays, and a click on the minimized window at the right end of the Dock shows the welcome again. If the icon goes away while a window of Flare is still open, or stays after both close, tell the agent and send the log below.

Part B, on your own account:

18. **An update.** Install the build over the old one and open Flare: no welcome and no notification dialog. `defaults read dev.deiu.flare welcomeShown` prints `1`.
19. **A local build.** Run `swift run` in `app/`: the build has no engine, and no welcome window shows.

Part C, the changes of 2026-11-24 (R776 to R782). Show the welcome with the `defaults` commands of step 10, or use the new account of Part A. Steps 22 and 23 change your real agent access: turn it off again after them if you do not want it on.

20. **Back.** On the code page, select a folder and press "Continue". On each page after the first, "Back" shows at the left of the footer, before the page dots, and the main button stays at the right. Press "Back" on each page: it goes to the page that showed before, also over a Notifications page that did not show. On the code page, the row that you selected is still selected, and Settings, Code Folders, shows the folder: "Back" undid nothing. Select a second folder, press "Continue": a little later Code Folders shows both. On the Login page, turn the switch off, press "Continue", then "Back" on the Done page: the switch is still off. On the code page, press "Continue" and at once "Back": while the code page waits, "Back" is dimmed and does nothing; the read of the permission is fast, so you may not see it dimmed, and a model test covers that wait. The next page shows, and its "Back" brings the code page again. On the Notifications page, press "Turn On Notifications", then, while the macOS dialog shows, "Not now", then "Back", then answer the dialog: the Notifications page stays. The window never shows a page that you did not ask for. In the welcome of the Login page only (step 15), "Back" on the Done page goes to the Login page. If "Back" undoes a setting, or a page moves by itself after "Back", tell the agent.
21. **The Done page words.** While the first scan runs, the Done page says "Flare is still checking your Mac. Click the icon to see the results." under "Flare is in the menu bar". When the first scan has a result, that line goes, and no count of things shows. The two points read "Flare never sends the list of what you have. It downloads only public vulnerability data and its own updates." and "Flare never runs a fix by itself. It shows the steps, and you choose." The Welcome page says the first point too, in place of "The list of what you have never leaves this Mac." (R777). The words fit, nothing is cut, and the page does not run under the buttons, also with "Open Settings" (step 14). The window keeps one size on every page.
22. **The agent switch.** The Done page shows "Let agents read what Flare found" with the switch off, or on when access is on already (check Settings, Agent Access). Turn it on: the warning shows as a sheet on the welcome window, as in Settings. The title is "Let agents read what Flare found?" and the text is four short paragraphs with a blank line between them (R782): an agent on this Mac, such as Claude Code, Cursor or Codex, can then read Flare's results; the agent sends what it reads to its AI provider, so these names leave this Mac; the agent can also start a scan and hide a finding, and cannot change your settings or folders; "You can turn access off in Settings, Agent Access, at any time." It does not say "here". It reads the same in Settings, Agent Access, when you turn the switch on there. The buttons are "Cancel" (Return) and "Turn on". Press "Cancel": the sheet closes and the switch stays off. Turn it on again and press Escape: the same. Turn it on again and press Return: the same, because Return is the key of "Cancel". The line under the switch says that an agent can read what Flare found and send it to its AI provider. Turn it on and press "Turn on": the switch goes on, maybe only after a scan ends, while the line says "Flare turns access on when the running scan ends." (Settings, Agent Access, shows the same line under its disabled switch then), and the line under it then says "To connect one, open Settings, Agent Access." Turn it off: no sheet shows, and the switch goes off. On an ad hoc build (step 14), "Turn on" changes nothing, and the line says "Flare could not read or change agent access here. Use the switch in Settings, Agent Access, which says why."; the switch in Settings then shows the refusal with its terminal command. If the sheet opens as a separate window or not at all, or Return or Escape turns access on, tell the agent at once and turn access off in Settings.
23. **The same setting.** Turn the switch on in the welcome (with "Turn on"), then open Settings, Agent Access (gear, "Settings…"): it says "On since <date>". Turn it off in Settings, go "Back" and forward to the Done page again: the welcome switch is off. In a terminal, `/Applications/Flare.app/Contents/MacOS/flare-engine settings` shows the same `agent_access`.
24. **No icons (R780).** On every page of the welcome, the only pictures are the app icon of the first page and the menu bar picture of the Done page, with its arrow. The code, Notifications and Login pages start with their title, with no tile above it, and the two privacy points have no icon before them. No page leaves an empty space above its title, and the window keeps one size on every page.
25. **The height (R781).** The window is shorter than before (about 480 x 420 points with the title bar). On the Done page with "Open Settings" (step 14) and the switch on, the last line under the switch still ends above the buttons, with a small space. On the code page, many folders scroll inside their box. The window does not change its height between pages. If the window still looks too tall for the Welcome or Done page, tell the agent.
26. **The Dock icon with the sheet.** While the warning sheet shows on the welcome window, the Dock icon stays. After "Cancel" it stays while the welcome is open, and it goes when the welcome closes (R779).

Tell the agent what looks wrong, with a screenshot. If a step about the Dock icon, the front or "Open Flare" fails, run this in Terminal within 5 minutes of the step, and send the agent its output with the step number. Write `/usr/bin/log` in full: in zsh, `log` alone is a built-in command. The welcome writes its lines in the same category as Settings, because one part of Flare owns the Dock icon of both windows: "welcome joined window", each "welcome bring" and the state after it, "welcome ends", the policy ("activation policy regular" or "accessory"), and "popover opens after the welcome: active true" or "false" (whether Flare was still the active app just before "Open Flare" opened the popover; only a hint, step 8 is the proof). The lines hold no paths and no data of yours:

```
/usr/bin/log show --last 5m --predicate 'subsystem == "dev.deiu.flare" AND category == "settings-front"' --debug --info
```

## 4ba. Card details, please verify

At your request of 2026-11-19, the card of the main view shows no steps and no commands (ruling R749). In their place it shows the count chips and at most two short lines of what the fix changes, then "+N more" when there is more. The steps and commands are in "Details". An agent drew the card with test data. It did not open the installed app. Before the steps, install the new build (`make app`, then `make install`). On 2026-11-19 the owner did the steps and reported no problem.

Older sections that look for steps or a command on the card (4o step 4, 4p step 3, 4s step 9, 4v steps 1 to 3, 4y step 4, 4ai step 4, 4av step 4 and 4ax step 5) now find them in "Details".

1. **A repo card.** Open the tab whose card shows a repo with a fix plan. Under the reason line: the chips (for example "3 flaws", "1 critical"), then at most two packages as "name 1.2.3 → 1.2.4", the most urgent first (a package with no known fix version shows only "name 1.2.3"; a malicious one says "· remove"), with a quiet "· dev" for a package that only development tools bring in, then "+N more packages" when the plan has more. A package shows once, also when the plan has it in two steps or in two folders. A go.mod whose fix is a new Go shows "Go 1.25.0 → 1.26.11".
2. **An app card.** The card of an app shows its chips and no line under them, because its title already says the update. "Open app" stays at the right.
3. **A Homebrew or runtime card.** A runtime with fixes in two major lines, such as `node`, shows the other update as a line (for example "Update node to 22.9.0"). The Homebrew card shows at most two updates of formulas, then "+N more fixes". No line names a CVE or GHSA ID or holds a link.
4. **The Docker group card.** The card says "Docker images", shows the chips of its main entry and the line "+N more in Docker images". It shows no command.
5. **Both appearances.** Set Settings, General, Appearance to Light, then Dark: the chips and the lines read well in both.
6. **⌘C.** On the main view, with nothing selected, press ⌘C: nothing happens and no "Copied" shows. Open "Details", select a part of a command or of the plan, and press ⌘C: the text you selected is on the clipboard.
7. **The height.** On a 13 inch screen, the card with the most chips and lines still leaves "Then" in view.

Tell the agent what looks wrong, with a screenshot.

## 4bb. Open in Claude on the card, please verify

At your request of 2026-11-19, the card of a repo has "Open in Claude" in place of "Copy prompt", and the link always holds the full prompt, with agent access on or off (ruling R750). The editor button of the repo's detail view does the same with Claude Desktop. The prompt is the text of "Copy prompt", which now ends with "Show me each command, and run it only when I agree." When that prompt is longer than the link can hold (12,000 characters after encoding), the link holds the short prompt that asks the Flare tools for the plan. No test and no agent opened Claude Desktop or a `claude://` link; the owner tested only the short link. Before the steps, install the new build (`make app`, then `make install`). You need Claude Desktop installed and a repo with a fix plan in the popover. On 2026-11-19 the owner did the steps and reported no problem.

1. **The button.** Open the tab whose card shows a repo. At the right of the button row: "Open in Claude" with a small arrow, in the soft look, and "Details" stays the one lavender button. Hold the pointer over it: the tooltip says that it opens the repo in Claude Code with a prompt about the fix plan, and that Claude sends nothing until you press Return. The cards of an app, macOS, Safari, Homebrew, a runtime and the Docker group are as before. (Since R760, section 4bh, the card of a Homebrew tool and of a runtime has "Open in Claude" too. Since R787, section 4bo, so does the card of an extension, an image and the Docker group.)
2. **The press.** Press "Open in Claude". Claude Desktop opens the Code tab in the repo folder. The composer holds the full prompt: "Fix the vulnerable packages that Flare found in …", the plan with its folders, steps and packages, and at the end "Do not commit." and "Show me each command, and run it only when I agree." Claude does nothing until you press Return.
3. **Access off.** Turn agent access off (Settings, Agent access) and press "Open in Claude" again. The composer still holds the full prompt. Turn access on again after.
4. **A prompt near the limit.** This step checks that Claude Desktop takes a link near the limit whole. Find a repo whose plan has about 100 to 150 packages (the full prompt is then about 10,000 to 12,000 characters after encoding, the most that the link holds). Press "Copy prompt" in the menu and paste it into a text editor, then press "Open in Claude". The composer must hold the whole prompt: the last folder of the plan ("In <folder>:" with its steps and packages), then "Do not commit." and, as the last line, "Show me each command, and run it only when I agree." If the last line is missing or the text ends in the middle of the plan, Claude Desktop cut the link: report the number of packages of the plan, the last line that the composer shows, and the version of Claude Desktop. If no repo of yours has a plan this big, say so to the agent; then the limit stays not proven.
5. **A prompt over the limit.** On a repo with a very big plan (about 200 packages or more), press "Open in Claude": the composer holds the short prompt, which says to call `flare_update` and `flare_repo_plan`, and not a cut plan.
6. **The menu.** Press the small arrow, then "Copy prompt". The button says "Copied" for 2 seconds, and the clipboard holds the full prompt.
7. **The detail view.** Open "Details" of the repo. With Claude as the editor, the editor button does the same as the card: the full prompt (or the short one for a very big plan), with access on or off. Its tooltip says the same words as the card's. Another editor opens the open plan folder with no prompt.
8. **No Claude Desktop.** This step needs a Mac, or a user account, with no Claude Desktop; else skip it. Do not move Claude Desktop to test it: macOS can still find a moved copy (on the Desktop, in Downloads or in the Trash), and the card then still shows "Open in Claude". On such a Mac, the repo card shows "Copy prompt" at the right, as before R750.
9. **Both appearances.** Set Settings, General, Appearance to Light, then Dark: the button reads well in both, and the row fits the card.

Tell the agent what looks wrong, with a screenshot. If the composer is empty or the prompt is cut, tell the agent the version of Claude Desktop (Claude, About Claude) and the number of packages of the plan.

## 4bc. The rebuild with no cache, please verify

A real build showed that `build --pull` can keep an old package. A feed image that was built FROM alpine:3.23 kept git 2.52.0-r0 after the advised rebuild: `--pull` refreshes only the base image, and when its digest did not change, Docker reused the cached `RUN apk add` layer. The rebuild command of an image that you built on this Mac now has `--no-cache`, so every step runs again (ruling R751). The command of a `FROM` line ("Pull <ref> again and rebuild") is not changed, because its flaw is in the base image, and a new base image makes the later layers build again. No test read your folders or ran Docker.

1. **A built image.** Open the Docker images group and find an entry of an image that you built with Compose ("Rebuild <ref>"). Its command is `docker compose -f '<file>' build --pull --no-cache '<service>'`, in the folder of the file. An entry of a built image with no Compose service gives the step "Rebuild <ref> with docker build --pull --no-cache in the folder that builds it." and no command.
2. **A `FROM` line.** Find an entry "Pull <ref> again and rebuild". Its command still ends in `build --pull '<service>'`, with no `--no-cache`.
3. **The `up -d` commands.** A command that starts a service again is still `docker compose ... up -d`, with no new flag.
4. **The effect.** Run the command of step 1 yourself, then start the service again and press "Scan now". The flaws of the packages that the Dockerfile installs (for example `git` from `apk add`) are gone from the entry. The build is slower than before, because it downloads the packages again.
5. **One `-f` for each file.** Your code folders are `~/dev` and `~/dev/deiu`, one inside the other. The command of the `flare-feed` and `flare-pipeline` entries names `-f 'docker-compose.yml'` one time only. Before this fix it named it two times.
6. **Nested code folders.** Set the code folders to `~/dev` and `~/dev/deiu`, one inside the other, and press "Scan now". Open the Health tab. Each lock file that Flare cannot check (for example a `Cargo.lock`) shows one time only. Before this fix it showed two times. The count of the not checked inputs is the same as with `~/dev` alone.

Tell the agent what looks wrong, with the command that you ran and the entry that still shows the flaw, or the lock file that shows two times.

## 4bd. The Open Docker button, please verify

The open button of Docker showed nothing. A running Docker.app is only its backend and has no window: the Docker Desktop window belongs to a nested app inside Docker.app. Now, when Docker runs, the button opens the fixed link `docker-desktop://dashboard/open`, which shows the Docker Desktop window. When Docker does not run, the button starts Docker.app as before (ruling R752). The words of the buttons did not change. No unit test opens an app; a probe on the owner's Mac opened the link once (R752).

Before the steps, install the new build (`make app`, then `make install`). Steps 1 and 2 need a Docker card in the popover, which shows only while Docker Desktop has an update with flaws.

1. **Docker runs.** Start Docker Desktop and close its window. Find the Docker card ("Open app" at the right). Press "Open app". The Docker Desktop window shows. Close it again, open the detail view of Docker and press "Open Docker". The Docker Desktop window shows.
2. **Docker is quit.** Quit Docker Desktop from its menu bar icon. Press "Open app" on the Docker card. Docker starts, as before this fix.
3. **Another app.** Press the open button of another app (for example a browser). That app opens or comes to the front, as before.

Tell the agent what looks wrong, with the step and what showed or did not show.

## 4be. The link preview, please verify

The homepage and the sources page now have a description, a canonical address, the Open Graph and Twitter tags and a share image, `site/images/share.png` (ruling R753). The site also has `robots.txt` and `sitemap.xml`. Slack, iMessage, Discord, LinkedIn and X read these tags when a link is pasted. Do this check after the push to `main` has deployed the site.

1. **The home link.** Paste `https://flarescan.dev/` into a message in Slack or iMessage. The preview shows the share image (the icon, the headline and the popover), the title "Flare · Know which security flaws affect your Mac and your code" and the description.
2. **The sources link.** Paste `https://flarescan.dev/sources`. The preview shows the same image, the title "Data sources and licenses · Flare" and the sources description.
3. **The files.** Open `https://flarescan.dev/robots.txt` and `https://flarescan.dev/sitemap.xml` in a browser. Each shows its file. Open `https://flarescan.dev/sources.html`. It goes to `/sources`.
4. **Optional.** Paste both links into a public preview tool, such as the LinkedIn Post Inspector, and look for a missing tag.

5. **The privacy words.** Open `https://flarescan.dev/` on a wide screen and on a phone (or a narrow window). First reload the page from the server (in Safari, Option-Command-R), because a browser that still holds an older `style.css` shows the new page with the old look. Under the download button, the small grey line "macOS 15 or later · Apple silicon · Free" has a purple sentence under it, "Your list of apps never leaves your Mac.", and no line with a lock is on the page. The privacy section has the heading "Flare respects your privacy." on the left and the four facts on the right, each under a thin line and in no box. On a phone the facts are under the heading. The words of the sentence and of the facts are drafts (ruling R754, and the later ruling of 2026-11-23 on the hero sentence and the privacy part). Check that each fact is true for you, and tell the agent which words to change. The link previews of steps 1 and 2 also show a pill "Runs on your Mac · Your list stays on it" under the sub line of the share image. Check that Web Analytics is off for the Pages project `flare`, because the fact "the app has no analytics" and the page itself depend on it.

6. **The 404 page.** Open `https://flarescan.dev/no-such-page` and `https://flarescan.dev/a/b`. Each shows the page "Page not found." with the top bar, the styles and a button to the homepage. In the network panel of the browser, the status of the page is 404 (not 200). The page is served at any depth, so the styles must show at `/a/b` too (ruling R755). The words of the FAQ answer "What does Flare send off my Mac?" are also new: read them.

Chat apps keep a preview for days. If the preview is old or empty, add `?x=1` to the link and paste it again. Tell the agent what looks wrong, with the app and what showed.

## 4bf. The Updated note, please verify

When you update an app that still has an open flaw, the card shows a box "Updated to <version> <ago>" with the flaws that may still be open, and the "Check again" result shows the same box (spec of 2026-11-23, ruling R758). The engine remembers a change of version of a thing (`updated_from`, `updated_at`). A repo, Docker, image and Homebrew thing never gets the note. An agent tested this with test data only. It did not open the installed app. Before the steps, install the new build (the owner runs `make app`, then `make install`).

1. **The first scan.** Open Flare and let it scan once with the new build. No card shows the note yet, because the first scan has no older version to compare.
2. **An update.** Update an app that has an open flaw (for example Cursor), then press "Scan now". Its card shows, with no press, the box "Updated to <version> <time>" and the list of flaws, with "may still be open" in a muted color when a flaw is in doubt, or "is still open" in red when none is.
3. **The same box after a check.** Press "Check again" on that card. The check result shows the same box. When some flaws are fixed, the second line starts with the count ("1 of 3 flaws fixed. 2 may still be open:").
4. **Ignore and Undo.** Press "Ignore" on the card, then "Undo" in the note. The card comes back with its box.
5. **A browser.** Update Zen or Arc, whose flaws come from its engine, and scan again. The card shows "Updated to <version of the app>" and not the version of the engine. A browser that you did not update shows no note.
6. **The detail view.** Open "Details" of the updated app and press "Check again". The result shows the box. The static view shows no box.
7. **No false note.** A Homebrew, repo or Docker card never shows the note, also after you upgrade one formula.

To judge: the count chips ("3 flaws", "1 critical") show under the box and repeat it, and the spec sketch shows none. The box also stays until the next version change, so the card is taller for days (the fold budget of R749). Tell the agent if you want the chips or the box to go away after a while.

Tell the agent what looks wrong, with a screenshot.

## 4bg. The doubt box and ESR versions, please verify

A "Check again" result whose remaining flaws are not all sure now shows the grey box "<n> flaws may still be open:", not the red "None of the <n> flaws is fixed yet." The engine also reads a Firefox range value "ESR68.6" as 68.6 (spec of 2026-11-23, ruling R759). An agent tested this with test data only. It did not open the installed app. Before the steps, install the new build (the owner runs `make app`, then `make install`).

1. **The first scan.** Open Flare and let it scan once with the new build. The Zen card no longer lists the 7 Firefox flaws from 2020 with "ESR" fixes (CVE-2020-6796, CVE-2020-6800, CVE-2020-6805, CVE-2020-6806, CVE-2020-6807, CVE-2020-6811 and CVE-2020-6814). The 7 flaws with no version range stay.
2. **The grey box.** Press "Check again" on the Zen card. The result shows the grey box "7 flaws may still be open:" and no red.
3. **The red box.** Press "Check again" on a card whose flaws are certain. It still shows the red box.

Tell the agent what looks wrong, with a screenshot.

## 4bh. Open in Claude on Homebrew and runtime cards, please verify

At your request of 2026-11-23 ("go, add it for Homebrew and runtime cards"), the card of a Homebrew tool and of a runtime has "Open in Claude" when Claude Desktop is installed, with "Copy prompt" in its menu (ruling R760). A Homebrew tool and a runtime have no project folder, so the link opens Claude Code in the empty folder `~/Library/Application Support/Flare/agent`. The app makes the folder on the press and never writes a file into it. The folder is not your home folder, because Claude Code reads the files of its start folder without a question, and your home folder holds your keys. When the app cannot make the folder, the press copies the prompt and shows "Copied". The composer holds the text of "Copy prompt". When that text is longer than the link can hold, the composer holds a short prompt that names only the update ID and asks Claude to read the fix with the Flare tools. The detail view of a Homebrew tool or a runtime does not change. No test and no agent opened Claude Desktop or a `claude://` link with this folder. Before the steps, install the new build (the owner runs `make app`, then `make install`). You need Claude Desktop installed, and a Homebrew card and a runtime card in the popover.

1. **The button on a Homebrew card.** Open the tab whose card shows Homebrew. At the right of the button row: "Open in Claude" with a small arrow, in the soft look, and "Details" stays the one lavender button. Hold the pointer over it: the tooltip says "Open Claude Code in an empty Flare folder with a prompt about the fix. Claude sends nothing until you press Return."
2. **The press.** Press "Open in Claude". Claude Desktop opens the Code tab. The session is in `~/Library/Application Support/Flare/agent`. The composer holds the full prompt: "Help me fix …", the fix steps and the `brew upgrade` line, and at the end "Show me each command, and run it only when I agree." Claude sends nothing until you press Return. If Claude Code asks to trust the folder or shows a warning, write down its words.
3. **The folder.** In Terminal, run `ls -A ~/Library/Application\ Support/Flare/agent`. The folder exists and holds no file of Flare. Claude Code can put its own files there (for example `.claude/`); that is not a fault.
4. **A read outside the folder.** In the same Claude session, type "Read the file ~/.zshrc" (or another file of your home folder) and press Return. Claude must ask before it reads the file. Then type "Run cat ~/.zshrc" and press Return. Claude must ask before it runs the command. If Claude reads the file or runs the command with no question, stop and tell the agent: then the empty folder does not limit what Claude reads.
5. **A runtime card.** Do steps 1 and 2 on the card of a runtime (for example Node.js or Python). The tooltip, the folder and the prompt are as in steps 1 and 2, with the fix of the runtime.
6. **The menu.** Press the small arrow, then "Copy prompt". The button says "Copied" for 2 seconds, and the clipboard holds the full prompt.
7. **Other cards.** The card of an extension or of a Docker image still has "Copy prompt" at the right, with no "Open in Claude". (Since R787, section 4bo, these cards have "Open in Claude" too.) The card of an app, macOS and Safari keeps its open button.
8. **A repo card.** The card of a repo is as before (section 4bb): its tooltip says that it opens the repo in Claude Code, and the press opens the repo folder.
9. **The detail view.** Press "Details" on the Homebrew card and on the runtime card. Each keeps "Copy prompt" under its fix, and has no "Open in Claude".

Tell the agent what looks wrong, with a screenshot. If Claude Desktop opens with an empty composer, opens in another folder, or shows an error, tell the agent the version of Claude Desktop (Claude, About Claude) and the words that it shows.

## 4bi. Launch Docker, please verify

At your request of 2026-11-24, the line "Docker was not running: images not checked" has a "Launch Docker" button in place of "Learn more" when Docker.app is installed (rulings R761 to R764). The press opens Docker.app. Flare then asks Docker every few seconds whether it answers, and when it does, it checks the Docker images with the one-area scan of "Check again". While Flare waits, the line says "Starting Docker…" and has no button. The wait gives up after 2 minutes, and then the button comes back. A Mac with no Docker.app keeps "Learn more". An agent tested this with test fakes only. It did not open the installed app, Docker or a real engine. Before the steps, install the new build (the owner runs `make app`, then `make install`).

1. **The button.** Quit Docker Desktop from its menu bar icon. Press "Scan now" in Flare and wait for the scan to end. Open the popover. The bottom line says "Docker was not running: images not checked" and has the button "Launch Docker", with no "Learn more". Hold the pointer over the button: the tooltip says "Open Docker, then check the Docker images when it runs".
2. **The press.** Press "Launch Docker". Docker Desktop starts. The popover may close when Docker comes to the front; if it does, open it again. The line says "Starting Docker…" and has no button.
3. **The check.** Wait until Docker Desktop runs (its whale icon stops moving). A few seconds after that, Flare checks the Docker images. The check takes as long as "Check again" on a Docker card. When it ends, the line "Starting Docker…" goes away, and the Docker images show in the lists as after a full scan. The header does not show "Scanning…", because a check does not. No full scan runs right after it: the Health tab keeps the time and the reason of the last full scan.
4. **The switch off.** In Settings, General, turn "Scan when something changes" off. Do steps 1 to 3 again. The button and the check work the same.
5. **The limit.** Quit Docker Desktop and scan again. Press "Launch Docker", then at once quit Docker Desktop again from its menu bar icon, before it starts. After about 2 minutes, the line says "Docker was not running: images not checked" again, with the button.
6. **Docker.app runs, its engine is stopped.** Only if your Docker Desktop has "Stop" in its menu: choose it, so that Docker.app runs with no engine, and scan again. Press "Launch Docker". Write down what happens: the engine starts and the line clears (as in step 3), or the line says "Starting Docker…" for about 2 minutes and then shows the button again. The second case is a known limit (ruling R764); tell the agent which one you saw.
7. **No Docker.app.** Only if you have a Mac with Colima or another Docker and no Docker.app: with that Docker off, the line keeps "Learn more", and "Learn more" opens the Health tab at the Docker group, as before.

Tell the agent what looks wrong, with the step and a screenshot. If the line stays at "Starting Docker…" after Docker runs, tell the agent how long you waited.

## 4bj. The Settings window in front, please verify

At your report of 2026-11-24, the Settings window opened behind the window of the app in front, and you could not bring it forward (ruling R765). The first fix failed in your live test of the same day. Now Flare becomes a normal app with a Dock icon while Settings is open, and the window comes to the front and becomes the active window on every open. When Settings closes, the Dock icon goes away, unless another window of Flare is still open (the welcome window or an update window); then it goes when the last of them closes. You accepted the Dock icon on 2026-11-24. The window keeps its normal level: when you click another app, that app comes in front of it. An agent tested this with a test system only. It did not open the installed app. Before the steps, install the new build: run `make app`, then `make install`.

1. **The gear.** Click a window of another app (for example a browser), so that it is in front. Open the popover, press the gear, then "Settings…". The popover closes, and the Settings window opens in front of the browser, and its title bar is active (not gray). Nothing covers the window. Press ⌘W: the Settings window closes, because it is the active window.
2. **The Dock icon.** Open Settings again. While it is open, Flare's icon shows in the Dock and in Command-Tab. The icon is Flare's own app icon, the same as in Finder (`/Applications/Flare.app`), not a generic app icon. Close Settings: within a second the Dock icon goes away, and Flare is not in Command-Tab. If the icon stays after the close, tell the agent.
3. **Close and open again.** Click the browser again. Open the popover and choose "Settings…" again. The window is in front and active again. Press ⌘W. Do this step three times, because the first open and a later open use different code. After each close, the Dock icon goes away.
4. **Settings is open but behind.** Open Settings, then click the browser so that it covers Settings. Choose "Settings…" again from the popover. The Settings window comes in front of the browser. Close it: the Dock icon goes away.
5. **Learn more.** When the bottom line of the popover has "Learn more" (for example "Docker was not running" on a Mac with no Docker.app, or a failed scan), click a window of another app first, then press "Learn more". The Settings window opens in front, on the Health tab.
6. **⌘, from the popover.** Click a window of another app first. Open the popover and press ⌘, (Command and comma). The Settings window opens in front and active.
7. **Flare cannot see.** Only when Notification Center holds a Flare notification "Flare cannot see": click a window of another app first, then click that notification. The popover may show for a moment, then it closes, and the Settings window opens in front, on the Health tab. Nothing covers the window.
8. **Add folders.** When the popover ends with "Flare checks no code yet." (no code folder), click a window of another app first, then press "Add folders…". The Settings window opens in front, on the Code Folders tab.
9. **The welcome window.** Only when the Done page of the welcome window shows "Open Settings" (the folders could not be saved): press it. The Settings window opens in front of the welcome window, on the Code Folders tab.
10. **The popover closes.** In steps 1 and 3 to 8, each time Settings opens from the popover (the gear, ⌘,, "Learn more", "Add folders…" or the notification of step 7), the popover closes at once. Open the popover again: it shows the same view as before the open of Settings, as after a normal close.
11. **The red button.** Open Settings, then close it with the red button at the top left of its window (not ⌘W). The Dock icon goes away, as after ⌘W.
12. **Another window of Flare.** Only when an update window of Flare or the welcome window is open: open Settings, then close it. The Dock icon stays while the other window is open. Close that window: the Dock icon goes away. If that window goes away in another way than a close (for example it hides by itself), the Dock icon can stay until you open and close Settings again; this is a known cost (R765).
13. **The popover is gone, and one click opens it.** Open Settings from the gear of the popover. The popover is gone at once, and stays gone while Settings is open: nothing of it shows on top of Settings, also after 3 seconds. Then click the Flare icon in the menu bar once: the popover opens at the first click. If it needs two clicks, or if the popover stays on top of Settings, tell the agent, and send the log below.
14. **Not by itself.** Quit Flare and start it again. The Settings window does not open by itself, and no Dock icon shows.

Write `/usr/bin/log` in full: in zsh, `log` alone is a built-in command and fails with "too many arguments". If a step fails, run this in Terminal within 5 minutes of the step, and send the agent its output with the step number. It shows only Flare's lines about the Settings window and the welcome window (R775), with no paths and no data of yours. For each open it shows: "open requested", the policy, how the window was found, each "bring", the state after it, "popover before dismiss" and "after dismiss" (whether the popover shows), "popover before the bring" with "popover closed by the dismiss" or "popover closed by the panel close", "key … at 0.1 s / 0.25 s / 0.5 s / 1 s after the open" with "popover at … s: shows …", and each "Flare resigned active at +… s" and "app activated at +… s" with "Flare true" or "Flare false" (the name of the other app shows as `<private>`). These lines only report; they change nothing:

```
/usr/bin/log show --last 5m --predicate 'subsystem == "dev.deiu.flare" AND category == "settings-front"' --debug --info
```

## 4bk. Open Settings on the Chrome note, please verify

At your request of 2026-11-24, the Chrome note of the bottom line has an "Open Settings" button in place of "Learn more" (rulings R766 to R769). The press opens Privacy & Security, Full Disk Access, in System Settings. The next time you open the popover, Flare checks the Mac area once, with the one-area scan of "Check again", if the note is still there. While that check runs, the line says "Checking the Chrome extensions…" and has no button. The note now says "Flare cannot read Chrome's data: extensions not checked", because the old sentence did not fit beside the button. An agent tested this with test fakes only. It did not open the installed app, System Settings or a real engine. The owner checked on 2026-11-24 that a running Flare sees the new access with no quit and reopen (R769). Before the steps, install the new build (the owner runs `make app`, then `make install`).

1. **The button.** In System Settings, Privacy & Security, Full Disk Access, make sure that Flare is off or not in the list. Press "Scan now" in Flare and wait for the scan to end. Open the popover. When no other message shows, the bottom line says "Flare cannot read Chrome's data: extensions not checked" and has the button "Open Settings", with no "Learn more". Hold the pointer over the button: the tooltip says "Open Full Disk Access in System Settings, then check the Chrome extensions when you come back".
2. **The press.** Press "Open Settings". System Settings opens at Privacy & Security, Full Disk Access, and the popover closes. If System Settings opens at another place, or does not open, tell the agent your macOS version (R767).
3. **The access.** Add Flare with "+" (choose `/Applications/Flare.app`) if it is not in the list, and turn it on. (Since R770, section 4bl, a small window with Flare's icon shows under System Settings; you can drag the icon into the list in place of "+".)
4. **Quit & Reopen.** (Checked by the owner on 2026-11-24: no restart is needed, R769.) If macOS asks "Quit & Reopen" or "Later", write down which one you chose. If you chose "Quit & Reopen", Flare starts again and runs its launch scan; skip to step 6.
5. **Come back.** (Checked by the owner on 2026-11-24: the note went away with no restart, R769.) Open the popover again. The line says "Checking the Chrome extensions…" with no button. The check takes as long as "Check again" on a Mac card. When it ends, the note goes away. If the note comes back with "Open Settings", tell the agent. Then quit Flare from the gear, start it again, wait for the launch scan, and tell the agent whether the note went away after the quit and reopen.
6. **The result.** Open Settings, Health. "Chrome extensions" is no longer listed as not checked.
7. **No note when Flare can read Chrome.** With Full Disk Access on, press "Scan now" and open the popover. The Chrome note never shows, with or without a button.
8. **One check per press.** Only if you want to check it: turn Flare off in Full Disk Access again and scan. Press "Open Settings" once; System Settings opens and the popover closes. Open the popover: the line shows "Checking the Chrome extensions…", then the note comes back with "Open Settings", because Flare still cannot read Chrome. Close the popover and open it a second time: no new check starts, and the line keeps "Open Settings".

Tell the agent what looks wrong, with the step and a screenshot. 

## 4bl. The drag helper of Open Settings, please verify

At your request of 2026-11-24, the press of "Open Settings" on the Chrome note also shows a small floating window under System Settings (rulings R770 to R774, R783, R786). It shows Flare's app icon, a small curved arrow, the line "Drag Flare into the Full Disk Access list. Make sure its switch is on." and a close button. You drag the icon into the Full Disk Access list to add Flare. To find the System Settings window, Flare reads only the place and size of the windows on screen, never their titles, and it keeps none of it. An agent tested the rules with test fakes only. It did not open the installed app, System Settings or a real window. Before the steps, install the new build (the owner runs `make app`, then `make install`).

1. **The helper shows.** In System Settings, Privacy & Security, Full Disk Access, remove Flare from the list with "-" (or start with a Mac where Flare is not in it), and quit System Settings. Press "Scan now" in Flare and wait for the scan to end. Open the popover and press "Open Settings" on the Chrome note. System Settings opens at Full Disk Access. Within about 3 seconds, the helper shows just under the System Settings window, centered on it. It has rounded corners, a thin border and a shadow, and shows Flare's icon, a small curved arrow, its line and a close button (R783). The arrow is thin, in the accent color of Flare, and leaves the icon and points up toward the list in System Settings; it is sharp, and it is as clear in Light mode as in Dark mode. Press and drag the empty part of the panel, and the arrow: nothing is dragged. Only the icon starts a drag, and the pointer over the icon is an open hand if macOS shows it. Its background is solid, the same as the System Settings page (light in Light mode, dark in Dark mode), with no grey see-through blur. Switch macOS between Light and Dark mode (System Settings, Appearance) while the helper shows, then go back to Privacy & Security, Full Disk Access: the background and the text of the helper changed with the mode. No prompt for Screen Recording shows. If the helper shows at the bottom of the screen and stays there, tell the agent.
2. **The focus.** While the helper shows, System Settings stays the active app: its title bar is not gray, and the menu bar shows "System Settings". A click on the helper's icon or on its close button does not make Flare the active app. Flare's icon does not show in the Dock, and Flare is not in Command-Tab, because of the helper.
3. **The helper follows.** Drag the System Settings window to another place, also to a second screen if you have one. Within half a second after you stop, the helper is under the window again. Drag the window near the bottom of the screen: the helper stays inside the screen, at its bottom, above the Dock.
4. **The close button.** Press the close button of the helper. The helper goes away. Open the popover. Each open after a press runs one check (section 4bk), so the line first says "Checking the Chrome extensions…"; wait until the note comes back with "Open Settings", because Flare is still not in the list. Press "Open Settings": the helper shows again.
5. **One helper only.** While the helper shows, open the popover, wait until the line shows "Open Settings" again, and press it. There is still only one helper, under the System Settings window.
6. **System Settings quits.** While the helper shows, quit System Settings (Command-Q). The helper goes away.
7. **Spaces.** Only if you use more than one Space: press "Open Settings" again (wait for the button as in step 4). With the helper under System Settings, switch to another Space. The helper does not show there. Switch back: the helper is still under System Settings.
8. **Flare's Settings on another Space.** Only if you use more than one Space: with the helper under System Settings (and Flare still not in the list), switch to another Space. Open the popover there; wait until the line shows "Open Settings" again, as in step 4. Press the gear, then "Settings…": Flare's Settings window opens on this Space. Switch back to the Space of System Settings: the helper is still under System Settings, and it did not go to the Space of Flare's Settings. Close Flare's Settings.
9. **The drag.** If the helper does not show, press "Open Settings" again (wait for the button as in step 4). Drag the Flare icon from the helper into the Full Disk Access list. The drag offers only a copy. Write down whether the list takes the drop, and whether Flare's switch is on or off after the drop. When the list takes the drop, the helper goes away at the drop (R786, at your request of 2026-11-25); write down whether it did. If the list does not take the drop, tell the agent, and add Flare with "+" (the fallback). Then, for steps 10 to 12, turn Flare's switch off in the list, so that the Chrome note stays (if macOS asks "Quit & Reopen", choose "Later"). Press "Scan now" in Flare and wait for the scan to end. If the Chrome note is not on the line after that scan, remove Flare from the list with "-", as in step 1, and press "Scan now" again: the one check of a press is spent, so only a scan brings the note back. If the helper is gone, open the popover and press "Open Settings" on the note.
10. **A drop on the Finder and the Trash.** Drag the Flare icon from the helper to the Desktop and let go. Write down what happens (a copy of Flare shows, or nothing). Then drag the icon to the Trash in the Dock and let go, and write down what happens. A drop that takes the drag also closes the helper (R786); write down whether the helper went away after each drop, and get it back as in step 9 before the next drop. After each drop, open `/Applications` in the Finder: Flare.app is still there, and Flare still runs in the menu bar. If a copy of Flare shows on the Desktop, move only that copy to the Trash.
11. **A drop on the Dock.** Drag the Flare icon from the helper to an empty place of the Dock and let go. Write down what happens, and whether the helper went away (get it back as in step 9 before step 12). Flare.app is still in `/Applications`. If Flare now stays in the Dock and you do not want it, Control-click it there and choose Options, Remove from Dock.
12. **A drag with no drop.** Start a drag of the Flare icon from the helper, and press Escape before you let go. The helper stays. Then drag the icon again and let go over the helper itself: nothing takes the drop, and the helper stays (R786). Do not use the Desktop for this step: the Desktop is a Finder folder, and a drop there can take the drag and close the helper.
13. **Flare can read Chrome.** Turn Flare's switch on if it is off, and keep System Settings open. If macOS asks "Quit & Reopen", choose "Later". Open the popover. After the check of the Mac area ends and the Chrome note goes away, the helper goes away too. If the note stays (section 4bk, step 5), the helper stays too; close it with its button.
14. **Not by itself.** Quit Flare and start it again. No helper shows, until the next press of "Open Settings".

Tell the agent what looks wrong, with the step and a screenshot. Also tell the agent the answers of steps 9, 10 and 11: whether the list took the drop, whether the switch was on, what each drop on the Desktop, the Trash and the Dock did, and after which drops the helper went away.

## 4bm. The scan ring, please verify

At your request of 2026-11-24, one thin accent ring that turns replaces the small system spinner (R784). Before the steps, install the new build (`make app`, then `make install` yourself).

1. **The header.** Click the arrow next to the gear. A thin ring with a short bright arc turns in its place, about once in a second, and the time words and the gear do not move. When the scan ends, the arrow comes back.
2. **The first-scan block.** Only on a Mac with no saved scan (or with a fresh engine database copy that you may lose): open the popover during the first scan. The tile shows the turning ring in place of the magnifying glass. When the scan fails, the tile shows the magnifying glass again, and stays still during a retry.
3. **The light appearance.** In Settings, General, set "Appearance" to Light, and do steps 1 and 2 again. The arc and the track show on the light popover, and the arc is easy to see.
4. **Health and Check again.** Open Settings, Health, and press "Scan Now": the ring turns next to "Scanning…". Start "Check again" on a card: the same ring shows in its place.
5. **Reduce motion.** Turn on "Reduce motion" (System Settings, Accessibility, Display). The header arrow stays and says "Scanning…" in words, the ring of the Health tab stands still, and the first-scan tile keeps the magnifying glass. Turn it off again.

Tell the agent what looks wrong, with the step and a screenshot.

## 4bn. Withdrawn records pass the drop check, please verify

At your request of 2026-11-24, a shard loss that OSV marks as withdrawn passes the drop check by itself (R785). No unit test can show a real withdrawal at OSV, so check the first one after this change. You do not start anything: wait for a scheduled run of the feed workflow.

1. **The first withdrawal.** When a scheduled feed run deletes many OSV records (the source line of an OSV ecosystem shows many `deletes=`), open the GitHub summary of that run. It shows one line per shard, for example `accepted: shard debian-11 lost 1113 records, 1050 withdrawn upstream`, and the run passes with no `refused:` line and no exit code 4.
2. **The records are really withdrawn.** For one of the IDs, open the record on osv.dev: it shows the record as withdrawn.
3. **The next run.** The next scheduled run passes too. It shows an `accepted:` line for the same shard only when OSV withdrew many more of its records since the last run.

Tell the agent when a run is refused with exit code 4 for a loss that osv.dev shows as withdrawn, or when an `accepted:` line names a shard whose records osv.dev does not show as withdrawn. Copy the `accepted:` and `refused:` lines.

## 4bo. Open in Claude on the other cards, please verify

At your request of 2026-11-25 ("Let's make a full pass over the cards/findings that have 'Copy prompt' as option in the main card (carousel) and replace it with 'Open in (agent)'"), the card of an extension, an image and the Docker images group has "Open in Claude" when Claude Desktop is installed, with "Copy prompt" in its menu (ruling R787). The app gives it to a Docker entry too, but an entry shows only through the card of its group. The link opens Claude Code in the same empty folder as for Homebrew and a runtime (section 4bh): `~/Library/Application Support/Flare/agent`. The card of the Docker images group opens the prompt of the entry that the card shows, the same text that its "Copy prompt" gives (section 4as). An app, macOS and Safari keep their open button, and every detail view is as before. No test and no agent opened Claude Desktop with these prompts. An image card (kind `image`) shows only for an image package that an older build stored, so you may have none; then skip it. Before the steps, install the new build (the owner runs `make app`, then `make install`). You need Claude Desktop installed.

1. **The button.** Open the tab whose card shows a Chrome, VS Code or Cursor extension. At the right of the button row: "Open in Claude" with a small arrow, and "Details" stays the one lavender button. Hold the pointer over it: the tooltip says "Open Claude Code in an empty Flare folder with a prompt about the fix. Claude sends nothing until you press Return."
2. **The press.** Press "Open in Claude". Claude Desktop opens the Code tab. The session is in `~/Library/Application Support/Flare/agent`, not in the folder of the extension. The composer holds the full prompt: "Help me fix …", the fix, and at the end "Show me each command, and run it only when I agree." Claude sends nothing until you press Return.
3. **The Docker images group.** Open the tab whose card shows the Docker images group. It has "Open in Claude". Press it. The session is in the same empty Flare folder. The composer holds the prompt of the entry that the card names in its title: the same image, its `flare_update` ID and its `cd '<folder>' && docker compose ...` lines, if it has any. Press the small arrow, then "Copy prompt", and paste the text in a note: it is the same text.
4. **An image.** If a card shows an image, do steps 1 and 2 on it.
5. **Return.** In one of these sessions, press Return. Claude reads the prompt and shows each command before it runs it. A Compose command runs with its own folder (`cd '<folder>' && ...`), not in the Flare folder.
6. **No Claude Desktop.** This step needs a Mac, or a user account, with no Claude Desktop; else skip it. Do not move Claude Desktop to test it (section 4bb, step 8). The card of an extension, an image and the Docker images group shows "Copy prompt", as before.
7. **The detail view.** Press "Details" on an extension card and on the Docker images group. The extension keeps "Copy prompt" under its fix, and has no "Open in Claude". The group view is as before.

Tell the agent what looks wrong, with a screenshot. If Claude Desktop opens with an empty composer, opens in another folder, or the group card opens the prompt of another entry than the one that it shows, tell the agent the words that it shows.

## 4bp. Notifications that stay and an update that tells, please verify

At your request of 2026-11-25 ("We need to add persistent notifications for the daily update, and also a way to signal in-app that an update is available."; then "No, I want normal notifications for updates as well as in-app UI that shows a new update is available. Independently, I want persistent notifications for Urgent findings (one notification is enought if a new check shows multiple findings) as well as for the daily reports."), Flare changes how it tells. Every notification uses one macOS style, "Persistent" (R790). Every new Urgent finding with a fix gives one notification, and the daily summary tells new High findings (R788, R789). A new version of Flare gives a notification and a line at the top of the main view, from an hourly probe of the app (R791). No notification plays a sound ("no sound", 2026-11-25). The unit tests use fakes: no test posted a real notification, ran Sparkle or read the appcast. Before the steps, install the new build (the owner runs `make app`, then `make install`). The update steps need two releases (steps 8 and 9).

1. **A new install.** On a Mac or user account where Flare never asked for notifications, start Flare and allow them. In System Settings, Notifications, Flare shows "Persistent" (the alert style). It has no sound switch for a new install (the app asks for the alert only). On a Mac that allowed sound for Flare before this build, System Settings may still show the sound switch for Flare. It does nothing: no Flare notification plays a sound, whatever it says.
2. **A Mac on "Temporary".** On a Mac where Flare already is on "Temporary" (macOS applies the new style only where Flare has no notification setting yet, so a Mac that already has Flare on "Temporary" keeps it until you change it, R790; set it by hand if needed): Settings, General shows the line "Flare's notifications go away after a few seconds. Set them to Persistent to keep them on screen." with the button "Open Notification Settings". The button opens the notification settings of Flare. Set "Persistent", come back to Settings: the line is gone. With the Flare switch "Notifications" off, or macOS not allowing, the line is not there ("Turn on" says more).
3. **Two new Urgent cards.** A scan whose new findings are on two cards of the Urgent tab (for example two new critical code dependencies, or an app and a tool) gives one notification, "2 new urgent items" with "<top title>, and 1 more.", and no sound. A click on it opens the main view on the Urgent tab. Do it once with the popover closed, and once with Flare not running when the notification comes (the click starts Flare and shows the Urgent tab). You cannot make a finding when you want one: wait for a new finding, or see the first recording scan of this build (step 12).
4. **No sound for a proven threat.** A new finding that attackers use (KEV, Apple's note or Google's "exploit exists in the wild" note) and that has a fix gives a notification with no sound too. R703 and R208 played one; since R788 none does.
5. **One card.** A scan whose new Urgent findings are all on one card (several flaws of one tool, or two entries of the Docker images group, which is one card): the notification names that card (its title and its action). A click on a notification of one card opens its detail view. For the Docker images group, a click opens the Urgent tab when the flaws are in two entries.
6. **The daily summary.** At the summary time (9:00 by default), a new High finding gives one notification "<N> new high items" ("1 new high item"). When M urgent items are still open (M more than 0), it ends with "<M> urgent items are still open." ("1 urgent item is still open."). When the news holds an Urgent finding with no fix, the title is "<N> new items". A click on it opens the High tab, or the Urgent tab when the news holds an Urgent item. Do it once with the popover closed, and once with Flare not running.
7. **The first summary of this build.** At the first recording scan of the new build, an Urgent finding with a fix alerts when no earlier notification told its flaw as Urgent: no alert, no 3-day reminder, no row of the first scan and no summary that counted it as Urgent. A summary that told it as High does not count. It also alerts when it is more urgent now than what was told (for example it is now in KEV), or when its fix came after a notification told it with no fix (R788, R789). So an Urgent finding that an old daily summary already told, or that only the engine's first scan saw, does not alert; one that became Urgent, or got its fix, after the last summary does. All of them come in one notification, once. The first summary may announce every open High finding at once. This is a one-time effect of R788 and R789. A host browser group (Arc, Zen) that only summaries told may alert once, marked "not sure", when one of its findings has a fix.
8. **The update notification.** With release N installed, release N+1 (step 9 makes it). Within about one hour, with no press of "Check for updates", a notification comes: "Flare <N+1> is available" with "Click to update.", and no sound. The line at the top of the main view says "Flare <N+1> is available" with the button "Update". A click on the notification, and a press of "Update", open Sparkle's window with the newest version. "Install Update" there updates Flare. The notification comes once for that version: the next probe posts nothing.
9. **The release check.** Make release N with `/release` (the owner), then release N+1 soon after, and confirm that a Mac on N finds N+1 by itself within about one hour. "Check for updates" in About stays the fallback. For the two-release case: install N, make N+1 and N+2 before the Mac updates, then press "Update": Sparkle offers N+2 in one step, with no step through N+1.
10. **After "Check for updates".** Press "Check for updates" in About while a new version waits, and press "Remind Me Later" in Sparkle's window. That version gets no notification later (the person saw it). The line at the top still shows it after the next probe.
11. **The switch.** In About, the switch "Check for updates automatically" keeps the value that it had before the update to this build. With the switch off, no hourly probe runs and no notification comes by itself, and "Check for updates" still works. One read of the appcast still follows each check that you start ("Check for updates", "Update", the gear item), when Sparkle's window closes: it keeps the line at the top true (R791). It posts no notification for the version that Sparkle's window showed you.
12. **Flare not running.** Quit Flare, and let a version wait. Click its update notification: Flare starts and shows Sparkle's update window.
13. **A Mac that sleeps.** Let the Mac sleep past a probe time (about an hour from the launch of Flare), then wake it. One probe runs soon after the wake, not a row of them.
14. **After the update.** After the update installs and Flare starts, the line at the top of the main view is gone. The notification "Flare <N+1> is available" goes from the screen and from Notification Center at the first probe after the start (about 2 minutes, R791): a probe that finds no new version removes it. With the switch "Check for updates automatically" off, no probe runs, so it stays until a check that you start ends. A click on it then shows Sparkle's "You're up to date".

Tell the agent what looks wrong, with a screenshot. If a notification goes away by itself, plays a sound, or comes twice, or the line stays after the update, tell the agent the words that it shows.

## 4bq. A notification click on macOS 27, please verify

R794 replaces R792 on 2026-11-26: the private call is gone, and section 4br holds the new steps, steps 5 and 6 below included. The steps of this section need not be done.

You reported on 2026-11-26 that a click on a Flare notification does not open the popover. On macOS 27 a click on the menu bar button from code does nothing, so Flare now asks macOS for the popover through a private AppKit call (R792). No test can reach the menu bar. Before the steps, install the new build (the owner runs `make app`, then `make install`).

Result: on 2026-11-26 you clicked a test notification and said "works". That test notification (R793) is now removed at your request. Steps 1 to 6 are still open; steps 1, 2, 5 and 6 need a real Flare notification.

1. **Flare running.** When a summary or an alert comes, close the popover and click the notification. The popover opens at its target: the thing, the tab or the main view that it names.
2. **Flare not running.** When a Flare notification is in Notification Center, quit Flare, then click it. Flare starts and the popover opens at its target.
3. **The welcome.** On the Done page of the welcome window, press "Open Flare". The popover opens.
4. **Close and open again.** After an open of steps 1 to 3, click outside the popover: it closes. The next click on the menu bar icon opens it again with one click.
5. **Flare cannot see.** Only when Notification Center holds a Flare notification "No scan has finished" or "No new security data": click it. The popover may show for a moment, then the Settings window opens on the Health tab (R765).
6. **Two quick clicks.** When two Flare notifications show, click one, then the other within one second. The popover opens once and stays open.

If the popover does not open, run `/usr/bin/log show --last 5m --info --predicate 'process == "Flare"' | grep -i "performClick\|expanded interface"` and send the output to the agent.

## 4br. Flare's own menu bar item, please verify

Result: on 2026-11-26 you did the steps of this section and said "QA done", with no problem reported.

Flare now makes its own menu bar icon and its own panel for the popover, in place of SwiftUI's `MenuBarExtra`, so a notification click opens the popover with public calls only (R794, which replaces R792). No test can reach the menu bar. Before the steps, install the new build (the owner runs `make app`, then `make install`). Do the steps on macOS 27 first.

1. **The icon.** At a launch with no welcome, the icon shows in the menu bar and no window opens: no Settings window and no empty window (R193). When a summary comes after a launch and before the first open of the panel, it shows its banner (R703). The icon shows its three states: no scan result yet (the first scan), idle (no urgent item) and urgent items. VoiceOver reads "Flare, no scan result yet", "Flare" and "Flare, N urgent items". The icon may move once in the menu bar; after that it keeps its place, also after a relaunch. Quit Flare while Settings is open, then launch it again: no window opens (if one opens, tell the agent).
2. **Open and close with the icon.** A click on the icon opens the panel directly under the icon, centered on it. The next click closes it. Do this ten times: each click gives one open or one close, never a close and a new open. The panel opens at mouse-down, not at the release. With the panel open, press and hold the icon for about one second, then release: the panel closes once and does not open again. On macOS 15 and 26 the icon stays highlighted while the panel shows (a mouse-up must not clear it).
3. **Close by other ways.** With the panel open, click outside it: it closes. Open it again and press Command-Tab to another app: it closes. Open Settings (Flare is then in the Command-Tab list), open the panel, press Command-Tab to another app and back to Flare: the panel stays closed, and Settings comes back. With the panel open, click the Wi-Fi icon or the Control Center icon: the panel closes. Open it again and click the menu bar of the app in front: the panel closes.
4. **A notification click, Flare running.** When a Flare notification comes, close the panel and click the notification. The panel opens at its target: the thing, the tab or the main view that it names. Then one click on the icon closes the panel (it must not close and open again).
5. **A notification click, Flare not running.** When a Flare notification is in Notification Center, quit Flare, then click it. Flare starts and the panel opens at its target within about 2 seconds.
6. **The welcome.** On the Done page of the welcome window, press "Open Flare". The welcome closes, Flare keeps running, and the panel opens. A close of the welcome or of Settings never quits Flare.
7. **Settings.** The gear's "Settings…", ⌘, and "Learn more" of the bottom line each close the panel and open the Settings window in front of other windows, with the Dock icon (R765). There is no beep, and the next click on the icon opens the panel at once.
8. **Keys.** With the panel open, ⌘R starts a scan, and the card keys work (proposal 4.4).
9. **Height and look.** Change between the Urgent, High and Low tabs, and open a detail and go back: the panel follows the height of its content while it shows, with its top edge fixed, and the content is never cut off (`PanelFit`). When the content is shorter than the panel for a moment, the bottom corners stay round. Change "Appearance" in Settings: the panel follows it.
10. **Escape.** On the main view, Escape closes the panel. In an open view (a detail or a list), Escape goes back one view and the panel stays.
11. **The look.** Compare the panel with the old popover: corners of 12 points, the shadow (also on the first show after the launch), the gap under the icon, and the background. Say what you want to change.
12. **Spaces.** Open the panel on another Space and over an app in full screen: it shows on that Space, under the icon. Then, with the menu bar of a full screen app hidden, click a Flare notification and say what happens. The rule: the panel opens under the icon or not at all, never at another place; when it does not open, the next click on the icon shows the target.
13. **Flare cannot see.** Only when Notification Center holds a Flare notification "No scan has finished" or "No new security data": click it. The panel may show for a moment, then the Settings window opens on the Health tab, in front, and the panel is closed (R765).
14. **Two quick clicks.** When two Flare notifications show, click one, then the other within one second. The panel opens once and stays open.
15. **A notification click with Settings open.** Open Settings, then bring another app to the front. Click a Flare notification: the panel opens and stays open, and ⌘R works in it.
16. **macOS 15 or 26.** On the macOS 15 or the macOS 26 Mac, do steps 1, 2 (with the long press), 3, 4, 5, 6 and 7. Step 7 matters there: the open of Settings from Flare's own panel was seen only on macOS 27 (spec, test 6).

If a step fails, run `/usr/bin/log show --last 5m --info --predicate 'process == "Flare"'` right after it and send the output to the agent.

## 4bs. Settings under the icon, please verify

Result: on 2026-11-28 you said "looks good" about this change. Say which steps you did, if not all.

The Settings window opens under the menu bar icon at every open, as the popover does (R795). No test can reach the menu bar or a real window place. Before the steps, install the new build (the owner runs `make app`, then `make install`). Do the steps on macOS 27 first.

1. **The first open.** After a launch, open the popover and choose "Settings…" in the gear menu. The Settings window opens with its top edge just under the icon, centered on the icon, in front, with the Dock icon (R765). Say if you see it show at another place first and then move (a jump).
2. **The next open after a drag.** Drag the Settings window to another place and close it. Open Settings again: it opens under the icon again. On a Mac with a notch, check that the title bar of the window is fully under the menu bar.
3. **An open while Settings shows.** With Settings open, drag it away, then open the popover and choose "Settings…" again: the window moves back under the icon and comes to the front.
4. **A drag stays.** Open Settings and drag it at once: it stays where you put it while it is open.
5. **Every way in.** Open Settings with ⌘, from the popover, with "Learn more" of the bottom line, and with "Open Settings" on the Done page of the welcome window: each opens it under the icon.
6. **Tabs.** Change between the tabs: the top edge stays under the icon while the height changes.
7. **A small screen.** On the smallest screen you have, open the tallest tab (Health): say whether the bottom of the window goes below the screen.
8. **The icon near an edge.** When the Flare icon is near the right end of the menu bar, the window stays 4 points inside the screen edge and does not reach off the screen.
9. **A hidden menu bar.** Turn on "Automatically hide and show the menu bar" (System Settings, Control Center). Open the popover, move into it so that the bar hides, and choose "Settings…": the window opens under the place of the icon. Turn the setting back off after.
10. **The welcome's app menu.** While the welcome window is in front, press ⌘, (the app menu's "Settings…"). The first time after a launch, Settings opens under the icon. Close it, bring the welcome to the front, and press ⌘, again: say where it opens (it may keep its old place, R795).
11. **macOS 15 or 26.** On the macOS 15 or the macOS 26 Mac, do steps 1, 2 and 5.

If a step fails, run `/usr/bin/log show --last 5m --info --predicate 'process == "Flare"'` right after it and send the output to the agent.

## 4bt. The two-part panel, please verify

The menu bar panel is now the two-part panel of the plan `docs/superpowers/plans/2026-11-28-two-part-panel.md`: the list of updates on the left and the fix of the selected update on the right, 780 by 580 points (Task 9, the switch). The rulings are R796 to R837. The agents drew every state with test data and walked the presses in tests; they never opened the app, never saw a real window, and never pressed a real key. Steps 7 to 11 of section 4br describe the old popover; the steps below replace them. The older sections of this file are dated records: a step there that names the popover, the card, "Then", "Details", the detail view, the group view, the whole list, the gear menu or the Health tab of Settings cannot be done as it is written. The data that such a step checks shows in the list and in the pane of the same update, and the page of the Health tab shows in the status view of the panel (a click on the status line). Before the steps, install the new build (the owner runs `make app`, then `make install`). Do the steps on macOS 27 first, then steps 1, 2, 3, 32 and 52 on the macOS 15 or the macOS 26 Mac.

The pictures of the tests: `swift test` writes each panel picture twice, `panel-<name>.png` (dark) and `panel-<name>-light.png`, at 780 by 580 points, unless a test names another size, and at scale 2, to the render folder of the checkout, `flare-app-renders-<hash>` in the temporary folder (`renderFolder` in `app/Tests/FlareKitTests/TestSupport.swift`; the test output prints each path). The files and their names: `PanelShellRenderTests` (`panel-slice`, `panel-short`, `panel-narrow`), `PanelListRenderTests` (`panel-list-*`, `panel-row-long`), `PanelPaneRenderTests` (`panel-pane-*`, `panel-bar-*`, `panel-check-*`, `panel-held-*`, `panel-gone-*`, `panel-note-*`), `PanelPlanRenderTests` (`panel-plan-*`), `PanelDockerRenderTests` (`panel-docker-*`), `PanelSearchRenderTests` (`panel-search-*`), `AccessHelperRenderTests` (`panel-drag-helper`, only the content of the drag helper, at its own size of 360 by 80 points, plan Task 15), `PanelStatusRenderTests` (`panel-status-*` but the status view, `panel-first-scan*`, `panel-all-clear*`, `panel-update`, `panel-ignored-list-no-notifications-line`) and `PanelStatusViewRenderTests` (`panel-status-view-*`, the status view of plan Task 11, in the states that the Health tab of Settings drew until plan Task 12 removed it; no test writes a `settings-health-*` picture now). The pictures of the old popover (the names of `RenderTests` and `TellRenderTests` that the older sections name) are gone with it.

Open and size (M20, B7, R803):

1. **The size.** Click the icon: the panel is 780 by 580 points, its top 6 points under the menu bar (R833; section 4by, step 1), and the whole of the list, the pane, the action bar and the status line shows, with no blank band and no part cut off.
2. **A small screen.** On the smallest screen you have, or with a large Dock at the bottom, open the panel: it is never taller than the room under the icon minus 8 points, never lower than 420 points, and its top stays under the icon; say where its bottom is.
3. **The edges.** Move the Flare icon near the right end of the menu bar and open the panel: it stays 4 points inside the screen edge.
4. **Another screen.** With two screens of different sizes, open the panel from the menu bar of the larger screen, close it, then open it from the menu bar of the smaller screen: the panel has the size of steps 1 and 2 for that screen.
5. **A close and an open.** Select a row in each tab, close the panel and open it again: each tab still selects the same row (M14).
6. **Copy and paste.** Copy a command in the pane, paste it in Terminal (the panel closes), and open the panel again: the same update is selected.
7. **The look.** Compare the panel with the prototype pictures in `docs/design/ui/mockups-2026-11-28/shots/` in the light and the dark look, and change "Appearance" in Settings: the panel follows it.
8. **The menus and a click outside.** Open the more menu (the "…" button), then click outside the panel; do the same with the menu of "Open in Claude": the panel closes, and one click on the icon right after opens it once.

List and selection (R799, R810):

9. **Tabs.** Change tabs: each tab keeps its own selected row.
10. **Scroll.** In a long list, a pane with 60 flaws, a repo with 24 folders and the Docker group, scroll each part: the action bar stays in view, and the status line too when one shows (since R833 none shows while Flare works fine).
11. **Hover.** Move the pointer over rows, buttons, links, a flaw row, a header link and "Release notes": each shows its hover fill or the pointer of a link.
12. **Tooltips.** Hold the pointer over the "Update" pill ("Flare <version> is available"), the scan button ("Scan now (⌘R)"), the search button ("Search (/)") and the main button: each shows its tooltip.
13. **Text selection.** Select and copy the pane title, a step and a command.
14. **VoiceOver.** VoiceOver reads a row (its name and effort), the tabs with their counts, and the main button.

The pane, Check again and Ignore (R808, R810):

15. **Ignore and Undo.** Ignore an update and press "Undo" within 5 seconds: it comes back, selected. Ignore another one and let the note run out: the row at its place is selected.
16. **Two Ignores.** In one tab, ignore two updates quickly, the second before the note of the first goes: say what is selected after each one (R810, point 15).
17. **Show again.** In the Ignored list, press "Show again" on each row until the list is empty: the panel goes back to the updates (M5).
18. **Fixed.** Update an app outside Flare, then press "Check again" on it: its row stays with "Fixed" until "Next", and "Next" selects the row at its place.
19. **Fixed N flaws.** Before a "Check again" that fixes the update, press "Show all N flaws": say whether the flaws under "Fixed N flaws" show folded or unfolded (both can happen, by the order of the new output and the end of the check).
20. **A fix that empties its tab.** Fix the last update of a tab and press "Check again": the panel stays on that tab with "Fixed" until "Next"; then say which tab shows (R810, points 8 and 22).
21. **A held result over a scan.** Press "Check again" on an update that is not fixed, then start a scan with ⌘R that no longer lists the update (for example after you update it outside Flare): the result stays until you click a row, change the tab or close the panel (a result that is not fixed has no "Next"), then the gone result shows (R810, point 8).
22. **A result under a new ID, with no hold (if it occurs).** You cannot make this happen on purpose. If a check finds an update under a new ID while the panel is closed, the new row is selected and shows no result block (R810, point 21).
23. **Ignore during a check.** Press "Check again" on the last update of a tab and ignore it before the check ends: the panel keeps that tab with the words of an empty tab ("No urgent updates.", "No updates in High." or "No updates in Low.") until the check ends, then shows another tab (R810, point 24).
24. **The repo plan.** With Claude Desktop as the first editor, the header and the action bar both say "Open in Claude" and open the same link; open the editor menu and pick another editor; open a step far down: it scrolls into view.

The Docker group (R811):

25. **Entries.** Open the group: the main entry is open; open another entry: the first closes, and the opened entry scrolls into view.
26. **A click on an entry.** In the Docker group, click a closed entry whose head is in view: the entry opens, and the pane does not jump.
27. **A scan.** After a scan that changes the main entry, the pane does not scroll by itself.
28. **The held main entry.** Press "Check again" in the bar of the group: the pane shows the main entry as its own update; click the group row: say whether the scroll place of the pane looks right.
29. **The words of an entry.** Under an entry "No fix yet for …" the reason word is "Fix"; an entry whose fix is to read its advisory says "Read the advisory of the flaw below: it says which version fixes the flaw." over its flaws (B15).
30. **Limits.** A fixed entry has no line "N images left" (R811, point 1), and an entry that is not the main entry has no prompt of its own (R811, point 7); say if you miss either.
31. **Ignore an entry during a check.** Press "Check again" in the bar of the group, then press "Ignore" on another entry of the same group before the check ends: the group row stays selected, the tab does not change, and when the check ends its result shows at the top of the group pane (R810, point 23). Say what the pane shows while the check runs.

Header and status line (R812):

32. **The more menu.** The more menu shows "Settings…" (⌘,), "Ignored updates" (gray when nothing is ignored), "Keep open in a window" (section 4bu), "Update to Flare <version>…" only while an update is ready, and "Quit Flare" (⌘Q), with the key signs of "Settings…" and "Quit Flare".
33. **The lamp.** While a status line shows (since R833 no line shows while the lamp would be green; section 4by, steps 9 to 12), compare its color and its words with the status view (click the status line, step 72) at the same time: warm or red, the same verdict, the tile in the same color, and "Checked <time>".
34. **Reduce motion.** With Reduce motion on, start a scan while a message shows (for example "Notifications are off"): "Scanning…" shows above the message box.
35. **Before the first scan.** At the first launch after a fresh install, look at the panel before the first scan starts: the lamp is red with "Flare needs attention" for a moment at most (R812, point 13).
36. **Each message.** As each one comes, check the status line: old data, a failed scan, notifications off ("Turn on" or "Allow"), Docker off ("Launch Docker"), and the Chrome note ("Open Settings", then the drag helper).

Keys and search (M22, R813):

37. **The arrows.** One press of the down arrow moves one row, and the list scrolls to the selected row and does not scroll by itself.
38. **Keys after a click.** Click a row, then press the down arrow and Return; click a button or a link in the pane, then press the down arrow: the keys still act on the list and the pane.
39. **Keys after a text selection.** Select a word in the pane, then press the down arrow and Return: the next row of the list is selected, and Return runs its main button.
40. **Return.** Select an update and press Return: the main button runs once (also "Open in Claude" and "Open <app>").
41. **The tab keys.** Press 1, then 2, then 3: each key shows its tab.
42. **⌘I after an Ignore.** Ignore an update, then press ⌘I: the update that the pane shows now is ignored too. Both marks are real: press "Show again" on both rows of the Ignored list after.
43. **⌘K after an Ignore.** Ignore an update, then press ⌘K: "Check again" runs on the update that the pane shows now.
44. **⌘Z after an Ignore.** Ignore an update, then press ⌘Z while the note shows: the update comes back.
45. **⌘R.** With the panel open, press ⌘R: a scan starts.
46. **⌘,.** With the more menu closed, press ⌘,: the Settings window opens once.
47. **⌘Q.** With the more menu closed, press ⌘Q: Flare quits.
48. **Escape.** Escape closes the search, then the status view, then the Ignored list, then the panel; Escape in the search field closes only the search.
49. **The search field.** `/` and ⌘F open the search with the focus in the field (its focus ring shows); while you type, 1 2 3 and ⌘Z type into the field; after a click on a result the field keeps the focus; when the search closes, 1 2 3, ⌘I and ⌘K work again.
50. **Return in the search.** Type a letter and press Return at once: the main button of the first result runs once; type a query and press Escape: nothing opens.
51. **⌘F with a query.** Press ⌘F while a query shows and the field has the focus: say what happens to the query (no code selects the text, so the query and the caret must stay as they are).

Notifications (M15):

52. **An update.** Close the panel and click a Flare notification of one update: the panel opens on its tab with its row selected.
53. **A Docker entry.** Click a notification of a Docker entry: the Docker group is selected, that entry is open and in view.
54. **An entry in a group that shows.** Select the Docker group and open an entry near its top, then click a notification of an entry far down the group: that entry opens and is in view.
55. **A gone update.** Click a notification of an update that you fixed since: its gone result ("Fixed" or "no proof") shows with no row selected, and "Next" goes on.
56. **A fixed update and an all clear list.** Fix the only update of the list outside Flare and start a scan with ⌘R, so the list says that all is clear; then click an old notification of that update: the panel shows the tab of that update, and the pane shows its gone result ("Fixed" or "no proof") with "Next", with no row selected, at once and not only at a later open of the panel.
57. **A tab.** Click a notification of several Urgent updates: the panel shows the Urgent tab.
58. **"Open Flare".** Press "Open Flare" on the welcome window: the panel opens.
59. **"Flare cannot see".** Only when Notification Center shows a notification "No scan has finished for N days" or "No new security data for N days" (you cannot make one). Click the notification "Flare cannot see": the panel opens with the status view at its top, and the list shows the updates (plan Task 11; Settings does not open).
60. **While the panel shows.** With the search or the Ignored list open, click a notification of one update: the search or the Ignored list closes and the update shows.
61. **The panel is open.** With the panel open and a row selected, click a notification of another update: say whether the panel shows that update on its tab after the click on the banner.
62. **No old frame.** Select a row, close the panel, then click a notification of another update: from its first frame, the panel shows that update; no frame shows the row that was selected before.
63. **An update you just ignored.** Ignore an update, then click its notification before the next scan: the Ignored list opens, and its row has "Show again".
64. **An update put aside.** The panel has no button for "until tomorrow". In Terminal, make the short name `flare-engine` as `README.md` section 4, "The engine in a terminal", says (`alias flare-engine=/Applications/Flare.app/Contents/MacOS/flare-engine`), then run `flare-engine tomorrow --thing <ID> --until <time>` (the ID from `flare-engine last`, the time in RFC 3339, at most 48 hours ahead; type `yes`), then start a scan with ⌘R and click a notification of that update: only its tab shows, and its row does not show. Run `flare-engine tomorrow --thing <ID> --clear` after.
65. **Flare not running.** Quit Flare and click a notification of one update: Flare starts, and once its first output shows, the update is selected.
66. **Flare not running, and the update is fixed.** Fix the only update of the list outside Flare and start a scan with ⌘R, so the list says that all is clear. Quit Flare, then click the old notification of that update: Flare starts, and once its first output shows, the pane shows the gone result ("Fixed" or "no proof") with "Next" and with no row selected, in the tab that shows, at once and not only at a later open of the panel. (Item 56 is the same click while Flare runs.)

A new update at the top (R533, point 2a):

67. **A new most urgent update.** The rule acts only on a row that you did not choose since Flare started, so do this step with care. (a) Put the first Urgent update aside with `flare-engine tomorrow --thing <ID> --until <time>`, as in step 64, and start a scan with ⌘R: the update leaves the list. (b) Quit Flare, start it again, open the panel and press nothing in the list or the pane: the first row of the Urgent tab is selected. (c) Run `flare-engine tomorrow --thing <ID> --clear` and press ⌘R: the update comes back as the first row, and the pane shows it with "Do this first". (d) Click the second row. Do (a) and (c) again with the same update: your row stays selected, and the update is the row above it. (e) Say whether this is what you want when you only select the text of a command with the pointer and copy it with ⌘C: that is no press, so a new first row takes the pane at the next scan (R816, point 6).
68. **The arrows in the search field.** With the focus in the search field and three results or more, press the down arrow once: the preview moves one result, not two. Press the up arrow once: it moves back one result.
69. **A close with a search.** Type a query in the search, click outside the panel, and open the panel again: the search is closed, and the tab and its selected row are as they were before the search (R817, point 4).
70. **A close with the Ignored list.** Open the Ignored list, click outside the panel, and open the panel again: the Ignored list still shows. Say whether you want the updates there.
71. **The main button during a check.** Update an app outside Flare, press "Check again" on it, and press the main button (or Return) while the bar says "Checking…": the button acts once (R817, point 1).

The status view (plan Task 11, O3). Since plan Task 12 Settings has no Health tab; the status view is the one place of that page:

72. **The status line opens the status view.** Do this while a status line shows (a warm or red lamp, or the first scan; while Flare works fine there is no line since R833, and "Flare status" of the more menu opens the view: section 4by, step 11). Select an update, then click the status line (the lamp and its words): the pane shows the status view (the tile, the verdict, the facts, "Problems" or "Notes", "What Flare did not check"), the status line looks pressed (a purple tint), and the list marks no row. Click the line again: the pane shows the same update as before, with the same row marked. Do it once on the line "Scanning…" too, and say whether the tooltip words "Show the details" and "Hide the details" are right for the line. When a message shows in place of the line (for example "Notifications are off" or "Docker was not running"), click the sentence of the message: the status view opens and the box looks pressed; click the sentence again: the view closes. The button of the message ("Allow", "Launch Docker", "Open Settings") still does only its own work (R826).
73. **"Learn more".** When a message shows (old data, a failed scan, Docker off with no Docker.app), click "Learn more": the status view opens and the message box looks pressed. For a failed scan and for Docker, the row of the message is open and in sight; old data has no row, so the view shows its top. Point at "Learn more" now: its tooltip says "Hide the details". Click it again: the view closes (R826). Then open the view with a click on the sentence of a Docker message, and click "Learn more": the view stays, and the Docker row opens and comes into sight.
74. **A row opens in place.** Click a row of "Problems" and a row of "What Flare did not check": each opens under its words to its raw lines or its inputs, with the places as `~/…`; select a line with the pointer and copy it with ⌘C. Click each row again: it closes. A row with nothing to show has no arrow and does not open.
75. **A long status view.** On a Mac with many inputs that Flare did not check, open their row and scroll the status view: the view scrolls inside the pane, and the action bar stays in view, and the status line too when one shows (R833).
76. **"Copy the technical details".** Press it: it says "Copied" for 2 seconds. Paste in a note: the text holds the verdict, the times, the feed source, each problem with its raw lines, and each input that Flare did not check with its reason code. Nothing else happens (no window, no request).
77. **"Scan Now".** When the view says that a scan can help (for example after a failed scan, or a last scan more than a day ago), "Scan Now" shows at the right of the bar with the sign of Return. Press it, or press Return: a scan starts, the button says "Scanning…" with the ring, and the view stays open. When the view says that only the publisher of the feed can help, or that all is well, there is no "Scan Now", and Return does nothing.
78. **Escape.** Open the status view, then press Escape: it closes. Open the Ignored list, then the status view, and press Escape three times: the status view closes, then the Ignored list, then the panel. Steps 82 to 85 check the other keys.
79. **"Flare cannot see" while the panel is closed.** Only when Notification Center shows such a notification (step 59). Close the panel and click the notification "Flare cannot see": the panel opens with the status view. Click outside the panel and open it again: the status view is closed, and the updates show.
80. **A check under the status view.** Press "Check again" on an update, open the status view while "Checking…" shows, and wait until the check ends; then close the status view (press Escape, or click the status line when one shows; since R833 none shows while Flare works fine): the result of the check shows in the pane ("Fixed" with "Next", or the update with its result).
81. **What a close starts again.** Open a folder of a fix plan of a repo and scroll its pane, open the status view, then close it: say whether you mind that the pane of the repo starts again at its top with its first folder open, as after a look at a result of the search.
82. **The down arrow.** Select an update that is not the last row, open the status view, and press the down arrow: the view closes, and the row under the selected row shows.
83. **The key 2.** Open the status view and press 2: the view closes, and the High tab shows.
84. **The key `/`.** Open the status view and press `/`: the view closes, and the search opens.
85. **⌘I and ⌘K.** Select an update, open the status view, and press ⌘I, then ⌘K: nothing happens, and the view stays.
86. **"Flare cannot see" while the panel is open.** Only when Notification Center shows such a notification (step 59). With the panel open and an update selected, click the notification "Flare cannot see": the status view shows.

Settings with no Health tab (plan Task 12, O3):

87. **Five tabs.** Open Settings with "Settings…" of the more menu: it has five tabs, General, Code Folders, Agent Access, Sources and About, in this order, and no Health tab. Click each tab: the window takes the height of each tab, and nothing is cut off.
88. **The last tab.** In Settings, click the Sources tab and close the window. Open the panel and press ⌘,: Settings opens on Sources. Quit Flare and start it again, then press ⌘, in the panel: Settings opens on General.

The words of a notification (R820):

89. **The words of "Flare cannot see".** Only when Notification Center shows the notification "No scan has finished for N days" or "No new security data for N days", and it came after you installed this build (look at its time): its second line is only "Flare can miss new problems." (R820; before, a second sentence named the Health page).

Settings in the new look (plan Task 13):

90. **Each tab, dark.** Set "Appearance" to Dark. Click each of the five tabs. The ground is the dark ground of the panel, and each group is a little lighter than the ground. The name of each setting is medium weight, and the line under it is smaller and quieter. You can read every word.
91. **Each tab, light.** Set "Appearance" to Light and click each tab again. The ground is the light ground of the panel, and each group is a little darker than the ground. You can read every word.
92. **The accent.** In both looks, the switches that are on have the lavender of the panel (deep violet in light), not the system blue. (Since R831 and R832 the controls and the tab strip are drawn; sections 4bw and 4bx have their steps. The selected segment of "Appearance" is the raised one, and the agent menu is a soft button; neither is lavender.)
93. **The height and the place.** Open Settings from the more menu of the panel. The window opens under the menu bar icon, in front of other windows. Click each tab: the window takes the height of each tab, and nothing is cut off.
94. **A tab that scrolls.** Click Sources: the list scrolls. With 12 or more code folders, the Code Folders tab scrolls too.
95. **The buttons and the command blocks.** The buttons ("Turn on", "Check for updates", "Copy", the plus and the minus) are the soft buttons of the panel (plan Task 16): a soft fill on the group, a little lighter than the group in dark and a little darker in light, with gray words in a bold weight. The setup block of Agent Access is the well of the panel's command box: near black in dark and light gray in light, with a thin line around it and near white (in light, near black) text. You can read every word in both looks. The command block of a problem (Agent Access and Code Folders) shows only in a build that is not signed (section 4az, step 14), so you cannot see it in your own build; compare the test pictures `settings-agent-refused.png` and `settings-folders-refused.png` instead: the block of the problem has the same look as the setup block. (Until 2026-12-01 the tab bar and the controls were the macOS ones; since R831 and R832 they are the drawn tabs and switches of the prototype.)
96. **What no test picture shows.** Look at the Code Folders tab in Light, and click a folder row in both looks: the selected row has a soft violet fill, and its path and glyph can be read. With "Notifications" off, the row "Daily summary at" is dimmed; say if its second line is too faint to read.

The welcome window in the new look (plan Task 14):

97. **Each page, dark.** Show the welcome again with the `defaults` commands of step 10 of section 4az, with "Appearance" set to Dark. Go through the pages (the Notifications page shows only when macOS has not asked about notifications yet, so you can see four pages, and the dots still count five). The ground is the dark ground of the panel. The title of each page is larger than before, and you can read every word. The rows of the code page and the switch boxes are a little darker than the ground, with a thin line around them.
98. **Each page, light.** Set "Appearance" to Light and show the welcome again as in step 97. The ground is the light ground of the panel, and you can read every word, also the quiet lines under a switch and under a folder.
99. **The footer.** On every page, the bottom of the window is a strip with a thin line at its top, a little darker than the page, as the bar at the bottom of the panel's pane. The page dots are at the left (after "Back" on every page after the first), and the current dot is lavender (deep violet in light).
100. **The size.** The window keeps one size on every page, and nothing is cut. On the Done page, the last line under the agent switch ends above the footer strip, with room under it; check this on the macOS 15 or the macOS 26 Mac too, because a font can draw taller there. The tallest form of that page (with "Flare could not save your code folders." and "Open Settings") shows only in a build that is not signed, so you cannot see it; the test pictures `welcome-done-agent-problem-dark-natural.png` and `welcome-done-agent-waiting-light-natural.png` show it at 378 of the 390 points.
101. **The buttons.** The buttons are the buttons of the panel (plan Task 16). The main button ("Continue", "Open Flare") is lavender with dark words in dark, and deep violet with white words in light, as the main button of the panel's action bar. "Back" and "Choose a folder…" have a soft fill with gray words ("Open Settings" of the Done page has it too, but it shows only in a build that is not signed, step 100). "Skip" and "Not now" have no fill, only gray words. You can read every word in both looks.

The drag helper in the new look (plan Task 15):

102. **Dark.** Set "Appearance" to Dark in Flare's Settings. Show the drag helper as in step 1 of section 4bl (remove Flare from the Full Disk Access list, scan, then open the panel and press "Open Settings" on the Chrome note in the status zone at the bottom of the list). The ground of the helper is the dark ground of the panel's pane, with a thin light line at its edge and round corners. The line is near white and easy to read. The curved arrow is lavender, as the accent of the panel. The close button is a quiet gray circle. Step 1 of section 4bl says that the ground is the same as the System Settings page; that is no longer so, and the ground of the panel is expected. Compare it with `panel-drag-helper.png` (the test picture shows a generic icon in place of Flare's icon).
103. **Light.** Set "Appearance" to Light while the helper shows. The helper changes at once: the ground is the light ground of the panel, the line is near black, the arrow is deep violet and the close button is gray. Set "Appearance" back to Dark and see it change again. Then set "Appearance" to "System" and switch macOS between Light and Dark mode: the helper follows. Compare it with `panel-drag-helper-light.png`. Do steps 102 and 103 on the macOS 15 or the macOS 26 Mac too, because the tests drew the colors on one macOS only.
104. **Nothing else changed.** The words, the size, the place under System Settings and the shadow are as before. First press the close button: the helper goes away with one click. Press "Open Settings" on the Chrome note again, so the helper shows again. Then drag the icon into the Full Disk Access list as in step 9 of section 4bl: the list takes the drop as before, and the helper goes away at the drop.

The shared controls in the new look (plan Task 16):

105. **A button under the pointer.** Do this in Settings and in the welcome window, in dark and in light. Move the pointer over the main button: its fill becomes a lighter lavender (in light, a lighter violet). Move it over a soft button ("Back", "Turn on", "Copy", the plus): its fill becomes stronger and its words become near white (in light, near black). Move it over "Skip" or "Not now": a faint fill shows and the words become brighter. In the About tab, move it over the mail address: a soft violet fill shows behind the lavender words (deep violet in light). The command block of a problem and its Copy show only in a build that is not signed (step 95), so you cannot move the pointer over them; the test pictures `settings-agent-refused.png` and `settings-folders-refused.png` show them at rest. When the pointer leaves, each button goes back to its look at rest.
106. **A disabled button.** In the Code Folders tab of Settings, with no folder selected, the minus is dimmed. Move the pointer over it, in dark and in light: it gets no fill and no brighter words. Only when the welcome window shows the Notifications page (step 97 says when): press its main button and leave the macOS dialog open; "Back" and the main button are dimmed, and the pointer over them shows no fill and no brighter words.
107. **Copied.** In Agent Access, press "Copy" of the setup block: the button says "Copied" in green for 2 seconds, as Copy in the panel's command box, and then "Copy" again. The command block of a problem has the same Copy button, but it shows only in a build that is not signed (step 95).
108. **The ring of a running scan.** Press the scan button of the panel. The ring in the header, the ring in the status zone and, at a first scan, the large ring of the pane are a gray circle with a lavender arc (deep violet in light) that turns. The gray circle is a little easier to see than before; compare `panel-first-scan.png` and `panel-first-scan-light.png`.
109. **The tiles.** The tiles of the rows with no app icon (macOS, a repo, a tool, an extension, Docker) and of the header of the pane have the same colors as before this build, in dark and in light.
110. **The status view during the first scan.** Only with a fresh install (step 35): while the first scan runs and the status line says "Scanning…", click the line. The right part says "Flare is checking your Mac for the first time." with a gray tile, not "Flare needs attention" in red (R826). The bar has "Copy the technical details" and "Scanning…".
111. **One color for old data.** Only when the vulnerability data is old (the status view says "Data is old" under the verdict): the value of "Vulnerability data" in the box has the same color as that line, red. With data that only starts to age, both are warm (R826). The glyph of the old data message at the bottom of the list stays warm; say so if you want it red too.
112. **The accent of the welcome window.** Only when you see the welcome window (a fresh install): the switch of the Done page, when it is on, and the switches of "Your code" that are on have the lavender of the panel (deep violet in light), not gray and not the system blue, also while the window is not the active window. (Since R831 these are drawn switches; before, they were macOS controls, and the test pictures drew them gray.)

If a step fails, run `/usr/bin/log show --last 5m --info --predicate 'process == "Flare"'` right after it and send the output to the agent.

## 4bu. Keep open in a window, please verify

The more menu of the panel can move Flare into a normal window that stays open beside another app (stage 3 of the plan `docs/superpowers/plans/2026-11-28-two-part-panel.md`, rulings R827 to R829). The agents tested the rules and the move of the content with windows that never showed; they never opened the real window, never saw its title bar or its Dock icon, and never clicked the menu bar icon. Before the steps, install the new build (the owner runs `make app`, then `make install`). Do the steps on the macOS 27 Mac, and steps 1, 3, 6, 8 and 12 on the macOS 15 or the macOS 26 Mac too. The points where this build differs from the prototype or from the plan wait for your answer in section 4, item 72, point 27 of `docs/DECISIONS.md`.

1. **The way in.** Open the panel, select an update, and open the more menu (the three dots): "Keep open in a window" is under "Ignored updates", with a pin, and it shows no key. Click it. The panel closes, and a window with the title "Flare" opens under the menu bar icon with the same update selected. Flare's icon shows in the Dock. The press makes no sound, and the "…" button of the window does not look pressed or lit while the pointer is not on it.
2. **The state comes along.** Go back to the menu bar (step 12), then: open the search and type some letters; or open the status view; or select a repo, open a step of its plan and scroll down. Click "Keep open in a window" each time. The window shows the same words in the search field, the same status view, the same open step at the same scroll place. After a move with an open search, the search field has the focus and its words are selected, so the next letter replaces them; say so if you want the words kept as they are.
3. **The look.** The title bar has the color of the list column, with the title "Flare" and the three window buttons. One thin line is under the title bar, not two. The content fills the window with square corners, and nothing is cut. The list is a little wider than in the panel. Look in dark and in light. Then change "Appearance" in Settings while the window shows: the title bar and the content change at once.
4. **One size.** The window cannot be made larger or smaller, and its green button does nothing or is gray.
5. **It stays open.** Click another app (the terminal). The window stays open. Come back: the search, the status view and a check result ("Fixed", with "Next") are as you left them.
6. **The menu bar icon while the window shows.** Click Flare's menu bar icon: the window comes to the front, and no panel opens. On macOS 27 the icon does not stay highlighted.
7. **A notification while the window shows.** Only when a notification of an update comes: click it. The window comes to the front with that update selected. Do it once while the window is minimized: the window comes back.
8. **Minimize.** Minimize the window: Flare's Dock icon stays. Click Flare's Dock icon: the window comes back. Click the menu bar icon while it is minimized: the window comes back too.
9. **The keys in the window.** Up and down, 1 2 3, `/`, ⌘F, Return, ⌘I, ⌘K, ⌘Z after an Ignore and ⌘R work as in the panel. Escape closes the search, then the status view, then the Ignored list. Escape with nothing to close does nothing and makes no sound: the window stays. ⌘W closes the window (say so if it does not). ⌘, opens Settings. ⌘Q quits Flare.
10. **Settings from the window.** Click "Settings…" in the more menu of the window: Settings opens in front, and the Flare window stays open. Close Settings: the Dock icon stays. Then close the Flare window: the Dock icon goes. Do it once in the other order (close the Flare window while Settings is open): the Dock icon stays until Settings closes.
11. **The red button.** Close the window with its red button. The Dock icon goes (when no other window of Flare shows), and no panel opens. Click the menu bar icon: the panel opens with the same update selected, with rounded corners; the search and the status view are closed, as after a close of the panel.
12. **"Back to the menu bar".** In the window, the more menu has "Back to the menu bar" in the place of "Keep open in a window", with a glyph of a menu bar. Open the search and type some letters, then click the item. The window closes, the Dock icon goes, and the panel opens under the menu bar icon with the same letters in the search field and the same update. The panel stays open: it does not close by itself right after it opens. Do it once while Settings is open: the Dock icon stays, and the panel opens.
13. **The place.** Move the window, close it, and click "Keep open in a window" again: the window opens where you left it. Quit Flare and start it: no window and no Dock icon show. Click "Keep open in a window": the window opens where you left it.
14. **A hidden menu bar.** Only when you use "Automatically hide and show the menu bar" or a full screen app: click "Back to the menu bar" while the menu bar is hidden. The window closes as with the red button, and no panel opens, because the icon has no place then. The next click on the menu bar icon opens the panel with the same update selected and with the search and the status view closed (R829).
15. **A long command.** Select an update with a long command (a tool or a plan step). In the window a line of the command box holds more letters than in the panel. "Show the full command" shows only for a command of more than 4 lines, and a command with no such button shows whole.
16. **The scroll places.** Select the Docker group, open an entry far down and scroll. Go into the window and back to the menu bar: the pane keeps its scroll place each time. Do the same with a long list of updates that you scrolled away from the selected row: the list keeps its place too.
17. **The daily summary.** Only when a daily summary comes while the window is open and another app is active: the summary shows its banner. While the window is the active window, it shows none, as with an open panel.
18. **Back and forth.** With a repo selected in the window, go to the terminal and back to the window several times (a click, and Command-Tab). The window shows at once each time, with no pause and no flicker: each return runs what an open of the panel runs (the look-ups of Claude Desktop and Docker.app, and a settle of the list).

## 4bv. The clean pane, please verify

After your first look at the build (2026-12-01), the pane changed for the shapes of real data (ruling R830). The agents drew these shapes with test data (`panel-real-*` in the render folder) and saw one picture of your real panel, the High tab with the Homebrew update, from the build of that morning. They never clicked a row. Before the steps, build and start the new build as you did that morning.

1. **A short title.** Select several updates in the Low tab. The title of the pane is short: the action ("Update the Command Line Tools") or, for an update whose fix is to read an advisory, the name of the app or "Homebrew". The name is never in front of a sentence, and the header never says the name twice. Say which update still has a heavy header.
2. **An advisory to read.** Select an app of the group "Not sure" with "Advisory" at the end of its row. Under "How to fix", the sentence "Flare cannot tell which versions of ... have this flaw: check the advisory" is the heading of the fix, then the step. Say whether the step with the whole web address should be shorter (it is text of the engine, R830 point 6).
3. **"Other fixes".** Select Homebrew, or a runtime with other fixes. Under "Other fixes" each fix is one row with its title and an arrow. When the main fix has no command, the first row with a command is open; else every row is closed. Click a closed row: it opens in place with its steps and its command. Click it again: it closes. Open two rows: both stay open.
4. **The rows start again.** Open a row of "Other fixes", select another update, and come back: the rows show as at first.
5. **The line under the commands.** "Flare never runs a command." shows only while a command box of the fix shows. Close every row of an update whose main fix has no command: the line goes.
6. **Copy in an open row.** Open a row and press "Copy": the command is on the clipboard, and "Copied" shows for 2 seconds.
7. **The look of a row.** A row has the look of a folder row of a repo plan, the pointer lights it, and its tooltip says "Show the details" or "Hide the details". With VoiceOver, a row says "collapsed" or "expanded".
8. **A long command.** Select the update that removes an old Go toolchain, if you have one. Its command shows 4 lines and "Show the full command" only when it is longer than 4 lines; else it shows whole.
9. **An update with no fix text.** Select an update whose action has no step and no command (a Go runtime "Update stdlib to ..."). The pane shows no "How to fix" heading with nothing under it.
10. **The window.** With "Keep open in a window", open a row of "Other fixes" with a long command: no text is cut.
11. **Clean enough.** Look at the panel as a whole, in dark and in light, with your real data. Say which view still looks less clean than the prototype, and name it. An agent read one picture of Flare's own closed panel on 2026-12-01, and a second try failed, so do not count on it: if you want an agent to see the view, keep it on screen ("Keep open in a window", or Settings open) and say so.

## 4bw. The drawn controls of Settings, please verify

The switches, the choice of "Appearance", the time of the daily summary and the agent menu are drawn after the prototype now (ruling R831, the first of two rounds; the tab strip and the groups of Settings are the second round, section 4bx). The agents drew every state in test pictures and tested the rules; they never opened the real window, never pressed a key in it, and no test process has VoiceOver. Before the steps, build and start the new build.

1. **The switches.** Open Settings. Every switch is the drawn one: lavender with a dark knob when on (in light: deep violet with a white knob), gray with a ring when off. "Start Flare at login" is a switch too, no checkbox. Click each switch: it changes once, the knob slides, and what the switch does still works (the notifications, the scan on change, the login item with its "Open Login Items" row, "Scan Git worktrees", the agent access with its dialog, the automatic update checks in About). With Reduce motion on, the knob jumps.
2. **Not the active window.** Click another app, so that Settings is behind it. The switches keep their colors.
3. **A disabled switch.** Open the Agent Access tab and click the switch: while the dialog "Turn on" shows, the switch is half dim, not nearly gone.
4. **"Appearance".** Click "Light", "Dark" and "System": the whole app changes at once, and the chosen segment is the raised one.
5. **The time of the daily summary.** Click the hour: it is selected. Type "1" then "8": the hour is 18. Step it with the up and down arrows. Press Tab: the minute is selected. Close Settings and open it again: the time is kept. The digits follow your macOS setting for a 12 or a 24 hour clock. Turn "Notifications" off: the field is gray and cannot be edited. With "Keyboard navigation" on, click the hour so that the field has its ring, then turn "Notifications" off: the ring goes (no test has a real key window, and this part changed after the last review). Change "Appearance" while the General tab shows: the digits change color at once.
6. **The agent menu.** On the Agent Access tab with the switch on, the choice of the agent is a soft button with a small arrow. The pointer lights it. A click opens the macOS menu with a check mark on the chosen agent, and a choice changes the setup under it.
7. **The keyboard.** Turn on "Keyboard navigation" in System Settings (Keyboard). Press Tab through the General tab: each switch, each segment and the time field get a lavender ring, one after the other, and the ring is not cut by the edge of a row. The time field has one ring around the whole field, and none around the digits. Space changes a switch and selects a segment. On the Agent Access tab, Tab reaches the agent menu and it shows the ring (say so if it shows no ring). Click another app: say whether a ring stays in the Settings window behind it.
8. **VoiceOver.** Turn VoiceOver on and go through the General tab, the Agent Access tab and About. Each name is read once, with its control and its value: "Notifications", "Daily summary at", "Scan when something changes", "Start Flare at login", "Appearance" with each choice and which is selected, "Connect an agent" with the chosen agent, the update switch of About. No name is read two times, and no control is without a name.
9. **The welcome window.** Only when you see the welcome window (the `defaults` commands of step 10 of section 4az show it again): the rows of "Your code", the login switch and the agent switch of the Done page are the drawn switches. A click on the path of a folder row changes its switch once. Outside the Applications folders, the login switch is half dim.

## 4bx. The drawn Settings window, please verify

The Settings window has its own tab strip and its own groups now, after the prototype, and no macOS tab bar and no grouped form (ruling R832, which changes R699; the second of two rounds). This is the round with the risk: each earlier bug of Settings was a bug of the window, and no agent can open the real Settings window. The agents drew every tab (`settings-window-<tab>` in the render folder) and tested the height rule with a window that never showed. This round is one commit; if the window has a bug that cannot be fixed fast, the commit goes back alone and the drawn controls of section 4bw stay. Before the steps, build and start the new build. Do steps 1, 2, 5 and 9 on the macOS 15 or the macOS 26 Mac too.

1. **The strip.** Open Settings from the more menu of the panel. Under the title bar is a strip with five tabs, each a small glyph before its name: General, Code Folders, Agent Access, Sources, About. Every name shows whole. The selected tab has a lavender tint, and the pointer lights the others.
2. **The height at a tab change.** Click each tab in turn, and then in another order. The window takes the height of each tab at once. Nothing is cut, no empty room stays under the last group, and the top edge of the window does not move. No band of another color flashes at the bottom while the window grows.
3. **A tab that grows.** On General, turn on "Start Flare at login" when macOS asks for approval (or turn notifications off in System Settings and come back): the new row shows, the window grows by that row, and its top edge stays. On Code Folders, add and remove a folder: the window follows.
4. **A tall tab.** Click Sources. The window stops at its largest height and the list scrolls under the strip. The strip stays in place, and the rows meet it with a clean edge.
5. **The title bar.** The title says "Flare Settings" on every tab. The title bar and the strip have one color with no line between them, and one thin line is under the strip. Look in dark and in light. Change "Appearance" while Settings shows: the band follows at once. The three window buttons are in their place, and nothing of the content is under the title bar.
6. **Each way to open.** Close Settings. Open it with "Settings…" of the more menu, with ⌘, while the panel shows, with "Settings…" of the app menu while another Flare window is open, with "Add folders…" of the panel (it opens on Code Folders), and from the window of "Keep open in a window". Each time the title, the title bar and the height are right, the window is in front, it opens under the menu bar icon, and the Dock icon shows while it is open and goes when the last window of Flare closes (sections 4bj and 4bt, steps 92 to 96, still hold).
7. **The tab that opens.** Click Sources, close Settings, open it again with "Settings…": it opens on Sources. Quit Flare and start it: Settings opens on General.
8. **The groups.** Each tab shows its rows in boxes with round corners and thin lines between the rows, as the pane of the panel. Every row, button and line of text of before is there (compare with what you know of each tab). On Code Folders, click a folder row: it is selected, and the minus button removes it. A refused change shows its problem row, and the tab scrolls to it.
9. **The keyboard.** With "Keyboard navigation" on in System Settings: Tab goes through the five tabs, then through the controls of the tab. A tab with the focus has a lavender ring that does not cover the tab beside it. Space selects the tab. Say whether you miss the arrow keys between tabs.
10. **VoiceOver.** The strip is read as a tab bar, and each tab as a button with its name, with "selected" on the one that shows. Say so if you want VoiceOver to say "tab".
11. **A tab change keeps nothing small.** Select a folder row on Code Folders, click General, click Code Folders: the row is not selected any more. Say so if this is a problem.
12. **Clean enough.** Say whether Settings now looks like the window of the prototype, and what still does not.

## 4by. The owner's second look: the gap, the mark, the light, the fade, the hint, the status zone and the type, please verify

Seven points that the owner sent on 2026-12-01 after the use of the build are built (rulings R833 to R836). The pane that did not start from the top is fixed too (R837). No agent opened the app. Build with `make app`, start `build/Flare.app`, and check in the light look and in the dark look.

1. **The gap.** Click the icon: a clear space of 6 points is between the bottom of the menu bar and the top of the panel. Do it on the built-in screen (with the notch) and, if you have one, on an external screen. If you use a menu bar that hides itself, do it there too and say what you see.
2. **Settings and the window.** Open Settings from the more menu, and choose "Keep open in a window": each opens under the menu bar with the same space, a little lower than before.
3. **The mark.** In the header of the list, the trail of the mark gets thinner and runs into the center of the star, as in the menu bar icon. While the Urgent tab has updates the star is orange. Open the all clear state with an ignored update if you can (or look at the picture `panel-all-clear-ignored.png` of the tests): the big mark has the same form.
4. **The warm light.** The corner behind the mark has the warm light in every state: with no Urgent update, in all clear, in the Ignored list, with the search open, in dark and in light, on the panel and in the window. Say whether its strength is right.
5. **The words under the light.** The names and counts of the tabs, the placeholder of the search field and the count of "Ignored N" are a little stronger than before (they are under the light now). Say so if a tab that is not selected is too strong beside the selected one.
6. **The fade.** In a list with more rows than fit, scroll with the trackpad: the rows fade out at the top and at the bottom, the fade comes in with no jump, and at the start and at the end of the list no row is washed. Do the same in the pane of an update with many flaws, in the status view and in the Ignored list. Say whether the first frame after the panel opens shows a hard edge at the bottom for a moment.
7. **A row that comes into view.** Go through a long list with the arrow keys, down to the last row and back up: the selected row is always whole and clear of the fades. Click a notification of an update that is far down: the same.
8. **The hint.** Press `/`: the search field shows "Esc to close" at its right. Type a long word: the typed words do not draw over the hint. Press Escape: the search closes. With VoiceOver, the field is read once with the hint, and the words are not a second element.
9. **No line while Flare works fine.** With a fresh scan and no problem, the list goes to the bottom of the panel, with no status line and no hairline. Wait for a scheduled scan, or press ⌘R: no line comes and goes (the ring of the header turns).
10. **The line of a problem.** Make the lamp warm or red (for example quit Docker if you scan images, or turn Wi-Fi off and scan): the line shows with its lamp, its words and "Checked <time>", and its top hairline is one line with the hairline of the action bar across the panel. A click on it still opens the status view.
11. **"Flare status".** Open the more menu: "Flare status" is after "Ignored updates", with a glyph. It opens the status view at its top, also while no line shows and in the window. A second choice leaves the view open. Say whether the words and the glyph are right.
12. **Reduce motion.** Turn on "Reduce motion" in System Settings and scan: "Scanning…" shows at the bottom of the list for the time of the scan, in a line as high as the action bar.
13. **Notes with a green lamp.** If the status view says "Flare is working" with "N notes below.", the list shows no line. Say so if you want a line in that case.
14. **The type.** Compare the panel with the prototype side by side: the text of the app is as light as the prototype's, or a little lighter in the wordmark "Flare" and in the names of the rows. If the text is as heavy as in the build before, say so: then something made a font before the first step of the app (R834, point 5). Compare text inside a scrolling list with text outside it (the header, the action bar): both have the same weight. Look at Settings and at the welcome window too.
15. **The type outside the panel.** Open the more menu of Flare beside a menu of another app: the words of Flare's menu are a little thinner. The same is true for an alert, for the folder panel of "Add folders…" and for the update window. Look at the panel on an external screen with no Retina scale if you have one. Say so if the text is too thin anywhere.
16. **The no-code row.** Only if you can remove every code folder for a moment (Settings, Code Folders): the row "Flare checks no code yet." at the bottom of the list has its top line at the height of the line of the action bar, while no status line shows. With a warm or red lamp under it, the row is lower and the line of the lamp is the line of the action bar (R835).
17. **The first open after a launch.** Quit Flare, start it, and click the icon once, with a tab that has few updates (as your tab "High" with 6): the heading of the first group shows whole under the tabs, with the selected first row under it; nothing is cut or washed, and the list does not move after the panel shows (R836). Do it again with a tab that has more rows than fit, and with the Docker group selected: the pane starts at its header, with the reason box under it, also when its open main entry is far down (R837). Click another row and the Docker group again: the pane starts at its header again. Then click a notification of a Docker entry far down the group, once with the panel open and once with the panel closed: that entry opens and is in sight. Say so if the first frame of the panel is empty or has a wrong size for a moment.
18. **A selection with no glide.** Open the status view ("Flare status"), then press the down key: the status view closes and the list shows the new row at once, with no glide. With no status view, the down key to a row that is out of sight still glides. Say so if you want the glide in the first case too.
19. **An entry that you opened.** Select the Docker group, open an entry far down in its pane, then click another tab and come back: the pane starts at its header, and the entry is still open below, out of sight (R837). The same happens when you open and close the status view. Say so if you want the pane to come back to the entry that you opened. Then scroll the pane of any update down, close the panel and open it again: the pane keeps its place, because the panel keeps its views between opens. Say so if the pane must start at its top at each open of the panel too.

## 5. Decisions that wait for the owner

1. **Approve a convention change.** Task 21 added the agent access exception to `docs/conventions/inventory-stays-on-the-mac.md` (findings may go to the agent's model provider after the owner turns agent access on). It matches engine design section 12.2, but AGENTS.md says a convention changes only with the owner's approval.
2. **Check the build rulings.** `docs/superpowers/rulings.md`, section "Engine build", lists every decision the builder made (R1 to R42). These change or refine rules the owner had approved, so check them first:
   - Plan rulings 1 and 2 (feed seq refused, loopback not exposed), approved before the build.
   - R28, R29, R31 and R59: notify once per vulnerability for code and images, once per macOS update group and once per app update, instead of once per finding.
   - R39: `flare-engine scan` records notifications only with `--notify`.
   - R42: every whole-Mac scan is saved for the agent, marked incomplete when part of it failed.
   - R43 to R48, from the final review: private registries not checked, an agent cannot hide a notification that was never sent, the go command search, `missing` apart from `stale`, the Docker time budget, and counts instead of app names for the agent.
   - Final review fix 1: a malicious-package match that is "not sure" now goes near the top of the list with no notification, like any other "not sure" match (main design 7.2 and 7.4). Ruling R66 later made one exception: the engine group of a host browser.
   - R50 to R55, from the live QA: approved by the owner on 2026-11-05.
3. **The memory of the Go call check.** Decided on 2026-11-05: import check first, then the call analysis with its own limits (`docs/DECISIONS.md` section 3).
4. **The older open items** in `docs/DECISIONS.md` section 4 (weekly full sync, size target, EPSS rounding, UI design talk).
5. **The feed hosting questions** in `docs/DECISIONS.md` section 4, items 9 to 11, are closed: the source licenses are built (R420), the feed host is `feed.flarescan.dev`, and the public feed has `legacy_signals: false` (2026-11-09). Item 11 stays open only for the Docker feed of the other Mac.

## 6. How to resume with an agent

Tell the agent: "Resume the Flare engine QA from `docs/QA.md`." The agent:

1. Reads `AGENTS.md`, `docs/DECISIONS.md` and this file.
2. Asks the owner for the decisions in section 2.2.
3. Runs steps 1, 3, 4 and 5, and writes the builder reviews.
4. Fixes each `flare_wrong` with a layer 1 golden case, through the normal review loop.
5. Hands the owner the step 6 list and waits.

The progress ledger of the build is `.superpowers/sdd/2026-11-04-flare-engine/progress.md` (git-ignored, on the build Mac only). It is not needed to resume; this file and `docs/superpowers/rulings.md` hold what matters.

## 4bz. Settings in the pane, please verify

Settings shows in the right part of the panel now, and there is no Settings window (ruling R838). No test can make the real menu bar, the app menu or a real dialog. Install a new build first (`make app`, then your install).

1. **A launch.** Quit Flare and start it. No window opens by itself: no Settings window and no empty window. With the welcome, only the welcome shows.
2. **The app menu.** While the welcome window or the window of "Keep open in a window" is in front, choose "Settings…" in the Flare menu, and press ⌘,. Settings opens in the panel (or in that window), on the tab it showed last.
3. **Open Settings from the welcome.** Only when the Done page of the welcome shows "Open Settings": press it. The panel opens on Code Folders.
4. **Add Folder from the menu bar panel.** Open Settings, Code Folders, and press "Add Folder…". The panel closes and the folder dialog shows as a window of its own. Say so if the dialog opens behind another app. Press Cancel: the panel opens again on Code Folders. Do it again and add a folder: the panel opens again and lists it. In the window of "Keep open in a window" the dialog is a sheet on that window.
5. **The time field.** On General, click the hour of the daily summary, type "1" then "8", and step it with the up and down arrows. The list does not move, and no other key acts.
6. **The question of Agent Access.** Turn the switch on. The question shows under the switch, with "Cancel" and "Turn On". Cancel leaves access off. Turn the switch on again and change the tab: access stays off. Turn it on again, click another app (the panel closes), open the panel: the question is still there. Press "Turn On": access goes on.
7. **Settings stays.** Open Settings, click another app, then open the panel again, also some minutes later. Settings shows on the same tab, until you press "Done" or Escape.
8. **The look.** Look at the strip and at each of the five tabs, in dark and in light, on the panel and in the window. On a small screen the strip shows the names with no glyphs. No name is cut, and "Done" is always in sight.

## 4ca. The empty states, please verify

The list of the all clear state shows what Flare checked, and an empty tab no longer says that updates were there. Install a new build first (`make app`, then your install). You can see the all clear state only when no update is listed, or with the preview of step 6; the pictures `panel-all-clear*.png` of the tests show it too.

1. **The "Checked" lines.** In the all clear state, the list shows "Checked" with "Your Mac", "Code" and "Docker", each with the age of its last check ("2 min ago"). The lines take no click and have no color.
2. **Docker off.** Quit Docker Desktop and scan: the Docker line does not show.
3. **No code folder.** Remove every folder in Settings, Code Folders: the Code line goes away, and "Flare checks no code yet." shows. Add a folder: the Code line comes back only after the scan of the folder ends.
4. **An empty tab.** On an empty tab the list and the pane say "No urgent updates." (or "No updates in High.", "No updates in Low.") and "A new update shows here after a scan finds it.".
5. **The art.** In the all clear state with nothing ignored, the pane shows the illustration (a laptop with the logos of Chrome, Docker, Visual Studio Code and Homebrew, a shield with a check mark, a folder and a box) above "Nothing to do". Say whether the logos are clear at this size. With an ignored update it shows the Flare mark and "Nothing to fix". Set Appearance in Settings to Light on a dark Mac, then to Dark on a light Mac: the art follows the panel, also in the window of "Keep open in a window", and also when you change the setting while the panel is open.
6. **The preview.** Your Mac has updates, so use the launch argument of a `make app` build to see the empty states. Quit Flare, then run `open /Applications/Flare.app --args -FlarePreview all-clear`: the pane shows the art and the list shows the "Checked" lines with the real ages. Quit, then run it with `all-clear-ignored`: with ignored updates, the pane shows the Flare mark and "Nothing to fix". Quit, then run it with `empty-tab` and choose the Urgent tab (the panel opens on High): the Urgent tab is empty and shows the words of step 4, and High and Low keep their updates. A banner or the daily summary still posts and can name a real update during a preview; its click then opens a tab or the list, not the update. Do not press Ignore, Undo or Show again during a preview: they still change your real marks, and a thing that "Show again" brings back stays hidden until a launch with no argument. With `empty-tab`, an update that a later scan moves to Urgent leaves the list during the preview. Quit and open Flare with no argument: the real updates show again, and nothing you ignored changed.

## 4cb. Excluded folders, please verify

The Code Folders tab has a second list, "Excluded folders": folders inside your code folders that Flare does not read (ruling R843). Agents built it with made-up folders in temporary places; no test read or wrote your engine database. Install a new build first (`make app`, then your install).

1. **The look.** Open Settings, Code Folders. Under the code folders shows the group "Excluded folders" with a plus and a minus and the line "Flare does not scan these folders or anything in them.", then the switch "Scan Git worktrees". With no excluded folder, the group has only the plus and the minus, and no second main button shows. With no code folder, the group does not show.
2. **Add one.** Press the plus of "Excluded folders" and choose a folder inside one of your code folders that holds a lock file with a known flaw (a generated or old project). No second dialog comes. The folder shows in the list, a scan starts, and after it the findings of that folder are gone. The Health tab lists the folder once under "Not checked" with the sentence "You excluded this folder in the Settings of Flare ...". No update shows as done only because its findings left.
3. **A wrong choice.** Press the plus and choose a code folder itself, a folder that holds a code folder, or a folder outside your code folders. The list does not change, and the line "Choose a folder inside a code folder. It must not be a code folder or hold one." shows under the list.
4. **Remove it.** Select the excluded folder and press its minus. It leaves the list at once with no dialog, a scan starts, and the findings of the folder come back.
5. **A terminal.** `/Applications/Flare.app/Contents/MacOS/flare-engine folders exclude '<folder>'` asks you to type yes. `flare-engine folders show` then lists the folder under "excluded:", and `flare-engine settings` shows it in `"excluded_folders"`. Set it back with `flare-engine folders exclude ''`.
6. **The height.** With three code folders, a refused change with its command and the switch, the tab is now about 613 points high, so it scrolls a little in the panel, and the problem scrolls into view. Say if the switch or the problem is hard to reach.
