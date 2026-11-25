# Notifications that stay, Urgent notifications and the update sign

Date: 2026-11-25. Owner request, agreed in a design talk on the same day.

## Intent

The owner wants to know at once when something needs action, and not lose
it when the notification goes off the screen:

1. A new version of Flare: a normal macOS notification, and a sign in the
   app that an update is available. The app checks for an update every
   hour.
2. New Urgent findings: a notification that stays on the screen. One
   notification is enough when a scan finds more than one.
3. The daily summary: a notification that stays on the screen. Because
   Urgent findings come at once, the summary announces the new High
   findings and counts the open Urgent items (owner choice B).

## Goals

- The person sees each new Urgent finding once, soon after the scan that
  finds it, in one notification for each scan.
- The person sees a new version of Flare within about one hour, as a
  notification and as a line in the main view, and updates to the newest
  version in one step, also after two releases.
- The daily summary has news: the new High findings, and a count of the
  Urgent items still open.
- Flare's notifications stay on the screen on a new install, and Flare tells
  a person whose Mac shows them as temporary how to change it.

## Non-goals

- A different style for each notification. macOS keeps one style for each
  app ("Persistent" or "Temporary" in System Settings, Notifications), so
  the update notification stays on the screen too. The owner accepted this.
- A sign of the update on the menu bar icon. Its dot belongs to Urgent
  items.
- A change of what is Urgent (the tiers), or of what is a proven threat.
- The interruption levels "Time Sensitive" and "Critical".

## Anti-goals (a failure even if it works)

- The same flaw announced twice. The rule of R28 stays: Flare remembers each
  flaw ID it told, also across a new version, a new image or a new repo
  read.
- An update notification every hour for the same version.
- A notification while the switch "Notifications" is off, or while macOS
  does not allow Flare's notifications.
- More than one notification for one scan.

## Constraints

- The engine decides and records what it told (`internal/finding`,
  `Notifications`, the sent rows). The app keeps no record of findings.
- FlareKit never links Sparkle (`app/AGENTS.md`). Sparkle sits behind
  `UpdateDriving`.
- Every notification goes through the gate of the `Teller`: the switch
  "Notifications", the macOS permission, and a display that is awake (a
  post while the display sleeps waits, R735).
- The update check sends nothing about the Mac (R677,
  `allowedSystemProfileKeys` is empty). Only the frequency changes.
- Tests use fakes and a test clock; no test posts a real notification or
  starts Sparkle.

## Approaches

### Part 2, the Urgent notification

- **Chosen: the engine's alert rule.** A new Urgent finding becomes due as a
  proven threat is today. The engine already records what it told for each
  flaw ID, already puts all the alerts of one scan into one banner, and the
  app already posts that banner.
- Not chosen: the app compares the Urgent tab before and after each scan.
  The app keeps no record of what it told, so it would announce the same
  flaw again after a restart, a new version or a new image, and the agent
  tools would not know that the person was told.

### Part 1, the update

- **Chosen: the app's own hourly probe.** The app turns off Sparkle's own
  scheduled checks and runs a probe (`SPUUpdater.checkForUpdateInformation`)
  every hour, counted from the launch of the app. A probe only reads the
  appcast and ends at once, so the next probe always runs. A press of
  "Update" starts a check that the person starts (`checkForUpdates`), which
  reads the appcast again and offers the newest version. So a person who
  waits through two releases updates in one step.
