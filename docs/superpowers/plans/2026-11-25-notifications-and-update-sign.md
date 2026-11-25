# Notifications that stay, Urgent notifications and the update sign: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Tell the person at once about new Urgent findings, tell them each day about new High findings, keep Flare's notifications on screen, and announce a new version of Flare with a notification and a line that always lead to the newest version.

**Architecture:** The engine decides and words what a scan and a summary tell (`internal/finding`, `internal/engine`); the app only posts the engine's banner and picks its sound and click (`app/Sources/FlareKit/Tell`). The update side moves from Sparkle's scheduled check to an hourly probe that FlareKit schedules and the `Flare` target's `SparkleUpdater` runs; the app posts one notification for each new version and shows a line at the top of the main view.

**Tech Stack:** Go 1.x (engine), Swift 6 with SwiftUI and Swift Testing (app), Sparkle 2.6.4 (only in the `Flare` target), UserNotifications.

**Spec:** `docs/superpowers/specs/2026-11-25-notifications-and-update-sign-design.md`

## Global Constraints

- Read the root `AGENTS.md` (landmines), the `AGENTS.md` of each folder a task touches, and each file of `docs/conventions/` whose subject the task touches. Never run the installed app, `make install`, the pipeline or a notarization.
- Docs, comments and commit messages in simple English (`docs/conventions/docs-in-simple-english.md`); no em dashes, no `---` separators; no AI attribution of any kind in commits.
- Each new test fails once before its code exists, or once with the code broken (`docs/conventions/prove-each-new-test.md`). Go test names are sentences (`TestAnUrgentFindingThatIsNotAThreatAlerts`); Swift test functions are sentences too.
- Tests use fakes and test clocks; no test posts a real notification, starts Sparkle or sleeps (`docs/conventions/unit-tests-do-not-sleep.md`).
- FlareKit never links Sparkle. The app runs no command of a thing.
- Verification of every task: `go vet ./... && go test -race ./...`, `(cd app && swift test)`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`. All three pass before the commit.
- Rulings: R788 (Tasks 1 and 2), R789 (Task 3), R790 (Task 5), R791 (Tasks 6 and 7), each in `docs/superpowers/rulings.md` in the form of R786 (decision, builder calls, reason, cost if wrong). R788 and R789 say in those words that they change R69, an owner decision of 2026-11-05.
- Exact words (from the spec):
  - Urgent banner, several cards: title `<N> new urgent items`, body `<top title>, and <N-1> more.`
  - Summary with news: title `<N> new high items` (`1 new high item`); open sentence `<M> urgent items are still open.` (`1 urgent item is still open.`), left out when M is 0.
  - Update notification: title `Flare <version> is available`, body `Click to update.`
  - Update line: `Flare <version> is available` and the button `Update`.
  - Settings line: `Flare's notifications go away after a few seconds. Set them to Persistent to keep them on screen.` and the button `Open Notification Settings`.

## Review Focus

1. A thing already in Urgent gets a new flaw: only the new flaw ID notifies, and the told ones never come again (R28). Test in Task 1.
2. New Urgent flaws in two entries of the Docker images group: the group is one card, so the title is the one-card form, and the click opens the Urgent tab because the flaws resolve to two entries. Tests in Tasks 2 and 4.
3. The update notification is dropped because the switch "Notifications" is off: it is not recorded, and the next probe after the switch goes on posts it. Test in Task 6.
4. The person installs the update: the session ends, the probe finds nothing, and the line goes. Test in Task 6.
5. A "Tomorrow" mark ends on an Urgent thing that is not a proven threat: no notification. Test in Task 1.

---

### Task 1: New Urgent findings alert (engine)

**Files:**
- Modify: `internal/finding/notify.go` (`Notifications`, `alertDue`)
- Modify: `internal/finding/alert.go` (doc of `Alerts`, which stays the proven-threat rule)
- Test: `internal/finding/notify_test.go`
- Docs: `internal/finding/AGENTS.md`, `docs/superpowers/rulings.md` (R788, first half)

