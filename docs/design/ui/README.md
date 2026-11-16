# Flare app UI design

This folder holds the UI design talk of 2026-11-05 for the Swift menu bar app (step 3 of `docs/DECISIONS.md`). The design is not final. The owner approved the direction and the details below "for now". The app is built in stages in `app/` (`docs/superpowers/specs/2026-11-05-app-stages-design.md`). Stages 1, 3 and 4 are built. Stage 2 is partly built: the popover redesign of 2026-11-10 (section "The popover redesign" below) has Ignore and the progress line, and the rest of stage 2 waits.

## What is here

| Path | What |
|---|---|
| `renders/*.png` | One picture per board. Open these first. |
| `renders/icon-design.png` | The owner's design of 2026-11-08 for the app icon (left) and the three menu bar icons (right: idle, attention, dim). `scripts/extract-icons.py` cuts the app icon out of it (ruling R422) and draws the menu bar glyph from points traced on it (ruling R425). |
| `renders/app-icon.png` | The app icon at 1024 pixels: a copy of the master `app/Resources/AppIcon-1024.png`, made by `scripts/make-app-icon.sh` with `app/Resources/AppIcon.icns`. |
| `renders/app-redesign-*.png` | The views of the popover redesign, drawn by `app/Tests/FlareKitTests/RenderTests.swift` from test data (generic names only): `app-redesign-urgent` (the Urgent tab with the card, "Then" and the progress line; this render has no "Ignore" button, because the render test has no controller, so do not read it as the whole card), `app-redesign-list` (the whole list of a tab with its groups, its accent bar and its ignored things), `app-redesign-empty` (an empty tab with the links) and `app-redesign-note` (the card with the note "macOS ignored" and "Undo"). |
| `renders/app-stage-1-*.png` | The record of stage 1: the views of the stage 1 app, from before the redesign (they show the old strip, the "How to fix" button and the severity squares; do not read them as the current look), drawn by `app/Tests/FlareKitTests/RenderTests.swift` from test data: the popover, the all-clear state (`all-clear`), the state with only Later things (`later-only`), the This week list (`list-this-week`), six detail views (`detail-not-sure`, `detail-not-checked`, `detail-reachable`, `detail-flaws` for an app with its open button and its flaws, `detail-browser` for a host browser like Arc), the header while a scan runs (`header-scanning`), the header with a warm time after a missed scan (`header-overdue`), the full list of the flaws of a thing (`flaw-list`), the fix plan of a repo (`repo-plan`, with every step kind and the override open) and of a monorepo with 24 lock folders, of which only the first is open (`repo-plan-folded`), a refresh step of 85 packages with its long command and snippet capped at four lines (`repo-plan-long`), the buttons of a repo with the editor menu, "Copy prompt", "Dependabot" and the manifest lines of its packages (`repo-buttons`), and the menu bar icons (`icon-idle`, `icon-attention`, `icon-no-result`), each at 8 times its size on white under a light appearance and on dark gray under a dark one. |
| `boards/*.dc.html` | The boards. They are written for the claude.ai design canvas. The canvas runtime (`support.js`) is not in the repo, so a browser does not show a board as it is. |
| `boards/canvas.json` | The canvas layout: where each board sits and its title. |
| `render.sh` | Renders one board to a PNG with headless Chrome: `docs/design/ui/render.sh docs/design/ui/boards/OptionD.dc.html /tmp/d.png`. It needs Google Chrome in `/Applications` and `python3`. |
| `briefs/` | The design briefs, as given to the design agents. They are dated records: they name the scratch folder of that session, and the agents changed some words later. Do not change them to match the boards. |
| `2026-11-16-ux-audit.md` | A UX audit of the whole app at commit `bae54eb`: what makes it cluttered, view by view, ranked, with the render and the source of each point. A report; it decides nothing. |
| `2026-11-16-redesign-proposal.md` | The redesign proposal that follows from the audit. Approved by the owner on 2026-11-16 and built (Tasks 0 to 12; the plan in a window, Task 13, waits for the owner); the owner's check is `docs/QA.md` section 4ah. Section 6 lists what needed the owner's yes, and the rulings are R690 to R706. |
| `mockups-2026-11-16/` | The mockups of the proposal as HTML pages (open `index.html` in a browser). Each page puts a render of the current app, from `mockups-2026-11-16/before/`, next to the proposed view at its real size. |

