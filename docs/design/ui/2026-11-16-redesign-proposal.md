# A calmer, more native Flare: redesign proposal

Date: 2026-11-16. State: approved by the owner on 2026-11-16 ("UI redesign approved"), with every owner decision that it changes (section 6). Nothing is built yet. The reasons are in `2026-11-16-ux-audit.md`. The mockups are in `mockups-2026-11-16/` (open `index.html`); each section below names its page.

Each proposed decision has a mark: **(owner)** the owner decided it and the proposal keeps it, **(my call)** the author proposes it and the owner can change it, **(builder)** left to the builder. A line that says **changes an owner decision** asks the owner for a yes; section 6 lists all of them.

Each change also says how big it is: **polish** (small, keeps every decision) or **structural** (a new layout or behavior).

## 1. Intent

The owner said that the UI is "very cluttered and not very intuitive" and wants "a polished macOS experience" **(owner)**.

The audit found five causes: too many things with the same weight, long views that open unfolded, facts that repeat, color with no single meaning, and raw engine text. This proposal removes those causes. It does not change the model of the app.

### Goals

- A person sees the one next step in each view within a second.
- A long view opens folded, and one click opens a part.
- A fact shows once in a view.
- The app looks and behaves like a Mac app: system font, standard controls, a key for each command.

### Non-goals

- No new security rule. The engine's three levels, its tiers and its alert rules stay **(owner)**.
- No new feature, except that "Check again" shows its name after a copy (section 5.2) and a plan can open in a window (section 5.6). Both are optional.
- No change to the engine's JSON output. Two small engine needs are in section 7.

### Anti-goals

These hold as before **(owner)**:

- The main view never shows a tier name, "KEV" or "CVE". The one exception is the result box of "Check again", which names the flaws that remain (owner, 2026-11-16).
- The app never runs a command. Every command comes from the engine and is copied.
- Nothing leaves the Mac. The app reads icons only from this Mac.
- A change of look never hides a finding. A folded part is one click away and its row says how much it holds.

## 2. What stays

The proposal keeps every decision in this table.

| Part | Decision | Who |
|---|---|---|
| Model | Things, not vulnerabilities. One card first, the rest waits (board D). | owner |
| Tabs | Urgent, High and Low, with counts, and the red dot of the Urgent tab. | owner |
| Card | The main button is "Details" (tooltip "View finding"), then the icons "Ignore" and "Check again", and "Copy prompt" at the right. | owner, 2026-11-16 and 2026-11-12 |
| Card | The button is as wide as its words and 28 points high. | owner, 2026-11-06 |
| Rows | A reason is words with no glyph. Short effort words in rows. | owner, 2026-11-12 and 2026-11-10 |
| "Then" | The next 3 things, then one link to the whole list. | owner |
| Ignore | One click, "Undo" for 5 seconds, "Show again" in the whole list. | owner |
| Check again | The five results and their words. The box names the flaws that remain. | owner, 2026-11-16 |
| Header | The time of the last scan sits next to "Scan now", which keeps its words. | owner, 2026-11-06 |
| Footer | The data age warning and the link "Learn more". | owner, 2026-11-07 and 2026-11-16 |
| Detail view | The top stays in place and the rest scrolls. "How to fix" comes before "What this fixes", with "Flare never runs a command." under the fix. | owner, 2026-11-10 and 2026-11-12 |
| Detail view | Every thing except the Docker group has "Copy prompt". A repo with a plan keeps its own. | owner, 2026-11-12 |
| Detail view | The description of an app in the top. The column of small glyphs (section 5.4 keeps it and narrows it). | owner, 2026-11-10 and 2026-11-12 |
| Flaws | Each flaw shows its ID and a link to its details. | owner, 2026-11-06 |
| Docker | One group "Docker images" with the sections of mockup A. | owner, 2026-11-10 |
| Settings | The switch "Notifications" with the macOS state, the summary time, "Scan Git worktrees", "Connect to Claude Desktop", the About tab, the sources list with the NVD sentence. | owner |
| Notifications | An alert only for a proven threat. One daily summary. | owner, R69 |
| Look | Dark. The colors of `Theme.swift`. Warm red for urgent. The owner's menu bar glyph and orange dot. | owner |