**Interfaces:**
- Produces: `func UrgentDue(f Finding) bool` in `notify.go`: true when `f.Tier == Notify || EngineDue(f) || Alerts(f)`, and `f.Tier != Hidden`. `alertDue` uses `UrgentDue` in place of `Alerts` as its first test. `Alerts` keeps its meaning (a proven threat) for `Reminders`, the `returning` path of `Notifications`, `alertRank` and the sound.

- [ ] **Step 1: Write the failing tests** in `notify_test.go`, each built with the helpers that `TestNotifyOnceAndEscalate` uses:
  - `TestAnUrgentFindingThatIsNotAThreatAlerts`: a certain critical code dependency finding (tier `Notify`, not KEV, not malicious), no sent rows, `first` false: `Notifications` returns one notification with its `VulnID`, and the recorded row has channel `alert`.
  - `TestATopFindingDoesNotAlert`: the same finding at tier `Top`: no notification, no row.
  - `TestOnlyTheNewFlawOfAnUrgentThingAlerts`: two findings of one component, one with a sent row on channel `summary` for its notify ID: one notification, for the other ID.
  - `TestTheFirstScanRecordsUrgentFindingsWithoutAnAlert`: `first` true: no notification, the row has channel `first`.
  - `TestAReturningUrgentFindingThatIsNotAThreatStaysQuiet`: a told `Notify` finding (not a threat) with its key in `returning`: no notification. The same with a KEV finding: one notification.
  - `TestAnUrgentFindingThatIsNotAThreatGetsNoReminder`: a sent row on channel `alert` 4 days old for a non-threat `Notify` finding: `Reminders` returns none.

- [ ] **Step 2: Run them.** `go test ./internal/finding/ -run 'Urgent|ATopFinding|OnlyTheNewFlaw|FirstScanRecordsUrgent|Returning'`. Expected: `TestAnUrgentFindingThatIsNotAThreatAlerts` and `TestOnlyTheNewFlawOfAnUrgentThingAlerts` FAIL (no notification); the others pass already and are proven in Step 4 by breaking `UrgentDue`.

- [ ] **Step 3: Implement `UrgentDue`** and use it in `alertDue`. The group pass of `Notifications` (other members of a group that alerts) keeps its test. Update the doc comments of `Notifications`, `alertDue` and `Alerts` to say that every new Urgent finding alerts and that only a proven threat has the reminder, the return of a "Tomorrow" mark and the sound (R788).

- [ ] **Step 4: Run the package tests, then break `UrgentDue` once** (return `Alerts(f)`, then return true): the new tests must fail each time; restore. Fix any older test whose expectation was "a Notify finding that is not a threat waits for the summary"; name each such test in the report.

- [ ] **Step 5: Docs.** `internal/finding/AGENTS.md`: the alert rule (every new Urgent finding alerts; a proven threat keeps the reminder, the return and the sound). Write R788 (first half). Run the three checks.

- [ ] **Step 6: Commit** `Alert on every new Urgent finding`.

### Task 2: One banner that counts cards and carries the threat flag (engine)

**Files:**
- Modify: `internal/finding/banner.go` (`Banner`, `BannerFor`)
- Create: `internal/engine/cards.go` (the card of each finding key)
- Modify: `internal/engine/engine.go:842` (the call of `BannerFor`)
- Test: `internal/finding/banner_test.go`, `internal/engine/cards_test.go`
- Docs: `internal/finding/AGENTS.md` (the banner words), R788 (second half)