The boards:

| Board | Title | State |
|---|---|---|
| `boards/Main.dc.html` | A: Queue | Rejected. The owner kept its style. |
| `boards/OptionB.dc.html` | B: Next | Rejected. The owner kept its approach. |
| `boards/OptionC.dc.html` | C: Console | Rejected. |
| `boards/OptionD.dc.html` | D: Focus (A's style, B's approach) | The chosen direction. |
| `boards/IconOptions.dc.html` | E: App icon | Candidate A (arc flare) was chosen. The owner's design of 2026-11-08 (`renders/icon-design.png`) replaces it for the app icon and the menu bar icon. |
| `boards/RedOptions.dc.html` | F: Urgent red | Candidate D (warm red) is chosen. |

## The chosen direction: D, Focus

The owner said: "I like the style of A but the approach of B", and asked for less information, because A felt overwhelming. D is A's style with B's approach: one "Next up" card first, and the rest waits.

The model of D:

1. Flare counts things to do, not vulnerabilities. A thing is one update: one app, macOS, one Homebrew command, or one code repo. On the owner's Mac, 1,224 engine action groups become 79 things: 16 today, 24 this week, 40 later (the app now says Urgent, High and Low). Vulnerability counts appear only in the detail view.
2. The tabs Urgent, High and Low (owner, 2026-11-10; they replace the time words Today, This week and Later and the strip below the card). The engine keeps its time codes `today`, `this_week` and `later`: Urgent is `today`, High is `this_week`, Low is any other. The main view never shows "notify", "top", "list", "hidden", "KEV" or "CVE".
3. Each thing shows one plain reason, the strongest one: "Used in real attacks", "Reachable from the internet", "Critical flaw", or "May be behind on security fixes" (not sure).
4. Each thing shows its effort: "Relaunch, 1 min", "Restart, about 20 min", "One command" or "Code change".
5. One card for the most urgent thing of the tab, then "Then" with the next 3 things and a link to the whole list of the tab (it replaces the two places to act, "Apps and tools" and "In your code"). Code has one row per repo.
6. Progress: "N of M fixed" with a bar, on the Urgent tab only, and "· K ignored" when you ignored something today. A thing that the next scan does not find is done.
7. The main button of the card is "View finding" (it was "How to fix"), and the soft button next to it is "Ignore" (owner, 2026-11-10). Since 2026-11-16 (owner) the main button is "Details" with the tooltip "View finding", followed by the icon buttons "Ignore" (eye with a slash) and "Check again" (a circular arrow), which scans the area of the thing and shows its result on the card. "Tomorrow" and "Not relevant…" are not in the app any more; the engine keeps `flare-engine tomorrow`.
8. The footer is one line. Inputs that Flare did not check and errors go to a Health page in Settings (built in stage 4 as a tab of the Settings window, R193). The footer shows a warning only when it changes the results.
9. Notifications (owner, ruling R69): Flare interrupts only for a proven threat: a flaw that attackers use (KEV, Apple's note, or Google's "exploit exists in the wild" note) with a fix, or a malicious package. The rest come in one daily summary at a time the user chooses.

The look: a dark ground (`#0f1115`), a lavender accent (`#c4b5fd`), warm red (`#f7867a`) for urgent, reason words in two colors (warm red for "Used in real attacks" and "Malicious package", apricot for "Critical flaw", plain for every other reason; the six pastel labels and the font Inter of board D are gone since 2026-11-16, R690) and the system font in four styles, and the icon of each thing: an app shows its own icon, and macOS, Safari, Docker and an editor extension show the icon of that app (owner, 2026-11-10: the "No brand logos" rule of stage 1 is gone); a thing with no icon on the Mac keeps a glyph tile. Since 2026-11-16 (owner) Settings > General has "Appearance" with "System" (the default), "Light" and "Dark", and every color has a light form (R706); the dark values above are the dark form. The filled and the dashed square are gone: a sign with a glyph and words ("Used in real attacks", "Not sure") says why a thing is on the list, so severity reads without color.

