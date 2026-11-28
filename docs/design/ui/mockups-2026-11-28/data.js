// Test data of the prototype. Every name is generic and made up for the
// design; nothing here comes from a real Mac. The amounts are the worst
// cases that the design must hold: 16 urgent, 24 high and 40 low updates, a
// browser with 60 flaws, a monorepo with 24 lock folders, and one step with
// 85 packages.

const REASONS = {
  attacks: { label: "Used in real attacks", tone: "attack", icon: "zap", line: "Attackers use a flaw here now. Update today." },
  malicious: { label: "Malicious package", tone: "attack", icon: "octagon-x", line: "This package was published to steal data or run harmful code. Remove it today." },
  reachable: { label: "Reachable from the internet", tone: "calm", icon: "globe", line: "Other computers can reach a service on this Mac that has a flaw." },
  critical: { label: "Critical flaw", tone: "critical", icon: "triangle-alert", line: "A flaw here has the highest severity." },
  support: { label: "Out of support", tone: "calm", icon: "calendar-x", line: "This version gets no more security fixes." },
  fix: { label: "Security fix", tone: "calm", icon: "shield", line: "An update fixes known flaws." },
  behind: { label: "May be behind on security fixes", tone: "calm", icon: "circle-help", line: "Flare is not sure that these flaws apply to this version." },
};
const REASON_ORDER = ["attacks", "malicious", "reachable", "critical", "support", "fix", "behind"];

let seed = 11;
function rnd() { seed = (seed * 16807) % 2147483647; return seed / 2147483647; }
function pick(list) { return list[Math.floor(rnd() * list.length)]; }

const FLAW_TITLES = [
  "Remote code execution through a crafted web page", "Use after free in the renderer", "Sandbox escape through the GPU process",
  "Heap overflow in the PDF reader", "Type confusion in the script engine", "Out of bounds write in the font parser",
  "Address bar can show a false site name", "An extension can read local files", "Privilege escalation through the helper tool",
  "Path traversal in the archive tool", "Certificate check skipped after a redirect", "Crash through a crafted image",
  "Information leak in the media decoder", "Update check accepts an unsigned answer", "Prompt injection lets a web page run commands",
  "Integer overflow in the audio decoder", "Race condition in the file picker", "Cross-site scripting in the preview pane",
  "Wrong origin check in the message channel", "Stack overflow in the regular expression engine", "Unsafe reading of a project file",
  "Memory leak shows parts of other pages", "Permission dialog can be covered", "Download warning can be skipped",
];
let cveNo = 21000;
function makeFlaws(mix, fixed, ghsa) {
  const out = [];
  const add = (level, n, extra) => {
    for (let i = 0; i < n; i++) {
      cveNo += 1 + Math.floor(rnd() * 3);
      const id = ghsa ? "GHSA-" + [0, 1, 2].map(() => Math.floor(rnd() * 1679616).toString(36).padStart(4, "0")).join("-") : "CVE-2026-" + cveNo;
      out.push(Object.assign({ id, title: pick(FLAW_TITLES), level, fixed }, extra));
    }
  };
  add("critical", mix.exploited || 0, { exploited: true });
  add("critical", mix.critical || 0, {});
  add("high", mix.likely || 0, { likely: true });
  add("high", mix.high || 0, {});
  add("medium", mix.medium || 0, {});
  add("low", mix.low || 0, {});
  return out;
}
function counts(flaws) {
  const c = { total: flaws.length, exploited: 0, likely: 0, critical: 0, high: 0, medium: 0, low: 0 };
  flaws.forEach((f) => { c[f.level] += 1; if (f.exploited) c.exploited += 1; if (f.likely) c.likely += 1; });
  return c;
}

const PKG_A = ["tiny", "fast", "micro", "node", "safe", "deep", "lite", "core", "pico", "easy", "lazy", "smart"];
const PKG_B = ["glob", "parse", "merge", "fetch", "queue", "cache", "path", "yaml", "uuid", "mime", "color", "retry", "event", "stream", "clone", "delay"];
function makePackages(n, via) {
  const out = [];
  const seen = new Set();
  while (out.length < n) {
    const name = pick(PKG_A) + "-" + pick(PKG_B) + (seen.size > 150 ? "-" + out.length : "");
    if (seen.has(name)) continue;
    seen.add(name);
    const major = 1 + Math.floor(rnd() * 6), minor = Math.floor(rnd() * 9), patch = Math.floor(rnd() * 9);
    out.push({ name, from: `${major}.${minor}.${patch}`, to: `${major}.${minor}.${patch + 1 + Math.floor(rnd() * 4)}`, via: via ? pick(via) : "" });
  }
  return out;
}