**Interfaces:**
- Consumes: `Notification.FindingKeys`, `.Reminder`, `.Malicious`, `.Exploited`, `BlindVulnID`.
- Produces:
  - `Banner.Threat bool` with JSON `threat,omitempty`: true when a notification of the banner has `Malicious` or `Exploited`.
  - `func BannerFor(alerts []Notification, cardOf map[string]string) *Banner`. `cardOf` maps a finding key to the ID of its card: the thing ID, and for an entry of the Docker images group the group ID `docker`. A notification with no key in the map counts as a card of its own.
  - `func cardsByKey(things json.RawMessage) (map[string]string, error)` in `internal/engine/cards.go`, read from `out.Things` (the group holds its entries).
- Rules of `BannerFor`:
  - No alert: nil.
  - Every alert is new (no `Reminder`, no `BlindVulnID`) and they cover one card: title and body of the most urgent alert (as one alert today), `Count` 1.
  - Every alert is new and they cover N cards (N > 1): `<N> new urgent items`, `<top title>, and <N-1> more.`, `Count` N.
  - A reminder or the blind alert in the banner: the words of today (one alert: its own; several: `<N> problems need action now`, N = number of alerts).
  - The order of `alertRank` decides the top, as today.

- [ ] **Step 1: Write the failing tests.** `banner_test.go`: `TestNewUrgentAlertsOfTwoCardsAreCountedByCard` (three alerts, keys of two things: title `2 new urgent items`, body `<top>, and 1 more.`, `Count` 2), `TestNewUrgentAlertsOfOneCardUseTheWordsOfOneAlert` (two alerts of one thing: title and body of the top alert, `Count` 1), `TestTwoEntriesOfTheDockerGroupAreOneCard`, `TestABannerWithAReminderKeepsTheOldWords`, `TestABannerWithAThreatSaysSo` (`Threat` true with one exploited alert, false with none). `cards_test.go`: `TestEachKeyMapsToItsCard` (a repo thing and a Docker group with two entries: the entry keys map to `docker`).

- [ ] **Step 2: Run them**: they fail to compile (new signature and field).

- [ ] **Step 3: Implement** `Banner.Threat`, the new `BannerFor` and `cardsByKey`; at `engine.go:842` build the map from `out.Things` (an error goes to `out.Errors`, and the banner then counts each alert as a card). Update every other caller of `BannerFor` (grep).

- [ ] **Step 4: Run the tests; break the card count once** (count alerts) and see the two-card test fail; restore.

- [ ] **Step 5: Docs.** `internal/finding/AGENTS.md`: the banner words, and that "N problems need action now" stays only for a banner with a reminder or the blind alert. Finish R788 (the card count, the threat flag). Run the three checks.

- [ ] **Step 6: Commit** `Count the cards of an Urgent banner and say when it holds a threat`.

### Task 3: The daily summary of new High findings (engine)

**Files:**
- Modify: `internal/finding/summary.go` (`BuildSummary`), `internal/finding/output.go` (`Summary`)
- Modify: `internal/engine/summary.go` (`Summary`, `SummaryBanner`)
- Test: `internal/finding/summary_test.go`, `internal/engine/summary_test.go`
- Docs: `internal/finding/AGENTS.md`, R789

**Interfaces:**
- Consumes: `UrgentDue` (Task 1), `cardsByKey` (Task 2).
- Produces:
  - `BuildSummary`: a finding is a news candidate when `f.Tier == Top && !UrgentDue(f)`; it is new by the rule of today (never told, or `MoreUrgent`), and its row goes on channel `summary`. `Open` counts the notify IDs of the Urgent and High candidates, told or not; `Top` is the most urgent of them. The weekly rule and the engine reminder of R67 stay.
  - `Summary.OpenUrgent int` with JSON `open_urgent`: the number of cards (`cardsByKey` of the saved output) that hold an active `UrgentDue` finding. `engine.Summary` sets it, after the marks and the "Tomorrow" holds.
  - `SummaryBanner` with news: title `<N> new high items` / `1 new high item`; body for one item `<title>\n<action>`, for more `<top title>, and <N-1> more.`; then, when `OpenUrgent` > 0, a space (after a list) or a new line (after one item) and `<M> urgent items are still open.` / `1 urgent item is still open.` The weekly banner keeps its words.

