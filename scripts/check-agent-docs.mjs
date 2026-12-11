#!/usr/bin/env node
// Fails when a living doc names a file that is not there any more, when a
// convention file is malformed or missing from AGENTS.md, or when a nested
// AGENTS.md has no one-line CLAUDE.md beside it or no line in the root index.
//
// Stale docs come in one shape: a change updates the doc section it is already
// editing and leaves an older sentence elsewhere that now contradicts it.
// Nobody re-reads a whole doc looking for the claim they just invalidated, so
// the mechanical half of that job belongs to a script: the doc is the input,
// the file system is the oracle, and nothing here needs a hand-kept list.
//
// Meaning drift ("not started", counts, numbers) stays with whoever makes the
// change, per "Keep these docs truthful and brief" in AGENTS.md. This catches
// paths, renames and splits.
//
// It also holds each file under `docs/conventions/` to the four-field shape
// the review pass reads, and to a line in the "Conventions" list of AGENTS.md,
// which is how an agent writing code learns that the rule exists.
//
// The guide is split: a short root AGENTS.md and one AGENTS.md in the folder
// of each sub-system. Each nested file is a living doc too, needs a sibling
// CLAUDE.md that is exactly `@AGENTS.md` (Claude Code reads CLAUDE.md, Codex
// reads AGENTS.md), and needs a line in the root "Sub-systems" index, which is
// how a session that reads only the root learns that the file exists.
//
// Adapted from the same gate in the Foxy desktop repo. Zero dependencies on
// purpose: `node scripts/check-agent-docs.mjs` from the repo root, exit 0 or a
// list of failures and exit 1.

import { readFileSync, existsSync, readdirSync } from "node:fs";
import { join, dirname, resolve } from "node:path";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");

// Living docs only. `docs/superpowers/rulings.md` is a dated record: a ruling
// written on November 3 is supposed to still name the files it named then, so
// checking it would report history as drift.
function livingDocs() {
  const docs = ["README.md", "AGENTS.md", "CLAUDE.md", join(".claude", "CLAUDE.md"), join("deploy", "README.md")];
  for (const f of readdirSync(join(ROOT, "docs"))) {
    if (f.endsWith(".md")) docs.push(join("docs", f));
  }
  // `docs/conventions/` is living too: one rule per file, which the review
  // pass reads as its checklist, so a rule naming a moved exemplar would point
  // every review at nothing.
  for (const f of conventionFiles()) docs.push(join("docs", "conventions", f));
  // The nested guides and their one-line CLAUDE.md files. The import check
  // below then proves that each CLAUDE.md reaches its own AGENTS.md.
  for (const f of nestedGuides()) docs.push(f, join(dirname(f), "CLAUDE.md"));
  return docs.filter((d) => existsSync(join(ROOT, d)));
}

// Folders that hold no guide of this repo: build output, dependencies, Git's
// own data, and the copies of other repos that tests commit as `dot-git`.
// Every dot folder is skipped too, because `.claude/worktrees/` holds whole
// checkouts of this repo, each with its own nested guides.
const SKIP_DIRS = new Set(["node_modules", ".build", "build", "dot-git"]);

// SwiftPM warns about every file in a target folder that is not a source or
// a declared resource, so a guide under `app/Sources/` would make each build
// of the app noisy. Those folders get a section of `app/AGENTS.md` instead.
const NO_GUIDE_UNDER = join("app", "Sources");

function guidesUnder(dir) {
  const found = [];
  if (!existsSync(join(ROOT, dir))) return found;
  for (const entry of readdirSync(join(ROOT, dir), { withFileTypes: true })) {
    const rel = join(dir, entry.name);
    if (entry.isDirectory()) found.push(...guidesUnder(rel));
    else if (entry.name === "AGENTS.md" || entry.name === "CLAUDE.md") found.push(rel);
  }
  return found;
}

