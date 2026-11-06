# App stage 1 polish: owner feedback of 2026-11-06

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix the five points that the owner found in the installed stage 1 app.

**Architecture:** One engine task adds the flaw data and fixes the action words in Go. Two app tasks change the popover header and the detail view. The rules stay in Go; the app only shows them.

**Tech stack:** Go (engine), Swift 6 and SwiftUI (app, macOS 26).

**Spec:** `docs/superpowers/specs/2026-11-05-app-stages-design.md` (stage 1), changed by the owner feedback below. Owner words, 2026-11-06:

1. "clicking the Scan now button should turn into "Scanning..." with a spinner or something to show that an scan is taking place"
2. "the "Checked 1 minute ago" notice should be near the scan button (think about how to best place it) so the user knows at a glance if they need to scan or not"
3. "for apps (like Cursor), when viewing the notice for the item, we should have the option to launch/open the app so the user can act immediately"
4. "the Fixes numbers are not very useful since there's no other information there; ultrathink how we can improve this and also add a link to the website/resource that has more information about the exploit/attack"
5. "I've updated Arc and ran the scan again, but the app was still in the list."

## What point 5 is

The scan was correct. Arc was updated at 09:55:19 and scanned at 09:55:33. Arc 1.169.0 ships Chromium 155.0.8059.80, and Chrome has fixes up to 157.0.8103.38, so Arc has 419 known flaws that its maker has not shipped. The defect is the words: the action "Update arc" says that an update fixes it, and the person did that. Flare cannot know the newest Arc version without a request to the vendor, which `inventory-stays-on-the-mac` does not allow. So the action must say what is true: check for an update, and if there is none, the fix is not out yet.

The lowercase names ("Update arc", "Update cursor to 3.0", "Update chrome to 156...") are a second defect: the titles use the mapping ID, not the name the person knows.

## Global constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs.
- The rules stay in Go. The app shows what the engine says.
- Output schema stays 3: the new fields are added, and the app ignores fields it does not know.
- The main view never shows vulnerability IDs, the tier names (`notify`, `top`, `list`, `hidden`), "KEV" or "CVE". The flaw list (detail view, then "Show all") may show IDs in small mono text (ruling below).
- The app never runs a fix command. Opening an app or System Settings is not a fix command (owner, point 3).
- The app opens links in the default browser; the app itself makes no network request.
- Never run `flare-engine scan --notify`, `summary --record`, `mark` or `tomorrow` against `~/Library/Application Support/Flare/`. Never launch the app; the owner does.
- Gate before each commit: `make check`.
- Commits go to `main`, with no AI attribution line of any kind.

## Rulings made for this plan (they go to `docs/superpowers/rulings.md` in Task 4)

- The flaw list may show the vulnerability ID in small mono text, because the owner asked for a link to the details, and a developer searches by the ID. The main view rule stays.
- A flaw is "likely to be used soon" when its EPSS is 0.10 or more (a 10% chance of use in the next 30 days, which is in the top few percent).
- The link of a flaw is the first reference that is not a plain index page (`cve.org`, `osv.dev`, `nvd.nist.gov`) and not a closed bug tracker (`issues.chromium.org`, `bugs.chromium.org`); else the first reference. A flaw used in real attacks that is in the KEV list also gets the CISA catalog link.
- A host browser engine action becomes "Check <App> for an update", with effort `check_update` ("Check for an update"), because Flare cannot know if an update exists. Urgency does not change (R66).
- The popover header shows the time of the last scan next to "Scan now". The time turns warm when the last complete scan is more than 4 hours 30 minutes old, because the app scans every 4 hours, so an older time means a scan was missed. This changes R115 and R113 (owner).
- "Open <App>" shows for app things; "Open Software Update" shows for macOS and Safari. Other kinds get no open button in this round.

## Task 1: The flaw data and the action words (engine)

**Files:** `internal/things/` (things.go and a new flaws.go with its test), `internal/finding/actions.go` and its test, the golden or fixture data the tests need.