- [ ] **Step 1: Write the failing tests.** `summary_test.go`: `TestANewHighFindingIsSummaryNews`, `TestAnUrgentFindingIsNotSummaryNews` (it counts in `Open`), `TestATopFindingToldBeforeIsNotNewAgain`, `TestTheWeeklySummaryCountsHighFindingsAsOpen`. `internal/engine/summary_test.go`: `TestTheSummaryBannerNamesNewHighItemsAndOpenUrgentItems` (two news items and `OpenUrgent` 3: the exact title and body), `TestTheSummaryBannerLeavesOutTheOpenSentenceWithNoUrgentItem`, `TestOpenUrgentCountsCardsAfterTheTomorrowHold`.

- [ ] **Step 2: Run them**: they fail (news is Urgent today; no `OpenUrgent`).

- [ ] **Step 3: Implement.** Keep the R75 test (`alertDue`) in the candidate loop: it now never holds a `Top` finding back, and its comment says why it stays.

- [ ] **Step 4: Run the tests; break the candidate rule once** (back to `Notify`) and see the news tests fail; restore. Fix older summary tests whose news were Urgent findings, and name them in the report.

- [ ] **Step 5: Docs.** `internal/finding/AGENTS.md` (the summary rule) and R789 (it changes R69: the summary carries the High tab; the owner chose option B on 2026-11-25). Run the three checks.

- [ ] **Step 6: Commit** `Make the daily summary announce new High findings`.

### Task 4: Sound and click of the new banners (app)

**Files:**
- Modify: `app/Sources/FlareKit/Tell/Notifier.swift` (`NotificationKind`, `NotificationTarget`, `NotificationLook`, userInfo)
- Modify: `app/Sources/FlareKit/Tell/AlertContent.swift` (`scanNotification`, `summaryNotification`)
- Modify: `app/Sources/FlareKit/Model/ScanOutput.swift` (decode `threat`; `SummaryOutput` decodes `open_urgent` only if a view needs it, else not)
- Modify: `app/Sources/FlareKit/Present/PopoverRouter.swift` and the main view that owns the selected tab (`PopoverView.swift`)
- Test: `app/Tests/FlareKitTests/` (the file that tests `scanNotification` today; grep `scanNotification(`)
- Docs: `app/AGENTS.md` (`Tell/`), R788 (the app part)

**Interfaces:**
- Consumes: `Banner.threat` (Task 2).
- Produces:
  - `NotificationKind.urgent`: no sound, a banner like `.alert`, thread `alerts`.
  - `NotificationTarget.tab(UrgencyTab)`, kept in userInfo as `tab` = the raw value; an unknown value reads as `.main`.
  - `PopoverRouter.show(tab: UrgencyTab)`: clears the stack and sets `@Published public var requestedTab: UrgencyTab?`, which the main view takes (sets its tab, then sets it back to nil).
  - `scanNotification`: kind `.alert` when `banner.threat`, else `.urgent` (the blind alert stays `.health`). Target: the one thing when every notification resolves (`thing(for:key:in:)`) to the same thing; else `.tab(.urgent)` when no notification is a reminder or the blind alert; else `.main`. The ID rules of today stay.
  - `summaryNotification`: one new item: its thing; more news: `.tab(.high)`; weekly: `.main`.

- [ ] **Step 1: Write the failing tests**: `aBannerWithNoThreatHasNoSound`, `aBannerWithAThreatPlaysTheAlertSound`, `twoAlertsOfOneThingOpenThatThing`, `twoEntriesOfTheDockerGroupOpenTheUrgentTab`, `aBannerWithAReminderOpensTheMainView`, `aSummaryWithNewsOpensTheHighTab`, `aWeeklySummaryOpensTheMainView`, `aTabTargetSurvivesTheUserInfo` (round trip, and `tab` = `nope` reads `.main`), `showTabClearsTheStackAndAsksForTheTab`.

