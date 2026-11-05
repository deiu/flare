# Flare app UI design

This folder holds the UI design talk of 2026-11-05 for the Swift menu bar app (step 3 of `docs/DECISIONS.md`). The design is not final. The owner approved the direction and the details below "for now". The app work (step 4) has not started.

## What is here

| Path | What |
|---|---|
| `renders/*.png` | One picture per board. Open these first. |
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
| `boards/IconOptions.dc.html` | E: App icon | Candidate A (arc flare) is chosen. |
| `boards/RedOptions.dc.html` | F: Urgent red | Candidate D (warm red) is chosen. |

## The chosen direction: D, Focus

The owner said: "I like the style of A but the approach of B", and asked for less information, because A felt overwhelming. D is A's style with B's approach: one "Next up" card first, and the rest waits.

The model of D:

1. Flare counts things to do, not vulnerabilities. A thing is one update: one app, macOS, one Homebrew command, or one code repo. On the owner's Mac, 1,224 engine action groups become 79 things: 16 today, 24 this week, 40 later. Vulnerability counts appear only in the detail view.
2. Time words, not tiers: Today (Flare would notify), This week, Later. The main view never shows "notify", "top", "list", "hidden", "KEV" or "CVE".
3. Each thing shows one plain reason, the strongest one: "Used in real attacks", "Reachable from the internet", "Critical flaw", or "May be behind on security fixes" (not sure).
4. Each thing shows its effort: "Relaunch, 1 min", "Restart, about 20 min", "One command" or "Code change".
5. Two places to act: "On this Mac" and "In your code". Code has one row per repo.
6. Progress: "1 of 4 done on this Mac". A thing that the next scan does not find is done.
7. The soft button next to the main button is "Tomorrow". It moves the thing to tomorrow. "Not relevant…" is only in the detail view.
8. The footer is one line. Inputs that Flare did not check and errors go to a Health page in Settings. The footer shows a warning only when it changes the results.
9. Notifications (builder proposal): only a flaw used in real attacks on something reachable gives an immediate notification. The rest come in one daily summary at a time the user chooses. This changes an approved rule. The last section says how.

The look: a dark ground (`#0f1115`), a lavender accent (`#c4b5fd`), warm red (`#f7867a`) for urgent, soft pastel reason labels, a pastel icon tile for each thing, and a filled square (certain) or a dashed square (not sure) so that severity reads without color.

## Words the owner chose

- The soft button is "Tomorrow" (owner). Not "Not today", "Skip" or "Postpone": "Tomorrow" says when the thing comes back. Never "Later", because "Later" is a section name.

## The urgent color

The urgent color is warm red `#f7867a` (owner, candidate D on board F). It marks "Used in real attacks", the filled severity square, the critical count and the immediate alert. It replaces peach `#f5b0a0`, because peach looked orange and was too similar to the apricot `#f0c6a0` of "Critical flaw". Its text has a contrast of 6.9:1 on the popover surface and 5.4:1 on its own tinted label.

## The app icon

The owner chose candidate A, the arc flare: a thin trail that rises to a 4-point spark (owner). It replaces the flame. It is a macOS template image (one color, 16 px).

- Idle (nothing to do): the spark is hollow.
- Attention (something to do today): the spark is filled, and the count shows next to it.
- App icon: the same shape in the lavender accent on a dark rounded square.

## What the design needs from the engine (builder, not approved yet)

The engine does not give these yet. Each one needs a plan and the owner's approval:

- One action group per app or repo. Today Chrome is split into 6 action groups by fix version.
- An effort value for each thing.
- A plain reason sentence for each reason code.
- "Done since the last scan" data.
- A "Tomorrow" mark with an end date (a snooze).
- The daily summary. It changes an approved owner rule: "Notify for KEV or critical exposed tools", with one notification per app update (R59). Only a flaw used in real attacks on something reachable would notify at once. The rest would wait for the summary. The owner decides this.