Two tensions with Apple's guidance stay as they are, by the owner's choice: the app is dark in both appearances, and a menu bar extra opens a popover and not a menu. The second one is right for Flare, because its content is too complex for a menu.

## 3. The six rules

Mockup page: `mockups-2026-11-16/index.html`.

1. **One job for each view** **(my call)**. The popover says what to do next. The detail view says how and why. Settings says how Flare behaves and whether it works.
2. **One accent, one job** **(my call)**. A lavender fill is the one main action of a view. Lavender text is a link that moves the person to another view. Every button that acts (Copy, Copy prompt, Ignore, Check again, Undo, Show again) is neutral. Source: HIG, Buttons ("Keep the number of prominent buttons to one or two per view.") and Color.
3. **Red means a real attack** **(my call)**. "Used in real attacks" and "Malicious" are red. "Critical" is apricot. Every other reason keeps its words and is plain text. Green is only "fixed" and "healthy". Source: HIG, Color. This rule **changes an owner decision** for the headings of the whole list (section 5.3).
4. **Say a fact once in a view** **(my call)**. Source: NN/g heuristic 8.
5. **Show the next step, fold the reference** **(my call)**. A long view opens folded to its headings. One click opens a part. A folded part never holds another fold. Source: NN/g, Progressive disclosure, and HIG, Disclosure controls.
6. **Look like the Mac** **(my call)**. System font, standard controls, a key for each command, standard forms in Settings. Source: HIG, Designing for macOS, Typography and Settings.

## 4. The shared parts

All of section 4 is **polish**, except 4.1 and 4.2 where a line says more.

### 4.1 Text

- The app uses the system font (San Francisco) always **(my call)**. This **changes an approved look**: board D names the font Inter, and `Theme.font` uses Inter when the Mac has it. Today two Macs can show two different apps.
- Four styles **(my call)**:

  | Style | Size and weight | Use |
  |---|---|---|
  | Title | 15 semibold | The title of a card, a detail view and a header |
  | Body | 13 regular; 13 medium for the name of a row | Steps, rows, form labels |
  | Small | 12 regular; 12 medium in a button | Buttons, the reason line, a command (monospaced) |
  | Caption | 11 regular; 11 semibold for a section name | Section names, the second line of a row, help text |

- Body text is 13 points, the macOS default. Today most text is 12.
- No text in capitals. The card label "DO THIS FIRST" becomes "Do this first".
- Numbers in a column use tabular figures, so that counts line up.

### 4.2 Color

- The proposal adds no color. It uses the colors of `Theme.swift`.
- The accent and the reason colors follow rules 2 and 3. This **narrows an approved look**: board D gave each reason its own pastel color. For the headings of the whole list it **changes an owner decision** of 2026-11-12 (section 5.3). No reason word goes away: only its color changes.
- Text has four colors: `text`, `soft`, `muted` and `quiet`. Each is 5 to 1 or more on the surface and on the card. `faint` (3.7 to 1) is for dots and lines, never for words.
- The switches and the selection of the Settings window take the app's accent, so the window has one accent and not two.

### 4.3 Buttons and rows

- Three button looks **(my call)**: main (lavender fill, at most one in a view), neutral (a soft fill), plain (words only, for "Scan now"). All are 28 points high; a button inside a row or a command block is 24.
- An icon button is 28 by 28 points and always has a tooltip and the same words for VoiceOver.
- One row for a thing everywhere ("Then", the whole list, an empty tab): the icon, the name, the reason word, the effort, on one line of 32 points. The reason and the effort sit in two columns that line up.
- "Copy" shows "Copied" in the button for 2 seconds. Today a line under the command says "Copied. Paste it into a terminal." and the view grows by a row.

### 4.4 Keys

While the popover is open **(my call)**:

| Key | Does |
|---|---|
| ⌘R | Scan now |
| ⌘, | Open Settings |
| ⌘Q | Quit Flare (today) |
| ← and → | Step the card (today) |
| Return | Open the detail view of the card |
| ⌘C | Copy the command of the card, when no text is selected |
| Esc | Go back from a list or a detail view |

Tab reaches every control in reading order.

### 4.5 Motion and VoiceOver