- [ ] **Step 2: Run them**: compile failure (new cases).

- [ ] **Step 3: Implement**; the click handler of the app (where `onOpen` is set) calls `router.show(tab:)` for `.tab`.

- [ ] **Step 4: Run the tests; break the target rule once** (always `.main`) and see the click tests fail; restore.

- [ ] **Step 5: Docs** (`app/AGENTS.md`, `Tell/`: the sound only for a threat, the tab clicks). Run the three checks.

- [ ] **Step 6: Commit** `Give Urgent and summary notifications their sound and tab`.

### Task 5: Notifications that stay (app and bundle)

**Files:**
- Modify: `scripts/app-plist.sh`, `scripts/appplist_test.go` (`NSUserNotificationAlertStyle` = `alert`, in every build, not only a release build)
- Modify: `app/Sources/FlareKit/Tell/Notifier.swift` (`NotifyStyle`, `Notifying.style()`), `SystemNotifier.swift`, `Teller.swift`
- Modify: `app/Sources/FlareKit/Tell/NotificationsOff.swift` (`MacNotificationsLine`), `app/Sources/FlareKit/Settings/GeneralTab.swift` (`NotificationsRows`)
- Test: the tests of `MacNotificationsLine` and of the `Teller` permission read (grep), `scripts/appplist_test.go`
- Docs: `app/AGENTS.md` (`Settings/`, `Tell/`), `scripts/AGENTS.md` if it lists the plist keys, R790

**Interfaces:**
- Produces:
  - `public enum NotifyStyle: Sendable, Equatable { case persistent, temporary, unknown }`.
  - `Notifying.func style() async -> NotifyStyle`, with a protocol extension default `.unknown`, so the fakes do not change. `SystemNotifier` maps `UNAlertStyle.alert` to `.persistent`, `.banner` to `.temporary`, else `.unknown`, from the same `notificationSettings()` read.
  - `Teller`: `@Published public private(set) var style: NotifyStyle`, read every time the `Teller` reads the permission.
  - `MacNotificationsLine.temporary`: when the switch is on, the permission is `.allowed` and the style is `.temporary`. `init?(switchOn:permission:style:)` (the old init passes `.unknown`). Its sentence is the exact Settings line of the Global Constraints; its button `Open Notification Settings` calls `openNotificationSettings(bundleID:open:)`.

- [ ] **Step 1: Write the failing tests**: `aTemporaryStyleGivesTheLineAndItsButton`, `aPersistentStyleGivesTheAllowedLine`, `theSwitchOffGivesNoLineWhateverTheStyle`, `theTellerReadsTheStyleWithThePermission` (a fake with `.temporary`); Go `TestThePlistAsksForPersistentNotifications`.

- [ ] **Step 2: Run them**: they fail.

- [ ] **Step 3: Implement.** The row in `NotificationsRows` shows the sentence and the button under the switch, as the `.needed(.turnOn)` row does.

- [ ] **Step 4: Run the tests; break the style mapping once**; restore.

- [ ] **Step 5: Docs** and R790 (cost if wrong: macOS applies the key only where Flare has no notification setting yet; the settings URL with `id` is the same as for "Turn on"). Run the three checks.

- [ ] **Step 6: Commit** `Ask for notifications that stay and say when they do not`.

### Task 6: The hourly update probe and the update notification (app)

