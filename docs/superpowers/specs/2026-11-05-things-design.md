# Things: the engine data for app design D

Date: 2026-11-05. State: approved by the owner "for now" (2026-11-05); the owner checks it in the live QA of the app.

Each decision has a mark that tells who made it: **(owner)**, **(my call)** or **(builder)**.

## 1. Intent

Board D (`docs/design/ui/README.md`) shows things to do, not vulnerabilities. Today the engine gives action groups and findings. On the owner's Mac, it gives 1,224 action groups, and the app would have to turn them into the 79 things of board D by itself. This design moves that work into the engine. Then the app only shows what the engine says, and the rules stay in Go, where the tests and the harness are.

The engine must give five things that it does not give now:

1. One "thing" for each app, repo or other unit that one update fixes.
2. An effort value for each thing.
3. A plain reason for each thing, and a plain sentence for each reason code.
4. The things that are done since the last scan.
5. A "Tomorrow" mark that puts a thing aside until the next day.

## 2. Goals, non-goals and anti-goals

### Goals

- The scan output has a list of things. The app can draw the main view of board D from this list with no other rule.
- A thing keeps the same ID from scan to scan, also when its version changes. "Done" and "Tomorrow" depend on this.
- Each thing has: its place, its time word, its strongest reason, its effort, its action, its counts, and its findings.

### Non-goals

- The app itself. The app is step 4 and has not started.
- The text of the alert banner and of the daily summary. The engine keeps the R69 rules for them. The app makes the summary text of board D ("4 things on your Mac today. Quickest: Chrome, 1 min.") from the things **(my call)**.
- New matching rules. The findings, tiers, confidence and alert rules do not change.

### Anti-goals

- A thing must never show as done when Flare did not look again. A false "done" makes the person stop at a real risk. This is the worst outcome of this design.
- "Tomorrow" must never hide a new, worse risk.
- The main view must not show vulnerability IDs, tier names or counts of flaws (board D, owner).

## 3. What one thing is

A thing is one unit that the person fixes in one sitting **(owner, for apps and repos)**.

On this Mac:

- One thing per app at its path. The findings of a browser engine (R60, R66) belong to the thing of the host app, because one update of Arc fixes both **(owner)**.
- One thing for macOS. Its action uses the highest fix that the findings need. Today Chrome alone gives 6 action groups (one per fix version); as a thing, it is one **(owner)**.
- One thing for all of Homebrew, with one `brew upgrade` command that names every formula and cask that needs it **(owner)**.
- One thing per runtime install, for example node 20 from nvm. Its end-of-life findings belong to it **(owner)**.
- One thing per extension **(owner)**.
- One thing per Docker image, under "On this Mac". Its action is to rebuild or pull the image **(my call; the owner did not choose a place)**.

In your code:

- One thing per repo. It holds every dependency finding of every lock file in the repo, the end-of-life findings of its Dockerfile base images and the Go standard library findings of its `go.mod` files **(owner)**. The person fixes all of them in one sitting **(owner)**.

Safari: one thing of its own, because Apple ships Safari updates also apart from macOS **(my call)**.

### 3.1 The thing ID

The ID is the place, the kind and the stable name and location of the unit **(my call)**:

- an app: its bundle ID and its path;
- macOS: one fixed ID; Safari: one fixed ID; Homebrew: one fixed ID;
- a runtime: its name, its source (nvm, pyenv, and so on) and its major line;
- an extension: its host (VS Code, Cursor, Chrome profile, Firefox profile) and its extension ID;
- a Docker image: its repository name and tag;
- a repo: its path.

The ID never has the installed version, so an update keeps the ID. The exact format is **(builder)**.

### 3.2 Time word, reason and counts

- The time word comes from the most urgent finding of the thing: `notify` is Today, `top` is This week, `list` is Later **(owner, board D)**. A due engine finding of a host browser (`EngineDue`, R66) counts as Today, because board D shows "Update Arc" in Today **(my call, from board D)**. A thing whose findings are all `hidden` is not a thing.
- The strongest reason is the first one that a finding of the thing has, in this order **(my call)**:
  1. Malicious package (board D has no label for it; I add it as the strongest).
  2. Used in real attacks (KEV, Apple's note or Google's note, R69).
  3. Reachable from the internet (the finding is exposed).
  4. Critical flaw.
  5. May be behind on security fixes (a not sure finding).
- A thing that has none of these five reasons gets one of two more reasons: "Out of support" (only end-of-life findings) or "Security fix" (any other finding) **(owner for the labels, my call for the rule)**.
- A not sure reason shows only when no certain finding of the thing has a stronger reason.
- Each reason has a code and a label. The app shows the label. The labels are the words of board D **(owner)**.
- The counts (number of flaws, number of critical flaws) are for the detail view only **(owner)**.

### 3.3 Effort