// The fix plan of the repo "web": the plan that the current app draws as one
// page of 1,800 points.
const PLAN_WEB = [
  {
    path: "web", tool: "npm", open: true,
    closing: "Then run your tests and commit package.json and package-lock.json.",
    steps: [
      {
        title: "Remove the malicious packages, and remove or limit the packages with no fix", tone: "attack", open: true,
        notes: ["Remove the malicious packages from the project, and change to a safe version if one exists.", "For a package with no fix: remove it or limit its use."],
        warn: "Rotate the secrets on this Mac, because install scripts can already have run.",
        packages: [
          { name: "evil-pkg", from: "1.0.1", to: "", malicious: true, line: 14 },
          { name: "old-parser", from: "2.3.0", to: "", via: "legacy-kit" },
        ],
      },
      {
        title: "Update the direct packages in their major version",
        commands: ["npm install lodash@4.17.21 express@4.21.2 axios@1.7.9"],
        packages: [
          { name: "lodash", from: "4.17.20", to: "4.17.21", line: 22 },
          { name: "express", from: "4.19.2", to: "4.21.2", line: 18 },
          { name: "axios", from: "1.6.0", to: "1.7.9", line: 12 },
        ],
      },
      {
        title: "Refresh the indirect packages",
        commands: ["npm update minimist qs semver tough-cookie ws word-wrap json5"],
        notes: ["Your package.json already allows the fixed versions. The command moves the lock file to them."],
        packages: [
          { name: "minimist", from: "1.2.5", to: "1.2.8", via: "mkdirp" }, { name: "qs", from: "6.5.2", to: "6.5.3", via: "request" },
          { name: "semver", from: "7.3.5", to: "7.6.3", via: "node-gyp" }, { name: "tough-cookie", from: "2.5.0", to: "4.1.3", via: "request" },
          { name: "ws", from: "8.11.0", to: "8.17.1", via: "socket-kit" }, { name: "word-wrap", from: "1.2.3", to: "1.2.4", via: "optionator" },
          { name: "json5", from: "2.2.1", to: "2.2.2", via: "config-kit", dev: true },
        ],
      },
      {
        title: "Move to a new major version",
        commands: ["npm install next@15"],
        notes: ["A new major version can change how the package works. Read its release notes first."],
        packages: [{ name: "next", from: "13.5.6", to: "15.1.0", line: 20 }],
      },
    ],
  },
  {
    path: "web/tools/report", tool: "pip",
    closing: "Then run your tests and commit requirements.txt.",
    steps: [
      { title: "Change the pins in requirements.txt", notes: ["Set jinja2 to 3.1.6 on line 4 of requirements.txt."], checks: ["pip install -r requirements.txt"], packages: [{ name: "jinja2", from: "3.1.2", to: "3.1.6", line: 4 }] },
    ],
  },
];

const MONO_FOLDERS = ["apps/web", "apps/admin", "apps/docs", "apps/mobile", "apps/status", "packages/ui", "packages/config", "packages/auth", "packages/api-client", "packages/icons", "packages/hooks", "packages/charts", "packages/forms", "packages/i18n", "packages/logger", "packages/testing", "services/billing", "services/search", "services/mail", "services/media", "services/gateway", "tools/codegen", "tools/release", "tools/lint-rules"];
const VIA = ["build-kit", "test-kit", "style-kit", "lint-kit", "server-kit", "bundle-kit"];
const PLAN_MONO = MONO_FOLDERS.map((path, i) => {
  if (i === 0) {
    const many = makePackages(85, VIA);
    return {
      path: "platform/" + path, tool: "pnpm", open: true,
      closing: "Then run your tests and commit pnpm-lock.yaml.",
      steps: [
        { title: "Update the direct packages in their major version", commands: ["pnpm update react-dom@19.1.2 vite@6.3.4"], packages: [{ name: "react-dom", from: "19.0.0", to: "19.1.2", line: 31 }, { name: "vite", from: "6.1.0", to: "6.3.4", line: 44 }] },
        { title: "Refresh the indirect packages", open: true, commands: ["pnpm update " + many.map((p) => p.name).join(" ")], notes: ["Your package.json already allows the fixed versions. The command moves the lock file to them."], packages: many },
        { title: "Move to a new major version", commands: ["pnpm add eslint@9"], packages: [{ name: "eslint", from: "8.57.0", to: "9.17.0", line: 52 }] },
      ],
    };
  }
  const n = 1 + Math.floor(rnd() * 3);
  const pk = makePackages(2 + Math.floor(rnd() * 5), VIA);
  return {
    path: "platform/" + path, tool: i % 5 === 4 ? "npm" : "pnpm",
    closing: "Then run your tests and commit the lock file.",
    steps: [
      { title: "Refresh the indirect packages", commands: ["pnpm update " + pk.map((p) => p.name).join(" ")], packages: pk },
      { title: "Update the direct packages in their major version", commands: ["pnpm update typescript@5.7.3"], packages: [{ name: "typescript", from: "5.5.2", to: "5.7.3", line: 12 }] },
      { title: "Move to a new major version", commands: ["pnpm add vitest@3"], packages: [{ name: "vitest", from: "1.6.0", to: "3.0.5", line: 18 }] },
    ].slice(0, n),
  };
});