**Files:**
- Modify: `app/Sources/FlareKit/Update/UpdateModel.swift`
- Create: `app/Sources/FlareKit/Update/UpdateProbeLoop.swift`, `app/Sources/FlareKit/Update/UpdateAnnouncer.swift`
- Modify: `app/Sources/Flare/SparkleUpdater.swift`, `app/Sources/Flare/FlareApp.swift` (wiring)
- Modify: `app/Sources/FlareKit/Tell/Notifier.swift` (`NotificationKind.update`, `NotificationTarget.update`), `app/Sources/FlareKit/Settings/AboutTab.swift` only if its switch binding changes
- Modify: `scripts/app-plist.sh`, `scripts/appplist_test.go` (`SUEnableAutomaticChecks` false; `SUScheduledCheckInterval` removed)
- Test: `app/Tests/FlareKitTests/UpdateModelTests.swift` (or the file that tests `UpdateModel` today), a new `UpdateProbeLoopTests.swift`
- Docs: `app/AGENTS.md` (`Update/`, `app/Sources/Flare/`), `docs/RELEASES.md` (the check interval and gentle reminders), R791

**Interfaces:**
- `UpdateDriving` gains `func probe()` (runs `checkForUpdateInformation`; does nothing while a session is open). `automaticallyChecks` now means the hourly probe: the driver keeps it in the defaults key `updateProbeOn`; the first start of this build copies Sparkle's old `automaticallyChecksForUpdates` into it, then sets Sparkle's to false at every start.
- `SparkleUpdater` (as `SPUUpdaterDelegate`): `updater(_:didFindValidUpdate:)` calls `model?.found(version: item.displayVersionString)`; `updaterDidNotFindUpdate(_:)` calls `model?.noneFound()`. `standardUserDriverWillFinishUpdateSession` calls `model?.sessionEnded()`. The gentle-reminder delegate methods go (no scheduled check runs).
- `UpdateModel`:
  - `init(driver: (any UpdateDriving)?, announcer: UpdateAnnouncer? = nil)`.
  - `found(version:)` sets `ready` and starts `Task { await announcer?.announce(version) }`; the tests await the announcer through the fake tell.
  - `noneFound()` clears `ready`.
  - `sessionEnded()` asks the driver for a probe at once and does not clear `ready`.
  - `update()` is `driver?.checkForUpdates()` (a check that the person starts reads the appcast again).
  - `probeNow()` is `driver?.probe()`, called by the loop only while `automaticallyChecks` is true.
- `UpdateProbeLoop` (`@MainActor`): `init(model: UpdateModel, clock: some Clock<Duration>, firstDelay: Duration = .seconds(120), interval: Duration = .seconds(3600))`, `func run() async`: waits `firstDelay`, probes, then probes every `interval` counted from the start of the loop, until cancelled. The app starts it at launch with `ContinuousClock`; tests use a test clock.
- `UpdateAnnouncer` (`@MainActor`): `init(tell: @escaping (NotificationContent) async -> Teller.TellResult, defaults: UserDefaults)`, `func announce(_ version: String) async`. It posts only when `version` differs from the defaults key `announcedUpdateVersion`, and stores the version on `.told` or `.held`, never on `.missed`. Content: ID `update`, thread `update`, kind `.update`, the exact title and body of the Global Constraints, target `.update`.
- `NotificationKind.update`: no sound, a banner also while the popover is open. `NotificationTarget.update`: the click calls `UpdateModel.update()`.

- [ ] **Step 1: Write the failing tests** (fake `UpdateDriving`, fake tell, a `UserDefaults(suiteName:)` removed after the test, a test clock):
  - `aFoundVersionIsAnnouncedOnce` (two `found` of 0.5.0: one post), `aNewerVersionIsAnnouncedAgain`, `aMissedPostIsTriedAtTheNextFind` (`.missed` then `.told`: two posts, stored after the second), `aHeldPostCountsAsAnnounced`.
  - `noneFoundClearsTheLine`, `theEndOfASessionProbesAtOnceAndKeepsTheLine`, `updateStartsACheckThatThePersonStarts`.
  - `theLoopProbesAfterTheFirstDelayAndThenEachHour` (advance the clock 120 s: 1 probe; +3600 s: 2), `theLoopDoesNotProbeWhileTheSwitchIsOff`.
  - Go: `TestTheReleasePlistTurnsOffSparklesOwnChecks` (`SUEnableAutomaticChecks` false, no `SUScheduledCheckInterval`).