- A view that opens (a list, a detail view) slides in over 150 ms. With "Reduce motion" on, it fades. A step or an entry that opens grows in place; with "Reduce motion" on, it changes with no animation.
- The spinner of a scan stays. The arrow of "Check again" turns while a check runs (`CheckViews.swift`, line 39) and does not read "Reduce motion" today. With "Reduce motion" on, it shows "Checking…" and does not turn.
- Each folded row says its state to VoiceOver ("Step 3, Refresh the indirect packages, 7 packages, collapsed").
- The two arrows of the card are "Previous" and "Next" for VoiceOver.

### 4.6 Words

- The word "thing" does not reach the person **(my call)**. "Next thing" becomes "Next". "The last scan no longer has this thing" becomes "This is no longer on the list." VoiceOver says "Flare, 4 urgent items".
- "Details" means only the detail view. The link of a flaw is the whole row, with an arrow.
- The names of the tabs in Settings use title case: "Code Folders", "Agent Access".

## 5. Each view

### 5.1 The menu bar icon

Mockup: `1-popover.html`, section 1.1.

- It stays as it is **(owner)**.
- VoiceOver says "items" in place of "things" (section 4.6). Polish.

### 5.2 The popover

Mockup: `1-popover.html`, sections 1.2 to 1.6.

**The header.**

- Stays: "Flare", and the time of the last scan next to "Scan now" with its words **(owner)**.
- Gets quieter: "Scan now" loses its filled background and its arrow glyph. The arrow then means only "Check again". Polish **(my call)**.
- Moves: "Quit Flare" goes into a menu of the gear, with "Settings…" and "Scan Now" and their keys. The power button leaves the header. Polish **(my call)**.
- Goes away: "Scan now" in the header of a list or a detail view. It stays on the main view and in the gear menu. Polish **(my call)**.

**The tabs and the progress line.**

- Stay **(owner)**.
- Gets quieter: a tab with 0 things is dim. The red dot of the Urgent tab stays. Polish.
- Goes away: the progress line when it has no news ("0 of 2 fixed" and nothing ignored). It shows when a thing is fixed or ignored today. Polish **(my call)**.

**The card.**

- Stays: the icon, the title, the line "reason · effort", the steps, the command with "Copy", and the four buttons in their order **(owner)**.
- Goes away: the label that repeats the tab ("URGENT", "HIGH", "LOW"). "Do this first" stays for the first thing of the Urgent tab. Polish **(my call)**.
- Moves: the step control goes to the top line of the card: "2 of 9" and two arrows. The row "Previous, 2 of 9, Next" under the buttons goes away. The words become tooltips and VoiceOver labels, and the arrow keys work as today. Structural. This **changes an owner decision** (popover redesign 3.4: the row under the buttons). The card loses two rows and two lavender words.
- Gets quieter: "Copy", "Copy prompt" and the two icon buttons are neutral. Only "Details" is lavender. Polish.
- New, optional: after the person presses "Copy" on the card, or opens the app from the detail view, "Check again" shows its words on that card, and "Copy prompt" folds to its icon with a tooltip. At rest the row is the owner's row. Structural **(my call)**. This **extends an owner decision** (the icon row of 2026-11-16, and "Copy prompt" on the card of 2026-11-12).

**A check result on the card.**

- Stays: the five results, their words, and the list of the flaws that remain **(owner)**.
- Gets shorter: the card lists the 3 most urgent flaws and counts the rest ("and 4 more, in Details"). Today it lists 5. The detail view lists them all. Polish **(builder: the cap)**.
- "Fixed" leaves one button, "Next" (today "Next thing"), as the main button. This touches the approved mockup of the results (section 6, point 10).

**"Then".**

- Stays: 3 rows and one link **(owner)**.
- Changes: the shared row of section 4.3, and the colors of rule 3. Polish.

**The line at the bottom.**

- One line, one message **(my call)**. Structural. The order is: the "ignored" note with "Undo" (5 seconds), an error that stops scans, old or outdated data, "Notifications are off".
- The data age warning and "Learn more" stay **(owner)**.
- An engine error shows as a short sentence ("The last scan failed"), and "Learn more" opens the Health tab at that part. The raw text is there.
- "Notifications are off" shows on the line only when nothing more serious does, and always in Settings, General. This **changes an approved detail** of stage 3, which shows the line in every state.

### 5.3 The whole list and the empty states

Mockup: `2-lists.html`.

