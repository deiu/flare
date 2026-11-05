# Alert Rules Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the alert rules that the owner approved on 2026-11-05 (ruling R69): Flare interrupts the person only for a proven threat, and every other due finding goes into one daily summary.

**Architecture:** The tiers stay as they are and decide where a finding shows. A new predicate, `finding.Alerts`, decides which due findings interrupt. The notified table gets a channel (`alert`, `summary`, `reminder`), so a finding that was only in a summary can still alert later. `Notifications` returns alerts only; a new `BuildSummary` returns the summary, which a new `flare-engine summary` command gives to the app at the time the person chose. A 3-day reminder, a "Flare cannot see" alert and one banner per scan complete the rule. Google's "exploit exists in the wild" note joins KEV and Apple's note as proof of an attack.

**Tech Stack:** Go 1.26.3, SQLite (modernc), the standard `testing` package, Node for the docs gate.

**Spec:** Ruling R69 in `docs/superpowers/rulings.md` (the approved rule, read it first), `docs/DECISIONS.md` section 3 ("The alert rules"), main design `docs/superpowers/specs/2026-11-03-flare-design.md` section 7.2 and engine design `docs/superpowers/specs/2026-11-04-flare-engine-design.md` sections 3.3 and 5. R69 changes those sections where they disagree; the design files are dated records and are not rewritten.

## Global Constraints