**Produces (JSON on each thing):**

```go
// FlawCounts counts the flaws of a thing for the detail view.
type FlawCounts struct {
    Exploited int `json:"exploited"` // used in real attacks (KEV, Apple note, Google note)
    Likely    int `json:"likely"`    // EPSS >= 0.10 and not exploited
    Critical  int `json:"critical"`
    High      int `json:"high"`
    Medium    int `json:"medium"`
    Low       int `json:"low"`
    Unknown   int `json:"unknown"`
}

// Flaw is one flaw of a thing, in the words of the detail view.
type Flaw struct {
    ID        string `json:"id"`         // the vulnerability ID
    Title     string `json:"title"`      // plain title, see below
    Level     string `json:"level"`      // critical, high, medium, low, unknown
    Exploited bool   `json:"exploited"`
    Likely    bool   `json:"likely"`
    Fixed     string `json:"fixed"`      // the fixed version, "" when none
    URL       string `json:"url"`        // the details page, see the ruling
    AttackURL string `json:"attack_url"` // the CISA KEV page, "" when not in KEV
}
```

`Thing` gets `Counts FlawCounts json:"counts"`, `FlawList []Flaw json:"flaw_list"` (every flaw of the thing, one per vulnerability ID; the existing `flaws` and `critical` ints stay), and `Note string json:"note,omitempty"`.

Rules:
- Order of `flaw_list`: exploited first, then level (critical, high, medium, low, unknown), then likely, then EPSS from high to low, then ID.
- `Title`: the record summary with a leading product self-description sentence removed ("Cursor is a code editor built for programming with AI."): only a first sentence that starts with the component or product name (case insensitive) followed by "is a" or "is an", and only when another sentence follows. A first sentence that does not start with the name stays (negative test: "A crafted page is able to ..." stays whole), cut at a word boundary to 160 characters with "...". Empty summary gives "No description in the record".
- `Note` for a thing with host browser engine findings: "<App> uses Chromium <engine version>. Chrome has fixes up to <highest fixed version>. <App> may already have some of these fixes, because Flare compares its Chromium version only. If <App> says it is up to date, it has not shipped a newer Chromium yet." (Gecko: Firefox and the Gecko milestone, same shape.) Empty for every other thing. The hedge keeps `doubt-means-not-sure` and agrees with the `browser_engine` sentence.
- Action of host engine findings: title "Check <App> for an update" (it reads right for every name: "Check Arc for an update", "Check Zen for an update"), steps `["Open <App> and look for an update."]`, effort `check_update` with label "Check for an update". Add the effort to the effort table and its label.
- App names in action titles: use the app's own name (the bundle name, as `describe` gives for apps: "Arc", "Cursor", "Google Chrome"), not the mapping ID. This holds for update, relaunch and host engine titles.

The new effort and the title change touch other code: grep every use of `ActionUpdateApp`, `EffortUpdate`, the effort table, `groupKey` and the action titles (golden `want.json` files, `testdata/golden/layer1`, the app fixture). Expect diffs such as "Update cursor" to "Update Cursor". Read each diff and say in the report why it is right; do not accept a golden update blindly.

Tests (sentence names, beside the code): the order rule; the title rule (the Cursor sentence, a Chromium sentence kept whole, a long one cut, an empty one); the link rule (cve.org first then a GHSA link gives GHSA; a Chromium record gives the release blog, not the bug tracker; only cve.org gives cve.org); the counts; the KEV link; the note for an Arc thing with two fix versions; the host engine title and effort; an app title uses "Cursor", not "cursor". Break each new test once.

- [ ] Write the failing tests. Run them and see them fail.
- [ ] Implement. Run `make check`.
- [ ] Commit in two commits: "Name apps by their own name in action titles" and "Add the flaw list, counts and engine note to things".

## Task 2: The scan state and the time of the last scan (app)