- Stays: the groups by reason, the accent bar on the thing of the card, "Ignored" with "Show again".
- Goes away: the second line of each row, which repeats the name. Polish **(my call)**.
- Gets quieter: only the two attack headings are red, and "Critical flaw" is apricot. The other headings are plain. This **changes an owner decision** (2026-11-12: "a heading of the whole list has the color of its reason"). The reason is rule 3: with one color for each reason, color marks nothing.
- "Show again" is a neutral button. Polish.
- An empty tab gives its ways out as two rows ("High 2", "Ignored 1") and not as two text links. Polish.
- The all-clear view does not change.

### 5.4 The detail view of an app

Mockup: `3-detail.html`.

**The top, which stays in place** **(owner)**.

- The title, then the same line "reason · effort" as on the card, then the description of the app **(owner: the description stays in the top)**. Structural **(my call)**.
- Stays: the column of small glyphs **(owner, 2026-11-12)**, with one row for each statement. The row of the reason has its glyph and its sentence ("Attackers use a flaw here now. Update today."), with "Release notes" as a link at its end.
- Stays in full: every statement of doubt and of evidence. "Not checked in the last scan", the doubt of a host browser, and the evidence of "Reachable from the internet" each keep their row, their glyph and their whole sentence.
- Goes away: the reason words on the reason row, because the header line has them. The row of the effort with its clock, because the header line has the effort. This **narrows an owner decision** (2026-11-12: "The detail view keeps its column of small glyphs").
- Goes away: the severity square on the icon. The popover redesign already removed the square from the main view **(owner)**.
- Gets quieter: the path. An app in the Applications folder shows no path. A repo, a runtime and an app in another folder show it, because it tells copies apart. The tooltip of the icon always has it. Polish **(my call)**.
- Gets smaller: the open button is as wide as its words and 28 points high, as the owner asked for the card button. "Check again" sits next to it with its words. Polish.

**"How to fix"** **(owner: first)**.

- Goes away: the title of the action when it is the title of the header.
- Moves: "Flare never runs a command." goes to the line of "Copy prompt". It keeps its place under the fix **(owner)**.

**"What this fixes".**

- The count line becomes chips: the total, then only what is urgent (exploited, likely soon, critical, high). Polish **(my call)**.
- A flaw is two lines: its title, cut to one line, then severity, "Exploited" when it is, and its ID. The fixed version shows only when it is not the version of the title. The whole row opens the advisory. The exploited row has "Attack report" in its context menu. Structural **(my call)**. The ID and the link stay **(owner)**.
- The page of all flaws uses the same row. Nine flaws take less room than six take today.

### 5.5 The check result in the detail view

- Stays as designed **(owner)**. While a check runs, the button shows a spinner and "Checking…" in place.

### 5.6 The fix plan of a repo

Mockup: `4-repo-plan.html`.

- The content of the plan does not change. Every command, note and package is still there, and "Copy prompt" copies the whole plan **(owner)**.
- **A step is one row until it opens** **(my call)**. Structural. The row has the number, the engine's title and the count of packages. The first step that is not done is open. Opening a step closes the other.
- **A package is one line**: name, versions, and how it comes in ("via socket.io", "dev"). The manifest line is a small link ("line 14") in place of "Open the manifest" on a row of its own. Structural.
- **A note that matters stays open**: a note about a malicious package or about secrets. A note of the kind "if this did not work" and the override snippet open on a click. This is the last level. Structural **(builder: which notes are which; the plan data has `note_packages` and the step kinds)**.
- The header has the name, the line "reason · effort", and the path. The editor button is as wide as its words. Polish.
- "Dependabot" moves into the menu of the editor button. This **changes an approved detail** of the repo fix plan design (my call there).
- The closing line says "Then run your tests and commit …". The app replaces "and press Scan now" as the MCP layer replaces it (R657), because "Check again" is in the header **(builder)**.
- Optional, last: "Open in a window" for a plan with more than two steps or more than one folder. The window is 560 points wide and shows every step open. Source: HIG, Popovers ("Consider letting people detach a popover.").

### 5.7 The Docker images group

Mockup: `5-docker.html`.