const PLAN_API = [
  {
    path: "api", tool: "go", open: true,
    closing: "Then run your tests and commit go.mod and go.sum.",
    steps: [
      { title: "Update the modules", open: true, commands: ["go get golang.org/x/net@v0.38.0 golang.org/x/crypto@v0.36.0", "go mod tidy"], packages: [{ name: "golang.org/x/net", from: "v0.30.0", to: "v0.38.0", line: 9 }, { name: "golang.org/x/crypto", from: "v0.28.0", to: "v0.36.0", line: 8 }] },
      { title: "Build with a newer Go", commands: ["go mod edit -toolchain=go1.26.3"], notes: ["Go 1.25.1 has 2 flaws in its standard library."], packages: [{ name: "Go", from: "1.25.1", to: "1.26.3" }] },
    ],
  },
];

const DOCKER = {
  summary: "2 Dockerfiles in 2 repos, 3 running containers, 1 stopped container, 2 unused images",
  sections: [
    {
      title: "Dockerfiles in web",
      entries: [
        { id: "d1", title: "Pull node:22-alpine again and rebuild", word: "Exploited", tone: "attack", meta: "FROM node:22-alpine in Dockerfile", effort: "Pull", commands: [{ cmd: "docker pull 'node:22-alpine'" }, { cmd: "docker compose -p 'web' -f 'compose.yaml' build --no-cache", folder: "~/dev/web" }], steps: ["Start the service again from the new image."], flaws: 9 },
        { id: "d2", title: "Rebuild on node:22-alpine", word: "No support", tone: "calm", meta: "FROM node:16-alpine in Dockerfile.worker. Build stage, not shipped", effort: "Code change", steps: ["Change the FROM line in Dockerfile.worker to node:22-alpine.", "Build the image again and run your tests."], flaws: 31 },
      ],
    },
    {
      title: "Containers",
      entries: [
        { id: "d3", title: "Pull postgres:17 and start db again", word: "Exploited", tone: "attack", meta: "db is running", effort: "Pull", commands: [{ cmd: "docker pull 'postgres:17'" }, { cmd: "docker compose -p 'web' -f 'compose.yaml' up -d", folder: "~/dev/web" }], flaws: 4 },
        { id: "d4", title: "Pull redis:7 for cache", word: "Critical", tone: "critical", meta: "cache is not running now", effort: "Pull", commands: [{ cmd: "docker pull 'redis:7'" }], flaws: 2 },
      ],
    },
    {
      title: "No fix yet",
      entries: [{ id: "d5", title: "No fix yet for glibc", word: "High", tone: "calm", meta: "in postgres:17", effort: "No fix yet", steps: ["No version of glibc fixes these flaws yet. Flare tells you when one does."], flaws: 3 }],
    },
    {
      title: "Unused images",
      entries: [{ id: "d6", title: "Remove the images that nothing uses", word: "Unused", tone: "calm", meta: "old:1, spare:1", effort: "Remove", commands: [{ cmd: "docker image rm 'old:1' 'spare:1'" }], flaws: 57 }],
    },
  ],
  notChecked: { title: "1 image that Flare cannot check", meta: "FROM internal/base:3 in services/Dockerfile. The image is not on this Mac.", cmd: "docker pull 'internal/base:3'" },
  ignored: ["cache:7"],
};

