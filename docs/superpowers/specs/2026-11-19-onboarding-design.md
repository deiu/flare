# Onboarding: the welcome window at the first launch

Date: 2026-11-19. State: approved by the owner on 2026-11-19 ("approved"). A builder check read it on 2026-11-19, and its points are written in.

Each decision has a mark that tells who made it: **(owner)**, **(my call)** or **(builder)**.

## 1. Intent

Flare is public since the first release (flarescan.dev, 2026-11-18). A new person downloads it, opens it, and today sees almost nothing: no window opens, the menu bar icon shows, and macOS asks for notification permission with no reason given. The code folder list is empty, so Flare checks no code. The popover does not say so, and when the Mac part is clean it says "Your Mac and code are up to date as far as Flare can see.", which is false for code. "Start Flare at login" is off, so Flare stops at the next restart and says nothing.

The owner wants a good first impression for new users after the public release **(owner)**. In the first minute, a new person must learn three things: what Flare checks, that the list of what they have stays on their Mac, and that the first result is real **(my call, agreed by the owner)**.

## 2. Goals, non-goals and anti-goals

### Goals

- A welcome window at the first launch, with five pages: Welcome, Your code, Notifications, Login, Done **(owner)**.
- The code page suggests the code folders that it finds in the home folder by name **(owner)**.
- The notification page says why Flare notifies before macOS asks **(owner)**.
- "Start Flare at login" is on by default on the login page **(owner)**.
- When no code folder is chosen, the popover says that Flare did not check code, and offers to add folders. It never says "Your Mac and code are up to date" then **(owner)**.

### Non-goals

- No agent access in the welcome **(owner)**. It stays in Settings.
- No tour of the popover or of its tabs **(my call)**. The Done page points to the menu bar icon and opens the popover; the popover explains itself.
- No Full Disk Access step for the Chrome data folder **(my call)**. A request for Full Disk Access at the first launch is a large request from an unknown app. The existing Chrome note of the popover (R712) and the Health tab stay as they are.
- No button that moves the app to the Applications folder **(my call)**. The login page says what to do (section 6.4).
- No "Show the welcome again" item **(my call)**. The owner's live check removes the defaults key (section 11).

### Anti-goals

- The welcome must never hold up the first scan of the Mac **(owner)**. The scan starts at launch, as today.
- Every page can be skipped, and the whole welcome takes less than a minute **(owner)**.
- The welcome must not show to a person who already uses Flare, for example the owner after an update **(owner)**.
- The words must not promise more privacy than the code gives. The engine downloads the shards that the Mac needs, so the choice of shards follows what is on the Mac (`docs/conventions/inventory-stays-on-the-mac.md`). The words say that the list never leaves the Mac. They do not say that Flare sends nothing **(my call)**.
- A choice that the person did not see is never applied. If the person closes the window on page 2, the login item is not turned on **(my call)**.

## 3. Approaches