Each thing has an effort code and a label **(my call; the labels of board D are the owner's words)**:

| Action of the thing | Effort label |
|---|---|
| The update is on disk and needs a relaunch | Relaunch, 1 min |
| Update an app, an extension or a runtime | Update, a few min |
| Update macOS | Restart, about 20 min |
| Homebrew | One command |
| A repo | Code change |
| A Docker image | Rebuild |
| No fix exists | No fix yet |

A thing with several actions (for example an app that needs an update and has a finding with no fix) takes the effort of the action that fixes its most urgent finding **(my call)**.

### 3.4 Plain sentences for reason codes

Every reason code that the output can hold gets one plain sentence: the confidence reasons of a match (for example `browser_engine`, `homebrew_vs_upstream`, `version_not_comparable`) and the reasons of the "not checked" list (for example `docker_not_running`, `scan_budget`). Each sentence says in simple English what Flare does not know, or why it did not look. Example: `browser_engine` gives "Arc may already have this fix. Flare compares its Chromium version only." The sentences are in the engine, in one table, and a test checks that every reason code has one **(my call)**. The words are **(builder)**, and the owner reads the list in the review.

## 4. Done since the last scan

- A thing is done when the last scan had it and this scan does not, and this scan checked its place again **(owner)**.
- "Checked again" means: the area of the thing did not fail as a whole, and the input of the thing is not in the "not checked" list and has no error line of its own **(my call, from the anti-goal)**. Errors are kept for each input, so that one broken lock file does not stop every repo from being done **(my call)**.
- A unit that is gone from a place that Flare checked again is done. Examples: the person removed the app or the extension, rebuilt the image on a newer tag, or moved the runtime to a new major. Flare tells the person to do these things, so they must count **(my call)**.
- These exits are not "done" **(my call)**:
  - A folder that the owner removed from Flare's list. The repo leaves the list with no word.
  - A thing whose findings all have a "Not relevant" mark (from the owner or the agent). It goes to the marked list. An agent must never make a thing look done.
  - A thing whose findings all fell to `hidden`. It leaves the list with no word.
- A thing whose place Flare did not check in this scan stays in the list with the findings of the last scan that checked it, and has a "not checked" flag with the reason. Examples: Docker is off, the scan budget ended, or a lock file has an error **(my call; the owner accepted "It shows as not checked instead")**.
- If this scan finds only some of the findings of a thing, the thing stays, with lower counts **(owner)**.
- The output lists the things done during the current day, with their ID, name and place, so the app can show "1 of 4 done on this Mac". The day starts at the last daily summary **(my call)**. The progress counts are per place: the done things of Today, and the Today things that are left.
- A thing that comes back after it was done (for example a new flaw in the same app) is a new item and not "undone" **(my call)**.

## 5. The "Tomorrow" mark

All of this section is **(owner)** except where it says otherwise.

- "Tomorrow" puts one thing aside until the next daily summary. It does not mark anything safe and it does not change the urgency.
- Until then, the thing does not show in Today, in "Next up", in the alert reminder or in the daily summary. It shows in a quiet list in the detail of the app **(my call for the list)**.
- When the time ends, the thing shows again in the same way as before. If it was an alert, Flare alerts again, with the same reason and the same urgency. This alert goes past the notify-once rule of R28 and R69 **(owner)**. If the person presses "Tomorrow" each day, Flare alerts each day **(my call, from the owner's answer)**.
- While the mark is on, the findings of the thing are left out of every alert, reminder and summary, and no row is recorded for them, so the next summary after the mark still has them **(my call)**. When one notification covers several things (one CVE in three repos, R28), the other things still get it.
- A fix that comes for a finding of the thing (`fixCame`, R69) ends the mark like a more urgent finding, because then the person can act **(my call)**.
- If the thing gets a finding that is more urgent (the "more urgent" rule of R28 and R69) during that time, the mark ends at once and Flare shows the thing immediately.
- The person can press "Tomorrow" again each day. Flare does not count the presses.
- If the next scan does not find the thing, it is done (section 4), and the mark goes away.
- The mark is stored in the engine database with the thing ID, the end time and the facts of the thing at the time of the mark **(my call)**. The app gives the end time, because only the app knows when the summary comes **(my call)**.
- The command line has a `tomorrow` command for the app. Like `mark`, it asks for a typed `yes` in a terminal unless the app calls it **(builder: how the app call is told apart)**.
- The agent cannot press "Tomorrow". The MCP server gets no tool for it **(my call)**: an agent that hides an alert for a day hides it from the person.

## 6. Where the data goes

- The scan output JSON gets a `things` list and a `done` list, and its schema version goes from 2 to 3 **(my call)**. The action groups and findings stay in the output for the harness and the detail view.
- The agent read tools return the things too **(my call)**.
- The engine database stores what "done" and "Tomorrow" need: the thing IDs of the last scan, and the marks **(builder: the tables)**.

## 7. Constraints

- The conventions in `docs/conventions/` hold, in particular `doubt-means-not-sure` (a thing is not done on doubt) and `one-change-at-a-time`.
- The scan must not get slower in a way that the person sees. The things are made from the findings that the scan already has.
- The output stays readable by the harness. The harness keeps comparing findings, not things.

## 8. Left to the builder

- The exact ID format, the table layout and the JSON field names.
- The words of the reason sentences (the owner reads them in the review).
- How the `tomorrow` command knows that the app calls it.
- A "Not relevant…" mark for a whole thing (board D has it in the detail view). The mark scopes of today (key, vuln, component, image) have none for a repo. This waits for the app step **(my call)**.
- The order of things in a time word. A rule close to the order of `finding.Group` is the default.
