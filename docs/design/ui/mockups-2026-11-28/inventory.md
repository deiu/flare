# Flare panel rebuild: state inventory

Made on 2026-11-28 from the working tree at commit `078b568`. Read-only: no repo file was changed.

How the facts were made:

- The render names come from a real run of `swift test` in `app/` (711 tests passed). The run printed 315 lines "render:", which are 312 different names. `check-not-fixed`, `notifications-allowed` and `notifications-allowed-old-data` are each drawn two times (the second draw overwrites the first).
- Four more names go through the render helper only with `FLARE_WRITE_SITE_IMAGES=1` (`make site-images`): `site-popover`, `site-urgent`, `site-plan`, `site-check`.
- Names use shell braces: `a-{x,y}{,-light}` is `a-x`, `a-x-light`, `a-y`, `a-y-light`.
- "Prototype" is `docs/design/ui/mockups-2026-11-28/`. A name after `#` is a state of `route()` in `app.js`.
- Paths with no folder in front are relative to `app/Sources/FlareKit/`.

## Counts

| Test file | Different render names | Draws |
|---|---|---|
| `RenderTests.swift` | 169 (173 with the site images on) | 170 |
| `SettingsRenderTests.swift` | 93 | 93 |
| `TellRenderTests.swift` | 10 | 12 |
| `WelcomeRenderTests.swift` | 40 | 40 |
| Total | 312 (316) | 315 |

No render test draws the drag helper (`Watch/AccessHelperPanel.swift`), the status item, or the real panel. Only one render test is off in a normal run (`writeTheSiteImages`); the other three render files have no such test.

| Rules | keeps | moves | dies | total |
|---|---|---|---|---|
| `ViewRulesTests.swift` | 18 | 26 | 2 | 46 |
| The 7 small files | 1 | 14 | 25 | 40 |
| Total | 19 | 40 | 27 | 86 |

## Part A: the render inventory

Homes: list column, pane, pane action bar, status line or warning box, the small note, status view, Settings, Welcome, drag helper, "old view only, gone".

### A1. `RenderTests.swift` (169 names)