// Every AGENTS.md below the root, as a path from the root. The root file
// itself is not in the list: it is the index, not an entry of it.
function nestedGuides(dir = "") {
  const found = [];
  for (const entry of readdirSync(join(ROOT, dir), { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (entry.name.startsWith(".") || SKIP_DIRS.has(entry.name)) continue;
      found.push(...nestedGuides(join(dir, entry.name)));
    } else if (dir !== "" && entry.name === "AGENTS.md") {
      found.push(join(dir, entry.name));
    }
  }
  return found.sort();
}

function conventionFiles() {
  const dir = join(ROOT, "docs", "conventions");
  return existsSync(dir) ? readdirSync(dir).filter((f) => f.endsWith(".md")) : [];
}

// A convention is cited by its `name` and judged by its `requirement`, and the
// review pass reads all four fields, so a file missing one, leaving one empty,
// or whose name is not its file's, is a rule nobody can cite or check. Only the
// frontmatter's top-level keys are read, each with the indented lines under it
// (a folded `>` value); the values themselves are free prose.
const CONVENTION_FIELDS = ["name", "subject", "requirement", "purpose"];

function conventionProblems(file, text) {
  const match = text.replace(/\r\n/g, "\n").match(/^---\n([\s\S]*?)\n---(?:\n|$)/);
  if (!match) return ["has no frontmatter"];
  const keys = new Map();
  let current = null;
  for (const line of match[1].split("\n")) {
    const key = line.match(/^([a-z]+):[ \t]*(.*)$/);
    if (key) {
      current = key[1];
      keys.set(current, key[2].replace(/^>[-+]?$|^\|[-+]?$/, "").trim());
    } else if (current && /^\s/.test(line)) {
      keys.set(current, `${keys.get(current)} ${line.trim()}`.trim());
    }
  }
  const problems = [];
  for (const k of CONVENTION_FIELDS) {
    if (!keys.has(k)) problems.push(`has no \`${k}\``);
    else if (keys.get(k) === "") problems.push(`has an empty \`${k}\``);
  }
  const name = keys.get("name")?.replace(/^(["'])(.*)\1$/, "$2");
  const stem = file.replace(/\.md$/, "");
  if (name && name !== stem) {
    problems.push(`is named \`${name}\` but its file is \`${stem}.md\``);
  }
  return problems;
}

// AGENTS.md is the one file every session reads, so its "Conventions" list is
// how an agent writing code learns a rule exists; a file missing from that
// section is checked at review and never seen while the code is written. Only
// that section counts, since other sections also name some of these files.
function conventionsSection() {
  return rootSection("Conventions");
}

// One `## ` section of the root AGENTS.md, or "" when it is not there.
function rootSection(title) {
  const text = readFileSync(join(ROOT, "AGENTS.md"), "utf8");
  const start = text.indexOf(`\n## ${title}\n`);
  if (start === -1) return "";
  const end = text.indexOf("\n## ", start + 1);
  return end === -1 ? text.slice(start) : text.slice(start, end);
}

// The nested guides that the root "Sub-systems" index names. Only that
// section counts, as for the conventions: a guide named elsewhere in the root
// is not one that a reader of the index will find.
function indexedGuides() {
  return new Set(
    [...rootSection("Sub-systems").matchAll(/`([^`\s]+\/AGENTS\.md)`/g)].map((m) => m[1]),
  );
}

// A token has to look like a path in this repo before we hold the doc to it.
// Three conditions, no allowlist: a known file extension, a directory part,
// and a root this repo has. Dropping any one of them floods the output with
// URLs, Go import paths (`net/http`) and bare file names that are prose as
// often as they are files.
const EXTENSIONS = [
  ".go", ".swift", ".md", ".yaml", ".yml", ".json", ".jsonl", ".sql",
  ".plist", ".sh", ".mjs", ".toml", ".mod",
];
const ROOTS = [
  "cmd/", "internal/", "docs/", "deploy/", "mapping/", "scripts/",
  "testdata/", "harness/", ".claude/", ".github/", "app/", "release/", "site/",
];

// Every path in these docs is written from the repo root. Files at the root
// itself (`go.mod`, `pipeline.example.yaml`) have no folder part and are not
// checked: a bare file name is prose as often as it is a path.
const BASES = [""];

// Only `token` decides; where it came from (inline code or a Markdown link)
// does not. The line number of a `file.go:247` citation is a claim about the
// line, not the file, so it goes before any other test, or the extension
// check would never see `.go`.
function keepToken(raw) {
  const token = raw.trim().replace(/[.,;)]+$/, "").replace(/:\d+(-\d+)?$/, "");
  // A placeholder, a glob or a brace list describes a shape, not a file.
  if (/[\s<>*$%{}]/.test(token)) return null;
  if (!token.includes("/")) return null;
  if (!ROOTS.some((r) => token.startsWith(r))) return null;
  // A token that ends in "/" names a folder; the sub-system index and the
  // nested guides name many folders.
  if (token.endsWith("/")) return token;
  if (!EXTENSIONS.some((e) => token.endsWith(e))) return null;
  return token;
}

function pathLikeTokens(text) {
  const found = new Set();
  let inFence = false;
  for (const line of text.split("\n")) {
    // Inline backticks mean nothing inside a fenced block, and the fences here
    // hold commands, YAML and directory trees rather than claims about files.
    if (/^\s*(```|~~~)/.test(line)) {
      inFence = !inFence;
      continue;
    }
    if (inFence) continue;
    for (const [, raw] of line.matchAll(/`([^`\n]+)`/g)) {
      const token = keepToken(raw);
      if (token) found.add(token);
    }
    for (const [, raw] of line.matchAll(/\]\(([^)\s#]+)(?:#[^)]*)?\)/g)) {
      const token = keepToken(raw);
      if (token) found.add(token);
    }
  }
  return found;
}

// `CLAUDE.md` is one line, `@AGENTS.md`, so that AGENTS.md stays the single
// source of truth. If that import ever stops resolving, Claude Code silently
// reads nothing. Claude Code reads an import relative to the file that holds
// it, so only that folder counts.
function imports(text) {
  return new Set(
    [...text.matchAll(/(?:^|\s)@([\w./-]+\.md)\b/g)].map((m) => m[1]),
  );
}

// macOS does not see letter case in file names, so `existsSync` would accept
// `internal/Feed/manifest.go`; a checkout on a case-sensitive disk would not.
// Each part of the path is compared with the real names in its folder.
function existsExact(relPath) {
  const parts = relPath.split("/").filter((p) => p !== "" && p !== ".");
  let dir = ROOT;
  for (const part of parts) {
    if (part === "..") {
      dir = dirname(dir);
      continue;
    }
    let names;
    try {
      names = readdirSync(dir);
    } catch {
      return false;
    }
    if (!names.includes(part)) return false;
    dir = join(dir, part);
  }
  if (relPath.endsWith("/")) {
    try {
      readdirSync(dir);
    } catch {
      return false;
    }
  }
  return true;
}

function resolvesInRepo(token, bases) {
  return bases.some((b) => existsExact(b ? `${b}/${token}` : token));
}

// The local records under `docs/superpowers/`, such as `rulings.md`, are
// git-ignored and exist only on a Mac that made them, so a doc may name them
// and a fresh clone must still pass. The skip holds only for that folder: a
// typo of a path under `bin/` or `build/` is ignored by Git too, and must
// still fail. Git asks only for a name that is not there, so a clean run
// starts no process. Outside a Git checkout nothing counts as ignored.
function gitIgnored(token) {
  if (!token.startsWith("docs/superpowers/")) return false;
  try {
    execFileSync("git", ["check-ignore", "-q", "--", token], { cwd: ROOT, stdio: "ignore" });
    return true;
  } catch {
    return false;
  }
}

const failures = [];
let checked = 0;

for (const doc of livingDocs()) {
  const text = readFileSync(join(ROOT, doc), "utf8");
  const docDir = dirname(doc) === "." ? "" : dirname(doc);
  const checks = [
    ...[...pathLikeTokens(text)].map((t) => [t, [...BASES, docDir]]),
    ...[...imports(text)].map((t) => [t, [docDir]]),
  ];
  for (const [token, bases] of checks) {
    checked++;
    if (resolvesInRepo(token, bases) || gitIgnored(token)) continue;
    const line = text.split("\n").findIndex((l) => l.includes(token));
    failures.push({ doc, line: line + 1, token });
  }
}

const malformed = [];
const listed = conventionsSection();
const conventions = conventionFiles();
for (const f of conventions) {
  const doc = join("docs", "conventions", f);
  for (const problem of conventionProblems(f, readFileSync(join(ROOT, doc), "utf8"))) {
    malformed.push(`  ${doc}  ${problem}`);
  }
  if (!listed.includes(`\`${doc}\``)) {
    malformed.push(`  ${doc}  is not listed in AGENTS.md, "Conventions"`);
  }
}

// A nested guide that Claude Code cannot reach, or that no reader of the root
// can find, is a guide that only one harness, or nobody, reads. The index is
// checked both ways, and a name in it is checked on its own, because
// `keepToken` drops paths under roots such as `app/` and `release/`.
const guideProblems = [];
const guides = nestedGuides();
const indexed = indexedGuides();
for (const guide of guides) {
  const claude = join(dirname(guide), "CLAUDE.md");
  if (!existsExact(claude)) {
    guideProblems.push(`  ${guide}  has no ${claude} beside it`);
  } else if (readFileSync(join(ROOT, claude), "utf8") !== "@AGENTS.md\n") {
    guideProblems.push(`  ${claude}  is not exactly the line \`@AGENTS.md\``);
  }
  if (!indexed.has(guide)) {
    guideProblems.push(`  ${guide}  is not listed in AGENTS.md, "Sub-systems"`);
  }
}
for (const file of guidesUnder(NO_GUIDE_UNDER)) {
  guideProblems.push(`  ${file}  is in a SwiftPM target folder; put its text in app/AGENTS.md`);
}
for (const name of indexed) {
  if (!existsExact(name)) {
    guideProblems.push(`  AGENTS.md, "Sub-systems"  names ${name}, which does not exist`);
  } else if (!guides.includes(name)) {
    guideProblems.push(`  AGENTS.md, "Sub-systems"  names ${name}, in a folder that the walk skips`);
  }
}

if (failures.length === 0 && malformed.length === 0 && guideProblems.length === 0) {
  console.log(
    `check-agent-docs: ${checked} path references resolve, ` +
      `${conventions.length} conventions are well formed and listed, ` +
      `${guides.length} nested guides have their CLAUDE.md and an index line.`,
  );
  process.exit(0);
}

if (failures.length > 0) {
  console.error(
    `check-agent-docs: ${failures.length} of ${checked} path references do not exist.\n`,
  );
  for (const { doc, line, token } of failures) {
    console.error(`  ${doc}:${line}  ${token}`);
  }
  console.error(
    "\nA doc names a file that is not there. Either the path moved and the doc" +
      "\nneeds the new one, or the doc is describing something that was removed." +
      "\nWhile you are in that line, check the sentence around it too: a rename" +
      "\nusually invalidates a claim, and only the path half is checkable here.",
  );
}
if (malformed.length > 0) {
  console.error(
    `${failures.length > 0 ? "\n" : ""}check-agent-docs: ${malformed.length} convention ${malformed.length === 1 ? "problem" : "problems"}.\n`,
  );
  for (const line of malformed) console.error(line);
  console.error(
    "\nEach file under docs/conventions/ needs `name` (its own file name)," +
      "\n`subject`, `requirement` and `purpose` in its frontmatter, and a line" +
      "\nin AGENTS.md, \"Conventions\".",
  );
}
if (guideProblems.length > 0) {
  console.error(
    `${failures.length + malformed.length > 0 ? "\n" : ""}check-agent-docs: ${guideProblems.length} nested guide ${guideProblems.length === 1 ? "problem" : "problems"}.\n`,
  );
  for (const line of guideProblems) console.error(line);
  console.error(
    "\nEach nested AGENTS.md needs a CLAUDE.md beside it whose whole content is" +
      "\nthe line `@AGENTS.md`, and a line in AGENTS.md, \"Sub-systems\", that" +
      "\nnames it from the repo root. Each file that the index names must exist.",
  );
}
process.exit(1);
