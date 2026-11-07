#!/usr/bin/env node
// Fails when a living doc names a file that is not there any more, or when a
// convention file is malformed or missing from AGENTS.md.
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
// Adapted from the same gate in the Foxy desktop repo. Zero dependencies on
// purpose: `node scripts/check-agent-docs.mjs` from the repo root, exit 0 or a
// list of failures and exit 1.

import { readFileSync, existsSync, readdirSync } from "node:fs";
import { join, dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");

// Living docs only. `docs/superpowers/` holds dated records (specs, plans,
// rulings, run reports): a plan written on November 3 is supposed to still name
// the files it planned, so checking it would report history as drift.
function livingDocs() {
  const docs = ["README.md", "AGENTS.md", "CLAUDE.md", join(".claude", "CLAUDE.md"), join("deploy", "README.md")];
  for (const f of readdirSync(join(ROOT, "docs"))) {
    if (f.endsWith(".md")) docs.push(join("docs", f));
  }
  // `docs/conventions/` is living too: one rule per file, which the review
  // pass reads as its checklist, so a rule naming a moved exemplar would point
  // every review at nothing.
  for (const f of conventionFiles()) docs.push(join("docs", "conventions", f));
  return docs.filter((d) => existsSync(join(ROOT, d)));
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
  const text = readFileSync(join(ROOT, "AGENTS.md"), "utf8");
  const start = text.indexOf("\n## Conventions\n");
  if (start === -1) return "";
  const end = text.indexOf("\n## ", start + 1);
  return end === -1 ? text.slice(start) : text.slice(start, end);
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
  "testdata/", "harness/", ".claude/", ".github/",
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
  // A token that ends in "/" names a folder; the repo map is mostly folders.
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
    if (resolvesInRepo(token, bases)) continue;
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

if (failures.length === 0 && malformed.length === 0) {
  console.log(
    `check-agent-docs: ${checked} path references resolve, ` +
      `${conventions.length} conventions are well formed and listed.`,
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
process.exit(1);