- Read `AGENTS.md` (landmines, verification, working agreements) and the conventions it lists before writing code, tests or docs. The conventions that apply to every task: `comments-explain-why`, `tests-sit-beside-the-code`, `tests-earn-their-place`, `tests-check-meaning-not-words`, `prove-each-new-test`, `unit-tests-do-not-sleep`, `doubt-means-not-sure`, `one-change-at-a-time`, `docs-in-simple-english`.
- Never run `flare-engine scan --notify` or `flare-engine summary --record` against the owner's real engine database (`~/Library/Application Support/Flare/engine/`). Tests use temporary data folders. Never run `flare-pipeline run` or `serve`.
- Live tests only for the package that a task changes: only Task 1 has one (`FLARE_LIVE=1 go test ./internal/source/chromerel/`).
- Times in tests are fixed values. No test reads the real clock or sleeps.
- Commits go straight to `main`, in simple English, with no trailer of any kind (no Co-Authored-By, no Claude-Session, no "Generated with").
- Verification for every task: `go vet ./... && go test -race ./...` and `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.
- A question that this plan does not answer becomes a ruling in `docs/superpowers/rulings.md` (decision; reason; cost if wrong), numbered after the last one (R69 today).
- The exact numbers of R69: a reminder after 72 hours, a weekly summary after 7 days, "Flare cannot see" after 72 hours, confirmed by a later scan at least 12 hours after the first one that saw it.

## Review Focus

1. A database from before this build has notified rows from the old rule. They must read as channel `alert`, so the first summary after the upgrade does not show Chrome, Cursor or the 13 code findings as new, and nothing alerts again (Task 3 and Task 4 tests).
2. The first scan after the upgrade is not a first scan: a saved output exists, so alerts are possible, but a KEV finding that the old rule told already must stay quiet (Task 5 test).
3. `flare-engine summary` with no saved scan must exit with a clear error and code 1, never panic and never record (Task 7 test).
4. A Mac that was off for days: if the first scan after it wakes syncs a fresh feed, there is no "Flare cannot see" alert; if the local pipeline has not published yet, the alert waits 12 hours and comes only if the feed is still old (Task 8 test rows).
5. A KEV finding with no fix sits in the summary; when the fix comes it must alert once, and its summary row must not silence it (Task 5 test).

### Task 1: Google's "exploit exists in the wild" note as a signal (pipeline)

**Files:**
- Create: `internal/source/chromerel/chromerel.go`, `chromerel_test.go`, `live_test.go`, `testdata/` (two or three real Atom pages from the Chrome Releases blog, saved by the live test the first time)
- Modify: `internal/store/store.go` (column, migration and method), `internal/store/store_test.go`, `internal/config/config.go` and `config_test.go` (`SourceURLs.ChromeReleases`), `internal/feed/types.go` (`Signal.GoogleExploited`), `internal/source/signals/signals.go`, `internal/pipeline/pipeline.go` (run order), `internal/pipeline/pipeline_test.go` (the fake upstream serves the new source), `AGENTS.md` (the `internal/source/` row)

**Interfaces:**
- Produces: `feed.Signal.GoogleExploited bool` with JSON `google_exploited,omitempty`; `(*store.Store).AddGoogleExploited(cves []string) error`; `store.CVEFacts.GoogleExploited bool`.

- [ ] **Step 1: Write the failing tests** in `chromerel_test.go`:
  - `TestASentenceThatSaysAnExploitExistsInTheWildMarksItsCVEs`: the text "Google is aware that an exploit for CVE-2026-1234 exists in the wild." gives `[CVE-2026-1234]`; "Google is aware of reports that exploits for CVE-2026-1 and CVE-2026-2 exist in the wild." gives both; a post that lists CVEs with no such sentence gives none.
  - `TestThePostsOfTheTestdataGiveTheKnownCVEs`: parsing each saved Atom page gives the CVEs that the test lists for that page.
  - `TestTheStoreKeepsEveryGoogleExploitedCVE`: `AddGoogleExploited([A])` then `AddGoogleExploited([B])` leaves both A and B marked (the blog feed keeps only recent posts, so an old post that leaves the feed must not clear its CVE).
  - `TestAnOlderStoreGetsTheGoogleColumn`: a store file made without the `google` column opens, gets the column with 0 in every row, and keeps its rows. The owner's `pipeline.db` is such a file, and the launchd job must not fail on it.
  - In `internal/source/signals`: `TestTheSignalCarriesGoogleExploited`.
- [ ] **Step 2: Run them, expect FAIL.** `go test ./internal/source/chromerel/ ./internal/store/ ./internal/source/signals/`
- [ ] **Step 3: Implement.** The source is named `chromerel`. It reads the URL in `SourceURLs.ChromeReleases` (YAML key `chrome_releases`, default `https://chromereleases.googleblog.com/feeds/posts/default`), because the pipeline may contact only the source URLs in its configuration (`docs/conventions/inventory-stays-on-the-mac.md`). It uses `internal/fetch` and an ETag cache, as `sofa` does. The fake upstream in `internal/pipeline/pipeline_test.go` serves a small Atom page for it, so no unit test calls the real network. In the text of each entry (HTML tags removed), each sentence that contains both "exploit" and "in the wild" marks every `CVE-\d{4}-\d{4,}` in that sentence. `cve_facts` gets the column `google INTEGER NOT NULL DEFAULT 0`. The store has no migration step today, so `Open` adds one: after the schema runs, when `pragma_table_info('cve_facts')` has no `google` column, it runs `ALTER TABLE cve_facts ADD COLUMN google INTEGER NOT NULL DEFAULT 0`. `AddGoogleExploited` only sets the flag and never clears it. An empty result is not an error. The pipeline runs `chromerel` before `signals`.
- [ ] **Step 4: Run the tests, expect PASS.** Then run the live test once: `FLARE_LIVE=1 go test ./internal/source/chromerel/`. It must find at least one CVE in the real feed, or report that the newest posts have none.
- [ ] **Step 5: Commit.** "Add Google's in-the-wild note as a pipeline signal"

### Task 2: The alert predicate and the vendor note in the facts (engine)

**Files:**
- Create: `internal/finding/alert.go`, `internal/finding/alert_test.go`
- Modify: `internal/finding/finding.go` (`Finding.GoogleExploited`, the facts builder), `internal/finding/tier.go` (`Facts.VendorExploited`, `Tier`, `MoreUrgent`), `internal/finding/tier_test.go`

**Interfaces:**
- Consumes: `feed.Signal.GoogleExploited` (Task 1).
- Produces: `Facts.VendorExploited bool` with JSON `vendor_exploited,omitempty` (Apple's or Google's note); `Facts.NoFix bool` with JSON `no_fix,omitempty` (the finding has no fix); `func Exploited(f Facts) bool` (KEV or VendorExploited); `func Alerts(f Finding) bool`; `func fixCame(old, cur Facts) bool` (old has `NoFix`, cur does not).