- Stays: one group, the sections of mockup A and their order, the entries and their words **(owner)**.
- **One entry is open at a time** **(my call)**. Structural. A row has the title in full, a second line with the reason and the context, and the effort. A click opens the entry in place: its commands, its folder, its steps and its buttons. The view opens with the first entry open. This **changes an owner decision**: in mockup A, each entry gives its command at once.
- "Ignore" is in the open entry, next to "Details" and "Check again". It is not a button on a line of its own in every entry. Structural.
- Every reason word stays **(owner, 2026-11-12)**. It moves to the second line of the row. "Exploited" and "Critical" keep their color; the others are plain.
- The images that Flare cannot check are one row that opens their list. Polish.
- The card of the group follows the step cap of every card (R544): the first command, then one line that counts the rest. Its top line says "Docker images, 1 of 6". The bold line with four counts moves to the group view. Polish **(my call)**.
- The detail view of an entry gets the "Ignore" icon.

### 5.8 The Settings window

Mockup: `6-settings.html`.

For every pane: a standard grouped form (SwiftUI `Form` with `.formStyle(.grouped)`, `LabeledContent` for a label with a value). The window takes the height of the pane. Help text shows only when it adds a fact. Structural **(my call)**.

**General.**

- Two groups: "Notifications" (the switch, the summary time) and "Scanning" ("Scan when something changes", "Start Flare at login").
- The macOS state is a row of its own only when there is a problem, with a button that says where it goes ("Open System Settings…"). The decisions of 2026-11-12 stay **(owner)**.
- One line under the first group says what a notification is for.

**Code Folders.**

- The list, with a plus and a minus under it. "Scan Git worktrees" is the next group **(owner: it stays in this pane)**.
- With no folder, a standard empty view (`ContentUnavailableView`) with "Add Folder…".

**Agent Access.**

- One switch with its state under it.
- "Connect an agent": a picker with Claude Desktop, Claude Code, Cursor, and Codex with ChatGPT. The pane shows only the setup of the chosen one, and "Copy" copies only that. "Connect to Claude Desktop" stays **(owner)**.
- A fix that can go first: with access on, the pane says "Your agent gets no data while access is off." (`AgentTab.swift`, line 138). Polish.

**Health.**

- A verdict first: one light and one sentence, "Flare is working" or "Flare needs attention", with "Scan Now".
- Then three facts as label and value: the last scan, the age of the data, why the last scan ran.
- Then "Problems": one row for each kind that the output has (a part that failed, data that was not updated, errors), in plain words. A row opens to the raw lines of today.
- Then "Not checked": one row for each reason, with a sentence and a count. No reason code shows as text.
- "Copy the technical details" gives one text for a report.
- The tab stays the home of what Flare did not check **(owner, board D point 8)**.

**About.**

- Five tabs in place of six: "Sources" becomes a group of "About" **(my call)**. A row opens to the license, the credit line and the address of a source.
- The NVD sentence stays word for word and always in view **(owner)**.
- To check before the build: that a credit line behind a click still meets each license. If one does not, that source shows its line open.

### 5.9 Notifications and the daily summary

Mockup: `7-notifications.html`.

- The rules of when Flare notifies stay **(owner, R69)**.
- **Only an alert makes a sound** **(my call)**. Structural, in the app. Today every notification plays the default sound.
- **The daily summary and the weekly reminder lose their sound** **(my call)**. They become passive (the macOS level for news that a person reads when they have time) only if macOS 15 still shows a banner for a passive notification **(builder: check first)**. The summary is the one channel for everything that is not an alert, so it must stay in view. An alert and "Flare cannot see" stay active. Flare does not use "time sensitive", which breaks through Focus.
- While the popover is open, Flare shows a new result in the popover and sends no banner for it **(my call; first check what the app does today)**.
- No action buttons.
- Words, which the engine makes, so **the owner decides the words**:

  | Today | Proposed |
  |---|---|
  | Flare found 3 problems that need action today. | 3 problems need action now |
  | Weekly reminder: 12 problems are still open. / Open Flare to see what to do. | Weekly reminder: 12 problems are still open / The most urgent: Update macOS to 15.8.3. |
  | Flare has not finished a scan for 3 days. / Flare can miss new problems. Open Flare to see why. | No scan has finished for 3 days / Flare can miss new problems. The Health page says why. |
  | Flare has had no new security data for 3 days. | No new security data for 3 days |

  A click on "Flare cannot see" opens the Health tab, not the main view.

## 6. What needs the owner's yes

Three changes of an owner decision:

