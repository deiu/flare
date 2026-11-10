# A calmer main view for the Flare popover

Date: 2026-11-10. State: approved by the owner on 2026-11-10 ("We will build the UI redesign in the main branch"), with the points of the review of 2026-11-10 ("Go with one button: Ignore") written in.

Each decision has a mark that tells who made it: **(owner)**, **(my call)** or **(builder)**.

## 1. Intent

The owner said that the popover "feels very cluttered and difficult to use". The owner wants three things from it **(owner)**:

1. See at once what is needed from them.
2. Know how to act on each level of urgency.
3. Get the irrelevant things out of the way.

The owner looked at three mockups and then at four working prototypes in the browser, and chose the design below, one change at a time. The prototypes were throwaway HTML in the session scratchpad; this document is the record.

What made the stage 1 popover cluttered (from the owner's screenshot of 2026-11-10, with 9 Today things, 11 This week and 9 Later):

- The same red "Used in real attacks" label was on almost every row, and the red severity square said it again.
- The Next up card and the rows below it showed the same 9 things in two ways (a "1 of 9" pager, and two cut sections with "4 more").
- The title repeated the effort word ("Rebuild golang:1.25 on a newer tag", then "Rebuild").
- 20 of 29 things sat behind the This week and Later strip at the bottom.
- There was no way to get a thing out of the way. "Tomorrow" and "Not relevant…" are stage 2, which is not built.

## 2. Goals, non-goals and anti-goals

### Goals

- One shape for the main view: tabs by urgency, one card, a short "Then" list, and a link to the whole list.
- One click to ignore a thing, with Undo.
- Each row shows only what is news: the icon, the name, a sign for why, and the effort.
- Real app icons, so a person knows an app before reading its name **(owner)**.

### Non-goals

- The detail view, the flaw list, the repo plan, the Settings window and the notifications do not change in this work **(my call)**. The detail view may get its own review later.
- No new security rule. The tabs use the engine's three levels as they are.
- "Copy" next to a command is already built (R151 and the Copy buttons of 2026-11-10). The commands in the card's steps keep their Copy button **(my call)**.

### Anti-goals

- An ignore must never hide a new flaw. It hides only the flaws that the thing has now **(owner)**.
- The main view must still never show vulnerability IDs, engine tier names (`notify`, `top`, `list`, `hidden`), "KEV" or "CVE" (stage design, anti-goals).
- The app reads icons only from this Mac. It downloads no icon and sends nothing (`docs/conventions/inventory-stays-on-the-mac.md`).
- The app never runs a fix command.

## 3. The main view

```
┌───────────────────────────────────────────┐
│ Flare   Checked 1 hour ago        ⟳   ⚙   │  header
│ ┌─────────┬───────────┬────────┐          │
│ │• Urgent 9│  High 11 │  Low 9 │          │  tabs
│ └─────────┴───────────┴────────┘          │
│ 0 of 9 fixed · 1 ignored  ▬▬▬▬▬▬▬▬▬▬       │  progress (Urgent only)
│ ┌───────────────────────────────────────┐ │
│ │ [icon] DO THIS FIRST                  │ │  card
│ │        Update macOS to 15.8.3         │ │
│ │        ⚡ Used in real attacks · 20 min│ │
│ │  1. Open System Settings › … Update   │ │
│ │  2. Install 15.8.3 and restart        │ │
│ │ [   View finding   ] [ Ignore ]       │ │
│ │ ‹ Previous       1 of 9        Next › │ │
│ └───────────────────────────────────────┘ │
│ Then                                      │
│ [icon] golang:1.25              ⚡ Rebuild │
│ [icon] seedling-file-scanner     ⚡ Rebuild │
│ [icon] node 26                ⚡ A few min │
│ 5 more after these ›                      │
└───────────────────────────────────────────┘
```

The popover keeps its width of 360 points and the colors of `app/Sources/FlareKit/Views/Theme.swift` **(my call)**.

### 3.1 Header

- "Flare", the time of the last scan ("Checked 1 hour ago"), and the scan, settings and quit buttons, as today. The header has no other change **(my call)**.
- The prototype showed "Scan now" as an icon only. The builder keeps the stage 1 "Scan now" button with words unless it does not fit next to the tabs; the header is not in the tab row, so it fits **(builder)**.

### 3.2 Tabs: Urgent, High and Low

- Three tabs replace the time words: **Urgent**, **High** and **Low** **(owner)**. Each tab shows its count.
- They map one to one to the engine's `when` values: `today` is Urgent, `this_week` is High, `later` is Low. The engine does not change for this **(my call)**.
- The Urgent tab has a small red dot when it has things.
- The tabs replace the This week and Later strip of board D **(owner, by choosing the tabs)**.
- The popover opens on the most urgent tab that has things. The person's tab choice holds while the app runs, until a new scan result adds a thing to a more urgent tab than the shown one; then that tab shows **(my call, as ruling R533 keeps a new more urgent thing in view)**.
- A tab with no things can still be chosen. It shows a calm block: "Nothing urgent left. Fixed, or ignored by you." with a link to the next tab that has things **(my call)**. With no thing in any tab, the popover shows the all-clear view of stage 1.
- When the person has ignored things, the empty block and the all-clear view also show one quiet line, "Ignored · N ›", which opens the list of the ignored things **(my call, from the builder check)**. So "Show again" can always be reached, also when no tab has things. The all-clear view then does not say "up to date": it says "Nothing to fix" **(my call)**.

### 3.3 Progress line

- Under the tabs, on the Urgent tab only: "N of M fixed", plus "· K ignored" when the person ignored a thing today, and a thin bar **(my call)**. The engine's `progress` counts only the Today things (`internal/things/progress.go`), so the High and Low tabs show no progress line.
- M is the Urgent things left plus those done since the day began. The ignored count is not part of M **(builder)**.

### 3.4 The card

- The card shows one thing of the chosen tab: its icon, a small label, its title, its reason with its sign, its effort and its fix steps.
- The label is "Do this first" for the first thing of the Urgent tab; otherwise the tab's name **(my call)**.
- The reason line is the sign, the reason words in the reason color, then "· " and the effort, on one line that wraps as text **(my call)**.
- The steps are the steps and the command of the thing's main action, in a quiet block. A long plan (a repo) shows at most 4 lines and ends with "…"; the whole plan is in the detail view **(builder: the exact cap)**.
- Two buttons: **View finding** (main, accent color) opens the detail view of the thing, as "How to fix" does today **(owner)**. **Ignore** (soft) ignores the thing (section 4) **(owner)**.
- Under the buttons: "‹ Previous", "1 of 9" and "Next ›", which step through the things of the tab **(owner)**. The rules of ruling R533 stay: the steps do not wrap, and a new result keeps the shown thing only when the person stepped away from the first thing. Each tab has its own position **(my call)**.

### 3.5 "Then"

- Under the card: the heading "Then" and the 3 things that come after the card in the tab **(owner)**. A click on one moves the card to it.
- A row is: the icon, the name, the sign of its reason (section 5), and the effort. No reason label and no severity square **(owner)**.
- Under the rows: "N more after these ›", in the accent color. It is the link that opens the whole list of the tab **(owner)**. There is no separate "Show all" link **(owner)**.
- When the card shows one of the last 3 things, the link says "See the whole list ›" **(my call)**, so the whole list (and the ignored things) can always be reached.

### 3.6 The whole list

- It opens in the popover, with a back button and the tab's name and count in the header, as the lists of stage 1 do.
- It groups the things of the tab by reason, with the sign and the reason words as the group title, and the count. Each row has the icon, the name, the action title, the effort and a chevron. A click on a row opens the card on that thing **(my call, from option A of the first mockup)**.
- The thing on the card is marked with a thin accent bar.
- At the end: "Ignored", with each ignored thing of that tab and "Show again" (section 4) **(my call)**.

### 3.7 What leaves the main view

- The sections "Apps and tools" and "In your code". The icons and the signs show the place **(my call, from the owner's choice of the card layout)**.
- "Tomorrow" never reaches the app **(owner: "I, as the user, would typically want to ignore a finding, not postpone it")**. Stage 1 has no Tomorrow button, so nothing is removed. The engine's `tomorrow` command stays as it is.

## 4. Ignore

### 4.1 What the person sees

- One click on **Ignore** hides the thing at once **(owner: "Just ignore")**. There is no reason choice.
- A short note shows at the bottom of the popover for about 5 seconds: "<name> ignored" with **Undo** **(my call)**. Undo shows the thing again.
- The card moves to the next thing in the tab.
- The ignored thing is listed under "Ignored" at the end of the whole list, with **Show again** **(my call)**.

### 4.2 What it does

- Ignore hides only the flaws that the thing has now **(owner)**. A new flaw in the same thing has no mark, so the thing comes back. A marked flaw that becomes more urgent also comes back, as every mark does today (`cmd/flare-engine/mark.go`).
- The ignore holds when the version changes **(owner, 2026-11-10: "stay ignored")**. Today a mark is on one finding key, and the key holds the installed version (`internal/finding/key.go`), so an app that updates itself and still has the flaw would come back. The thing mark is therefore on the thing and the flaw ID, with no version: for each flaw ID of the thing at the time of the ignore **(my call, from the owner's choice)**. A later scan hides a finding of that thing whose flaw ID is in the mark, whatever its version **(builder: the storage and how it sits next to the key marks)**.
- The app gives the reason itself: "Ignored in the Flare app on <date>" **(my call)**. The engine needs a reason for each mark; the person never types one.
- Show again and Undo remove those marks.
- An ignore follows its thing to a new thing ID by the rule of the "Tomorrow" marks (R474): when each finding of the new thing was in the old one. So a repo thing whose ID changes (R458) stays ignored **(my call)**.
- Ignore replaces "Skip this version", which the owner approved earlier on 2026-11-10 and then dropped ("Go with one button: Ignore") **(owner)**.
- When the Docker images group is built (`docs/superpowers/specs/2026-11-10-docker-group-design.md`), Ignore acts on one entry of the group, never on the whole group **(my call)**.

### 4.3 What the person sees before the next scan

A mark takes effect only in the next scan, and `flare-engine last` prints the saved scan exactly as the scan saved it. So the app hides an ignored thing itself until a scan applies the mark **(my call, from the builder check)**:

- On Ignore, the app adds the thing ID to a small local list of pending ignores, hides the thing at once, and calls the engine to write the marks.
- The list is kept on disk (the app's own settings), so a relaunch that shows the saved scan still hides the thing.
- The next scan that applies the marks makes the entry useless; the app drops an entry when a scan result no longer lists the thing as active, or lists it as ignored.
- When the engine is locked by a running scan, the app keeps the entry and writes the marks after that scan ends, then starts no extra scan; the next regular scan applies them **(builder: the retry)**.
- Undo before the marks are written only drops the entry. Undo after removes the marks.

### 4.4 Engine work

Today `mark` takes one finding key and asks for a typed `yes` in a terminal. This work adds:

- A way for the app to mark and unmark a whole thing: for example `flare-engine mark --app --thing <id>` and `flare-engine mark --app --thing <id> --remove` **(builder: the exact flags)**. It reads the finding keys of the thing from the last saved scan, as `tomorrow --thing` reads the thing.
- `--app` skips the prompt only under the same check as `agent enable --app` and `folders set --app`: the parent process is the signed Flare binary next to the engine (ruling R189). Else it exits 5. An agent or a script cannot use it **(my call)**. The MCP tool `flare_mark_irrelevant` does not change.
- The scan output lists the ignored things, so the app can show "Ignored" and "Show again": for each, at least its thing ID, name, kind, location, its `when` and the time of the ignore **(builder: the shape)**.
- An ignored thing is a thing whose findings are all marked. A thing that came back with a new flaw is active and shows in its tab with only its new flaws; it is not in "Ignored", and its old marks stay **(my call)**.
- Marks that the owner's agent made show under "Ignored" too, with the words "by your agent". "Show again" on such an entry removes the agent's marks; today `Unmark` removes only the owner's, so the engine gets this for `--app` only **(my call; it changes engine design 12.5, which the owner checks)**.
- A mark that would replace a review gives the error that `mark` gives today (`ErrWouldReplaceReview`); the app shows it as a short note and hides nothing **(builder)**.

## 5. Icons and signs

### 5.1 Icons

The severity square next to the icon goes away **(owner)**. The tab says how bad, and the sign says why. The icon is chosen by the thing's kind **(owner, from option C, and the terminal glyph choice)**:

| Kind | Icon |
|---|---|
| `app` | The app's own icon, read with `NSWorkspace` from its path on this Mac. |
| `macos` | The icon of System Settings. |
| `safari` | Safari's own icon. |
| `image` | Docker Desktop's icon when Docker Desktop is installed; else the box glyph. |
| `extension` | The icon of its host app (VS Code, Cursor, Chrome, Firefox) when the app can tell the host and the host is installed; else the puzzle glyph **(builder: how to tell the host)**. |
| `homebrew`, `runtime` | The terminal glyph. The cup glyph goes away **(owner)**. |
| `repo` | The folder glyph. |

- When the app cannot read an icon (no path, a missing app), it uses the glyph of stage 1 for that kind **(my call)**.
- This changes the stage 1 rule "No brand logos". The app draws no logo; macOS gives the icon of an app that is on this Mac **(owner, by choosing option C)**.
- The render tests must not depend on the apps of the Mac that runs them. The icon source is passed in, and the tests give a fixed one **(builder)**.

### 5.2 Signs

A sign is a small glyph in the reason color. It shows why a thing is in its tab **(owner, from option D)**:

| Reason code | Sign | Words in a "Then" row |
|---|---|---|
| `exploited` | bolt | none: the bolt is alone, because it is the common case |
| `malicious` | bolt | "Malicious" |
| `reachable` | globe | "Internet" |
| `critical` | "!" | "Critical" |
| `out_of_support` | clock | "No support" |
| `security_fix` | shield | "Fix" |
| a thing with `not_sure` | "?" | "Not sure" (it takes the place of the reason sign) |

- The words are my call, except "Not sure" and the bolt alone **(owner)**. The glyphs for `out_of_support` and `security_fix` are the builder's choice from SF Symbols **(builder)**.
- Signs are shapes, so a reason still reads without color, as board D asked of the square.

## 6. Words that change

- The "Then" rows and the whole list show short effort words; the card keeps the full words of board D **(owner, 2026-11-10: "short words")**. The app holds the short words, keyed by the effort code, so the engine does not change **(my call)**:

  | Effort code | Full words (card) | Short words (rows) |
  |---|---|---|
  | `relaunch` | Relaunch, 1 min | 1 min |
  | `update` | Update, a few min | A few min |
  | `restart` | Restart, about 20 min | 20 min |
  | `one_command` | One command | 1 command |
  | `code_change` | Code change | Code change |
  | `rebuild` | Rebuild | Rebuild |
  | `no_fix` | No fix yet | No fix yet |
  | `app_store` | Update in the App Store | App Store |
  | `download` | Download the new version | Download |
  | `check_update` | Check for an update | Check |
  | `check_advisory` | Check the advisory | Advisory |

  The codes are those of `internal/things/things.go`. A code that is not in the table shows its full words **(my call)**.

- "How to fix" becomes "View finding" **(owner)**.
- "Today", "This week" and "Later" become "Urgent", "High" and "Low" in the app **(owner)**.
- The VoiceOver label of the menu bar icon becomes "Flare, 4 urgent things" ("Flare, 1 urgent thing") **(my call)**.
- The engine's own texts (the banner, the daily summary, the MCP tools) keep their words in this work **(my call)**. The builder lists each place where an engine text says "today", "this week" or "later" in a way that now reads wrong, for the owner to decide later.

## 7. Approved rules that change

These were approved by the owner before. The owner chose the changes in this conversation, but each one goes to the owner by name:

- Board D, point 2: "Time words, not tiers". The tabs are Urgent, High and Low.
- Board D, point 7: the soft button is "Tomorrow", and "Not relevant…" is only in the detail view. The soft button is now "Ignore", on the card.
- `docs/design/ui/README.md`, "Words the owner chose": "Tomorrow", not "Skip". Tomorrow leaves the app.
- Board D: the This week and Later strip. The tabs replace it.
- Board D: "a filled square (certain) or a dashed square (not sure)". The square goes; "Not sure" is a sign with words.
- Stage design, icon tiles: "No brand logos". Apps show their own icon.
- "Skip this version" (approved 2026-11-10): dropped; Ignore replaces it, and an ignore holds across versions.
- Stage design, stage 2: "Tomorrow" and "Not relevant…" in the detail view. Stage 2 now has Ignore on the card. "Copy" and the rest of stage 2 still wait.

## 8. Left to the builder

- The exact layout values (paddings, font sizes), within board D's style and `Theme.swift`.
- The flags and the output shape of the engine work (section 4.4), with tests.
- The step cap of the card (section 3.4).
- How to tell the host app of an extension (section 5.1).
- The glyphs of the two rarer signs (section 5.2).
- Each question that this document does not answer becomes a ruling in `docs/superpowers/rulings.md`.

## 9. Verification

- Go, Swift and Docs pass (`make check`).
- Render tests draw: the Urgent tab with the card and "Then", the card on a middle thing, the whole list with an ignored thing, an empty Urgent tab with things in High, the note with Undo, and a row for each sign. The renders go to the temporary folder, as the other render tests.
- Engine tests: the thing mark hides every flaw of the thing, still hides them after a version change, does not hide a new flaw, `--app` refuses a parent that is not the Flare app, and the output lists the ignored thing.
- `docs/QA.md` gets a section for the owner's live check: ignore and undo on the real app, an icon for each kind, the tabs, and a new scan that brings an ignored thing back.
- `docs/design/ui/README.md`, `docs/DECISIONS.md` and `AGENTS.md` change in the same work where this document makes a line false.