- [ ] **Step 2: Run them**: they fail.

- [ ] **Step 3: Implement** in FlareKit, then the `SparkleUpdater` changes and the wiring in `FlareApp.swift` (the loop task lives as long as the app; the click of `.update` reaches `UpdateModel.update()`).

- [ ] **Step 4: Run the tests; break the announce record once** (store on `.missed`) and see `aMissedPostIsTriedAtTheNextFind` fail; restore. Build the app target: `swift build --package-path app`.

- [ ] **Step 5: Docs.** `app/AGENTS.md` (`Update/` and the `SparkleUpdater.swift` bullet: no gentle reminders now, the probe, the switch), `docs/RELEASES.md`, R791 (reason: one update step after two releases; cost if wrong: 24 requests a day to `downloads.flarescan.dev` for each Mac with the switch on, and nobody tested `checkForUpdateInformation` live). Run the three checks.

- [ ] **Step 6: Commit** `Probe for updates each hour and announce each new version once`.

### Task 7: The update line at the top of the main view (app)

**Files:**
- Create: `app/Sources/FlareKit/Views/UpdateLine.swift`
- Modify: `app/Sources/FlareKit/Views/PopoverView.swift` (the main view, under the header, above the tabs)
- Modify: `app/Sources/FlareKit/Present/BottomLine.swift` (remove the `update` message and its place in the order)
- Test: the `BottomLine` tests (grep `case update`), `app/Tests/FlareKitTests/RenderTests.swift`
- Docs: `app/AGENTS.md` (`Present/` bottom line order, `Views/`), R791 (the line)

**Interfaces:**
- Consumes: `UpdateModel.ready`, `UpdateModel.update()` (Task 6).
- Produces: `struct UpdateLine: View { let version: String; let update: () -> Void }`: the symbol `arrow.up.circle`, the words `Flare <version> is available` and a neutral button `Update`, in the look of the other neutral buttons; it shows only in the main view, while `ready` is not nil.

- [ ] **Step 1: Write the failing tests**: `theBottomLineNoLongerShowsAnUpdate` (a ready update with nothing else gives no bottom line message, or the next message in the order), and a render test `theMainViewShowsTheUpdateLineUnderTheHeader` that draws the main view with `ready` = `0.5.0` and checks the drawn height grows by the line (follow the pattern of the existing render tests).

- [ ] **Step 2: Run them**: they fail.

- [ ] **Step 3: Implement** `UpdateLine` and place it; remove the `update` case from `BottomLine`. The gear item stays.

- [ ] **Step 4: Run the tests; break once** (hide the line) and see the render test fail; restore.

- [ ] **Step 5: Docs** (`app/AGENTS.md`: the bottom line order without the update; the line). Run the three checks.

- [ ] **Step 6: Commit** `Show a ready update at the top of the main view`.

### Task 8: The owner's records and live checks

**Files:**
- Modify: `docs/DECISIONS.md` (the "Last update" line; owner entries of 2026-11-25: the request, the choice of one style for all notifications, option A of the line, option B of the summary; one item that lists R788 to R791 for the owner's accept and says that R788 and R789 change R69, an owner decision)
- Modify: `docs/QA.md` (a new section after the last one)

- [ ] **Step 1: Write the QA section** with these live checks, each with its expected result: a new install shows Flare as "Persistent"; the Settings line and its button on a Mac on "Temporary"; one notification, no sound, for a scan with two new Urgent cards, and its click opens the Urgent tab; the sound for a proven threat; the daily summary of a new High finding with the open Urgent sentence, and its click opens the High tab; the update notification within about an hour of a release (from the probe, with no press of "Check for updates"), the line at the top, and an update from a version two releases behind in one step.

- [ ] **Step 2: Update `docs/DECISIONS.md`.** Run the three checks.

- [ ] **Step 3: Commit** `Record the notification and update decisions and their live checks`.