1. **The step control of the card moves to its top line** (section 5.2). It changes the row "Previous, 1 of 9, Next" of the popover redesign (2026-11-10).
2. **The Docker group opens one entry at a time** (section 5.7). It changes mockup A (2026-11-10), where each entry gives its command at once.
3. **Only the attack and the critical headings of the whole list have a color** (section 5.3). It changes the decision of 2026-11-12 that each heading has the color of its reason.

One decision that the proposal keeps and narrows:

4. **The column of small glyphs of the detail view loses the effort row and the reason words** (section 5.4). The owner kept the column on 2026-11-12. The rows of the statements stay.

Smaller points that touch something approved:

5. "Check again" shows its words after a copy, and "Copy prompt" folds to its icon for that card (section 5.2). Optional.
6. The system font replaces Inter, and the reason words of the rows have two colors and not six (sections 4.1 and 4.2). Both change the look of board D.
7. "Notifications are off" shows in the popover only when nothing more serious does (section 5.2).
8. "Dependabot" moves into the menu of the editor button (section 5.6).
9. The words of four notifications (section 5.9). This also closes item 19 of `docs/DECISIONS.md`, section 4, for the banner.
10. The button "Next thing" of the "Fixed" result becomes "Next" and is the main button of that card (sections 4.6 and 5.2). The owner approved the mockup of the results on 2026-11-16 with the words "Next thing".

Everything else is polish or a structural change in a part that the popover redesign left open (the detail view, the flaw list, the repo plan, Settings and the notifications were non-goals of that work).

## 7. Order to build

Two builds change the app files now. Start after they land. Each step is a working app.

| Step | What | Size | Needs |
|---|---|---|---|
| 0 | Fixes that need no design: the wrong line of the Agent Access tab, the three `faint` captions. | polish | nothing |
| 1 | The shared parts of section 4: text styles, color rules, the three button looks, the shared row, the switch tint, the words, the keys. | polish | yes to points 3 and 6 of section 6, or keep Inter and the reason colors |
| 2 | The popover: the header and the gear menu, the dim tab, the progress line, "Then", the one line at the bottom, the whole list, the empty tab. | polish, one structural | yes to point 7, or keep the line |
| 3 | The detail view of an app and the flaw row. The cap of the check box on the card. | structural | yes to point 4, or keep the effort row |
| 4 | The Docker group and its card. | structural | yes to point 2 |
| 5 | The fix plan of a repo, folded. | structural | point 8 is optional |
| 6 | Settings: the forms, then Agent Access, then Health, then About with the sources. | structural | the engine need below for Agent Access |
| 7 | Notifications: sound and levels in the app. The words in the engine. | structural | yes to point 9 for the words |
| 8 | The card: the step control at the top, and "Check again" with words after a copy. | structural | yes to points 1 and 5 |
| 9 | Optional: a plan in a window. | structural | the owner's wish |

Steps 1 to 3 give most of the calm for the least risk. Steps 4 and 5 remove the two longest views.

Engine needs:

- Agent Access: `flare-engine agent setup` gives one text for all agents. The picker needs the setup of each agent apart **(builder: for example a JSON form)**.
- Notifications: the four texts of section 5.9, if the owner agrees.

Nothing else needs the engine. The plan data, the Docker entries, the reasons and the health data are already in the output.

## 8. Verification

- The render tests draw each changed view, with the same worst cases as today: the long image tag, 40 things, 60 flaws, 85 packages, 24 lock folders, a long error, each check result, the Docker group with Docker off.
- New renders: a folded and an open step, a folded and an open Docker entry, each Settings pane as a form, the one line at the bottom with two problems, the card after a copy.
- A test for each key of section 4.4, and one that the detail view fades with "Reduce motion" on.
- A test that only an alert has a sound.
- A section in `docs/QA.md` for the owner's live check of each build step.
- `docs/design/ui/README.md`, `docs/DECISIONS.md` and `AGENTS.md` change in the same work where a line becomes false.

## 9. Open questions

1. Points 1 to 10 of section 6.
2. Health: is "Flare needs attention" the right verdict for data that is only a few days old, or should that be "Flare is working" with a yellow light, as the freshness light of today (R309)? **(my call: keep the three lights of today; the sentence follows the light.)**
3. The plan in a window (section 5.6): wanted, or is the folded plan enough?
