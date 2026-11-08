# Flare app UI design

This folder holds the UI design talk of 2026-11-05 for the Swift menu bar app (step 3 of `docs/DECISIONS.md`). The design is not final. The owner approved the direction and the details below "for now". The app is built in stages in `app/` (`docs/superpowers/specs/2026-11-05-app-stages-design.md`). Stages 1, 3 and 4 are built; stage 2 waits.

## What is here

| Path | What |
|---|---|
| `renders/*.png` | One picture per board. Open these first. |
| `renders/icon-design.png` | The owner's design of 2026-11-08 for the app icon (left) and the three menu bar icons (right: idle, attention, dim). `scripts/extract-icons.py` cuts the app icon out of it (ruling R422) and draws the menu bar glyph from points traced on it (ruling R425). |
| `renders/app-icon.png` | The app icon at 1024 pixels: a copy of the master `app/Resources/AppIcon-1024.png`, made by `scripts/make-app-icon.sh` with `app/Resources/AppIcon.icns`. |
| `renders/app-stage-1-*.png` | The views of the stage 1 app, drawn by `app/Tests/FlareKitTests/RenderTests.swift` from test data: the popover, the all-clear state (`all-clear`), the state with only Later things (`later-only`), the This week list (`list-this-week`), six detail views (`detail-not-sure`, `detail-not-checked`, `detail-reachable`, `detail-flaws` for an app with its open button and its flaws, `detail-browser` for a host browser like Arc), the header while a scan runs (`header-scanning`), the header with a warm time after a missed scan (`header-overdue`), the full list of the flaws of a thing (`flaw-list`), the fix plan of a repo (`repo-plan`, with every step kind and the override open) and of a monorepo with 24 lock folders, of which only the first is open (`repo-plan-folded`), a refresh step of 85 packages with its long command and snippet capped at four lines (`repo-plan-long`), the buttons of a repo with the editor menu, "Copy prompt", "Dependabot" and the manifest lines of its packages (`repo-buttons`), and the menu bar icons (`icon-idle`, `icon-attention`, `icon-no-result`), each at 8 times its size on white under a light appearance and on dark gray under a dark one. |
| `boards/*.dc.html` | The boards. They are written for the claude.ai design canvas. The canvas runtime (`support.js`) is not in the repo, so a browser does not show a board as it is. |
| `boards/canvas.json` | The canvas layout: where each board sits and its title. |
| `render.sh` | Renders one board to a PNG with headless Chrome: `docs/design/ui/render.sh docs/design/ui/boards/OptionD.dc.html /tmp/d.png`. It needs Google Chrome in `/Applications` and `python3`. |
| `briefs/` | The design briefs, as given to the design agents. They are dated records: they name the scratch folder of that session, and the agents changed some words later. Do not change them to match the boards. |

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

1. Flare counts things to do, not vulnerabilities. A thing is one update: one app, macOS, one Homebrew command, or one code repo. On the owner's Mac, 1,224 engine action groups become 79 things: 16 today, 24 this week, 40 later. Vulnerability counts appear only in the detail view.
2. Time words, not tiers: Today (needs action now), This week, Later. The main view never shows "notify", "top", "list", "hidden", "KEV" or "CVE".
3. Each thing shows one plain reason, the strongest one: "Used in real attacks", "Reachable from the internet", "Critical flaw", or "May be behind on security fixes" (not sure).
4. Each thing shows its effort: "Relaunch, 1 min", "Restart, about 20 min", "One command" or "Code change".
5. Two places to act: "Apps and tools" and "In your code". Code has one row per repo.
6. Progress: "1 of 4 done on this Mac". A thing that the next scan does not find is done.
7. The soft button next to the main button is "Tomorrow". It moves the thing to tomorrow. "Not relevant…" is only in the detail view.
8. The footer is one line. Inputs that Flare did not check and errors go to a Health page in Settings (built in stage 4 as a tab of the Settings window, R193). The footer shows a warning only when it changes the results.
9. Notifications (owner, ruling R69): Flare interrupts only for a proven threat: a flaw that attackers use (KEV, Apple's note, or Google's "exploit exists in the wild" note) with a fix, or a malicious package. The rest come in one daily summary at a time the user chooses.

The look: a dark ground (`#0f1115`), a lavender accent (`#c4b5fd`), warm red (`#f7867a`) for urgent, soft pastel reason labels, a pastel icon tile for each thing, and a filled square (certain) or a dashed square (not sure) so that severity reads without color.

## Words the owner chose

- The soft button is "Tomorrow" (owner). Not "Not today", "Skip" or "Postpone": "Tomorrow" says when the thing comes back. Never "Later", because "Later" is a section name.

## The urgent color

The urgent color is warm red `#f7867a` (owner, candidate D on board F). It marks "Used in real attacks", the filled severity square, the critical count and the immediate alert. It replaces peach `#f5b0a0`, because peach looked orange and was too similar to the apricot `#f0c6a0` of "Critical flaw". Its text has a contrast of 6.9:1 on the popover surface and 5.4:1 on its own tinted label.

## The app icon and the menu bar icon

The owner first chose candidate A, the arc flare: a thin trail that rises to a 4-point spark (owner). It replaced the flame. On 2026-11-08 the owner gave a new design for the app icon and the menu bar icon (`renders/icon-design.png`), which replaces the arc flare (owner).

The menu bar icon is the spark and the trail of the design (right side of the image). The glyph cut out of the render was a blur at 18 points, so the owner chose a drawn glyph (option 2, owner, 2026-11-08): a sharp 4-point spark with no glow, and a solid trail on the design's curve that fades toward its tail. `scripts/extract-icons.py` draws it from points traced on the design as two masks of 36 x 36 pixels (`app/Sources/FlareKit/Views/MenuGlyphData.swift`), drawn at 18 x 18 points (rulings R423 and R425). The image is 20 x 18 points in every state, so its width never changes. `app/Sources/FlareKit/Views/MenuIcon.swift` makes the three images:

- Idle (nothing to do today): the glyph, as a macOS template image, so macOS colors it for a light or a dark menu bar.
- Attention (something to do today): the same glyph with an orange dot (`#FCA51B`, radius 2 points) at the top right of the spark. The glyph leaves a gap of 0.8 points around the dot, so the dot never touches the spark (ruling R425). The image is not a template, because a template cannot carry the orange; it draws the glyph white for a dark appearance and black for a light one. The count is not drawn; VoiceOver reads it ("Flare, 4 things today"). This changes the approved stage 1 rule that the icon shows the count (ruling R423).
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

Stage 4 is built in the same plan: the Settings window, opened from the gear in the popover header, with the tabs General (the summary time, the notification state, start at login), Code folders, Agent access and Health. `app/Tests/FlareKitTests/SettingsRenderTests.swift` draws the tabs to the temporary folder; no stage 4 render is in `renders/`.