const GRAD = [["#5b8def", "#2f55b8"], ["#f07a6a", "#b63f3a"], ["#55c2a2", "#22806a"], ["#b98cf2", "#6f46c2"], ["#f2b84b", "#b7781a"], ["#58b8e8", "#256f9f"], ["#ef7fb1", "#a83f73"], ["#8fa0b8", "#4c5a70"], ["#7fcf6a", "#3d8a30"], ["#f09a55", "#b25a1c"]];
function tile(icon, n) { const g = GRAD[n % GRAD.length]; return { icon, a: g[0], b: g[1] }; }
const FLAT = { repo: { icon: "folder-git-2", a: "#a3d3dc" }, tool: { icon: "square-terminal", a: "#b9c2f2" }, ext: { icon: "puzzle", a: "#d6bdf0" }, docker: { icon: "container", a: "#a9c8f0" } };

function appThing(o) {
  const flaws = makeFlaws(o.mix, o.to);
  return Object.assign({
    kind: "app", title: `Update ${o.name} to ${o.to}`, sub: `Version ${o.from} is installed`,
    effort: "Update, a few min", short: "A few min",
    steps: [`Open ${o.name} and install the update that it offers.`],
    open: { label: `Open ${o.name}`, icon: "arrow-up-right" }, flaws, counts: counts(flaws),
  }, o);
}
function toolThing(o) {
  const flaws = makeFlaws(o.mix, o.to);
  return Object.assign({
    kind: "tool", tile: Object.assign({ flat: true }, FLAT.tool), title: `Update ${o.name} to ${o.to}`,
    sub: `Homebrew. Version ${o.from} is installed`, effort: "One command", short: "1 command",
    commands: [{ cmd: `brew upgrade ${o.formula || o.name}` }], prompt: true, flaws, counts: counts(flaws),
  }, o);
}
function repoThing(o) {
  const flaws = makeFlaws(o.mix, "", true);
  return Object.assign({
    kind: "repo", tile: Object.assign({ flat: true }, FLAT.repo), title: `Fix ${flaws.length} flaws in ${o.name}`,
    sub: `~/dev/${o.name}`, effort: "Code change", short: "Code change", prompt: true, editor: true, flaws, counts: counts(flaws),
  }, o);
}
function extThing(o) {
  const flaws = makeFlaws(o.mix, o.to);
  return Object.assign({
    kind: "ext", tile: Object.assign({ flat: true }, FLAT.ext), title: `Update ${o.name} to ${o.to}`,
    sub: `Extension of Example Editor. Version ${o.from} is installed`, effort: "Update, a few min", short: "A few min",
    steps: ["Open Example Editor, then its Extensions view.", `Update ${o.name}.`], prompt: true, flaws, counts: counts(flaws),
  }, o);
}

const THINGS = [];
function add(tab, t) { t.tab = tab; t.id = "t" + THINGS.length; THINGS.push(t); return t; }

