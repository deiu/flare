# Claude-specific workflow for this repo

The working agreements (the sub-system index, landmines, verification) live
in `AGENTS.md`, which the root `CLAUDE.md` imports. Each sub-system folder has
its own `AGENTS.md`, which the `CLAUDE.md` beside it imports. The code
conventions live in `docs/conventions/`. This file adds only what is specific to Claude Code.

## Delegation

Write code through subagents, not inline in the main session. The main session
briefs, reviews, decides and commits. One-line fixes may stay inline.

- Brief each implementation agent with: the plan task (copy it in full), the
  spec sections it implements, the conventions whose subject the task touches
  (name the files), the rulings in `docs/superpowers/rulings.md` that apply,
  the verification commands from `AGENTS.md`, the root `AGENTS.md` itself
  (its landmines apply to every task), and the `AGENTS.md` of each folder that
  the task touches. Subagents do not read this file or any `AGENTS.md` unless
  the brief tells them to.
- The review pass of `AGENTS.md` ("Conventions") runs as a fresh
  `general-purpose` agent, briefed with the diff, the root `AGENTS.md`, the
  `AGENTS.md` of each folder that the diff touches and `docs/conventions/`,
  and nothing of your own conclusions.
- Never continue a subagent with a message. Each coding round, each fix
  round, each review and each re-check of a fix is a fresh agent with a
  brief that stands alone (owner, 2026-12-01).
- Run independent tasks in parallel only when they touch different packages.
- Claude's own memory keeps only facts about this Mac. A correction that
  should outlast the task goes through "Remember" in `AGENTS.md`, because no
  other harness reads Claude's memory.

## Running the docs gate

If `node scripts/check-agent-docs.mjs` fails with `MODULE_NOT_FOUND` in
`internal/preload` before the script runs, the harness exported a stale
`NODE_OPTIONS`. Run `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.