**Files:** `app/Sources/FlareKit/Engine/Scheduler.swift`, `app/Sources/FlareKit/Present/Presenter.swift`, `app/Sources/FlareKit/Views/PopoverView.swift`, `app/Sources/Flare/FlareApp.swift`, their tests, `RenderTests.swift`.

Rules:
- The scheduler tells when a scan starts (`onScanStart`), for the 4 hour scan, the locked retry and "Scan now".
- `Screen.scanning: Bool`. It is true from the start until a result arrives.
- While scanning, the button shows a small spinner and "Scanning…" and is disabled; the icon does not change.
- The header: "Flare" at the left; at the right, the time words ("Checked 2 min ago", from `checkedAgo`) next to the button, so both read as one unit, then the quit button. The time is muted, and warm when the last scan is more than 4 h 30 min old ("Checked 6 hours ago"). Before the first result, the time words are hidden.
- The footer shows only an error or a warning and is hidden when it has none.
- Tests: the presenter scanning flag (start, then each result kind ends it); the overdue rule at 4 h 30 min exactly (not warm) and one second more (warm); a render of the header while scanning and a render of an overdue header. Break each new test once.

- [ ] Write the failing tests; run; implement; read the renders; `make check`; commit "Show the scan state and the last scan time next to Scan now".

## Task 3: The detail view: open the app, and the flaws (app)

**Files:** `app/Sources/FlareKit/Model/ScanOutput.swift`, `app/Sources/FlareKit/Views/DetailView.swift` and a new flaw list view, tests, the fixture (`make fixture` after Task 1), renders.

Rules:
- Decode `counts`, `flaw_list` and `note` (all optional, so an older output still decodes).
- The button of an app thing whose effort is `relaunch` says "Switch to <App>": the same call brings the running copy forward, where its own relaunch button is. "Open <App>" would promise more than it does.
- "Open <App>" (app things, the bundle at `location`, only when it exists and ends with `.app`, with `NSWorkspace.shared.openApplication(at:configuration:)`) and "Open Software Update" (macOS and Safari, `x-apple.systempreferences:com.apple.Software-Update-Settings.extension`). The button is the accent button at the top of "How to fix".
- The "Fixes" stat row goes. In its place, "What the update fixes":
  - One line of counts, only the parts that are not zero, in this order: "<n> used in real attacks" (warm red), "<n> likely to be used soon", "<n> critical", "<n> high", "<n> medium", "<n> low". Example: "8 flaws: 3 high, 5 medium".
  - The `note` line when there is one.
  - The first 3 flaws as rows: the severity square, the title (2 lines at most), small tags ("Used in real attacks", "Likely to be used soon"), the fixed version, and a link button "Details ↗" that opens `url` (and "Attack report ↗" for `attack_url`). The ID shows in small mono text under the title.
  - "Show all <n> flaws" when there are more than 3: a list route with every flaw in the same row form, in `CappedScroll`.
- Tests: decode of the new fields and of an output without them; the counts line words; the open target per kind (app with a path, app with a missing path, macOS, Safari, repo gives none). Renders: a detail with flaws and a note (Arc-like), and the full flaw list. The golden fixture has no Arc-like thing, so hand-make that JSON in the test (as the earlier render tests do), with enough flaws to scroll. The full list uses `LazyVStack`, because a real browser thing has hundreds of flaws. Break each new test once.

- [ ] Run `make fixture`; write the failing tests; run; implement; read the renders and copy them to `docs/design/ui/renders/app-stage-1-*.png`; `make check`; commit "Add the open button and the flaw list to the detail view".

## Task 4: Docs and rulings

- `docs/superpowers/rulings.md`: the rulings of this plan, after the last R number; say "This changes R115:" and "This changes R113:" where they do.
- `docs/QA.md` section 4b: steps for the scan state, the header time, the open button, the flaw list and its links, and Arc after an Arc update.
- `docs/design/ui/README.md`: name the new renders.
- `AGENTS.md`: fix any line these changes make false.
- `make check`; commit "Add the stage 1 polish rulings and QA steps".