## Words the owner chose

- The soft button is "Ignore" (owner, 2026-11-10, "Go with one button: Ignore"). It replaces "Tomorrow" and "Skip this version"; an ignore holds across versions, and "Show again" undoes it. "Tomorrow" (owner, 2026-11-05) leaves the app; the engine keeps its mark. The tabs are "Urgent", "High" and "Low", and the main button is "View finding".
- The rows of "Then" and of the whole list use short effort words ("1 min", "A few min", "20 min", "1 command"); the card keeps the full words (owner, 2026-11-10, "short words").

## The urgent color

The urgent color is warm red `#f7867a` (owner, candidate D on board F). It marks "Used in real attacks", the filled severity square, the critical count and the immediate alert. It replaces peach `#f5b0a0`, because peach looked orange and was too similar to the apricot `#f0c6a0` of "Critical flaw". Its text has a contrast of 6.9:1 on the popover surface and 5.4:1 on its own tinted label.

## The app icon and the menu bar icon

The owner first chose candidate A, the arc flare: a thin trail that rises to a 4-point spark (owner). It replaced the flame. On 2026-11-08 the owner gave a new design for the app icon and the menu bar icon (`renders/icon-design.png`), which replaces the arc flare (owner).

The menu bar icon is the spark and the trail of the design (right side of the image). The glyph cut out of the render was a blur at 18 points, so the owner chose a drawn glyph (option 2, owner, 2026-11-08): a sharp 4-point spark with no glow, and a solid trail on the design's curve that fades toward its tail. `scripts/extract-icons.py` draws it from points traced on the design as two masks of 36 x 36 pixels (`app/Sources/FlareKit/Views/MenuGlyphData.swift`), drawn at 18 x 18 points (rulings R423 and R425). The image is 20 x 18 points in every state, so its width never changes. `app/Sources/FlareKit/Views/MenuIcon.swift` makes the three images:

- Idle (no Urgent thing): the glyph, as a macOS template image, so macOS colors it for a light or a dark menu bar.
- Attention (an Urgent thing): the same glyph with an orange dot (`#FCA51B`, radius 2 points) at the top right of the spark. The glyph leaves a gap of 0.8 points around the dot, so the dot never touches the spark (ruling R425). The image is not a template, because a template cannot carry the orange; it draws the glyph white for a dark appearance and black for a light one. The count is not drawn; VoiceOver reads it ("Flare, 4 urgent things"; it was "4 things today" until the redesign, R551). This changes the approved stage 1 rule that the icon shows the count (ruling R423).
- No result (the first scan, or an app that needs an update): the dim glyph of the design, as a template image. Its mask is the idle mask at half the alpha, so it shows dim in both menu bars (rulings R424 and R425).

The app icon is the owner's design of 2026-11-08 (owner, `renders/icon-design.png`, left). It replaces the arc flare drawing of ruling R295. It is a dark rounded tile with an orange glowing 4-point spark at the top right and a smoky white trail that falls to the bottom left. The design is a render with glow and smoke, so the icon is cut out of the image and not drawn in code (ruling R422). `scripts/extract-icons.py` squeezes the tile to a square of 824 of 1024 pixels at 100 pixels from each side (the grid of Apple's macOS icon template, with room for a soft shadow) and writes the master `app/Resources/AppIcon-1024.png`. `scripts/make-app-icon.sh` scales the master to `app/Resources/AppIcon.icns` and copies it to `renders/app-icon.png`, and `scripts/build-app.sh` puts the icon in the bundle.

## What the design needed from the engine

The plan `docs/superpowers/plans/2026-11-05-things.md` built all of these in the engine. The owner approved their design (`docs/superpowers/specs/2026-11-05-things-design.md`) "for now".

