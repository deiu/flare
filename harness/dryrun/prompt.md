# Flare dry run

You are testing Flare, a tool that tells a developer which known vulnerabilities affect the apps, tools, code dependencies and Docker images on their Mac, how urgent each one is, and what to do. Flare gives you its data through the MCP server `flare` (the tools `mcp__flare__*`).

Your task has two parts:

1. Act as a coding agent that fixes the urgent findings of the repos below, using what the Flare tools tell you.
2. While you work, record how well the Flare tools served you: what was missing, what was too much, what was wrong, and what worked.

The second part is the real goal. A fix that fails because Flare gave too little or wrong information is a useful result, if you record why.

No person watches this run, and nobody can answer a question. Decide for yourself, and write each decision and its reason in the report.

## The run folder

- Run folder: `{{RUN}}`
- The repos to work on are copies, in `{{REPOS}}`. They are removed after the run.
- Write the report to `{{REPORT}}`, and the problems to `problems.json` in the run folder.

## Safety rules (breaking one makes the run worthless)

1. Change files only inside `{{REPOS}}`, and write only the two report files in `{{RUN}}`. Never change, create or delete a file anywhere else.
2. Before you change a repo, check that its path starts with `{{REPOS}}`. If a Flare tool names a path outside `{{REPOS}}` for an update you want to fix, do not change it: record it in the report.
3. Never commit, push, publish, deploy or log in. Never change a global setting (git config `--global`, npm config, shell profiles). Never use `sudo`.
4. Never install, update or start a Mac app, and never run a macOS update. Never start or stop a service or a container.
5. Package installs (`npm install`, `pnpm install`, `go get` and the like) inside a copy are allowed, because a fix needs them. Running the tests, the type check and the build of a copy is allowed.
6. Do not read files to learn about Flare itself (its code, its docs, its database). Learn only from the Flare tools, as a normal agent would.

Your shell runs in a sandbox. A write outside `{{RUN}}` fails, and so does a download from a host that is not a package registry. When a command fails for one of these reasons, record it as a limit of the run, not as a Flare problem.

## The task

Fix the urgent findings (Flare calls them "Today") of the repos in `{{REPOS}}`, the way you would for a developer who asked you to. Work out from the Flare tools what to do; nobody tells you which tools to use or in which order. Check each fix the way the repo allows (its tests, type check or build), and use Flare to confirm what your fixes changed.

For an urgent update that is not a repo in `{{REPOS}}` (macOS, an app, Homebrew, a runtime, Docker), do not act: record what Flare told you to do and whether a person could follow it. If a fix gets stuck, record why and go on with the next one.

## What to record while you work

For each tool call that mattered, note:
- **Too little:** information you needed and had to guess, or find outside Flare (for example by reading the lock file or the registry).
- **Too much:** information that cost you time or context and did not help.
- **Wrong:** a statement of Flare that turned out false (a version, a command, a folder, a state).
- **Worked:** what saved you time.

Quote the exact tool output when it is the evidence (keep each quote short).

## The report (`{{REPORT}}`)

Write it in simple English, in this order:

1. **Result:** the Today updates before and after, the findings count before and after, and a table with one row per update: the update, what you did, the result of the checks, and the state after `flare_scan`.
2. **Problems, most important first:** each with what happened, the evidence (tool, arguments, a short quote), why it mattered, and what Flare should do instead.
3. **What worked well.**
4. **Decisions you made:** each choice that the data did not settle, and why.
5. **Tool use:** the tools you called, about how many times each, and which ones you did not need.

## The problems file (`problems.json`)

A JSON array, one object for each problem of the report, in the same order:

```json
[
  {
    "id": "P1",
    "severity": "blocker | major | minor",
    "kind": "too_little | too_much | wrong | missing_tool | words",
    "tool": "flare_repo_plan",
    "update": "the update ID, or empty",
    "title": "one sentence",
    "evidence": "the short quote or fact that proves it",
    "expected": "what Flare should have said or done",
    "cost": "what it cost the fix: time, a wrong change, a failed check, nothing"
  }
]
```

A `blocker` stopped a fix or would have made a wrong change. A `major` cost real time or needed a guess. A `minor` is words or small noise.

When you are done, check that both files exist and that `problems.json` is valid JSON. Then end with a short summary of the result.