- [ ] **Step 1: Write the failing tests.**
  - `TestAVendorNoteCountsLikeKEVForTheTier`: certain, severity high, not exposed, `VendorExploited: true` gives `Notify`.
  - `TestANewVendorNoteIsMoreUrgent`: `MoreUrgent` is true when the old facts were not exploited and the new facts have only `VendorExploited`; it is false when the old facts had KEV and the new facts have KEV and `VendorExploited` (the old rows of the owner's database have KEV and no `vendor_exploited`, and the macOS findings must not alert again after the upgrade).
  - `TestTheMergedSentRowsKeepTheVendorNote`: `sentByVuln` over one row with `VendorExploited` and one without gives `VendorExploited` true, and over two rows with `NoFix` true and false gives `NoFix` false.
  - `TestWhichFindingsAlert` (table): certain KEV with a fix: true; certain KEV with `Fix.NoFix`: false; certain vendor-exploited with a fix: true; certain malicious with `Fix.NoFix`: true; certain critical exposed, not exploited: false; certain critical code runtime dependency: false; not sure KEV: false; a host browser engine finding that `EngineDue` accepts and that is KEV with a fix: true; the same engine finding when it is critical but not exploited: false; a hidden finding: false.
- [ ] **Step 2: Run them, expect FAIL.** `go test ./internal/finding/`
- [ ] **Step 3: Implement.** `Tier` treats `Exploited(f)` where it treats KEV today. `MoreUrgent` compares `Exploited(old)` with `Exploited(cur)` in place of the KEV flags; this also brings back a finding that the owner marked irrelevant when a vendor note comes, as KEV does today. `NoFix` stays out of `MoreUrgent`, so a fix that comes never brings back a marked finding; only the alert path uses `fixCame`. `sentByVuln` merges `VendorExploited` with OR and `NoFix` with AND (one row with a fix means the fix is not new). `Alerts` is: not hidden, and either (certain and (malicious, or exploited with a fix)), or (`EngineDue(f)` and exploited with a fix). The facts builder sets `VendorExploited` from `AppleExploited || GoogleExploited` and `NoFix` from `Fix.NoFix`; the finding takes `GoogleExploited` from its signals as it takes `AppleExploited` (`finding.go`, the alias loop).
- [ ] **Step 4: Run the tests, expect PASS.**
- [ ] **Step 5: Commit.** "Add the alert rule and count vendor notes like KEV"

### Task 3: A channel on each notified row (store)

**Files:**
- Modify: `internal/edb/schema.sql`, `internal/edb/edb.go` (`schemaVersion` 4, `migrate`), `internal/edb/marks.go` (`NotifiedRow.Channel`, `Notified`, `SaveNotified`), `internal/edb/storage_test.go` (where the migration tests are), `internal/edb/settings.go` and `settings_test.go` (`AlertState`), `internal/finding/notify.go` (`Sent.Channel`), `internal/engine/marks.go` (`notify` reads and writes the channel), `internal/agent/tools.go` (`sentEntry.Channel` with JSON `channel`, and the tool description)
- Create: `internal/edb/testdata/schema_v3.sql`

**Interfaces:**
- Produces: `const ChannelAlert = "alert"`, `ChannelSummary = "summary"`, `ChannelReminder = "reminder"`, `ChannelFirst = "first"` in `internal/finding/notify.go` (`first` marks a finding that the first scan saw and did not show: it keeps later scans from alerting about it, but it does not count as told); `NotifiedRow.Channel string`; `Sent.Channel string`; and:
  ```go
  // internal/edb
  type AlertState struct {
      LastSummary  time.Time
      LastComplete time.Time
      BlindSince   time.Time
      BlindAlerted bool
  }
  func (d *DB) AlertState() (AlertState, error)
  func (d *DB) SaveAlertState(s AlertState) error
  ```
  The state lives in the `settings` table under the keys `last_summary`, `last_complete_scan`, `blind_since` and `blind_alerted`. `Settings()` ignores these keys.
- Decision: the key of `notified` stays the primary key, so a later row of the same finding key replaces the earlier one on any channel. A reminder row therefore uses the key `reminder|` plus the finding key, so that it never replaces the alert row (Task 6).

- [ ] **Step 1: Write the failing tests.**
  - `TestAVersion3DatabaseKeepsItsNotifiedRowsAsAlerts`: open a database made from `schema_v3.sql` with one notified row; after the upgrade `Notified()` returns it with `Channel == "alert"` and `user_version` is 4.
  - `TestTheChannelOfANotifiedRowIsStored`: save rows with each channel, read them back.
  - `TestTheAlertStateIsStored`: save and read back each field; a new database gives the zero value.
  - In `internal/agent`: `TestTheNotificationsToolShowsTheChannel`.
- [ ] **Step 2: Run them, expect FAIL.**
- [ ] **Step 3: Implement.** Version 4 adds `channel TEXT NOT NULL DEFAULT 'alert'` to `notified`, in the same transaction style as version 3 (the column is added only when the table exists without it). `notify` in `internal/engine/marks.go` still records `alert` for now.
- [ ] **Step 4: Run the tests, expect PASS.**
- [ ] **Step 5: Commit.** "Store the channel of each notification"

### Task 4: The daily summary (pure)

**Files:**
- Create: `internal/finding/summary.go`, `internal/finding/summary_test.go`
- Modify: `internal/finding/notify.go` (extract the builder; move the R67 reminder here), `internal/finding/output.go` (`Summary` type), `internal/finding/notify_test.go` (`TestEngineReminderWhenTheEngineLooksStuck` moves to `summary_test.go`)

**Interfaces:**
- Consumes: `Alerts`, `Exploited` (Task 2); `Sent.Channel` and the channel constants (Task 3).
- Produces:
  ```go
  type Summary struct {
      Due    bool           `json:"due"`
      Weekly bool           `json:"weekly"`
      New    []Notification `json:"new"`
      Open   int            `json:"open"`
  }
  func BuildSummary(active []Finding, sent map[string]Sent, lastSummary, now time.Time) (Summary, map[string]Sent)
  const weeklySummaryAfter = 7 * 24 * time.Hour
  ```
  `Notification` gets `Malicious bool` (JSON `malicious,omitempty`) and `Exploited bool` (JSON `exploited,omitempty`), true when any due finding of it is malicious or `Exploited`; Task 9 orders the banner by them. And the unexported `buildNotifications(due map[string][]Finding, active []Finding, reminder map[string][]Finding, engineSince map[string]time.Time, now time.Time) []Notification`, which both `Notifications` and `BuildSummary` use, so a summary item and an alert of the same findings have the same title, counts and action.

- [ ] **Step 1: Write the failing tests.**
  - `TestASummaryHasEveryDueFindingThatWasNeverTold`: a critical exposed Chrome finding and a critical code finding, no sent rows: two items in `New`, `Due` true, `Open` 2.
  - `TestAToldFindingIsNotNewAgain`: the same findings with sent rows of channel `summary` (or `alert`): `New` empty.
  - `TestAFindingThatBecameMoreUrgentIsNewAgain`: a summary row without KEV, the finding now has KEV and no fix: it is in `New`.
  - `TestTheWeeklySummary`: no new item, `Open` 2: last summary 8 days ago gives `Due` and `Weekly` true; 6 days ago gives `Due` false; `Open` 0 and 8 days gives `Due` false.
  - `TestTheStuckEngineReminderIsInTheSummary`: the old R67 test, now on `BuildSummary`; the item has `Reminder` true.
  - `TestTheSummaryRecordsItsFindingsOnTheSummaryChannel`.
  - `TestTheFirstSummaryListsWhatTheFirstScanSaw`: a KEV macOS finding with only a row on channel `first` is in `New`.
- [ ] **Step 2: Run them, expect FAIL.**
- [ ] **Step 3: Implement.** A finding is a candidate when its tier is notify or `EngineDue(f)` is true. It is new when its notify ID has no sent row on any channel other than `first`, or when it is more urgent than the merged rows of those channels (`sentByVuln`). A row on channel `first` never counts as told. `Open` counts the distinct notify IDs of the candidates. `Due` is true when `New` is not empty, or when `Open > 0` and the last summary is zero or 7 days old or more; `Weekly` is `Due` with an empty `New`. The R67 reminders (`engineReminders`) are computed here and no longer in `Notifications`.
- [ ] **Step 4: Run the tests, expect PASS.**
- [ ] **Step 5: Commit.** "Build the daily summary"

### Task 5: Notifications become alerts only

**Files:**
- Modify: `internal/finding/notify.go` (`Notifications`), `internal/finding/notify_test.go`, `internal/finding/osnotify_test.go`, `internal/engine/marks.go` (`notify`, `AgentMark`), `internal/engine/marks_test.go`, `internal/engine/engine.go` (pass `first`), `internal/engine/engine_test.go`, `cmd/flare-engine/main_test.go` (`TestScanRecordsNotificationsOnlyWithNotify` uses a KEV finding)

**Interfaces:**
- Consumes: `Alerts` (Task 2), the channels (Task 3), `buildNotifications` (Task 4).
- Produces: `func Notifications(active []Finding, sent map[string]Sent, now time.Time, first bool) ([]Notification, map[string]Sent)`.

- [ ] **Step 1: Write the failing tests.**
  - `TestOnlyAProvenThreatAlerts`: certain critical exposed Chrome: no alert; certain KEV macOS with a fix: one alert; certain malicious npm package: one alert.
  - `TestTheFirstScanNeverAlerts`: KEV macOS with `first` true: no alert, and its keys are recorded on channel `first`; the next scan with the same facts and `first` false: still no alert.
  - `TestAlertsDoNotWaitForTheSummary`: after a first scan, a new KEV finding at the second scan alerts, with no summary ever recorded.
  - `TestTheAgentCannotMarkWhatOnlyTheFirstScanSaw` (in `internal/engine`): a KEV finding with only a `first` row is not told, so `AgentMark` refuses it (ruling R44).
  - `TestASummaryRowSilencesAnAlertWithTheSameFacts`: KEV macOS with a fix was told on channel `summary` (the first summary): no alert at the next scan.
  - `TestAFixThatComesAfterTheSummaryAlerts`: KEV with no fix was told on channel `summary` (its row has `NoFix`); now it has a fix: one alert.
  - `TestAnAlertIsNotRepeated`: an `alert` row for the same ID and facts: no alert.
  - `TestARowOfTheOldRuleKeepsAKEVFindingQuiet` (Review Focus 2): a row with channel `alert` written before this build, same KEV facts: no alert.
  - `TestAHostBrowserEngineAlertsOnlyForAFlawUsedByAttackers`: the R66 engine finding with critical and no KEV: no alert (it is in the summary of Task 4); with KEV and a fix: one alert with `NotSure` true.
  - Keep the grouping tests (R59, R31, R28): change their findings to KEV where the test is about grouping, so that they still alert. Delete no test whose point still holds.
- [ ] **Step 2: Run them, expect FAIL.**
- [ ] **Step 3: Implement.** A finding is due for an alert when `Alerts(f)` is true and its notify ID has no row on any channel, or is more urgent than the merged rows of all channels (`MoreUrgent`), or `fixCame(merged, f.Facts)`. With `first` true, return no alert and record the findings that would alert on channel `first`. Other rows are recorded on channel `alert`. In `internal/engine`, `first` is true when `db.LastOutput()` finds no saved output before this scan. So alerts start at the second scan and never wait for the summary, while the first summary still lists everything that the first scan saw (Task 4). `AgentMark` does not count a `first` row as told (R44).
- [ ] **Step 4: Run the tests, expect PASS.**
- [ ] **Step 5: Commit.** "Alert only for proven threats"

### Task 6: One reminder 3 days after an alert

**Files:**
- Modify: `internal/finding/alert.go`, `internal/finding/alert_test.go`, `internal/engine/marks.go` (`notify` appends the reminders)

**Interfaces:**
- Produces: `func Reminders(active []Finding, sent map[string]Sent, now time.Time) ([]Notification, map[string]Sent)`; `const alertReminderAfter = 72 * time.Hour`.

- [ ] **Step 1: Write the failing tests.**
  - `TestAnOpenAlertGetsOneReminderAfterThreeDays`: alert row 71 hours old: none; 72 hours old: one, with `Reminder` true and the title "Still to do: " plus the alert's title; recorded on channel `reminder`; with that reminder row: none.
  - `TestAFixedAlertGetsNoReminder`: no active finding with that ID alerts any more: none.
  - `TestANewerAlertMovesTheReminder`: a second alert row of the same ID 1 day old: none.
- [ ] **Step 2: Run them, expect FAIL.**
- [ ] **Step 3: Implement.** For each notify ID: the newest row of channel `alert` is 72 hours old or more, no `reminder` row is newer than it, and an active finding of that ID still `Alerts`. The reminder ignores the "Tomorrow" mark, which does not exist yet (R69, cost if wrong); the plan that adds that mark must make the reminder skip a finding that has it.
- [ ] **Step 4: Run the tests, expect PASS.**
- [ ] **Step 5: Commit.** "Remind once about an open alert after 3 days"

### Task 7: The summary command

**Files:**
- Modify: `internal/engine/` (new file `summary.go` with its test), `cmd/flare-engine/main.go` (subcommand list and usage), new `cmd/flare-engine/summary.go`, `cmd/flare-engine/main_test.go`, `AGENTS.md` (the `cmd/flare-engine/` row)

**Interfaces:**
- Produces:
  ```go
  // internal/engine
  var ErrNoScan = errors.New("engine: no saved scan")
  func Summary(o Options, record bool, now time.Time) (finding.Summary, error)
  ```

- [ ] **Step 1: Write the failing tests.**
  - `TestTheSummaryCommandShowsAndRecords` (cmd): a fake scan with one critical exposed finding; `summary --format json` shows it in `new`; `summary --record` records it; the next `summary` has `due` false.
  - `TestTheSummaryCommandWithNoScanFails` (Review Focus 3): with no database and with a database that has no saved scan, `engine.Summary` returns an error that `errors.Is(err, engine.ErrNoScan)`, nothing is recorded, and the command exits with code 1.
- [ ] **Step 2: Run them, expect FAIL.**
- [ ] **Step 3: Implement.** `engine.Summary` takes `engine.lock` as `mark` does, reads the active findings from the saved output, the notified rows and the state. `Finding.Facts` is not in the JSON (`json:"-"`), so it sets the facts of each read finding again with `FactsOf`. `edb.ErrNoDatabase` and a missing saved output both give `ErrNoScan`. Then it calls `BuildSummary`, and with `record` and `Due` saves the rows and `LastSummary`. The command has `--record` and `--format json|text` (JSON by default, as `scan`). The text form prints one line per new item and one line "N open".
- [ ] **Step 4: Run the tests, expect PASS.**
- [ ] **Step 5: Commit.** "Add the summary command"

### Task 8: The alert when Flare cannot see

**Files:**
- Create: `internal/finding/blind.go`, `internal/finding/blind_test.go`
- Modify: `internal/engine/engine.go` (after the notifications), `internal/engine/engine_test.go`

**Interfaces:**
- Consumes: `AlertState` (Task 3); the feed time from `db.FeedGenerated()`.
- Produces:
  ```go
  type BlindState struct {
      Since   time.Time
      Alerted bool
  }
  func Blind(feedTime, lastComplete time.Time, st BlindState, now time.Time) (*Notification, BlindState)
  const blindAfter = 72 * time.Hour
  const blindConfirm = 12 * time.Hour
  ```

- [ ] **Step 1: Write the failing tests** (`TestFlareCannotSee`, a table):
  - feed 71 hours old, last complete scan now: no alert, state empty.
  - feed 73 hours old, empty state: no alert, `Since` = now.
  - same, 11 hours later: no alert; 12 hours later: one alert with VulnID `flare:blind`, title "Flare has had no new security data for 3 days.", action "Flare can miss new problems. Open Flare to see why.", `Alerted` true.
  - after that: no second alert.
  - feed fresh again: state empty; a later old feed starts a new episode.
  - feed fresh, last complete scan 4 days old: the alert title is "Flare has not finished a scan for 4 days." after the 12 hours.
  - Review Focus 4: the Mac was off for 5 days and the first scan after it syncs a fresh feed: no alert.
- [ ] **Step 2: Run them, expect FAIL.**
- [ ] **Step 3: Implement.** Blind when the feed is 72 hours old or more, or the last complete scan is. The number of days in the title is the whole days of the older of the two ages. In `engine.Run`: a scan is complete when it has no error line and no stale shard (the same rule as `completeOf` in `internal/agent`); a complete scan sets `LastComplete` to now; a zero `LastComplete` becomes now at the first scan, so the 3 days count from the first scan. Only a scan that records notifications reads and writes the state and adds the alert.
- [ ] **Step 4: Run the tests, expect PASS.**
- [ ] **Step 5: Commit.** "Alert once when Flare cannot see for 3 days"

### Task 9: One banner per scan

**Files:**
- Create: `internal/finding/banner.go`, `internal/finding/banner_test.go`
- Modify: `internal/finding/output.go` (`Output.Banner *Banner` with JSON `banner,omitempty`; `SchemaVersion` 2), `internal/engine/engine.go`

**Interfaces:**
- Produces:
  ```go
  type Banner struct {
      Title string `json:"title"`
      Body  string `json:"body"`
      Count int    `json:"count"`
  }
  func BannerFor(alerts []Notification) *Banner
  ```

- [ ] **Step 1: Write the failing tests** (`TestOneBannerPerScan`):
  - no alert: nil.
  - one alert: its title and its action, count 1.
  - three alerts (a malicious package, a KEV app, the blind alert): title "Flare found 3 problems that need action today.", body is the malicious alert's title followed by ", and 2 more.", count 3.
- [ ] **Step 2: Run them, expect FAIL.**
- [ ] **Step 3: Implement.** The top alert is the first by this order: `Malicious`, then `Exploited`, then the blind alert (VulnID `flare:blind`), then a `Reminder`; ties by VulnID. `SchemaVersion` goes to 2 because `notifications` now holds alerts only and the output has `banner`.
- [ ] **Step 4: Run the tests, expect PASS.**
- [ ] **Step 5: Commit.** "Group the alerts of a scan into one banner"

### Task 10: Docs

**Files:**
- Modify: `docs/conventions/doubt-means-not-sure.md` (only with the text that the owner approved; see the ledger), `AGENTS.md` (rows of `internal/finding/`, `internal/edb/`, `cmd/flare-engine/` if Task 7 did not), `docs/DECISIONS.md` (section 1 state), `docs/QA.md` (any line that says a critical exposed tool notifies), `docs/diagrams/engine.html` (the notification step, if it names the old rule), `docs/design/ui/README.md` (the engine work is done)

- [ ] **Step 1:** Search the living docs for the old rule: `grep -rn "critical exposed\|notif" AGENTS.md docs/*.md docs/diagrams/engine.html docs/design/ui/README.md`. Change each line that is now false. Do not change dated records under `docs/superpowers/`.
- [ ] **Step 2:** Run `NODE_OPTIONS= node scripts/check-agent-docs.mjs` and `go vet ./... && go test -race ./...`. Expected: both pass.
- [ ] **Step 3: Commit.** "Update the docs for the alert rules"

## Execution notes

- The tasks are in dependency order. Tasks 1 and 2 touch different packages but Task 2 needs the signal of Task 1, so they run one after the other.
- The app is not built. These items wait for the app plan and are recorded in `docs/DECISIONS.md`: showing the banner, running `summary` at the chosen time, and the alert when no scan ran at all for 3 days.