// Urgent: 16.
add("urgent", appThing({
  name: "macOS", from: "27.2", to: "27.2.1", reason: "attacks", tile: tile("laptop", 7), title: "Update macOS to 27.2.1", sub: "macOS 27.2 is installed",
  effort: "Restart, about 20 min", short: "20 min", steps: ["Open System Settings, then General, then Software Update.", "Install macOS 27.2.1. Your Mac restarts."],
  open: { label: "Open Software Update", icon: "settings" }, mix: { exploited: 1, critical: 1, high: 1 }, check: "not",
}));
add("urgent", appThing({
  name: "Example Browser", from: "141.0.7390.108", to: "142.0.7444.60", reason: "attacks", tile: tile("compass", 0), effort: "Relaunch, 1 min", short: "1 min",
  steps: ["Open Example Browser.", "Choose Example Browser, then About Example Browser. The update downloads.", "Click Relaunch."],
  about: "A web browser.", notes: true, mix: { exploited: 2, critical: 6, likely: 4, high: 26, medium: 18, low: 4 }, check: "partly",
}));
add("urgent", repoThing({ name: "web", reason: "malicious", plan: PLAN_WEB, dependabot: true, mix: { critical: 2, likely: 1, high: 4, medium: 5, low: 2 }, check: "not" }));
add("urgent", {
  kind: "docker", name: "Docker images", title: "Update 5 Docker images", sub: DOCKER.summary, reason: "attacks", tile: Object.assign({ flat: true }, FLAT.docker),
  effort: "Pull and rebuild", short: "Rebuild", prompt: true, docker: DOCKER, flaws: [], counts: null, check: "partly",
});
add("urgent", appThing({ name: "Example Editor", from: "2.6.3", to: "3.0.0", reason: "attacks", tile: tile("code-xml", 3), about: "A code editor.", notes: true, mix: { exploited: 1, likely: 1, high: 2, medium: 1 }, check: "fixed" }));
add("urgent", toolThing({
  name: "node 26", formula: "node", from: "26.1.0", to: "26.3.1", reason: "reachable", title: "Update node to 26.3.1",
  detail: "A node process listens on port 3000 on every network of this Mac.", mix: { critical: 1, high: 2, medium: 1 }, check: "fixed",
}));
add("urgent", repoThing({ name: "platform", reason: "critical", plan: PLAN_MONO, sub: "~/dev/platform. 24 folders with a lock file", dependabot: true, mix: { critical: 9, likely: 6, high: 71, medium: 98, low: 28 } }));
add("urgent", appThing({ name: "Example Notes", from: "1.8.2", to: "2.0", reason: "critical", tile: tile("notebook-pen", 4), mix: { critical: 1, high: 1 } }));
add("urgent", appThing({ name: "Safari", from: "27.1", to: "27.2", reason: "critical", tile: tile("compass", 5), sub: "Safari 27.1 is installed", steps: ["Open System Settings, then General, then Software Update.", "Install the Safari update."], open: { label: "Open Software Update", icon: "settings" }, mix: { critical: 2, high: 5, medium: 2 } }));
add("urgent", toolThing({ name: "python 3.13", formula: "python@3.13", from: "3.13.4", to: "3.13.9", reason: "critical", title: "Update python to 3.13.9", mix: { critical: 1, high: 3 } }));
add("urgent", toolThing({ name: "openssl@3", from: "3.4.0", to: "3.5.2", reason: "critical", mix: { critical: 1, high: 2, medium: 2 } }));
add("urgent", appThing({ name: "Example Chat", from: "4.41.0", to: "4.43.2", reason: "critical", tile: tile("message-square", 2), mix: { critical: 1, medium: 2 } }));
add("urgent", repoThing({ name: "api", reason: "critical", plan: PLAN_API, mix: { critical: 1, high: 3, medium: 2 } }));
add("urgent", appThing({ name: "Example Terminal", from: "3.5.1", to: "3.5.6", reason: "critical", tile: tile("terminal", 8), mix: { critical: 1, high: 1 } }));
add("urgent", appThing({ name: "Example Sync", from: "8.2", to: "8.4", reason: "critical", tile: tile("cloud", 5), effort: "Update in the App Store", short: "A few min", steps: ["Open the App Store, then Updates.", "Update Example Sync."], open: { label: "Open App Store", icon: "arrow-up-right" }, mix: { critical: 1 } }));
add("urgent", extThing({ name: "Example API Client", from: "0.33", to: "0.35", reason: "critical", mix: { critical: 1, high: 1 } }));