- **A. A welcome window** (the owner's choice). A new small window opens in the center of the screen at the first launch, with the five pages. The person sees something at once; with no window, many people think that a menu bar app did not start. The window has room for the privacy line and the folder list, and the macOS folder picker and notification dialog work normally from a real window. Cost: one new SwiftUI `Window` scene and a defaults key.
- **B. Cards inside the popover.** Not chosen. The app cannot open the popover by a public call (`MenuBarExtra` has none; `openPopover` in `app/Sources/Flare/FlareApp.swift` clicks the status item button, R183), so at launch the person sees nothing until they find the icon. The folder picker takes the focus, so the popover closes in the middle of the code page.
- **C. A "Get started" tab of the Settings window.** Not chosen. It reuses the `Form` parts, but it looks like settings and shows every other tab at the same time, so the first impression is "configuration".

## 4. When the welcome shows

The app keeps two keys in its defaults: `welcomeStarted`, written when the window opens, and `welcomeShown`, written when the window closes by any way ("Open Flare" on the Done page, or the close button on any page) **(my call)**. The first scan makes the engine database in its first seconds, so the database alone cannot tell a person who quit during the welcome from a person who used an older build. The decision at launch:

| `welcomeShown` | `welcomeStarted` | Engine database | Result |
|---|---|---|---|
| set | any | any | No welcome. |
| not set | set | any | The welcome shows again: the person quit during it. |
| not set | not set | none | The welcome shows: a new person. |
| not set | not set | exists | No welcome: a person who used an older build. The app writes `welcomeShown`. |

All checks are synchronous, so the app knows before the scene shows.

Notification permission **(my call)**:

- At a launch that shows the welcome, the app does not call `Teller.start()`, so macOS does not ask at launch. The Notifications page asks (section 6.3).
- After the welcome, a launch reads the permission but never asks. A person who chose "Not now", or closed the window before page 3, gets no cold dialog at a later launch. The popover's "Notifications are off" line and its button ask when the person wants (stage 3, Task 10).
- A person who used an older build was already asked, so nothing changes for them.
- This changes when macOS asks, for a new person only. The rule of R669 (no dialog while the switch is off) stays.

## 5. The window

- About 480 x 420 points, centered, not resizable, title "Welcome to Flare" **(my call)**. The exact size is **(builder)**.
- One page at a time. Small dots at the bottom show the page. The main button ("Continue", "Open Flare") is at the bottom right with the main look of `FlareButtonStyle`. "Skip" or "Not now" is next to it with the plain look **(my call)**. Return presses the main button.
- The colors come from `Views/Theme`, so the window follows the appearance setting and has a dark and a light form (R706) **(my call)**.
- Flare has no Dock icon (`LSUIElement`), so the app activates itself when the window opens, or the window opens behind other windows **(my call)**. How the scene opens at launch (for example `defaultLaunchBehavior` of macOS 15, or `openWindow`) is **(builder)**.
- The window and the Settings window use the same models: `FoldersModel`, `Teller` and `LoginModel`. The welcome has no second copy of a setting **(my call)**.

## 6. The five pages

The words below are drafts in plain English. The builder may change them, and the owner reads the render of each page.

### 6.1 Welcome

- The app icon, the title "Welcome to Flare", and three lines:
  - "Flare finds known vulnerabilities in the apps, tools, code dependencies and Docker images on this Mac, and tells you what to fix first."
  - "The list of what you have never leaves this Mac. Flare downloads the vulnerability data and does the checks here."
  - "Flare is checking your Mac now."
- The Mac scan already runs (section 4). The page does not show its progress.
- Button: "Continue".

### 6.2 Your code

- Title "Which folders hold your code?" and the line "Flare reads the lock files and Dockerfiles in these folders. It changes nothing."
- The suggestions: each folder directly in the home folder whose name is one of `Developer`, `dev`, `Dev`, `code`, `Code`, `src`, `projects`, `Projects`, `repos`, `git`, `GitHub`, `workspace`, and that is a real folder, not a link **(my call)**. The exact name list is **(builder)**.
- Each suggestion is a row with a checkbox, the path with `~`, and the number of Git repos in it, counted at depth 1 and 2 (the owner's own layout is `~/dev/<owner>/<repo>`), with a limit on the count and on the time **(my call)**. A row with at least one repo is selected; a row with none shows unselected **(my call)**.
- The page never lists `~/Documents`, `~/Desktop` or `~/Downloads`, because a read there makes macOS show its privacy dialog **(my call)**.
- "Choose a folder…" opens the folder picker at the home folder. The chosen folder becomes a selected row. When it is under `~/Documents`, `~/Desktop` or `~/Downloads`, the row gets the line "macOS asks whether Flare may read this folder. Choose Allow, or Flare cannot check this code." **(my call)**
- With no suggestion, the page shows only "Choose a folder…".
- Buttons: "Continue" (applies the selected rows), "Skip" (applies nothing). With no selected row, "Continue" does the same as "Skip".
- The folders go to the engine as in the Folders tab: `folders set --app`, then a scan with the reason `folders`. Section 7 says what happens while the first scan holds the engine lock.
- Builder ruling R191 makes the macOS open panel the only confirmation for an added folder. The welcome adds a second one: "Continue" on this page confirms its selected rows, because a person drives the window and sees each row with its path **(my call)**. An agent that starts Flare cannot press "Continue", and the welcome shows only on a Mac with no engine database or after a welcome that did not end. This needs a new ruling that changes R191, a builder ruling, and a new entry point of `FoldersModel` that adds folders without the panel.

### 6.3 Notifications

- Title "Flare tells you when something needs action". The lines say that Flare notifies at once only for a problem that needs action now, and gives one summary a day at the summary time (9:00 by default, `SummaryTime.standard`). The builder checks the words against the alert rule R69 and the tier `notify` **(builder)**.
- Buttons: "Turn On Notifications" (the switch stays on, then macOS shows its dialog, through `Teller.start()`), and "Not now" (no dialog; the switch stays on, and the popover shows "Notifications are off" with its button, as today).
- When macOS already answered (for example after a new install of Flare), the page does not show **(my call)**.
- After the welcome, no launch asks (section 4).

### 6.4 Login

- Title "Start Flare when you log in?" and the line "Flare checks in the background. If it does not run, it cannot tell you about a new problem."
- The switch "Start Flare at login", on by default **(owner)**. "Continue" applies the switch through `LoginModel.set`; macOS can then show its own "Login item added" banner.
- When the app is not in an Applications folder (for example it runs from the disk image), the switch is off and disabled, and the line says "Move Flare to the Applications folder and open it again. Flare can start at login only from there." **(my call)** `LoginModel` already knows this (`inApplications`).

### 6.5 Done

- Title "Flare is in the menu bar" and a picture or a pointer that shows the top right of the screen **(builder)**.
- The state of the first scan, from the presenter: "Flare is still checking your Mac." while it runs; then the count of things and how many are urgent, or "Nothing urgent on this Mac." When folders were chosen and their scan has not finished, the line adds "Your code is checked next." **(my call)**
- Button: "Open Flare". It closes the window and opens the popover with `openPopover`.

## 7. The first scan and the engine lock

The first scan holds the engine lock, and `folders set --app` needs it, so a folder change on page 2 meets the lock on most Macs. The person must never see "A scan is running. Try again in a minute." in the welcome **(my call)**:

- "Continue" on page 2 never waits. The app keeps the selected folders and sends them at once.
- On `locked`, the app sends them again after the running scan ends, then asks for a scan with the reason `folders`. How it waits (for example the scheduler's `afterResult`) is **(builder)**.
- Any other failure (a refusal of R189 in an ad hoc build, a failed command) shows in the Folders tab as today, and the Done page says "Flare could not save your code folders. Open Settings to add them." with a button that opens the Folders tab **(my call)**.

## 8. The popover with no code folder

- When the engine stores no code folder, the all clear block says "Nothing to do on your Mac" and "Flare checks no code yet." in place of "Your Mac and code are up to date as far as Flare can see." **(my call)**
- While no code folder is chosen, the main view ends with one quiet row, below the lists and above the bottom line: "Flare checks no code yet." with "Add folders…", which opens the Folders tab of the Settings window **(owner)**. The row shows in every tab of the main view, also with the all clear block, so it never hides behind a bottom line message. The bottom line and the order of R693 do not change **(owner)**. The look of the row (the height and style of a `ThingRow`, or lighter) is **(builder)**, and it must not look like a thing to fix.
- The app knows the folder list from `flare-engine settings`, which `FoldersModel` reads; the app reads it at launch and after each folder change **(my call)**. The exact source is **(builder)**.

## 9. Constraints

- macOS 15 or later (`release/config.json`, `app/Package.swift`).
- No new network request. The folder suggestions read folder names in the home folder only, and nothing inside a file (`docs/conventions/inventory-stays-on-the-mac.md`).
- `folders set --app` works only from the signed Flare app (R189). An ad hoc build shows the refusal, as the Folders tab does.
- Every change of a setting goes through the existing models, so the Settings window shows it at once.
- The words follow `docs/conventions/docs-in-simple-english.md` style: short sentences, no em dashes.

## 10. What is left to the builder

- The exact size and layout of the window, the pointer of the Done page, and the drawing of the dots.
- How the scene opens at launch and comes to the front.
- The final name list of the folder suggestions and the limits of the repo count.
- The final words of the Notifications page, checked against R69.
- Where the popover reads the folder list (section 8).
- Whether `openPopover` finds the icon when macOS hides it (a full menu bar, or the notch of a MacBook). If not, the Done page says where to look and how to show it.

## 11. Verification

- Unit tests: the decision of section 4 (no key and no database; no key and a database; the key), the folder suggestions with a fake home folder (names, links left out, the repo count at depth 2, the three protected folders never read), the retry after `locked` (section 7), the login page outside Applications, the words of the Done page for each scan state, and the popover words and the quiet row with no folder (section 8).
- `RenderTests` draw each page, light and dark, and the all clear block and the quiet row with no folder.
- A new section in `docs/QA.md` with the owner's live check, in a new macOS user account, so the first launch is real: the window shows, the scan runs during it, the suggestions are right, a folder under `~/Documents` gives the macOS dialog, the folders survive the lock, the notification dialog comes on page 3 and not at launch, the login item is on, "Open Flare" opens the popover. Then on the owner's own account: an update shows no welcome.
- `make check` passes.
