# Claude-specific workflow for this repo

The working agreements (the sub-system index, landmines, verification) live
in `AGENTS.md`, which the root `CLAUDE.md` imports. Each sub-system folder has
its own `AGENTS.md`, which the `CLAUDE.md` beside it imports. The code
conventions live in `docs/conventions/`. This file adds only what is specific to Claude Code.

## Delegation

A feature or a change of several files goes to a builder subagent (Opus,
medium effort; owner, 2026-12-02). The main
session briefs, reviews, decides and commits. Small work stays inline in the
main session: a fix of a few lines, a doc change, and the fixes that a review
asks for.

- **One builder, one reviewer.** A change is one builder agent, then one
  review agent, then the commit. The main session fixes the findings of the
  review itself and proves each fix with the tests. A second builder is only
  for a finding that needs new design or a large edit, and a second review
  only after such a round. No agent re-checks a small fix (owner, 2026-12-02;
  one fix had used five agents).
- **A new round is a new agent.** Never continue a subagent with a message
  (owner, 2026-12-01). A brief stands alone.
- **Brief short.** Give the task, how to know it is done, the files to start
  from, the conventions that the task touches (name the files), the root
  `AGENTS.md` and the `AGENTS.md` of each folder that the task touches, and
  the verification commands. Do not tell an agent to read every convention, a
  whole plan or the local `docs/superpowers/rulings.md`.
- **An agent ends with its report.** It leaves no script and no background
  process running, and it runs tests under a time limit. When an agent has
  sent nothing for 30 minutes, the main session checks it; it does not wait
  without end.
- **The review** is a fresh `general-purpose` agent, briefed with the diff,
  the root `AGENTS.md`, the `AGENTS.md` of each folder that the diff touches
  and the conventions that the diff touches, and nothing of your own
  conclusions.
- Run independent tasks in parallel only when they touch different packages.
- Claude's own memory keeps only facts about this Mac. A correction that
  should outlast the task goes through "Conventions" in `AGENTS.md`, because
  no other harness reads Claude's memory.

## Running the docs gate

If `node scripts/check-agent-docs.mjs` fails with `MODULE_NOT_FOUND` in
`internal/preload` before the script runs, the harness exported a stale
`NODE_OPTIONS`. Run `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.