// High: 24. Low: 40.
const APPS = [["Mail", "mail"], ["Calendar", "calendar"], ["Player", "video"], ["Photos", "image"], ["Sketch", "pen-line"], ["Vault", "lock"], ["Meet", "video"], ["Maps", "map"], ["Reader", "book-open"], ["Calc", "calculator"], ["Music", "music"], ["Draw", "palette"], ["Send", "send"], ["Feed", "rss"], ["Shop", "shopping-bag"], ["Pay", "wallet"], ["Stack", "layers"], ["Screen", "monitor"], ["Camera", "camera"], ["Books", "book-open"], ["Games", "gamepad-2"], ["Radio", "headphones"], ["Paint", "palette"], ["Keys", "key-round"]];
const TOOLS = ["git", "curl", "sqlite", "ffmpeg", "ruby", "go", "rust", "wget", "libxml2", "zlib", "imagemagick", "postgresql@17", "redis", "nginx", "gnupg", "jq", "tmux", "cmake", "protobuf", "libpng", "deno", "bun", "php", "openjdk", "dotnet", "lua"];
const REPOS = ["docs", "infra", "mobile", "scripts", "billing", "search", "gateway", "worker", "dashboard", "cli"];
const EXTS = ["Example Linter", "Example Themes", "Example Git Tools", "Example Preview"];
function ver() { return `${1 + Math.floor(rnd() * 9)}.${Math.floor(rnd() * 12)}.${Math.floor(rnd() * 9)}`; }
function bump(v) { const p = v.split(".").map(Number); p[2] += 1 + Math.floor(rnd() * 3); return p.join("."); }
function gen(tab, kind, i, reason) {
  const from = ver(), to = bump(from);
  const mix = tab === "high" ? { high: 1 + Math.floor(rnd() * 3), medium: Math.floor(rnd() * 3) } : { medium: 1 + Math.floor(rnd() * 2), low: Math.floor(rnd() * 3) };
  if (kind === "app") return add(tab, appThing({ name: "Example " + APPS[i][0], from, to, reason, tile: tile(APPS[i][1], i), mix }));
  if (kind === "tool") return add(tab, toolThing({ name: TOOLS[i], from, to, reason, mix }));
  if (kind === "repo") return add(tab, repoThing({ name: REPOS[i], reason, mix, plan: [{ path: REPOS[i], tool: "npm", open: true, closing: "Then run your tests and commit the lock file.", steps: [{ title: "Refresh the indirect packages", open: true, commands: ["npm update " + makePackages(3).map((p) => p.name).join(" ")], packages: makePackages(3, VIA) }] }] }));
  return add(tab, extThing({ name: EXTS[i], from, to, reason, mix }));
}
for (let i = 0; i < 10; i++) gen("high", "app", i, i === 3 ? "support" : i === 7 ? "behind" : "fix");
for (let i = 0; i < 6; i++) gen("high", "tool", i, i === 4 ? "support" : "fix");
for (let i = 0; i < 5; i++) gen("high", "repo", i, "fix");
for (let i = 0; i < 3; i++) gen("high", "ext", i, "fix");
for (let i = 10; i < 24; i++) gen("low", "app", i, i % 6 === 0 ? "behind" : "fix");
for (let i = 6; i < 26; i++) gen("low", "tool", i, i === 9 ? "support" : "fix");
for (let i = 5; i < 10; i++) gen("low", "repo", i, "fix");
gen("low", "ext", 3, "fix");

const IGNORED = [
  { id: "i1", name: "Example Player Classic", note: "Ignored 3 days ago" },
  { id: "i2", name: "Example Fonts", note: "Ignored by your agent, 2 days ago" },
  { id: "i3", name: "cache:7", note: "Docker image. Ignored today" },
];
const DONE = [
  { name: "Example Vault Pro", when: "Fixed 2 hours ago", tile: tile("lock", 3) },
  { name: "curl", when: "Fixed today at 08:12", tile: Object.assign({ flat: true }, FLAT.tool) },
  { name: "docs-site", when: "Fixed yesterday", tile: Object.assign({ flat: true }, FLAT.repo) },
];

const STATUS = {
  ok: {
    verdict: "Flare is working", line: "The last scan finished and the vulnerability data is new.", tone: "ok",
    rows: [["Last scan", "2 min ago, after an app changed"], ["Vulnerability data", "Published 3 hours ago"], ["Data source", "feed.flarescan.dev"], ["Next scan", "When something changes, and once a day"]],
    problems: [],
    notChecked: [["7 apps that Flare has no vulnerability data for", "Example Game Hub\nExample Printer Tool\nExample VPN\nExample Widget\nExample Tuner\nExample Scanner\nExample Recorder"], ["1 code folder that is not on this Mac", "~/dev/old-project"]],
  },
  problem: {
    verdict: "Flare needs attention", line: "2 problems. Flare can miss a recent flaw.", tone: "bad",
    rows: [["Last scan", "2 hours ago"], ["Vulnerability data", "16 days old", "warn"], ["Data source", "feed.flarescan.dev"], ["Next scan", "When something changes, and once a day"]],
    problems: [["The feed has had no new data since 12 November", "The publisher of the feed has to publish a new one. A scan cannot fix this.", "feed: manifest seq 212, generated 2026-11-12T05:17:44Z\nfeed: checked 2026-11-28T09:38:02Z, not newer"], ["The Docker scan did not finish", "Start Docker, then check again.", "docker: cannot connect to the Docker daemon at unix:///var/run/docker.sock"]],
    notChecked: [["7 apps that Flare has no vulnerability data for", "Example Game Hub\nExample Printer Tool\nExample VPN\nExample Widget\nExample Tuner\nExample Scanner\nExample Recorder"]],
  },
};

const PROMPT = "Fix the security flaws that Flare found in this folder. Use the plan below. Show me each command, and run it only when I agree.";