Main view, all clear (`PopoverView.main`, `Views/AllClearView.swift`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `all-clear` | A scan ran, no thing. "Nothing to do" / "Your Mac and code are up to date as far as Flare can see." | pane (calm block), list column | yes (`#clear`). Other words ("All clear"). The list shows "Fixed lately", which the app does not have (Part D). |
| `all-clear-ignored` | All clear with 2 ignored things: "Nothing to fix", no second line, "Ignored · 2 ›" | pane, list column link "Ignored N" | partly. The link: yes. The word rule (never "up to date" with ignored things, R549): no. |
| `no-code-row-all-clear{,-light}`, `no-code-row-all-clear-without{,-light}` | All clear with no code folder: "Nothing to do on your Mac" and the row "Flare checks no code yet." with "Add folders…" | no clear home (end of the list column, or the pane) | no. The prototype shows the fact "4 code folders" and has no state with none. |
| `no-code-row-things{,-light}`, `no-code-row-things-without{,-light}` | The same row under the lists of a tab | no clear home (end of the list column) | no |

Update line (`Views/UpdateLine.swift`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `update-line{,-light}`, `update-line-none{,-light}` | A ready app update: "Flare 0.5.0 is available" with "Update"; and none | list column header (the "Update" button) | yes. The tooltip holds the sentence. The "more" menu has no "Update to Flare X…" item, which the gear menu has today. |

Header (`PopoverView.header`, `GearMenu`, `ScanNowIconButton`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `header-longest` | Last scan 23 hours ago: "Checked 23 hours ago" fits beside the arrow and the gear | status line | yes for the words. The fit rule of the old header is gone. |
| `header-overdue` | Last scan 25 hours ago (a safety scan was missed): "Checked yesterday" in the warm color | status line | no. `app.js` never draws a late state. `style.css` has `.lamp.warn` and `.lamp.bad` for the lamp of the status line, and no code uses them. |
| `header-scanning` | A scan runs: the ring replaces the arrow, the button takes no click | list column header (ring), status line ("Scanning") | yes |
| `header-gear-{dark,light}` | The gear menu ("Settings…", "Quit Flare") is drawn by SwiftUI | list column header ("more" menu) | yes (`#menu`). New items: "Ignored updates", "Keep open in a window". |
| `header-notice` | The engine is missing: the notice, no time, no "Scan now" | no clear home (pane message) | no |

First scan (`MessageBlock` in `PopoverView.main`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `first-scan-scanning-{dark,light}` | No result yet, a scan runs: the ring turns in the tile | pane (calm block), list column (empty rows), status line "Checking your Mac" | yes (`#first`) |
| `first-scan-idle-{dark,light}` | No result yet and no scan runs (also after a failed first scan): still tile | pane | no. No words for "could not finish". |

Urgent tab with the card and "Then" (`PopoverView.things`, `TabBar`, `NextUpCard`, `ThenList`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `popover`, `appearance-popover-{dark,light}` | Urgent tab of the fixture: tabs with counts, the card of a repo, "Then", "See the whole list ›" | list column (tabs, rows) and pane (first Urgent update, label "Do this first"). The card and "Then": old view only, gone (the "Do this first" card and pager). | yes (`#repo`, both looks) |
| `card-middle`, `card-near-end` | The card stepped to 2 of 9 and 7 of 9: the label is the tab name, "Then" has 3 rows, "N more after these ›" | old view only, gone (the "Do this first" card and pager). A selected row replaces it. | as a selected row: yes |
| `tab-empty` | Urgent chosen with no thing: "Nothing urgent left." and the rows "High · N" and "Ignored · N" | list column (empty state) | yes ("Nothing urgent"). No rows to the next tab; the tabs and "Ignored N" stay in view. |
| `docker-row` | Urgent tab where the card is the Docker group: label "Do this first · Docker images", details of the main entry, "+N more in Docker images", no Ignore | list column row, pane (Docker group) | yes (`#docker`). But the action bar shows "Ignore" for the group, which `showsIgnore` forbids. |

Rows (`Views/ThingRow.swift`, `ThenList`, `WholeListView`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `row-then-{dark,light}`, `row-list-{dark,light}`, `row-one-{dark,light}` | Rows of one line of 32 points with a very long name and an unknown engine label | list column rows | rows: yes. `style.css` cuts a long name with an ellipsis (`.row .name`) and keeps the effort whole. A very long name and an unknown reason or effort label: no test data. |
| `signs` | One row for each reason sign, and the not sure sign | list column (the group heading replaces the sign of each row) | partly. 7 groups. No `critical_dev` ("Critical (deps)"), no "Not sure" group, no unknown code. Approved change (7): only the threat headings have a color, so the color of each sign goes. |
| `row-name-long-labels`, `row-name-short-labels` | The name keeps its room; only a long unknown label is cut | list column rows | no |

The card (`Views/NextUpCard.swift`). The card itself is "old view only, gone (the "Do this first" card and pager)". The table gives the home of what it holds.

| Names | State | New home of the content | In the prototype |
|---|---|---|---|
| `card-icon`, `card-icon-glyphs` | An app icon from `IconSource` in place of the glyph tile | list column row tile, pane header icon | yes (drawn tiles) |
| `card-details-repo{,-light}`, `card-details-block{,-light}`, `card-details-old-steps{,-light}` | The details block of the card: chips, 2 package lines, "+N more" | old view only, gone (the card; the pane shows the plan itself) | not needed |
| `card-fixes-{homebrew,node}{,-light}` | A card whose thing has other fixes (`Thing.actions`): the Homebrew group, a runtime with an update in another major version | the card block is gone. The other fixes need a place in the pane ("How to fix"). | no. A tool has one command only. |
| `card-buttons`, `card-buttons-docker` | The button row: "Details", Ignore and Check again as icons, then "Open app" or "Copy prompt". The Docker group has no Ignore. | pane action bar. "Details": gone (the "Details" button). | yes, with words on Ignore and Check again |
| `card-open-in-claude{,-light}` | A repo with Claude Desktop: split button "Open in Claude" with "Copy prompt" in its menu | pane action bar (main button) | yes (`#claude`) |
| `card-docker-advice{,-light}` | The group card whose main entry has no command | old view only, gone (the card) | not needed |
| `card-not-updated`, `card-updated`, `card-updated-not-sure` | A thing that was updated and still has flaws, with no check: box "Updated to <version> <time>" and "N flaws are still open:" (muted, "may still be open", when a flaw is in doubt) | pane (above the reason box) | no. The prototype has a banner only after a check, with no version, no time and no doubt look. |

Results of "Check again" on the card (`Views/CheckViews.swift`, `Check/CheckController.swift`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `check-checking` | "Checking Example Notes…" | pane action bar ("Checking") | yes |
| `check-fixed`, `check-fixed-next`, `check-fixed-no-next`, `next-button` | Fixed: "Fixed. X has no known flaws now." and only "Next" | pane (banner), pane action bar ("Next"), list column (row "Fixed") | yes (`#fixed`) |
| `check-partly` | "2 of 9 flaws fixed. 7 are still there:" with the flaws that remain and "and N more" | pane (banner) | partly. The sentence: yes. The list of the flaws that remain: no. |
| `check-not-fixed` | "None of the 7 flaws is fixed yet." | pane (banner) | yes |
| `check-doubt-not-fixed` | Not fixed, flaws in doubt: grey box "7 flaws may still be open:" | pane (banner) | no |
| `check-could-not` | "Flare could not check this: Docker is not running. Start Docker, then check again." | pane (banner) | no |
| `check-left` | "X is no longer on the list." with "Next" (no proof of a fix) | pane (banner), action bar | no |
| `check-group-fixed` | A check from the Docker group card fixed its main entry: "Fixed…" and "4 images still need action." | pane (banner) | partly ("2 of 5 images are still open" after `partly`) |
| `check-updated-partly`, `check-updated-not-fixed` | A result on an updated thing: the "Updated to…" box in place of the red box | pane (banner) | partly (title "Updated, but not all fixed" only) |
| `check-held-tab-emptied`, `check-held-tab-emptied-high` | The fix emptied the Urgent tab, the shown tab moved to High, the held card stays with "Fixed", "Next" and "1 of 1 fixed" | list column (row "Fixed" stays), pane, action bar | partly. The row stays until "Next". No case where the tab moves. |
| `check-held-all-clear`, `check-held-all-clear-released` | The fix emptied the whole list: the held card above the all clear view; then after "Next" | pane, list column | no (the all clear scenario has no held result) |
| `docker-check-held`, `docker-check-released` | A check from the group card: the card keeps the checked entry until "Next" | pane (Docker group, the entry) | no |

Whole list and Ignored (`Views/WholeListView.swift`; routes `.list`, `.ignored`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `list-urgent` | Whole list of Urgent: groups by sign with counts, the accent bar on the card's thing, then "Ignored" with a row "by your agent" and a pending row, each with "Show again" | list column (groups, selected row). The route: old view only, gone (the route stack and Back). | yes for groups and selection. No "Ignored" section at the end of a tab, no pending row. |
| `list-long` | A long list stops at the scroll cap and is not empty | list column (it scrolls in a fixed height) | yes (40 Low rows) |
| `list-ignored` | Every ignored thing, most urgent tab first, each row with its tab | list column ("Ignored N" view) | yes (`#ignored`). Other note words: the age ("Ignored 3 days ago"), no tab name. |
| `docker-list` | The whole list with the group row and its summary line under the name | list column row | row: yes. The summary is the pane subtitle, not in the row. |

Detail view (`Views/DetailView.swift`; route `.detail`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `detail-flaws` | An app with flaws: open button, count chips, first 3 flaws, "Show all N flaws ›" | pane, action bar | yes (`#browser`). First 5 flaws, and all of them unfold in place. |
| `detail-app-guide` | An app with a description line, a "Release notes" link and 3 steps; no "Copy prompt" | pane | partly. Steps and "Release notes": yes. The description (`Thing.about`): `data.js` has `about`, `app.js` does not draw it. |
| `detail-browser{,-light}` | A host browser: effort "Check for an update", the note under the chips, engine flaws with no "fixed in" words | pane | no. Only the reason "May be behind on security fixes" exists. No note, no "Check for an update". |
| `detail-many-flaws`, `detail-many-flaws-whole`, `detail-many-flaws-tiny` | 60 flaws: the top stays, the rest scrolls, the scroll area never under 120 points | pane (one scroll, pinned action bar). The pinned top rule is an old layout rule. | yes (60 flaws), new layout |
| `detail-reachable` | Reachable thing: reason label, the engine detail, the sentence of the reason | pane (reason box) | yes (`#tool`, node 26) |
| `detail-not-checked` | A thing whose place Flare did not check: "Not checked in the last scan" and its sentence; a repo with no plan: "Other fixes" | pane (reason box) | no |
| `detail-not-sure` | A thing in doubt: dashed tile, dashed reason glyph | pane (reason box), list column row | no |
| `appearance-detail-{dark,light}` | A detail view in both looks | pane | yes |
| `detail-check-partly` | "Check again" in the detail row, the result box under it | pane (banner), action bar | partly (as `check-partly`) |
| `detail-check-gone` | The detail of a thing that a check fixed: "Fixed" in place of the thing | pane | partly (`#fixed`) |
| `detail-gone-fixed`, `detail-gone-ignored`, `detail-gone-no-proof` | The open thing left the list (R734): "Fixed" with count, time and "Next"; ignored with "Show again"; no proof with "Check again" | pane | no |

Flaws (`Views/FlawViews.swift`; route `.flaws`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `flaw-list{,-light}` | Full list of 60 flaws: header "Flaws · 60", chips with "N lower", capped scroll | pane (unfolds in place). The route: old view only, gone (the route stack and Back). | yes (`#allflaws`) |
| `flaw-row-no-room`, `flaw-row-no-fix-words`, `flaw-row-room`, `flaw-row-room-no-fix-words`, `flaw-row-malicious{,-light}` | The "fixed in" words of a row show whole or not at all; a malicious flaw says "Malicious" | pane (flaw rows) | partly. Rows always say "fixed in X". No malicious flaw row. |

Repo plan (`Views/PlanViews.swift`, `Views/RepoButtons.swift`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `repo-plan{,-light}` | Plan of 2 folders: first folder with 4 step rows, step 1 open (malicious package, notes), second folder folded | pane | yes (`#repo`) |
| `repo-plan-step{2,3,4}`, `repo-plan-step3-light` | One step open: command, "To keep the cooldown of 14 days:" with its command, packages with "dev", "line N" links, "Release notes" of a major step, the override snippet, folded notes | pane | partly. No cooldown block, no override snippet, no "Release notes" of a package. "line N" is plain text, not a link. |
| `repo-plan-folded{,-light}` | Monorepo of 24 folders: one open (the first with a remove step), the others one row each, "· remove" on a folded folder | pane | yes (`#mono`). It shows 6 folders, then "Show 18 more folders". No "· remove". More than one folder can be open. |
| `repo-plan-long{,-light}` | A step of 85 packages: command of 4 lines with "Show the full command", 4 packages, "Show all 85 packages" | pane | yes (6 packages, command cut at more than 220 characters) |
| `repo-plan-pip` | A pip step with no command and an "Optional check" block | pane | yes ("Then check:") |
| `repo-buttons`, `repo-buttons-no-editor` | Under the title: "Open in Cursor" with a menu (other editors, "Open Dependabot on GitHub"), "Copy prompt"; with no editor a "Dependabot" link | pane header (links), action bar (split button) | partly. Links "Open in editor" and "Dependabot". No editor name, no menu, no case with no editor. |

Docker group (`Views/DockerGroupView.swift`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `docker-group`, `docker-group-whole{,-light}` | Group view: counts, Dockerfiles of each repo, containers, no fix, unused, the main entry open, the row of images that Flare cannot check, the ignored entries | pane | yes (`#docker`). No section of ignored entries, no count chips of the group. |
| `docker-group-open{,-light}` | The third entry open: commands with Copy, "In <folder>", step, buttons "Details", Ignore, Check again, and a check result under them | pane | yes, with no "Details" and no result under the entry |
| `docker-group-not-checked-open` | The row "1 image that Flare cannot check" open: the FROM line and its pull command | pane | yes |
| `docker-group-fixed-at-top` | A check fixed an entry, its row left, the result shows at the top of the view | pane | no |
| `docker-advice-{move,files,wait,base-file,long}{,-light}` | Entries of the pull advice: steps with no command, one command for each project file, a very long image name | pane | partly. Entries with steps and no command: yes. "Move tag", "Wait", a long name: no. |
| `docker-group-main-far-down` | The view opens with the main entry open and scrolled into view | pane | no. The prototype opens no entry by itself. |
| `docker-entry` | The detail view of one entry, opened from the group view | old view only, gone (the route stack and Back; the "Details" button). The flaw list of one entry has no new home. | no. An entry shows only "N flaws". |
| `docker-off`, `docker-off-whole` | Docker off: the section "Docker is not running" in place of the images that Flare cannot check, no pull command | pane | no |

Bottom line (`Views/BottomLineView.swift`, rule in `Present/BottomLine.swift`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `bottom-ignored-{dark,light}`, `note-undo` | After Ignore: "<name> ignored" with "Undo" for 5 seconds; the progress line counts the ignore | the small note | yes (`#toast`) |
| `bottom-data-{dark,light}` | "The vulnerability data is 11 days old" with "Learn more" | status line or warning box | yes (`#problem`) |
| `bottom-error-{dark,light}`, `bottom-failed-4`, `bottom-failed-292` | "The last scan failed." (red glyph) with "Learn more", the same height for any raw text | status line or warning box | no. `style.css` has a red icon class (`.q-foot .bad-i`) that `app.js` never draws. |
| `bottom-notifications-off-{dark,light}` | "Notifications are off. Flare cannot tell you about urgent problems." with "Turn on" | status line or warning box | no |
| `bottom-docker-off-{dark,light}`, `bottom-docker-launch-{dark,light}`, `bottom-docker-starting-{dark,light}` | "Docker was not running: images not checked" with "Learn more" or "Launch Docker"; "Starting Docker…" with no button | status line or warning box | no |
| `bottom-not-checked-{dark,light}`, `bottom-not-checked-open-settings-{dark,light}`, `bottom-not-checked-checking-{dark,light}` | "Flare cannot read Chrome's data: extensions not checked" with "Learn more" or "Open Settings"; "Checking the Chrome extensions…" with no button | status line or warning box. "Open Settings" then shows the drag helper. | no |

Menu bar icon (`Views/MenuIcon.swift`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `icon-idle`, `icon-attention`, `icon-no-result` | The three icon images on a light and a dark menu bar | none of the homes: the menu bar item, outside the panel. `MenuIcon.swift` is in `Views/`, and `FlareApp.swift` and `Welcome/WelcomeView.swift` use it. | the page draws an icon with a dot; it is not part of the panel |

Site pictures (only with `FLARE_WRITE_SITE_IMAGES=1`):

| Names | State | New home | In the prototype |
|---|---|---|---|
| `site-popover`, `site-urgent`, `site-plan`, `site-check` | Old views drawn for the homepage, also written to `site/images/{popover,urgent,plan,check}.png`; the same test writes `site/images/agent.png` from `AgentTab` | none: the test draws `PopoverView`, `DetailView` and `NextUpCard`, so it must be written again | no |

### A2. `SettingsRenderTests.swift` (93 names)

| Names | State | New home | In the prototype |
|---|---|---|---|
| `header-45-min`, `header-3-hours`, `header-23-hours` | Popover header (not Settings): "Checked N ago" stays next to the gear | status line | yes for the words |
| `footer-learn-more-long-error` | Popover bottom line (not Settings): a long error keeps "Learn more" beside it | status line or warning box | no (the box puts the action under the sentence, so the fit rule is gone) |
| `settings-general`, `settings-general-{macos-denied,macos-not-asked,notifications-off,login-on,login-needs-approval,login-outside-applications,scan-on-change-off}`, `settings-general-form-{dark,light}`, `settings-general-row-{allowed-on,denied-off,denied-on,notAsked-on}`, `settings-general-grows-needs-approval`, `appearance-settings-general-{dark,light}` (17) | General tab: Notifications switch with the macOS line or problem row, summary time, scan on change, login states, appearance | Settings | one state: yes (static picture). The macOS lines and the login problems: no. |
| `settings-folders`, `settings-folders-{none,refused,worktrees-on,worktrees-refused,unread,empty,two,seven,grows,grows-refused}` (11) | Code Folders tab: list, empty view, refused save, worktree switch | Settings | tab name only |
| `settings-agent-{on,desktop,cursor,codex,off,refused}{,-light,-margin}`, `settings-agent-grows{,-refused}` (20) | Agent Access tab: switch, chosen agent setup, refused enable | Settings | tab name only |
| `settings-sources` | Sources tab | Settings | tab name only |
| `settings-about`, `settings-about-updates{,-light,-busy,-none}` (5) | About tab, with and without the Updates group | Settings | tab name only |
| `settings-top-{general,folders,agent,sources,about}` (5) | A short tab starts at the top of a taller window | Settings | no |
| `settings-health-{clear,aging,old-data,scan-failed,scan-failed-fresh-data,problems,long,no-scan,feed-not-published,feed-and-parts,no-recent-scan,no-recent-scan-scanning,feed-expired,feed-not-read}` (14), `settings-health-scan-failed-fresh-data-light` | Health tab: verdict with light, facts, problem rows, not checked rows, for each data cause | status view | partly (`#status`, and `#problem-status`). One "working" state and one "needs attention" state. No light with three levels, no "Notes" heading, no state with no scan, no scanning state. |
| `settings-health-{closed,open}-{dark,light}` | A Health row opens in place to its raw lines | status view | yes (rows that fold) |
| `settings-health-reason`, `settings-health-clear-no-reason` | The fact "Why the last scan ran", shown only when the app knows | status view | yes ("Last scan: 2 min ago, after an app changed"); the case with no reason: no |
| `settings-health-grows-{feed-line,clear,failed-scan}{,-fresh}` (6), `settings-top-health`, `appearance-settings-health-{dark,light}` | The Health tab scrolls when it grows in a window that does not grow; top of the window; both looks | status view (the window rules die when the tab leaves Settings) | looks: yes |

### A3. `TellRenderTests.swift` (10 names)

| Names | State | New home | In the prototype |
|---|---|---|---|
| `notifications-allowed{,-old-data}` | Main view with notifications allowed (the measure) | no line | yes |
| `notifications-off{,-old-data}`, `notifications-not-asked{,-old-data}` | Main view with macOS "no" ("Turn on") or not asked ("Allow"). With old data the line says the data warning instead. | status line or warning box | no |
| `a-view-opened-on-top{,-allowed}` | A view on top of the main view does not show the notifications line | old view only, gone (the route stack and Back). The rule "main view only" needs a new meaning. | no |
| `the-notice-of-a-missing-engine{,-allowed}` | The engine is missing: the notice shows, the notifications line does not | no clear home (pane message) | no |

### A4. `WelcomeRenderTests.swift` (40 names)

| Names | State | New home | In the prototype |
|---|---|---|---|
| `welcome-{welcome,code,notifications,login,done}-{dark,light}{,-natural}` (20) | The five pages, in the fixed window and with the height of their content | Welcome | Welcome page: yes (static picture). The other four: no. |
| `welcome-done-agent-{off,on,waiting,problem}-{dark,light}{,-natural}` (16) | Done page with the agent switch off, on, waiting for a scan, with a problem | Welcome | no |
| `welcome-login-only-{dark,light}{,-natural}` (4) | The welcome of the Login page only (2 dots) | Welcome | no |

## Part B: states the prototype does not show

`Model/ScanOutput.swift` is "the model". "Today" gives the words and buttons of the current app.

| # | State | Source of the data | Today: words and buttons |
|---|---|---|---|
| 1 | Engine missing (notice) | `AppModel.notice` in `app/Sources/Flare/FlareApp.swift`, set when the bundle has no `flare-engine`; given as `PopoverView(notice:)`. Then `ignore`, `check`, `folders`, `dockerLaunch`, `chromeAccess` are all nil. | Block with a warning triangle: "The engine is missing from the app bundle". Header with no time and no "Scan now"; the gear stays. ⌘R is off. The bottom line shows only an ignore note (`bottomMessage` gives nil with a notice). The update line still shows. |
| 2 | Engine needs an update | `Screen.State.needsUpdate` (`Present/Presenter.swift`) from `ScanResult.needsUpdate`; `knownSchema = 4` in the model | "Flare needs an update" / "This app cannot read the results of its engine." Icon `noResult`. The footer can say "Flare may have missed a notification." No tabs, no progress. |
| 3 | First scan could not finish, or Flare does not know that it is the first | `firstScanMessage(_:)` in `Views/PopoverView.swift` from `Screen.footerError` and `Screen.noSavedScan` | "Flare could not finish its first scan." or "Flare could not finish its scan." with "Click the arrow at the top, or Flare tries again later." Without `noSavedScan`: "Flare is checking your Mac." (no "for the first time"). The ring turns only by `firstScanTileTurns`. |
| 4 | Failed scan, locked scan | `Presenter.apply(.failed)` and `.locked`: `Screen.footerError`, `footerErrorDetail` | "The last scan failed." or "A scan is running elsewhere. Flare tries again in 5 minutes." Red glyph, "Learn more" opens Health. The last good list stays. |
| 5 | A notification that the person may have missed | `Presenter.notificationFailed()`, `summaryNotShown(cause:)` | "Flare could not show a notification. Open Flare to see what is new." or "Flare may have missed a notification.", also after a cause sentence |
| 6 | The order of the bottom line | `bottomMessage(...)` in `Present/BottomLine.swift`: ignore note, error, data warning, notifications off, Docker off, Chrome note. One message only. "Notifications off" and the Chrome note show only with `mainView` true. | See rows 7 to 12. The prototype has one warning and the toast. With no route stack, `mainView` needs a new meaning. |
| 7 | Old data, part of the scan failed | `Presenter.warning(for:now:)`: `feedGenerated`, `feedExpires` (older than 3 days or expired) and `failedAreas` of `ScanOutput` | "The vulnerability data is N days old" (words of `dataAgeWords`, also "outdated" for an expired feed) or "Part of the scan failed", with "Learn more". Only the old data form is in the prototype. |
| 8 | Notifications off | `Teller` permission gives `MacNotificationsLine.needed(NotificationsOff)` (`Tell/NotificationsOff.swift`) | "Notifications are off. Flare cannot tell you about urgent problems." with "Turn on" (opens System Settings) or "Allow" (asks macOS). Bell glyph, quiet color. |
| 9 | Docker off | `Screen.notCheckedReasons` holds `docker_not_running` (from `ScanOutput.notChecked[].reason`); `DockerStart.of(canLaunch:starting:)`; in the group `DockerGroup.dockerOff` | Line: "Docker was not running: images not checked" with "Launch Docker" (Docker.app found), "Learn more" (not found), or "Starting Docker…" with no button. Group view: section "Docker is not running" in place of "Flare cannot check these", notes say "was running". Check result: "Flare could not check this: Docker is not running. Start Docker, then check again." |
| 10 | Chrome access note | `Screen.notCheckedReasons` holds `browser_data_not_readable`; `ChromeAccess.of(canOpen:checking:)`; `Watch/ChromeAccessCheck.swift` | "Flare cannot read Chrome's data: extensions not checked" with "Open Settings" (opens Full Disk Access, then the drag helper shows, and the next show of the panel checks the Mac area once) or "Learn more"; "Checking the Chrome extensions…" with no button. |
| 11 | Late scan | `Screen.scanIsOverdue(now:)` (more than 24 h 30 min) | The header time ("Checked yesterday") in the warm color |
| 12 | Ignore that failed | `IgnoreNote(text:undo: nil)` in `Ignore/IgnoreController.swift` | "Flare could not ignore <name>. <reason>", "<name> changed since you looked. Flare did not ignore it.", "Flare could not show <name> again." Red glyph, no "Undo". |
| 13 | No code folders | `showsNoCodeRow(state:hasRead:folders:)` in `Views/NoCodeFoldersRow.swift` from `FoldersModel`; `allClearWords(ignoredCount:noCodeFolders:)` in `Views/AllClearView.swift` | Row "Flare checks no code yet." with "Add folders…" (opens the Folders tab). All clear title "Nothing to do on your Mac" / "Your Mac is up to date as far as Flare can see." |
| 14 | Thing in doubt (`notSure`) | `Thing.notSure`, `Flaw.notSure`, reason code `may_be_behind`; `ReasonSign.of` (`Present/RowWords.swift`); `wholeListGroups` | Row sign "Not sure". Whole list group "Not sure" (it mixes reason codes). Detail: dashed tile and dashed reason glyph (`DetailView.reasonColors`). Boxes: "N flaws may still be open:" in a muted box (`updateNote`, `CheckWords.stillOpen(sure: false)`). |
| 15 | Host browser note | `Thing.note`; effort code `check_update`; `Flaw.fixedIn` | Note text under the chips of "What this fixes". Effort "Check for an update" (row: "Check"). Flaw rows say "fixed in Chrome <version>" or no fixed words. |
| 16 | Thing whose place was not checked | `Thing.notChecked` (a code) and `ScanOutput.texts[code]` | In the reason box: "Not checked in the last scan" and the engine sentence |
| 17 | Lists of what Flare did not check | `ScanOutput.notChecked: [NotCheckedEntry]` (kind, name, location, reason); `healthPage`, `notCheckedRows(page:sentence:)` in `Present/Health.swift` | Health group "Not checked": one row for each reason with its sentence from `texts` (or "Other reasons") and a count; an open row lists every input. The prototype status view has this ("What Flare did not check"); it is stage 2. |
| 18 | Gone thing (R734) | `goneResult(...)` in `Present/GoneResult.swift` from `Presenter.lastShown(id)`, `ScanOutput.done`, `ScanOutput.ignored`, the check state | Five results. Check fixed: "Fixed. <name> has no known flaws now." Check left: "<name> is no longer on the list." Fixed by a scan: "Fixed…" with "N flaws fixed 20 min ago." and "Next". Ignored: "<name> is ignored." with "Show again", then "Flare shows it again after the next scan." No proof: "<name> is not on the list after the last scan." / "Flare has no proof that it is fixed." with "Check again". A thing that the app never saw: "This item". A notification click can open this state directly. |
| 19 | Could not check, left the list | `CheckOutcome.couldNotCheck(CouldNotCheck)` and `.leftList` in `Present/CheckResult.swift`; `ScanOutput.check` (`CheckBlock.notChecked`) | "Flare could not check this: " and one of 6 reasons (Docker off, folder gone, folder not readable, another scan runs, Flare needs an update, did not finish). "<name> is no longer on the list." with "Next". |
| 20 | Held result after "Check again" | `CheckController.held: HeldCard` (id, snapshot, outcome, tab) in `Check/CheckController.swift`; `mainCard`, `cardTab`, `drawsHeldCard` | One held card at a time. It stays, with the tab of the press, until "Next", a step, a tab change, an Ignore, or the panel leaves (`clear()`). A fixed thing is no longer in `Screen.tabs`, so the row "Fixed" of the prototype must come from the snapshot. It also shows above the all clear view. |
| 21 | Flaws that remain after a check | `CheckOutcome.partly(fixed:of:still:)`; `StillThereBox` in `Views/CheckViews.swift` | Red box: headline, then the flaws that remain (ID, level, "Exploited"), then "and N more" |
| 22 | Updated thing with open flaws | `Thing.version`, `updatedFrom`, `updatedAt`; `updateNote(_:outcome:now:)` | Box "Updated to <version> <time ago>" and "N flaws are still open:", shown with no check too |
| 23 | Docker check details | `CheckState.done(_, name:, imagesLeft:)`; `DockerGroupView.lostResult` | "1 image still needs action." / "N images still need action." A check of the group checks its main entry. A result whose entry left shows at the top of the group view. |
| 24 | Detail of one Docker entry | `ScanOutput.allThings` (entries are things, kind `docker_entry`, with `flawList`); `thing(for:key:in:)` in `Tell/AlertContent.swift` never gives the group | Own detail view with its flaws, from "Details" of an open entry. A notification click names the entry ID, not the group. |
| 25 | Ignored entries of the group; group with no entry left | `ignoredRows(...)` filtered to `docker_entry`; `presenter.dockerGroup(id)` nil while the thing exists | Section "Ignored" at the end of the group view with "Show again". Block "No Docker entry is left to show" / "Entries that you ignored are in the Ignored list." |
| 26 | Ignored rows: tab, agent, pending | `IgnoredRow` (name, kind, location, when, byAgent, pending) in `Present/WholeList.swift` | Second line: tab name and "by your agent". A pending row is one that no scan has applied; its "Show again" is an Undo. `IgnoredRow` has no date; only `IgnoredThing.ignoredAt` has one, and a pending row has none. |
| 27 | Engine sentences (`texts`) | `ScanOutput.texts`, read by `Presenter.sentence(for:)` | The sentence under the reason label and under "Not checked". The prototype holds its own sentences in `REASONS`. An unknown reason code shows the engine label and sentence. |
| 28 | Editor chooser | `EditorChooser` (`Places/`), `repoActions(for:editors:open:)`, `editorMenuName`, `editorOpen` in `Views/RepoButtons.swift` | Button "Open in <Editor>" for the folder that is open in the plan; menu of the other editors; the choice is kept; no editor, no button. With Claude Desktop as the editor it opens the Code tab with the prompt. The list loads after the view shows. |
| 29 | Dependabot | `Thing.dependabotURL` | Menu item "Open Dependabot on GitHub", or a link "Dependabot" with no editor. The prototype has the link (shown). |
| 30 | Release notes | `Thing.releaseNotesURL` (apps only, `releaseNotesLink`); `PlanPackage.releaseURL` | Link "Release notes" in the detail row (in the prototype). Link "Release notes" on a package of a "major" step (not in the prototype). |
| 31 | Description line | `Thing.about` (JSON `description`) | One line under the title of the detail view |
| 32 | Worktrees | `PlanFolder.sameIn`, `PlanFolder.worktreeNote` | "Same steps in a, b" under a folder; the note text of a linked worktree |
| 33 | Cooldown commands | `PlanStep.cooldownCommands`, `cooldownDays` | "To keep the cooldown of N days:" and the command with Copy |
| 34 | Manifest link "line N" | `PlanPackage.manifest`, `line`; `Present/DetailWords.swift` ("line N", else the file name) | A link that opens the file in the editor at the line; tooltip "<file>, line N". Plain text with no editor. |
| 35 | Other plan parts | `PlanStep.override`, `notes`, `checks`, `kind`; `PlanFolder.closing`, `lockFile`; `Present/PlanFolds.swift` | Override snippet with Copy and "Show the full snippet"; notes that fold ("N more notes"); "Optional check"; "· remove" on a folded folder with a remove step; the closing line ends with "and press Scan now." |
| 36 | Other fixes, fix prompt | `Thing.actions`; `ActionBlock.copyText`; `copiesFixPrompt`, `fixPrompt(for:)` in `Views/DetailView.swift` | "Other fixes" for a repo with no plan. "Copy prompt" under the fix for every kind that is not an app, macOS, Safari, the group, or a repo with a plan. |
| 37 | Flaw row menu and words | `Flaw.url`, `attackURL`, `id`, `malicious`, `level`; `flawFixedWords` in `Present/DetailWords.swift` | The whole row opens the advisory. Context menu: "Attack report", "Copy ID". Words: "Malicious", "Exploited", "Likely to be used soon", "Not rated" for an unknown level, "remove this package", "no fix yet". |
| 38 | Open button with no target | `openTarget(for:exists:)` in `Present/DetailWords.swift`; `cardEndButton` gives `.none` | An app whose bundle is gone has no open button and no prompt. The Docker group with no main entry has no button. With no Claude Desktop the button is "Copy prompt" alone. |
| 39 | Thing put aside until tomorrow | `Thing.tomorrowUntil`; `Presenter.screen(for:pending:now:)` | The thing is in no tab until the time has come. No words. |
| 40 | Empty tab links | `emptyTabLink(from:tabs:)`, `UrgencyTab.emptyTitle` | "Nothing urgent left." / "Nothing left in High." / "Nothing left in Low." with a row to the nearest tab with things and a row "Ignored · N" |
| 41 | Stale shards, error lines | `ScanOutput.stale`, `ScanOutput.errors` | Health only: problem rows with raw lines. Error lines alone give no warning in the panel. |
| 42 | Notification data of a scan | `ScanOutput.banner` and `ScanOutput.notifications` | No view in the panel. They make the macOS notification and its click target only (`Tell/AlertContent.swift`). The new panel needs nothing from them. |
| 43 | Drag helper | `Watch/AccessHelper.swift`, `AccessHelperPanel.swift` (uses `Theme`) | A floating panel under System Settings with Flare's icon to drag. No render and no prototype. |

## Part C: the rules

Verdicts: **keeps** (the logic is outside `Views/`, untouched), **moves** (the rule holds, the type or its file changes), **dies** (with an approved change).

Three facts change how to read the verdicts:

1. "The logic layer stays" is not exact. Many rules are free functions or static members inside `Views/` files. Deleting the old view files deletes them. They are the rows marked "moves" with a `Views/` file.
2. `Present/` calls into `Views/`: `DetailView.showsPlan` and `DetailView.otherActions(of:)` (from `Present/CardDetails.swift`, `Present/CardSteps.swift`), `rowTitle` (`Present/CardDetails.swift`), `copiesFixPrompt` and `fixPrompt(for:)` (`Present/CardSteps.swift`), `claudeLinkPlace`, `claudeLinkFolder`, `ClaudeLinkPlace` (`Present/CardSteps.swift`), `RepoActions` (`Present/PlanFolds.swift`), `checkedAgo` (`Present/CheckResult.swift`, `Present/Health.swift`, `Settings/HealthTab.swift`). So `Present/` does not compile without these.
3. Some `Present/` code belongs to removed elements: `NextUpStepper.swift`, `CardWindow` and `thenLinkWords`, `CardDetails.swift`, `CardMainButton`, the stack of `PopoverRouter`, the cases `openCard` and `back` of `PopoverCommand`.

Other folders also use `Views/` symbols: `Settings/` uses `FlareButtonStyle`, `CopyLabel`, `CodeBlock`, `CopyButton`, `CopiedFlag`, `ScanNowButton`, `Theme`; `Welcome/WelcomeView.swift` uses `MenuIcon`, `Theme`, `Rule`, `FlareButtonStyle`; `Watch/AccessHelperPanel.swift` uses `Theme`; `FlareApp.swift` uses `PopoverView`, `WorkspaceIcons`, `MenuIcon`, `showsNoCodeRow`.

"Then" and the fitted height of the panel are not among the three removals that the task names. Rows that die with them say "implied". The fixed size of 780 by 580 is in the new line of `docs/DECISIONS.md`; "Then" is not named there, it goes with the card.

Because the old interface stays in the app until the new panel covers every state, a "moves" symbol can move out of its old view file first, and the old file can go last.

### C1. `ViewRulesTests.swift` (46)

| # | Test | Rule | Type under test | Verdict |
|---|---|---|---|---|
| 1 | `eachKindGetsItsGlyph` | Each kind has a glyph; an unknown kind still shows | `Glyph.of(kind:name:)`, `Views/Glyphs.swift` | moves |
| 2 | `theRowNamesTheThingOnlyWhenTheTitleDoesNot` | The row leads with the name only when the action title does not hold it; a repo shows its name | `rowTitle`, `Views/ThingRow.swift` | moves. The prototype row shows the name only, so the rule may apply to the pane title. |
| 3 | `theDetailSubtitleSaysTheNameOnce` | The subtitle never says the name twice | `detailSubtitle`, `Views/DetailView.swift` | moves |
| 4 | `theHeaderSaysTheAgeOfTheLastScan` | Age words ("2 min ago", "yesterday") | `checkedAgo`, `Views/PopoverView.swift` | moves (status line). Used by `Present/` and `Settings/`. |
| 5 | `theFirstScanMessageSaysOnlyWhatFlareKnows` | "first" only when the engine said so; "could not finish" after a failure | `firstScanMessage`, `Views/PopoverView.swift` | moves |
| 6 | `theFirstScanTileTurnsOnlyWhileTheScanRuns` | The ring turns only while a scan runs and has not failed | `firstScanTileTurns`, `Views/PopoverView.swift` | moves |
| 7 | `aRepoWithManyFoldersOpensOnlyTheFirst` | One plan folder open at a time, the most urgent first | `PlanFolding`, `Views/PlanViews.swift` | moves. The prototype lets more than one folder be open. |
| 8 | `onlyARepoWithAPlanShowsThePlan` | Only a repo with a plan shows the plan | `DetailView.showsPlan`, `Views/DetailView.swift` | moves. `Present/` calls it. |
| 9 | `aLongCommandShowsFourLines` | A long command shows 4 lines and a button | `CodeBlock.isLong`, `Views/PlanViews.swift` | moves. `Settings/` uses `CodeBlock`. |
| 10 | `theRepoButtonsActOnTheOpenFolder` | The editor button opens the open plan folder; the prompt needs a plan; no control character | `repoActions`, `Views/RepoButtons.swift` | moves |
| 11 | `claudeDesktopGetsTheFullPromptWhenItFits` | One decision for the Claude link: full prompt, else short prompt, else the folder | `claudeCodeOpen`, `takesClaudeLink`, `Views/RepoButtons.swift` | moves |
| 12 | `theLinkHoldsNoPromptLongerThanTheLimit` | No link for a prompt over the limit | `ClaudeLink.code`, `Places/Opener.swift` | keeps |
| 13 | `cardsThatAreNotReposOpenClaudeCodeInTheAgentFolder` | Every kind but a repo opens Claude Code in Flare's agent folder | `cardEndButton` (`Present/CardSteps.swift`), `claudeCodeOpen` (`Views/RepoButtons.swift`) | moves |
| 14 | `aPressMakesTheAgentFolderOrCopiesThePrompt` | The press makes the agent folder, or copies the prompt when it cannot | `claudeCardPress`, `Views/RepoButtons.swift` | moves |
| 15 | `theEditorPlaceIsTheOpenFolder` | The place of the editor button | `repoPlace`, `Views/RepoButtons.swift` | moves |
| 16 | `eachCopyGivesTheCdLineOfItsFolder` | Copy of a plan command gives the `cd` line of its folder | `planCopyLines`, `Views/RepoButtons.swift` | moves |
| 17 | `copyGivesExactlyTheCommandOfTheAction` | Copy of an action command; none with a control character | `ActionBlock.copyText`, `Views/DetailView.swift` | moves |
| 18 | `twoEditorsWithOneNameShowTheirFolders` | Two editors with one name show their folders | `editorMenuName`, `Views/RepoButtons.swift` | moves. Dead if the pane keeps the plain link with no menu. |
| 19 | `anEmptyTabLinksToTheNearestTabWithThings` | The link of an empty tab | `emptyTabLink`, `Present/Urgency.swift` | keeps. The prototype has no such link. |
| 20 | `theCardSaysDoThisFirstOnlyOnTheFirstUrgentThing` | "Do this first" only for the first Urgent thing | `cardLabel`, `Present/CardSteps.swift` | keeps. The half "else the tab's name" dies with the card. |
| 21 | `theLinkUnderThenCountsTheThingsAfterItsRows` | "N more after these ›" | `thenLinkWords`, `Present/CardSteps.swift` | dies with the "Do this first" card and pager (implied: "Then") |
| 22 | `wholeListGroupsFollowR552` | Groups by sign in the order of first appearance; "Not sure" group; unknown code is its own group | `wholeListGroups`, `Present/WholeList.swift` | keeps. The prototype uses a fixed order and has no "Not sure" group. |
| 23 | `ignoredRowsOfATab` | Ignored rows of a tab, pending rows, asked back | `ignoredRows`, `Present/WholeList.swift` | keeps |
| 24 | `theGroupOpensTheEntryOfItsCard` | The group view opens with its main entry open | `DockerGroupView.shownOpen`, `Views/DockerGroupView.swift` | moves. The prototype opens no entry. |
| 25 | `anOpenEntryThatLeavesOpensTheMainEntry` | One entry open; an entry that leaves gives its place to the main entry | `DockerGroupView.shownOpen` | moves |
| 26 | `aCheckWhoseEntryLeftShowsItsResultAtTheTop` | A result whose row left shows at the top | `DockerGroupView.lostResult` | moves |
| 27 | `eachRowSaysWhereItsEntryIs` | The second line of an entry row | `dockerRowContext`, `Present/DockerRows.swift` | keeps |
| 28 | `theNotCheckedRowCountsTheImages` | "1 image that Flare cannot check" | `notCheckedRowWords`, `Present/DockerRows.swift` | keeps |
| 29 | `theCardLabelNamesTheDockerGroup` | The group card says "Docker images" in place of the tab name | `cardLabel(isGroup:)`, `isDockerCard`, `Present/CardSteps.swift` | dies with the "Do this first" card and pager (implied: the pane shows the whole group, not one entry) |
| 30 | `theGroupCardHasNoIgnore` | The Docker group has no Ignore (the engine refuses it, exit 64) | `showsIgnore`, `Present/CardSteps.swift` | keeps. The prototype breaks it. |
| 31 | `aDockerCommandCopiesWithItsFolder` | Copy gives the `cd` line of a Compose command | `dockerCopyText`, `Present/DockerWords.swift` | keeps |
| 32 | `aFromLineOfTwoStagesIsListedOnceInTheGroup` | One FROM line listed once | `DockerGroup.keeping`, `Present/ShownDockerGroup.swift` | keeps |
| 33 | `theGroupViewListsItsSectionsInTheOrderOfTheView` | The sections of the group in order; Docker off in place of not checked | `dockerSections`, `Present/DockerWords.swift` | keeps |
| 34 | `anEntryNamesWhatElseUsesItsImage` | The notes under an entry | `dockerEntryNotes`, `Present/DockerWords.swift` | keeps |
| 35 | `theGroupViewDrawsTheStepsOfEachEntry` | Which steps of an entry show; one plain step for an advisory | `visibleSteps`, `dockerEntrySteps`, `Present/CardSteps.swift` | keeps. `dockerAdvisoryStep` says "Read the advisory in Details", and "Details" is gone. |
| 36 | `anEntryThatDoesNotShowIsLeftOutOfAlsoUsedBy` | "Also used by" leaves out hidden entries | `dockerEntryNotes` | keeps |
| 37 | `everyThingButAPlanTheGroupAndAnUpdateInAnAppCopiesTheFixPrompt` | Which kinds have the generic "Copy prompt" | `copiesFixPrompt`, `fixPrompt(for:)`, `Views/DetailView.swift` | moves. `Present/` calls both. |
| 38 | `theFixPromptHoldsTheActionsThatTheViewShows` | The prompt holds what the view shows | `fixPrompt`, `fixPromptActions`, `Views/DetailView.swift` | moves |
| 39 | `theCardCopiesThePromptOfItsDetailView` | The card and the detail view give one prompt | `cardCopiesPrompt`, `cardPrompt`, `Present/CardSteps.swift` | keeps (one pane now) |
| 40 | `theCardOpensTheAppInPlaceOfThePrompt` | The end button: open the app, the App Store or Software Update; else "Open in Claude"; else "Copy prompt"; else none | `cardEndButton`, `Present/CardSteps.swift` | keeps (the main button of the action bar) |
| 41 | `theDockerGroupCardCopiesThePromptOfItsMainEntry` | The group copies the prompt of its main entry | `cardPromptThing`, `Present/CardSteps.swift` | keeps |
| 42 | `aDisabledButtonDimsUnlessItShowsProgress` | A disabled button dims, a busy one does not | `FlareButtonStyle.opacity`, `Views/Buttons.swift` | moves |
| 43 | `aButtonLightsUnderThePointerOnlyWhenEnabled` | Hover and press fills | `ButtonFill.of`, `HoverLook`, `Views/Buttons.swift` | moves |
| 44 | `theProgressLineShowsOnlyWithNews` | The progress line shows only with a fix or an ignore today | `showsProgress`, `Present/Urgency.swift` | keeps. The prototype always shows it on Urgent. |
| 45 | `theNoCodeRowShowsOnlyAfterAReadFoundNoFolder` | When the row "Flare checks no code yet." may show | `showsNoCodeRow`, `Views/NoCodeFoldersRow.swift` | moves. `FlareApp.swift` calls it. No home in the prototype. |
| 46 | `theAllClearWordsSpeakOfCodeOnlyWhileFlareChecksCode` | The all clear words | `allClearWords`, `Views/AllClearView.swift` | moves. The prototype has other words. |

### C2. The seven small files (40)

| File | Test | Rule | Type under test | Verdict |
|---|---|---|---|---|
| `PanelFitTests` | `thePopoverPanelTakesTheHeightOfItsContentAndKeepsItsTop` | The panel takes the content's height, top edge in place | `fitsPanelToContent`, `Views/PanelFit.swift` | dies with the fixed 780 by 580 size (implied) |
| | `thePanelTakesTheNewHeightInTheSameLayoutPass` | The fit runs before AppKit draws | same | dies (implied) |
| | `anOpenOfThePanelFitsItAgain` | One more fit at an open | same | dies (implied) |
| | `aPanelThatAnotherWriterResizesStopsFitting` | No endless fight with another writer of the frame | same | dies (implied) |
| | `theContentSitsAtTheTopOfItsRoomWithoutAFit` | Content at the top of a taller room | `PanelSpace` | dies (implied) |
| | `aWindowThatIsNotAPanelKeepsItsHeight` | Only a panel is resized | same | dies (implied) |
| | `thePopoverLetsGoWhenItsPanelLeaves` | A callback when the panel resigns key or closes (it clears the held check) | `onPanelLeave`, in `Views/PanelFit.swift` | moves. It must leave `PanelFit.swift` before that file goes. |
| `CappedHeightTests` | `aListAndTheDetailViewOfThePopoverAskForTheirSettledHeightOnTheFirstPass` | A capped scroll asks for its real height on the first pass | `CappedScroll` in `PopoverView`, `DetailView` | dies with the fixed size (implied) and the route stack and Back |
| `PopoverRouterTests` | `aClickOnAThingOpensItsDetail` | A notification click opens its thing and drops older views | `PopoverRouter.show(thing:)` | moves (a selection in place of a stack) |
| | `aClickWithNoThingOpensTheMainView` | A click with no thing opens the main view | `show(thing: nil)` | moves |
| | `showTabClearsTheStackAndAsksForTheTab` | A click can ask for a tab; the view takes the request | `show(tab:)`, `requestedTab` | moves |
| | `nextFromAGoneItemDropsItsViewsAndOpensTheNextDetail` | "Next" of a gone item replaces its views | `next(_:after:)` | dies with the route stack and Back |
| | `nextToTheViewUnderTheGoneItemDoesNotOpenItTwice` | No view twice on the stack | `next(_:after:)` | dies with the route stack and Back |
| | `nextToTheDockerGroupOpensItOnTheEntryOfItsCard` | "Next" to the group starts with its main entry open | `next`, `DockerViewState` | moves |
| | `theIgnoredViewWithNoRowLeftGoesToTheMainView` | The Ignored view leaves when its last row leaves (owner, 2026-11-18) | `leaveIgnoredWhenEmpty` | moves. The prototype stays and says "Nothing is ignored". |
| | `theIgnoredViewWithRowsLeftStays` | It stays while a row is left | same | moves |
| | `anotherViewOnTopStaysWhenNoIgnoredRowIsLeft` | Only the Ignored view on top leaves | same | dies with the route stack and Back |
| | `aClickOnABlindAlertAsksForTheHealthPage` | "Flare cannot see" asks for Health; an older tab request is dropped | `openHealth`, `healthRequested` | moves (the status view, stage 2) |
| | `theHealthOpenWaitsForThePanel` | Settings opens only after the panel shows | `waitForPanel` | dies when the Health tab becomes the status view (stage 2); keeps until then |
| `PopoverCommandTests` | `eachKeyHasItsCommand` | ⌘R, ⌘,, ⌘Q, Return, Esc | `PopoverCommand` | moves (new table; `openCard` and `back` die) |
| | `eachKeyWorksOnlyWhereItCan` | Where each key is on; Return presses "Details" or "Next" | `PopoverCommand.isEnabled`, `PopoverKeyState`, `CardMainButton` | moves |
| | `theViewFadesWithReduceMotion` | A view that opens fades with Reduce motion | `RouteMotion`, `Views/PopoverView.swift` | dies with the route stack and Back |
| | `onlyAViewThatOpensSlidesIn` | Back fades, open slides | `RouteMotion` | dies with the route stack and Back |
| `NextUpStepperTests` | `oneThingShowsNoButtons` | One thing: no step buttons | `NextUpStepper` | dies with the "Do this first" card and pager |
| | `noThingShowsNothing` | No thing: nothing | same | dies (pager) |
| | `stepsForwardToTheLastAndStopsThere` | Next stops at the last | same | dies (pager) |
| | `previousStopsAtTheFirst` | Previous stops at the first | same | dies (pager) |
| | `aNewFirstThingShowsWhenThePersonDidNotStep` | A new result shows the first thing unless the person chose another | `NextUpStepper(ids:keeping:)` | moves (the selection after a new result). The test also says that an open of the popover resets nothing; approved change (2) selects the first Urgent update when the panel opens. A selection from a notification click must win over that. |
| | `aSteppedPositionStaysOnlyWhileTheThingIsInTheNewList` | A chosen thing stays only while it is in the new list | same | moves |
| | `aPreviousThingThatIsNotInTheListGivesTheFirst` | A chosen thing that left gives the first | same | moves |
| | `eachTabKeepsItsOwnPlace` | Each tab keeps its own card place | `Presenter.stepper(for:)` | dies (pager). The prototype selects the first row at each tab change. |
| | `aClickedRowMovesTheCardAndCountsAsAStep` | A clicked row is a choice that a new result keeps; a thing of another tab shows that tab | `Presenter.showOnCard` | moves |
| | `theCardWindowHoldsTheThreeAfterTheCard` | "Then" has 3 rows | `CardWindow` | dies (card; implied: "Then") |
| | `theCardWindowFollowsTheShownTabAndItsStep` | The window follows the tab and step | `Presenter.cardWindow` | dies (card; implied: "Then") |
| `CardDetailsTests` | `aRepoCardShowsEachPackageOnce` | Card lines of a plan: each package once, 2 lines, "+N more" | `cardDetails`, `Present/CardDetails.swift` | dies with the "Do this first" card and pager |
| | `aCardWithNoPlanShowsItsOtherFixes` | Card lines of other fixes | same | dies (card) |
| | `theCardChipsHoldTheTotal` | Card chips are `countChips(thing, lower: false)` | same | dies (card). `countChips` stays. |
| | `theGroupCardShowsItsMainEntry` | The group card shows its main entry and counts the others | same | dies (card) |
| | `aPackageLineSaysItsVersions` | Version words of a card package line | `cardVersionWords` | dies (card; only the card uses it) |
| `PanelPlaceTests` | `eachIconGivesItsPanelPlace` (5 rows) | Centered under the icon, x kept 4 points inside the visible frame, nil with no screen | `panelOrigin`, `MenuBar/PanelPlace.swift` | keeps. It needs rows for a 780 by 580 panel, and a y rule (Part E). |

Other test files that use `Views/` symbols and are not in the task list: `BottomLineTests`, `ChromeAccessCheckTests`, `DockerLaunchTests` (`BottomLineView`, `PopoverView`, `popoverWidth`), `CheckControllerTests` (`offersCardActions`, `shownCheck`), `CheckResultTests` (`CheckAgainLook`, `flawsStillThere`), `MenuIconTests`, `PlanFoldsTests` (`PlanFolding`, `PlanSection`, `RepoActions`, `popoverWidth`), `RowWordsTests` (`DetailView`, `ThingRowView`, `ReasonColor`, `iconTarget`).

## Part D: what the prototype invents

| Element | Backed today? | File and symbol | Gap |
|---|---|---|---|
| Search by name over all updates | no | A search for "search" and "searchable" in `Views/` and `Present/` finds only a text helper in `Views/ThingRow.swift`. | New. Data: `ScanOutput.things` (`Thing.name`); the Docker group is one row, its entries are in `allThings`. The tab choice rule (`chosenTab`) does not cover a search. |
| Chip "N lower" | yes | `countChips(_:lower:)` in `Present/DetailWords.swift` | Today only the full flaw page asks for it (`lower: true`). It is medium plus low plus unknown ("Not rated"); the prototype adds medium and low only. Today's first chip "N flaws" is the heading in the prototype. A thing from an older engine has no counts and gets no "lower" chip. |
| Status line "Flare is working. Checked 2 min ago" | yes, from two rules | `HealthVerdict.working` and `healthVerdict(...)` in `Present/Health.swift`; `checkedAgo` in `Views/PopoverView.swift`; `Screen.lastScan` | Today the header says only "Checked 2 min ago". The verdict needs `healthProblems(page:screen:now:)`. No words exist for the line before the first result or with a notice. The warm color of a late scan (`scanIsOverdue`) has no place. |
| Status view: verdict and line | yes | `healthVerdict`: "Flare is working" or "Flare needs attention"; line "N problems. Flare can miss a recent flaw." or "N notes below." | The prototype has no "Notes" case and no light (`Freshness`: "Data is up to date", "Data is getting old", "Data is old"). |
| Status view row "Last scan: 2 min ago, after an app changed" | yes | `checkedAgo(lastScan)`; `reasonWords(_:lastScan:)` and `ScanReasonRecord` in `Engine/ScanReason.swift` (today a row of its own, "Why the last scan ran") | The reason shows only when the app knows it. |
| Row "Vulnerability data: Published 3 hours ago" | partly | `dataAgeValue(_:now:)`: "Less than a day old", "1 day old", "N days old"; `ScanOutput.feedGenerated` | No words in hours today. `checkedAgo(feedGenerated)` could give them. |
| Row "Data source: feed.flarescan.dev" | yes | `feedLine(_:)` from `ScanOutput.feedSource`: "Feed: <host>" or the words for a folder; nil from an older engine | Today it is a small line under "Vulnerability data". |
| Row "Next scan: When something changes, and once a day" | no value | `Scheduler.safetyInterval` (24 h) and `EventScanSetting` (the switch "Scan when something changes") exist | Nothing gives a next scan time. The sentence is false when the switch is off. |
| Status view "Problems" with a note and raw lines | yes | `healthProblems` gives `HealthProblem(kind, words, detail)`; `problemNote(_:)` | |
| Status view "What Flare did not check" | yes | `notCheckedRows(page:sentence:)`, `HealthPage.Group` | Today the heading is "Not checked". |
| "Copy the technical details" | yes | `technicalDetails(page:screen:now:)` in `Present/Health.swift` | |
| "Scan now" in the status view, always | partly | `offersScanNow(page:problems:now:)` shows it only when a scan can help | The prototype always shows it. |
| "Fixed lately" in the all clear state | partly | `ScanOutput.done: [DoneThing]` (id, name, place, kind, when, doneAt, findingCount, notRecorded) | No view lists it today; it is only proof for a check and for the gone view. The engine lists a done row only until the next daily summary (comment at `ShownThing.proof` in `Present/GoneResult.swift`), so "Fixed yesterday" has no data. A row of a dry scan (`notRecorded`) has no true time. The Docker group has no done row; its entries have. |
| Progress line "3 of 19 fixed" | yes | `urgentProgress(...)`, `UrgentProgress`, `showsProgress` in `Present/Urgency.swift`; `ScanOutput.progress`; `Presenter.progress` | It counts only Today things done since the day began. Words today: "N of M fixed", plus "· K ignored". It shows only with news; the prototype always shows it. The Docker group counts by its Urgent entries. The prototype adds the fixed checks of the session by itself. |
| Row effort words | yes | `shortEffort(_:)` in `Present/RowWords.swift` | All six prototype words exist ("20 min", "1 min", "A few min", "Code change", "1 command", "Rebuild"). More exist with no prototype case: "No fix yet", "App Store", "Download", "Check", "Advisory", "Pull", "Remove", "Move tag", "Wait", and the engine's own label for an unknown code. The prototype says "A few min" for an App Store app; the app says "App Store". |
| Row shows the name only | partly | `Thing.name`; today `rowTitle` gives the action title, with the name in front when the title does not hold it | The prototype title "Fix 13 flaws in web" and the subtitle "Version X is installed" are new words. Today a repo title is its name, and the subtitle is "name · location" (`detailSubtitle`). `Thing.version` exists. |
| Group headings and their order | partly | `wholeListGroups` in `Present/WholeList.swift`; `ReasonSign` | The app groups in the order of first appearance, has a "Not sure" group and a group for each unknown code, and has `critical_dev`. The prototype sorts by a fixed order of 7 reasons. |
| Label "Do this first" | yes | `cardLabel(tab:index:isGroup:)` in `Present/CardSteps.swift` | First thing of the Urgent tab only. "First" is the engine order. |
| Reason box sentence | yes | `Thing.reason.label`, `Thing.detail`, `ScanOutput.texts[code]`, `Thing.effort.label` | The prototype holds its own sentences. |
| "Open in editor" link | yes | `repoActions`, `editorOpen`, `repoPlace` in `Views/RepoButtons.swift`; `EditorChooser` in `Places/` | Today a button with the editor's name and a menu. Only a repo has it. |
| "Dependabot" link | yes | `Thing.dependabotURL`; `EditorMenuItem.dependabotWords` | |
| "Release notes" link | yes | `releaseNotesLink(for:)` in `Present/DetailWords.swift` (apps only) | |
| Main button "Open <name>" | yes | `openTarget(for:exists:)` and `OpenTarget.label` in `Present/DetailWords.swift` | Labels: "Open <name>", "Switch to <name>" (effort `relaunch`), "Open <name> in the App Store", "Open Software Update". The card says the fixed words "Open app" today. No button when the bundle is gone. |
| Split button "Open in Claude" with "Copy prompt" | yes | `CardEndButton.openInClaude`, `cardEndButton` in `Present/CardSteps.swift`; `claudeCardPress`, `claudeCodeOpen` in `Views/RepoButtons.swift`; `findClaude` | Only with Claude Desktop installed and a folder that a link can open. Else "Copy prompt" alone. `.none` for the group with no main entry. The press makes the folder `~/Library/Application Support/Flare/agent` for every kind but a repo. |
| "Ignore" on every update | partly | `showsIgnore` | The Docker group has none; Ignore is on one entry. A fixed card has none. With no `IgnoreController` (engine missing) none. |
| Ignored list notes ("Ignored 3 days ago", "by your agent") | partly | `IgnoredThing.ignoredAt`, `byAgent` | `IgnoredRow` drops the date and shows the tab name. No age words exist. |
| "Show again" stays on an empty list ("Nothing is ignored") | no | `leaveIgnoredWhenEmpty` | Today the view leaves when its last row leaves (owner, 2026-11-18). |
| "Next" after a fixed check | yes | `CheckWords.next`, `NextThingButton`, `CheckController.dismissHeld()`, `CardMainButton.next` | See Part B row 20: one held result, cleared when the panel leaves. |
| "Check again" on a Docker entry | yes | `checkAgain` of `DockerGroupView`, `Scheduler.check(.docker)` | |
| First 5 flaws, "Show all N flaws" in place | partly | `FlawsSection.shown = 3`; route `.flaws` | Today 3 flaws, and the rest on its own view. |
| "Show N more folders" after 6 | no | `PlanFolding` | Today every folder is a row. |
| Keys | see below | `Present/PopoverCommand.swift`; hidden buttons in `PopoverView.keyButtons` | |

Keys:

| Key | Prototype | Today |
|---|---|---|
| ↑ ↓ | Move the selection in the list | Nothing. ← and → step the card (`NextUpCard`, `keyboardShortcut` with no modifier). |
| Return | Presses the main button of the action bar, any one ("Open <app>", "Open in Claude", "Next") | `openCard`: only "Details" or "Next", only on the main view with a card. It never opens an app or Claude today. |
| 1 2 3 | Urgent, High, Low | Nothing |
| / and ⌘F | Search | Nothing |
| ⌘I | Ignore | Nothing |
| ⌘K | Check again | Nothing |
| ⌘Z | Undo of the ignore note | Nothing |
| ⌘R | In the tooltip only; `app.js` has no handler | `scanNow`: off while a scan runs and with a notice |
| ⌘, and ⌘Q | Shown in the "more" menu only | `settings`, `quit`: always on |
| Escape | Closes the menu, then the search, then the status view | `back`: only with a route. On the main view the key is off, and `MenuPanel.cancelOperation` closes the panel. With no route stack, every Escape that the views do not take closes the panel. |

## Part E: the wiring surface

### E1. What the app target gives to the root view

`PopoverContent` (in `app/Sources/Flare/FlareApp.swift`) is the content of the panel. `AppModel.connectMenuBar()` gives it with `AppDelegate.menuBar.setContent(PopoverContent(model: self))`. It wraps the root view in:

- `TimelineView(.periodic(from: .now, by: 60))`, which gives `now` and draws each minute.
- `UpdateObserver(model: model.update)`, which gives the ready version.
- `NoCodeObserver(folders:presenter:)`, which gives `noCodeFolders` from `showsNoCodeRow`.
- `.environment(\.iconSource, WorkspaceIcons())` (`Views/ThingIcon.swift`).
- `.fitsPanelToContent()` (`Views/PanelFit.swift`).

The init of `PopoverView` (20 parameters):

| Parameter | Type | What the app gives |
|---|---|---|
| `presenter` | `Presenter` | `model.presenter` |
| `router` | `PopoverRouter` | `model.router` (one for the life of the app) |
| `now` | `Date` | the timeline date |
| `scanNow` | `() -> Void` | `model.scanNow` |
| `notice` | `String?` | `model.notice` ("The engine is missing from the app bundle" or nil) |
| `chooser` | `EditorChooser?` | `model.chooser` |
| `findClaude` | `(() -> EditorApp?)?` | `{ SystemClaudeDesktop().editor() }` |
| `teller` | `Teller?` | `model.teller` |
| `notificationsButton` | `(NotificationsOff) -> Void` | `model.notificationsButton` |
| `settings` | `SettingsNavigation?` | `model.settings` (tab, Health part, and `front: SettingsFront`) |
| `ignore` | `IgnoreController?` | `model.ignore` (nil with no engine) |
| `checks` | `CheckController?` | `model.check` (nil with no engine) |
| `findDocker` | `(() -> URL?)?` | `NSWorkspace` look-up of `DockerLaunch.bundleID` |
| `dockerLaunch` | `DockerLaunch?` | `model.dockerLaunch` |
| `chromeAccess` | `ChromeAccessCheck?` | `model.chromeAccess` |
| `update` | `String?` | the ready version |
| `installUpdate` | `() -> Void` | `model.update.update` |
| `panelOpen` | `(Bool) -> Void` | `{ AppDelegate.notifier?.panelOpen = $0 }` |
| `noCodeFolders` | `Bool` | from `NoCodeObserver` |
| `popover` | `(any PopoverControl)?` | `AppDelegate.menuBar` (`shows()`, `close()`, `closed()`, `state()`) |

Duties that the root view has today and the new root view must keep:

- `.onPanelLeave(..., onEnter:)`: on leave `checks?.clear()` and `panelOpen(false)`; on enter `panelOpen(true)`, the look-ups `findClaude` and `findDocker` (never on a draw), and `chromeAccess?.panelShown(reasons:outputShown:)`.
- `.onChange(of: router.healthRequested, initial: true)`: waits for the panel (`waitForPanel`), then opens the Health tab of Settings.
- `.onChange(of: router.requestedTab, initial: true)`: `checks?.dismissHeld()`, then `presenter.chooseTab`.
- Every open of Settings goes through `settings.front.open(popover:dismiss:)`, which closes the panel first. It reads `@Environment(\.openSettings)` and `\.dismiss`.
- The hidden key buttons.
- The update line and the gear item "Update to Flare <version>…".

Also in `connectMenuBar()`: `settings.front.place = { AppDelegate.menuBar.topLeft(forWidth: $0) }` (Settings opens under the icon), and the icon follows `presenter.$screen.map(\.icon)` through `MenuIcon.image(for:)`.

### E2. How a notification click opens the panel at a thing

1. `AppModel.init` sets `AppDelegate.notifier?.onOpen = { target in … }`, before the engine check, so it works with no engine too.
2. `NotificationTarget` (`Tell/Notifier.swift`): `.main` gives `router.show(thing: nil)`; `.thing(id)` gives `router.show(thing: id)` (the stack becomes `[.detail(id)]`, `requestedTab` is cleared); `.tab(tab)` gives `router.show(tab:)` (stack empty, `requestedTab` set); `.health` gives `router.openHealth()`; `.update` calls `update.update()` and opens no panel.
3. Then `Task { @MainActor in AppDelegate.menuBar.show() }`. A show before `install()` waits. A show with no place tries again for about 2 seconds, then opens nothing; the route stays for the next click on the icon.
4. The view draws `router.stack.last`. A thing that is gone shows the gone view (Part B row 18).
5. `Tell/AlertContent.swift` decides the target. The ID can be a Docker entry (kind `docker_entry`), never the group. The new list has no row for an entry, so the click must select the group row and open that entry in the pane.
6. Code outside `Views/` calls only three members of the router, all in `FlareApp.swift`: `show(thing:)`, `show(tab:)` and `openHealth()`. Everything else (`stack`, `requestedTab`, `healthRequested`, `healthShown()`, `docker`, `next(_:after:)`, `leaveIgnoredWhenEmpty`, `lastChangeOpened`) is read or called only by the views, and by the tests.

### E3. Size and place of the panel today

- Width: `popoverWidth = 360` in `Views/Theme.swift`, used once in the sources: `.frame(width: popoverWidth)` in `PopoverView.content`. Tests use it in 7 files (`RenderTests` 8 times, `SettingsRenderTests` 4, `ChromeAccessCheckTests` 2, `PlanFoldsTests` 2, `CappedHeightTests` 1, `DockerLaunchTests` 1, `TellRenderTests` 1). Every popover render helper frames the view at this width and checks it.
- Height: the content's own height. Scroll areas stop at `PopoverView.maxScrollHeight = 560` (`CappedScroll`, 4 uses, and the default `heightCap` of `DetailView`).
- At each show `MenuBarController.present()` runs `host.layoutSubtreeIfNeeded()`, takes `host.fittingSize`, calls `panelOrigin(icon:panelSize:screens:)` and `panel.setFrame`. While the panel shows, `fitsPanelToContent()` follows the content's height and keeps the top edge.
- Place: `panelOrigin` (`MenuBar/PanelPlace.swift`) centers the panel under the icon, 4 points under it. It keeps x 4 points inside the visible frame of the icon's screen. It does not clamp y. It gives nil when no screen holds the icon; then nothing opens.
- The panel: borderless `NSPanel`, level `.popUpMenu`, clear background, shadow, content clipped to a corner radius of 12, one `NSHostingView` made at the first show and kept.

What a fixed 780 by 580 size needs:

1. The root view takes a fixed frame of 780 by 580. `host.fittingSize` then gives that size and `present()` needs no change.
2. `fitsPanelToContent()` in `PopoverContent` has no job left. `onPanelLeave` lives in the same file (`Views/PanelFit.swift`) and must stay.
3. `CappedScroll`, `CappedHeight`, `maxScrollHeight` and `DetailView.scrollCap` go. Each part scrolls inside a fixed height.
4. `popoverWidth` changes or goes, with the 7 test files that use it.
5. The y of the panel. `panelOrigin` gives `icon.minY - height - 4` with no check against the bottom of the visible frame, so the panel needs 584 points under the icon. On the 14 inch screen of `PanelPlaceTests` (visible height 948) they fit. On a screen whose visible frame is lower than 584 points (a small scaled resolution with a Dock, for example; not measured here) the bottom goes under the Dock or off the screen. Today the scroll cap of 560 is there "so the popover stays on a 13 inch screen" (comment at `maxScrollHeight`). A rule is needed: clamp y, or make the panel shorter than 580 when the visible frame is lower. Then the inner layout cannot assume 580.
6. The x clamp already works for any width. When the visible frame is narrower than 788 points, `low` is greater than `high` and `min(max(x, low), high)` gives `high`, so the left edge leaves the screen. This is far from any Mac screen but is not guarded.
7. `PanelPlaceTests` uses a panel of 220 by 140. It needs rows for 780 by 580 and for the y rule.
8. `MenuBarController.topLeft(forWidth:)` uses `panelOrigin` with a height of 0 and the width of Settings. It does not change.
9. "Keep open in a window" (a later stage) needs a second surface. The level `.popUpMenu` is what `SettingsFront` and `onPanelLeave` use to find the panel or leave it out.
10. The window form of the prototype is 860 by 606 with a list of 320 points, not 780 by 580.

### E4. Scripts and docs that use render names

| Where | What it uses | Effect of the rebuild |
|---|---|---|
| `Makefile` target `site-images` | `FLARE_WRITE_SITE_IMAGES=1 swift test --filter writeTheSiteImages` | The test draws `PopoverView`, `DetailView`, `NextUpCard` and `AgentTab`; it must be written again. |
| `site/index.html` | `images/popover.png` (360 by 488), `urgent.png` (360 by 404), `plan.png` (360 by 920), `check.png` (342 by 143), `agent.png` (480 by 329), with fixed sizes and alt texts about "the card" | New pictures need new sizes and alt texts. A push to `main` deploys `site/`. |
| `scripts/make-share-image.py`, `scripts/AGENTS.md` | Reads `site/images/popover.png` and cuts a part of it for `share.png` | The cut depends on the old picture. |
| `release/AGENTS.md` | Says that `images/` comes from `make site-images` | Stays true. |
| `docs/design/ui/render.sh` | Draws design boards with headless Chrome | It uses no render name. |
| `docs/QA.md` | Points to `docs/design/ui/renders/app-stage-1-*.png` and `app-redesign-*.png`, and names the render test `theDetailOfAMonorepoFoldsItsFolders` (section with step 12, line 1191) | The pictures are dated copies. The test name goes stale if the test goes. |
| `docs/design/ui/README.md` | Lists 16 render names in backticks for the copies in `renders/` | Dated record. |
| `docs/design/ui/2026-11-16-ux-audit.md`, `docs/design/ui/mockups-2026-11-16/*.html` | 27 render file names; the mockups use copies in `mockups-2026-11-16/before/` | Dated records; do not rewrite. |
| `app/AGENTS.md` | Names the four render test files and the temporary folder | Update with the change. |

The render folder is `<temporary folder>/flare-app-renders-<hash of the package path>` (`renderFolder` in `TestSupport.swift`). No script reads that folder; a person does.

### E5. Does `swift test` compile the executable target `Flare`?

Yes. `app/Package.swift` has three targets: `FlareKit`, the executable `Flare` (which alone links Sparkle 2.6.4) and the test target `FlareKitTests`, which depends only on `FlareKit`. But a test build builds every target of the package. Proof: `swift build --build-tests` into an empty scratch folder outside the repo printed "Flare-product" steps and made `Flare.build/Debug/Flare-p.build/Objects-normal/arm64/FlareApp.o` and the product `Products/Debug/Flare` (exit 0). That scratch folder was removed after the check; its log is `build-tests.log` beside this file. So a change of the init of the root view, or the removal of `PopoverView`, `WorkspaceIcons`, `MenuIcon`, `showsNoCodeRow` or `fitsPanelToContent`, breaks `swift test` until `FlareApp.swift` follows. `swift build --package-path app` works in the repo ("Build complete"). The app was not run.

## Open points for the owner

Each is a place where the approved prototype and a rule of today disagree. None is in the list of eight changes of `docs/DECISIONS.md`, except that point 6 follows from change (1): the main button is no longer "Details". The inventory does not decide them.

1. "Ignore" on the Docker group (prototype) against `showsIgnore` (the engine refuses it).
2. The progress line always (prototype) against only with news (`showsProgress`, R694).
3. A fixed order of 7 reason groups (prototype) against the order of first appearance with a "Not sure" group (R552).
4. The Ignored list stays when empty (prototype) against going back (owner, 2026-11-18).
5. Tab change selects the first row (prototype) against each tab keeps its place (R543).
6. Return presses any main button (prototype) against Return never opens an app or Claude (today).
7. No entry of the Docker group open at first (prototype) against the main entry open (R697).
8. More than one plan folder open (prototype) against one at a time.
9. The row shows only the name, and the pane title "Fix N flaws in <repo>" is new (prototype) against R172.
10. "Fixed lately" and "Next scan" have no full data today.