- One thing per app or repo. Before, Chrome was split into 6 action groups by fix version.
- Each thing has an effort value.
- Each reason code has a plain sentence.
- The scan output lists the things done since the last daily summary.
- A "Tomorrow" mark puts one thing aside until a time (a snooze). The time is at most 48 hours ahead.

The alert rules and the daily summary are decided (owner, ruling R69). Their engine work is built (plan `docs/superpowers/plans/2026-11-05-alert-rules.md`). Their app work is built in stage 3 (plan `docs/superpowers/plans/2026-11-06-app-stages-3-4.md`): the banner of each scan that records, the daily summary at 9:00 (the person chooses the time in the General tab of the Settings window, R194), the app's own "Flare cannot see" alert, and the line "Notifications are off" in the popover. `app/Tests/FlareKitTests/TellRenderTests.swift` draws that line to the temporary folder; no stage 3 render is in `renders/`.

Stage 4 is built in the same plan (the tabs of the redesign of 2026-11-16 are in the section below): the Settings window, opened from the gear in the popover header, with the tabs General (the switch "Notifications" with the macOS state, the summary time, start at login), Code folders, Agent access and Health. `app/Tests/FlareKitTests/SettingsRenderTests.swift` draws the tabs to the temporary folder; no stage 4 render is in `renders/`.

## The UI redesign of 2026-11-16

The proposal `2026-11-16-redesign-proposal.md` (audit `2026-11-16-ux-audit.md`, mockups in `mockups-2026-11-16/`) was approved by the owner on 2026-11-16 and is built (the plan `docs/superpowers/plans/2026-11-16-ui-redesign.md`, Tasks 0 to 12; the rulings are R690 to R706; the owner's check is `docs/QA.md` section 4ah). The plan in a window (Task 13, R705) is not built and waits for the owner. What is true now, and was not in board D:

- The text is the system font in four styles; Inter is gone. Reason words have two colors, not six (R690).
- The card has the top line "Do this first · N of M" with the arrows (the row of steps under the buttons and the label that repeated the tab are gone), its buttons are "Details" (tooltip "View finding"), the icons "Ignore" and "Check again", and "Copy prompt" at the right; after a copy "Check again" shows its words (R704). The red box of the card lists 3 flaws and then "and N more, in Details" (R695).
- The header has no power button; the gear is a menu with "Settings…", "Scan Now" and "Quit Flare" (R692). The popover has one line at the bottom (R693). "Next thing" is "Next" (R691).
- The Docker group opens one entry at a time (R697). The fix plan of a repo is folded (R698). Settings has five tabs: General, Code Folders, Agent Access, Health and About, and each is a grouped form (R699 to R702). The data sources are in About.
- Only an alert plays a sound; the notification words changed (R703).

It changes these rules that the owner approved before: the row "Previous, N of M, Next" (2026-11-10), mockup A of the Docker group, the heading colors of the whole list (2026-11-12), the glyph column of the detail view (narrowed), the stage 3 line "Notifications are off" in every state, R132 (the power button), and the dark-only look (R706). `docs/DECISIONS.md` section 3 (2026-11-16, "UI redesign approved") lists each one.

## The popover redesign

The owner said on 2026-11-10 that the popover "feels very cluttered and difficult to use". The spec is `docs/superpowers/specs/2026-11-10-popover-redesign-design.md`, the plan `docs/superpowers/plans/2026-11-10-popover-redesign.md` and the rulings R534 to R552 in `docs/superpowers/rulings.md`. The renders are `renders/app-redesign-*.png`. It is built and waits for the owner's check (`docs/QA.md` section 4o).

It changes these rules that the owner approved before:

- Board D, point 2: "Time words, not tiers". The tabs are Urgent, High and Low.
- Board D, point 7: the soft button is "Ignore", on the card.
- "Words the owner chose": "Tomorrow" leaves the app.
- Board D: the This week and Later strip. The tabs replace it.
- Board D: the filled and the dashed square. The sign with words replaces them.
- Stage 1: "No brand logos". An app shows its own icon.
- "Skip this version": dropped; Ignore replaces it.
- Stage 2: "Tomorrow" and "Not relevant…" in the detail view. Stage 2 has Ignore on the card now.