- Not chosen: Sparkle's scheduled check with gentle reminders, which the app
  uses today, at an interval of one hour. Once a scheduled check finds a
  version, Sparkle holds that update open and runs no other check until the
  person acts (`SPUUpdater.m`: no check while `sessionInProgress`). A press
  of "Update" then shows the old version, and the person needs a second
  update for the newer one (the owner's objection).
- Not chosen: Sparkle's own window for a scheduled update. Flare is a menu
  bar app with no Dock icon, and a window that opens by itself is what the
  gentle reminders of R678 avoid.

### Part 3, persistent

- **Chosen (A):** the bundle asks for "Persistent" as the default of a new
  install, and Settings, General shows a line when macOS has Flare on
  "Temporary", with a button that opens Flare's notification settings. Only
  this reaches the Macs that already have Flare.
- Not chosen (B): only the default of a new install. The owner's Mac would
  stay on "Temporary" with no sign.

## The design

### Part 1: the update notification and the update line

1. **Hourly probe.** The driver sets Sparkle's
   `automaticallyChecksForUpdates` to false at each start, so Sparkle never
   schedules a check of its own and never holds an update open. The app
   runs a probe a few minutes after its launch and then every hour from the
   launch time, so the checks of different Macs are spread out by their own
   launch times (the owner's wish). The About switch "Check for updates
   automatically" now turns the app's probe on and off. It keeps its value:
   the first start of the new build takes the value that Sparkle held.
   - A probe that finds a version (`updater(_:didFindValidUpdate:)`) sets
     `UpdateModel.ready`. A probe that finds none (`updaterDidNotFindUpdate`)
     clears it. A skipped version is not found.
   - A probe never runs while a session that the person started is open.
     When that session ends (installed, skipped or closed), the app runs a
     probe at once, so the line shows the truth again.
   - "Update" in the line, the gear item and a click on the notification
     all start a check that the person starts. It reads the appcast again,
     so it offers the newest version, in one step.
2. **One notification for each version.** When a probe finds a version for
   which the app has not posted, the app posts a notification of a new kind
   `update`. The app keeps the last announced version in its defaults. A
   check that the person starts in About shows Sparkle's window at once and
   posts nothing.
   - Words: title "Flare <version> is available", body "Click to update."
   - No sound. It comes as a banner, also while the popover is open.
   - The ID is one fixed ID for the update, so a newer version replaces an
     older one in Notification Center.
   - It goes through the gate of the `Teller`. A post that the gate drops is
     not recorded as announced, so the next probe, one hour later, tries
     again. A post that waits for the display counts as announced, as the
     `Teller` rules say for other held posts.
3. **The line at the top of the main view (option A).** While
   `UpdateModel.ready` holds a version, the main view shows one line under
   its header and above the tabs:
   ```
   ⬆ Flare 0.4.3 is available     Update
   ```
   "Update" starts the check of point 1. No other message hides the line.
   The bottom line no longer shows the update (`BottomLine.swift`), and the
   gear item "Update to Flare <version>…" stays. The line goes when a probe
   finds no update.

### Part 2: the Urgent notification

1. **What is due.** A finding is due when it would put its thing in the
   Urgent tab (tier `notify`, or `EngineDue`, as `things.when` reads it), or
   when `Alerts` says so (a proven threat, as today), and the person was not
   told: the rest of the rule of `alertDue` stays (no sent row for its
   notify ID, or more urgent than that row, or its fix came). So a new
   finding of a thing that is already in Urgent is due too. This changes
   R69 (owner decision of 2026-11-05: "only a proven threat interrupts").
2. **When.** After each scan that records (the gate of the `Teller`), except
   the first scan, whose findings go to the first summary as today.
3. **One notification.** The scan's banner (`BannerFor`) covers all the due
   findings. With one Urgent thing, the banner names it and its fix, and a
   click opens its detail view. With more, the title says
   "<N> new urgent items", the body names the most urgent one ("<title>,
   and <N-1> more."), and a click opens the main view on the Urgent tab.
   N counts the things (the cards of the Urgent tab), not the flaw IDs,
   because the person counts cards. A scan whose banner also holds a 3-day
   reminder or the alert "Flare cannot see" keeps the title "<N> problems
   need action now" (the owner's words), with N counting every item, and a
   click on it opens the main view (controller call).
4. **Sound.** Only a banner that holds a proven threat (malicious or
   exploited) plays a sound, as today. The banner carries this as a field,
   because the app cannot tell it from the words.
5. **The 3-day reminder** of R69 stays for proven threats only (`Reminders`
   reads `Alerts`). An Urgent finding that is not a proven threat gets no
   reminder notification; the daily summary counts it while it is open
   (controller call).
6. **The end of a "Tomorrow" mark** notifies again only for a proven threat,
   as today (the `returning` path reads `Alerts`). An Urgent thing that the
   person puts aside each day does not notify each day (controller call).
7. **The records.** The new rows go on channel `alert`, as the alerts of
   today. A told finding is left out of the summary's news (R75).

### Part 2b: the daily summary (owner choice B)

After Part 2, every new Urgent finding is told at once, so the summary of
today (the new Urgent findings that did not alert) would have no news. The
owner chose: the summary announces the new findings of the High tab, and
counts the Urgent items that are still open.

1. **News.** A finding is a summary candidate when its tier is `top` (the
   High tab, `this_week`) and it is not an Urgent finding. It is new by the
   rule of today: its notify ID was never told, or it is more urgent than
   what was told (R28). The rows go on channel `summary`, as today.
2. **Open.** The summary counts the Urgent things that are still open, told
   or not.
3. **When.** At the time that the person chose, on a day with a new High
   finding. With no news, once a week while something is open (Urgent or
   High), as the weekly reminder of today.
4. **Words.** With news: title "<N> new high items" (or "1 new high item"),
   body "<the most urgent title>, and <N-1> more. <M> urgent items are still
   open." The last sentence is left out when M is 0. The weekly reminder
   keeps its words, "Weekly reminder: <N> problems are still open". A click
   opens the main view on the High tab for news, else the main view.
5. The engine reminder of R67 (a host browser engine that looks stuck)
   stays a summary item.

### Part 3: notifications that stay

1. **Default of a new install.** The bundle gets
   `NSUserNotificationAlertStyle` = `alert` (`scripts/app-plist.sh` and its
   test). macOS then sets Flare to "Persistent" on a Mac where Flare has no
   notification setting yet.
2. **The line in Settings, General.** When macOS allows Flare's
   notifications and its style is "Temporary" (`UNAlertStyle.banner`), the
   Notifications group shows under the switch: "Flare's notifications go
   away after a few seconds. Set them to Persistent to keep them on screen."
   and a button "Open Notification Settings". The button opens only a fixed
   URL, the notification settings of Flare in System Settings. The notifier
   reads the style with the permission, so no new request to macOS is made.

## Left to the builder

- The exact fixed URL of Flare's notification settings, and its fallback
  (the Notifications pane) when macOS does not take it.
- Where the banner gets the thing of each due finding (the engine builds
  the things after `Notifications`), and the name of the sound field.
- How the click "open the Urgent tab" reaches the popover (a new
  `NotificationTarget`, or the main view that opens on Urgent).
- The defaults key of the announced version and of the probe switch, the
  delay of the first probe, and how the `Teller` reports a held post back
  to the update poster.
- Whether `SUEnableAutomaticChecks` and `SUScheduledCheckInterval` stay in
  the bundle (Sparkle no longer schedules, but it must not ask for
  permission to check).
- The rulings (one for each part), `docs/DECISIONS.md` (R69 changes, and the
  owner's words of the banner change), the `AGENTS.md` lines of `app/` and
  `internal/finding/`, `docs/RELEASES.md` if it names the check interval,
  and the `docs/QA.md` sections for the live checks: a real notification
  that stays, the line in Settings, the settings URL, the hourly check, and
  one Urgent notification for a scan with several new findings, the daily
  summary of a new High finding, and an update from a version two releases
  behind in one step.
