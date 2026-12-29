---
name: fix-with-flare
description: Fix known vulnerabilities on this Mac with Flare. Use when the user asks what is vulnerable, what to update, how urgent a flaw is, or how to fix findings that Flare found in apps, Homebrew, runtimes, lock files, or Docker.
---

Flare is installed as the app at `/Applications/Flare.app`. Its MCP tools are the only source for findings. Do not invent CVEs, versions, or fix commands.

## Before you start

1. Call `flare_status`. If agent access is off, tell the user to turn it on in Flare Settings, Agent Access, and stop.
2. If there is no finished scan, call `flare_scan` and wait.
3. Prefer the saved scan for reads. Call `flare_scan` again only to check that a fix worked, or when the user asks for a fresh scan.

## How to work

1. Call `flare_updates` (or `flare_actions`) for the ordered list. Time words: `today` is most urgent, then `this_week`, then `later`.
2. For one update, call `flare_update` with its `update_id`. For a repo, call `flare_repo_plan` when you need the full plan.
3. Call `flare_advisories` for flaws with no upgrade to run (unverified, or confirmed with no upgrade target yet). Filter by `area` or `update_id` when an update shows `advisory_count`.
4. For a finding's proof and fix detail, call `flare_finding` or `flare_findings` with its key.
5. Run only the commands or steps Flare gives. Do not invent a package name or a brew token.
6. After a fix you believe worked, call `flare_scan` and read `since_last_scan` to see what left.

## Rules

- Never claim a finding is safe because Flare could not check it. Use `flare_not_checked` when the user asks what was skipped.
- Do not put anything aside until tomorrow. Flare has no MCP tool for that.
- A repo plan's steps run in order. Honor `urgent_step` when it is set: run through that step, because a later step can need an earlier one.
- For npm or pnpm cooldown commands, run either the normal commands or `cooldown_commands`, not both.
- When you mark a finding irrelevant, call `flare_mark_irrelevant` with a short reason that fits this Mac. Call `flare_unmark` to undo.
