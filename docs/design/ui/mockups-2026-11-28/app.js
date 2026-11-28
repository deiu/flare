// The behavior of the prototype. One state object, one render of the panel
// after each change. It only draws and copies; like the app, it runs nothing.

const S = {
  scenario: "updates", scheme: "dark", surface: "panel",
  tab: "urgent", sel: null, view: "thing", list: "things", search: null,
  scanning: false, check: {}, gone: [], opened: new Set(), closed: new Set(),
  all: new Set(), entry: null, menu: null, toast: null, copied: null, update: true, shown: [],
};
let toastTimer = null;

const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
const ic = (name, cls) => `<svg class="i ${cls || ""}" viewBox="0 0 24 24" aria-hidden="true">${ICONS[name] || ""}</svg>`;
const MARK = (cls) => `<svg class="${cls}" viewBox="0 0 24 24" aria-hidden="true"><path class="trail" d="M3.5 21C5.8 15.6 9.4 11.6 14.6 8.6"/><path class="spark" d="M16.5 1.6c.5 3.3 1.1 4 4.9 4.9-3.8.9-4.4 1.6-4.9 4.9-.5-3.3-1.1-4-4.9-4.9 3.8-.9 4.4-1.6 4.9-4.9z"/></svg>`;
const tileHTML = (t, lg) => `<span class="tile ${t.flat ? "flat" : ""} ${lg ? "lg" : ""}" style="--a:${t.a};--b:${t.b || t.a}">${ic(t.icon)}</span>`;
const plural = (n, one, many) => `${n} ${n === 1 ? one : many || one + "s"}`;
const byId = (id) => THINGS.find((t) => t.id === id);
const live = () => THINGS.filter((t) => !S.gone.includes(t.id));
const inTab = (tab) => live().filter((t) => t.tab === tab);

function visible() {
  if (S.search) {
    const q = S.search.toLowerCase();
    return live().filter((t) => t.name.toLowerCase().includes(q));
  }
  return inTab(S.tab);
}
function ordered(list) {
  const out = [];
  REASON_ORDER.forEach((r) => list.filter((t) => t.reason === r).forEach((t) => out.push(t)));
  return out;
}
function isOpen(key, byDefault) {
  if (S.opened.has(key)) return true;
  if (S.closed.has(key)) return false;
  return !!byDefault;
}
function toggle(key, byDefault) {
  if (isOpen(key, byDefault)) { S.opened.delete(key); S.closed.add(key); } else { S.closed.delete(key); S.opened.add(key); }
}

// The list part.

function queueHTML() {
  const urgent = inTab("urgent").length;
  const clear = S.scenario === "clear";
  const first = S.scenario === "first";
  const lit = !clear && !first && urgent > 0;
  let h = `<aside class="queue ${lit ? "lit" : ""}">`;
  h += `<header class="q-head">${MARK("mark " + (lit ? "lit" : clear ? "clear" : ""))}<span class="wordmark">Flare</span>`;
  if (S.update) h += `<button class="pill" data-act="update" title="Flare 0.5.0 is available">${ic("circle-arrow-up")}Update</button>`;
  if (!first && !clear) h += `<button class="icon-btn" data-act="search" title="Search (/)" aria-pressed="${S.search !== null}">${ic("search")}</button>`;
  h += `<button class="icon-btn" data-act="scan" title="Scan now (⌘R)">${S.scanning || first ? '<span class="ring"></span>' : ic("refresh-cw")}</button>`;
  h += `<button class="icon-btn" data-act="more" title="More" aria-pressed="${S.menu === "more"}">${ic("ellipsis")}</button></header>`;

  if (first) {
    h += `<div class="q-list">${[62, 48, 70, 40, 56].map((w) => `<div class="row" style="opacity:.5"><span class="tile" style="--a:var(--soft-hi);--b:var(--soft)"></span><span style="height:8px;width:${w}%;border-radius:4px;background:var(--soft)"></span></div>`).join("")}</div>`;
    h += `<footer class="q-foot"><span class="state"><span class="ring"></span><span>Checking your Mac</span></span></footer></aside>`;
    return h;
  }
  if (clear) {
    h += `<div class="q-list"><div class="grp">Fixed lately <span class="n">${DONE.length}</span></div>`;
    h += DONE.map((d) => `<div class="ig-row">${tileHTML(d.tile)}<span class="who"><div>${esc(d.name)}</div><small>${esc(d.when)}</small></span>${ic("check")}</div>`).join("");
    h += `<button class="q-link" data-act="ignored">${ic("eye-off")}Ignored <span class="n">${IGNORED.length}</span><span class="go">${ic("chevron-right")}</span></button></div>`;
    h += footHTML() + `</aside>`;
    return h;
  }
  if (S.list === "ignored") {
    h += `<button class="q-back" data-act="back">${ic("chevron-left")}Ignored <span class="n">${IGNORED.length}</span></button><div class="q-list">`;
    h += IGNORED.length ? IGNORED.map((g) => `<div class="ig-row"><span class="who"><div>${esc(g.name)}</div><small>${esc(g.note)}</small></span><button class="btn" data-act="showagain" data-id="${g.id}">Show again</button></div>`).join("") : `<div class="q-empty"><b>Nothing is ignored</b>An ignored update stays out of the list until you show it again.</div>`;
    h += `</div>` + footHTML() + `</aside>`;
    return h;
  }

  if (S.search !== null) h += `<label class="q-search">${ic("search")}<input id="q" type="text" placeholder="Search every update" value="${esc(S.search)}" autocomplete="off" spellcheck="false"></label>`;
  h += `<nav class="tabs" role="tablist">`;
  [["urgent", "Urgent"], ["high", "High"], ["low", "Low"]].forEach(([k, label]) => {
    const n = inTab(k).length;
    h += `<button class="tab ${n ? "" : "zero"}" role="tab" data-act="tab" data-tab="${k}" aria-selected="${!S.search && S.tab === k}">${k === "urgent" && n ? '<span class="dot"></span>' : ""}${label}<span class="n num">${n}</span></button>`;
  });
  h += `</nav>`;
  if (S.tab === "urgent" && !S.search) {
    const done = DONE.length + Object.values(S.check).filter((v) => v === "fixed").length, total = DONE.length + urgent;
    h += `<div class="progress"><span class="num">${done} of ${total} fixed</span><span class="bar"><i style="width:${Math.round((done / total) * 100)}%"></i></span></div>`;
  }

  const list = ordered(visible());
  S.shown = list.map((t) => t.id);
  h += `<div class="q-list" role="listbox" aria-label="Updates">`;
  if (!list.length) {
    h += S.search ? `<div class="q-empty"><b>No update has this name</b>Flare searches the names of all ${live().length} updates.</div>` : `<div class="q-empty"><b>Nothing ${S.tab === "urgent" ? "urgent" : "here"}</b>You fixed or ignored every update of this list.</div>`;
  }
  let lastReason = null;
  list.forEach((t) => {
    if (t.reason !== lastReason) {
      lastReason = t.reason;
      const r = REASONS[t.reason];
      h += `<div class="grp ${r.tone}">${esc(r.label)} <span class="n num">${list.filter((x) => x.reason === t.reason).length}</span></div>`;
    }
    const fixed = S.check[t.id] === "fixed";
    h += `<button class="row ${fixed ? "fixed" : ""}" role="option" data-act="row" data-id="${t.id}" aria-selected="${S.view === "thing" && S.sel === t.id}">${tileHTML(t.tile)}<span class="name">${esc(t.name)}</span><span class="eff">${fixed ? ic("check") + "Fixed" : esc(t.short)}</span></button>`;
  });
  if (!S.search) h += `<button class="q-link" data-act="ignored">${ic("eye-off")}Ignored <span class="n num">${IGNORED.length}</span><span class="go">${ic("chevron-right")}</span></button>`;
  h += `</div>` + footHTML() + `</aside>`;
  return h;
}

function footHTML() {
  const on = S.view === "status";
  if (S.scanning) return `<footer class="q-foot"><button class="state" data-act="status" aria-pressed="${on}"><span class="ring"></span><span>Scanning</span></button></footer>`;
  if (S.scenario === "problem") return `<footer class="q-foot warn"><div class="notice ${on ? "on" : ""}">${ic("triangle-alert", "warn-i")}<div class="notice-body"><button class="notice-text" data-act="status">The vulnerability data is 16 days old</button><button class="text-btn" data-act="status">Learn more</button></div></div></footer>`;
  return `<footer class="q-foot"><button class="state" data-act="status" aria-pressed="${on}" title="Flare status"><span class="lamp"></span><span>Flare is working. Checked 2 min ago</span></button></footer>`;
}

// The pane part.

function cmdHTML(c, key, clip) {
  const done = S.copied === key;
  const where = c.folder ? `<p class="where">In <span class="mono">${esc(c.folder)}</span></p>` : "";
  return `${where}<div class="cmd ${clip ? "clip" : ""}"><code>${esc(c.cmd)}</code><button class="btn ${done ? "done" : ""}" data-act="copy" data-key="${key}" data-text="${esc(c.folder ? `cd '${c.folder}' && ${c.cmd}` : c.cmd)}">${done ? ic("check") + "Copied" : ic("copy") + "Copy"}</button></div>`;
}

function flawsHTML(t) {
  if (!t.flaws.length) return "";
  const c = t.counts, all = S.all.has("flaws:" + t.id);
  let h = `<section class="sec"><h3>${S.check[t.id] === "fixed" ? "Fixed" : "Fixes"} ${plural(c.total, "flaw")}</h3><div class="chips">`;
  if (c.exploited) h += `<span class="chip attack">${c.exploited} used in real attacks</span>`;
  if (c.likely) h += `<span class="chip">${c.likely} likely soon</span>`;
  if (c.critical) h += `<span class="chip">${c.critical} critical</span>`;
  if (c.high) h += `<span class="chip">${c.high} high</span>`;
  if (c.medium + c.low) h += `<span class="chip">${c.medium + c.low} lower</span>`;
  h += `</div>`;
  (all ? t.flaws : t.flaws.slice(0, 5)).forEach((f) => {
    const level = f.level[0].toUpperCase() + f.level.slice(1);
    h += `<div class="flaw"><span class="lv ${f.exploited ? "exploited" : f.level}"></span><span class="ttl">${esc(f.title)}</span><button class="out" data-act="link" data-what="the advisory of ${f.id}" title="Open the advisory">${ic("arrow-up-right")}</button><span class="meta">${level}${f.exploited ? ' &nbsp; <span class="x">Used in real attacks</span>' : f.likely ? " &nbsp; Likely to be used soon" : ""} &nbsp; <span class="mono">${f.id}</span>${f.fixed ? ` &nbsp; fixed in ${esc(f.fixed)}` : ""}</span></div>`;
  });
  if (t.flaws.length > 5) h += `<button class="more-link" data-act="all" data-key="flaws:${t.id}">${all ? "Show the first 5" : `Show all ${t.flaws.length} flaws`}</button>`;
  return h + `</section>`;
}

function pkgHTML(p) {
  let tag = "";
  if (p.malicious) tag = `<span class="x">Malicious</span>`;
  else if (!p.to) tag = "no fix";
  if (p.via) tag += `${tag ? " &nbsp; " : ""}via ${esc(p.via)}`;
  if (p.line) tag += `${tag ? " &nbsp; " : ""}line ${p.line}`;
  if (p.dev) tag += `${tag ? " &nbsp; " : ""}dev only`;
  return `<span class="p mono">${esc(p.name)} <span class="v">${esc(p.from)}${p.to ? " → " + esc(p.to) : ""}</span></span><span class="tag">${tag}</span>`;
}

function planHTML(t) {
  const allF = S.all.has("folders:" + t.id);
  const folders = allF ? t.plan : t.plan.slice(0, 6);
  let h = `<section class="sec"><h3>Fix plan <span class="right">${t.plan.length > 1 ? plural(t.plan.length, "folder") : plural(t.plan[0].steps.length, "step")}</span></h3>`;
  folders.forEach((f, fi) => {
    const fk = `fold:${t.id}:${fi}`, fo = isOpen(fk, f.open);
    h += `<div class="fold ${fo ? "open" : ""}"><button class="fold-head" data-act="fold" data-key="${fk}" data-def="${f.open ? 1 : 0}">${ic("folder")}<span class="ttl">${esc(f.path)}<small>${esc(f.tool)}</small></span><span class="cnt">${plural(f.steps.length, "step")}</span>${ic("chevron-right", "chev")}</button>`;
    if (fo) {
      h += `<div class="fold-body">`;
      f.steps.forEach((s, si) => {
        const sk = `step:${t.id}:${fi}:${si}`, so = isOpen(sk, s.open);
        h += `<div class="step ${so ? "open" : ""}"><button class="step-head" data-act="fold" data-key="${sk}" data-def="${s.open ? 1 : 0}"><span class="no ${s.tone || ""}">${si + 1}</span><span class="ttl">${esc(s.title)}</span><span class="cnt">${plural(s.packages.length, "package")}</span>${ic("chevron-right", "chev")}</button>`;
        if (so) {
          h += `<div class="step-body">`;
          (s.notes || []).forEach((n) => { h += `<p>${esc(n)}</p>`; });
          if (s.warn) h += `<p class="warnline">${esc(s.warn)}</p>`;
          (s.commands || []).forEach((c, ci) => { h += cmdHTML({ cmd: c, folder: "~/dev/" + f.path }, `${sk}:${ci}`, c.length > 220); });
          (s.checks || []).forEach((c, ci) => { h += `<p class="where">Then check:</p>` + cmdHTML({ cmd: c }, `${sk}:k${ci}`); });
          const allP = S.all.has("pkgs:" + sk);
          h += `<div class="pkgs">${(allP ? s.packages : s.packages.slice(0, 6)).map(pkgHTML).join("")}</div>`;
          if (s.packages.length > 6) h += `<button class="more-link" data-act="all" data-key="pkgs:${sk}">${allP ? "Show the first 6" : `Show all ${s.packages.length} packages`}</button>`;
          h += `</div>`;
        }
        h += `</div>`;
      });
      h += `<p class="closing">${esc(f.closing)}</p></div>`;
    }
    h += `</div>`;
  });
  if (t.plan.length > 6) h += `<button class="more-link" data-act="all" data-key="folders:${t.id}">${allF ? "Show the first 6 folders" : `Show ${t.plan.length - 6} more folders`}</button>`;
  return h + `<p class="quiet">Flare never runs a command.</p></section>`;
}

function dockerHTML(t) {
  const d = t.docker;
  let h = `<section class="sec">`;
  d.sections.forEach((sec) => {
    h += `<div class="dk-sec">${esc(sec.title)}</div>`;
    sec.entries.forEach((e) => {
      const open = S.entry === e.id;
      h += `<div class="entry ${open ? "open" : ""}"><button class="entry-head" data-act="entry" data-id="${e.id}"><span class="ttl">${esc(e.title)}</span><span class="eff">${esc(e.effort)}</span>${ic("chevron-right", "chev")}<span class="meta"><b class="${e.tone}">${esc(e.word)}</b> &nbsp; ${esc(e.meta)}</span></button>`;
      if (open) {
        h += `<div class="entry-body">`;
        (e.commands || []).forEach((c, ci) => { h += cmdHTML(c, `${e.id}:${ci}`); });
        (e.steps || []).forEach((s) => { h += `<p>${esc(s)}</p>`; });
        h += `<div class="entry-tools"><button class="btn" data-act="entry-check">${ic("rotate-cw")}Check again</button><button class="btn" data-act="entry-ignore" data-name="${esc(e.title)}">${ic("eye-off")}Ignore</button><span class="quiet" style="margin:4px 0 0 6px">${plural(e.flaws, "flaw")}</span></div></div>`;
      }
      h += `</div>`;
    });
  });
  const n = d.notChecked, nOpen = S.entry === "nc";
  h += `<div class="dk-sec">Not checked</div><div class="entry ${nOpen ? "open" : ""}"><button class="entry-head" data-act="entry" data-id="nc"><span class="ttl">${esc(n.title)}</span><span class="eff"></span>${ic("chevron-right", "chev")}<span class="meta">${esc(n.meta)}</span></button>`;
  if (nOpen) h += `<div class="entry-body"><p>Pull the image, and the next scan checks it.</p>${cmdHTML({ cmd: n.cmd }, "nc:0")}</div>`;
  return h + `</div><p class="quiet">Flare never runs a command.</p></section>`;
}

function checkBanner(t) {
  const c = S.check[t.id];
  if (!c || c === "checking") return "";
  if (c === "fixed") return `<div class="banner ok">${ic("circle-check")}<span class="txt"><b>Fixed</b><small>Flare checked again and no longer finds a flaw here.</small></span></div>`;
  if (c === "partly") return `<div class="banner mid">${ic("circle-alert")}<span class="txt"><b>Updated, but not all fixed</b><small>Flare checked again. ${t.kind === "docker" ? "2 of 5 images" : "14 of " + t.counts.total + " flaws"} are still open.</small></span></div>`;
  return `<div class="banner bad">${ic("circle-x")}<span class="txt"><b>Not fixed yet</b><small>Flare checked again and still finds every flaw.</small></span></div>`;
}

function thingPane(t) {
  const r = REASONS[t.reason];
  const firstOfAll = inTab("urgent").length && ordered(inTab("urgent"))[0].id === t.id;
  let h = `<div class="pane-scroll fade"><div class="p-head">${tileHTML(t.tile, true)}<div class="txt">${firstOfAll ? '<div class="eyebrow">Do this first</div>' : ""}<h2 class="p-title">${esc(t.title)}</h2><div class="p-sub">${esc(t.sub)}${t.notes ? ` &nbsp; <a data-act="link" data-what="the release notes">Release notes</a>` : ""}${t.editor ? ` &nbsp; <a data-act="link" data-what="the folder in your editor">Open in editor</a>` : ""}${t.dependabot ? ` &nbsp; <a data-act="link" data-what="Dependabot on GitHub">Dependabot</a>` : ""}</div></div></div>`;
  h += checkBanner(t);
  const fixed = S.check[t.id] === "fixed";
  if (!fixed) h += `<div class="why ${r.tone}"><span class="label">${ic(r.icon)}${esc(r.label)}</span><span class="effort">${ic("clock")}${esc(t.effort)}</span><p>${esc(r.line)}</p>${t.detail ? `<p>${esc(t.detail)}</p>` : ""}</div>`;
  if (fixed) h += "";
  else if (t.kind === "repo") h += planHTML(t);
  else if (t.kind === "docker") h += dockerHTML(t);
  else {
    h += `<section class="sec"><h3>How to fix</h3>`;
    if (t.steps) h += `<ol class="steps">${t.steps.map((s) => `<li>${esc(s)}</li>`).join("")}</ol>`;
    (t.commands || []).forEach((c, i) => { h += cmdHTML(c, `${t.id}:${i}`); });
    if (t.commands) h += `<p class="quiet">Flare never runs a command.</p>`;
    h += `</section>`;
  }
  h += flawsHTML(t) + `</div>`;

  const c = S.check[t.id];
  h += `<footer class="actions">`;
  if (c !== "fixed") h += `<button class="ghost" data-act="ignore" title="Ignore (⌘I)">${ic("eye-off")}Ignore</button>`;
  h += c === "checking" ? `<span class="ghost"><span class="ring"></span>Checking</span>` : c === "fixed" ? "" : `<button class="ghost" data-act="check" title="Check again (⌘K)">${ic("rotate-cw")}Check again</button>`;
  h += `<span class="gap"></span>`;
  if (c === "fixed") h += `<button class="primary" data-act="next">Next<span class="key">${ic("corner-down-left")}</span></button>`;
  else if (t.open) h += `<button class="primary" data-act="primary" data-what="${esc(t.open.label.replace("Open ", ""))}">${esc(t.open.label)}<span class="key">${ic("corner-down-left")}</span></button>`;
  else {
    h += `<span class="split"><button class="primary" data-act="primary" data-what="Claude with the fix plan as a prompt">${ic("sparkles")}Open in Claude</button><button class="caret" data-act="claude-menu" title="More">${ic("chevron-up")}</button></span>`;
  }
  return h + `</footer>`;
}

function statusPane() {
  const s = STATUS[S.scenario === "problem" ? "problem" : "ok"];
  let h = `<div class="pane-scroll fade"><div class="p-head"><span class="tile lg flat" style="--a:var(--${s.tone === "ok" ? "ok" : "attack"})">${ic(s.tone === "ok" ? "shield-check" : "triangle-alert")}</span><div class="txt"><h2 class="p-title">${s.verdict}</h2><div class="p-sub">${s.line}</div></div></div>`;
  h += `<dl class="kv">${s.rows.map((r) => `<div><dt>${r[0]}</dt><dd class="${r[2] || ""}">${r[1]}</dd></div>`).join("")}</dl>`;
  const folds = (title, items, pfx) => {
    if (!items.length) return "";
    let x = `<section class="sec"><h3>${title}</h3>`;
    items.forEach((it, i) => {
      const k = `${pfx}:${i}`, o = isOpen(k, false), raw = it[it.length - 1];
      x += `<div class="fold wrap ${o ? "open" : ""}"><button class="fold-head" data-act="fold" data-key="${k}" data-def="0"><span class="ttl">${esc(it[0])}${it.length === 3 ? `<small>${esc(it[1])}</small>` : ""}</span>${ic("chevron-right", "chev")}</button>${o ? `<pre class="raw">${esc(raw)}</pre>` : ""}</div>`;
    });
    return x + `</section>`;
  };
  h += folds("Problems", s.problems, "prob") + folds("What Flare did not check", s.notChecked, "nc") + `</div>`;
  h += `<footer class="actions"><button class="ghost" data-act="copy" data-key="tech" data-text="Flare status, test data">${S.copied === "tech" ? ic("check") + "Copied" : ic("copy") + "Copy the technical details"}</button><span class="gap"></span><button class="second" data-act="scan">${ic("refresh-cw")}Scan now</button></footer>`;
  return h;
}

function calmPane() {
  if (S.scenario === "first") return `<div class="rest"><span class="ring big"></span><h2>Flare is checking your Mac for the first time</h2><p>It reads your apps, your tools, your code folders and your Docker images. Your list stays on this Mac.</p></div>`;
  return `<div class="rest">${MARK("bigmark")}<h2>All clear</h2><p>Flare found nothing to fix on your Mac or in your code. It checks again when something changes.</p><div class="facts"><span>${ic("check")}Apps and tools</span><span>${ic("check")}4 code folders</span><span>${ic("check")}Docker images</span></div></div>`;
}

function paneHTML() {
  let inner;
  if (S.view === "status") inner = statusPane();
  else if (S.scenario === "first" || S.scenario === "clear") inner = calmPane();
  else {
    const t = byId(S.sel);
    inner = t ? thingPane(t) : `<div class="rest"><h2>Nothing is selected</h2><p>Select an update in the list to see its fix.</p></div>`;
  }
  return `<main class="pane">${inner}</main>`;
}

function overlays() {
  let h = "";
  if (S.menu === "more") h += `<div class="menu"><button data-act="menu" data-what="settings">${ic("settings")}Settings…<span class="k">⌘,</span></button><button data-act="ignored">${ic("eye-off")}Ignored updates</button><button data-act="surface">${ic(S.surface === "panel" ? "pin" : "picture-in-picture-2")}${S.surface === "panel" ? "Keep open in a window" : "Back to the menu bar"}</button><hr><button data-act="menu" data-what="quit">${ic("power")}Quit Flare<span class="k">⌘Q</span></button></div>`;
  if (S.menu === "claude") h += `<div class="menu up"><button data-act="copy" data-key="prompt" data-text="${esc(PROMPT)}">${ic("copy")}Copy prompt</button></div>`;
  if (S.toast) h += `<div class="toast ${S.toast.undo ? "" : "plain"}">${ic(S.toast.icon || "info")}<span>${esc(S.toast.text)}</span>${S.toast.undo ? `<button class="text-btn" data-act="undo">Undo</button>` : ""}</div>`;
  return h;
}

// The draw of the whole panel.

const root = document.getElementById("flare");
function render(keepPane) {
  const ql = root.querySelector(".q-list"), ps = root.querySelector(".pane-scroll");
  const qTop = ql ? ql.scrollTop : 0, pTop = ps ? ps.scrollTop : 0;
  const hadFocus = document.activeElement && document.activeElement.id === "q";
  root.className = `flare ${S.surface === "window" ? "window" : ""}`;
  root.innerHTML = (S.surface === "window" ? `<div class="titlebar"><span class="lights"><i></i><i></i><i></i></span><span>Flare</span></div>` : "") + queueHTML() + paneHTML() + overlays();
  const ql2 = root.querySelector(".q-list"), ps2 = root.querySelector(".pane-scroll");
  if (ql2) ql2.scrollTop = qTop;
  if (ps2 && (keepPane || !S.drawn)) { ps2.scrollTop = keepPane ? pTop : 0; ps2.classList.remove("fade"); }
  S.drawn = true;
  const q = document.getElementById("q");
  if (q && (hadFocus || S.focusSearch)) { q.focus(); q.setSelectionRange(q.value.length, q.value.length); S.focusSearch = false; }
  const sel = root.querySelector('.row[aria-selected="true"]');
  if (sel && !keepPane) sel.scrollIntoView({ block: "nearest" });
  document.querySelectorAll("[data-pick]").forEach((b) => b.setAttribute("aria-pressed", String(S[b.dataset.pick] === b.dataset.value)));
  document.querySelectorAll(".schemed").forEach((el) => { el.classList.toggle("scheme-dark", S.scheme === "dark"); el.classList.toggle("scheme-light", S.scheme === "light"); });
  const mb = document.querySelector(".mb-flare");
  fit();
  if (mb) { mb.classList.toggle("on", S.surface === "panel"); mb.querySelector(".dot").hidden = !(S.scenario !== "clear" && S.scenario !== "first" && inTab("urgent").length); }
}

function toast(text, opts) {
  clearTimeout(toastTimer);
  S.toast = Object.assign({ text }, opts || {});
  toastTimer = setTimeout(() => { S.toast = null; S.undo = null; render(true); }, S.toast.undo ? 5000 : 2400);
}
function selectFirst() { const l = ordered(visible()); S.sel = l.length ? l[0].id : null; S.view = "thing"; }
function move(d) {
  if (S.view !== "thing" || !S.shown.length) { selectFirst(); return; }
  const i = S.shown.indexOf(S.sel);
  S.sel = S.shown[Math.max(0, Math.min(S.shown.length - 1, i + d))];
}
function copy(text) { try { navigator.clipboard.writeText(text).catch(() => {}); } catch (e) { /* With no clipboard, the prototype still says Copied, because it only shows the look. */ } }

const ACT = {
  tab(el) { S.tab = el.dataset.tab; S.search = null; S.list = "things"; selectFirst(); },
  row(el) { S.sel = el.dataset.id; S.view = "thing"; },
  ignore() {
    const t = byId(S.sel); if (!t) return;
    const i = S.shown.indexOf(t.id); S.gone.push(t.id);
    S.sel = S.shown[i + 1] || S.shown[i - 1] || null; S.undo = t.id;
    toast(`${t.name} ignored`, { undo: true, icon: "eye-off" });
  },
  undo() { S.gone = S.gone.filter((x) => x !== S.undo); if (S.undo) { S.sel = S.undo; S.tab = byId(S.undo).tab; } S.toast = null; S.undo = null; },
  check() {
    const t = byId(S.sel); if (!t) return; const id = t.id;
    S.check[id] = "checking";
    setTimeout(() => { S.check[id] = t.check || "not"; render(S.sel === id); }, 1300);
    return true;
  },
  next() { const i = S.shown.indexOf(S.sel); const id = S.sel; S.gone.push(id); delete S.check[id]; DONE.unshift({ name: byId(id).name, when: "Fixed just now", tile: byId(id).tile }); S.sel = S.shown[i + 1] || S.shown[i - 1] || null; },
  copy(el) { copy(el.dataset.text); S.copied = el.dataset.key; S.menu = null; if (el.dataset.key === "prompt") toast("Prompt copied", { icon: "check" }); setTimeout(() => { if (S.copied === el.dataset.key) { S.copied = null; render(true); } }, 2000); return true; },
  primary(el) { toast(`The app opens ${el.dataset.what}`, { icon: "arrow-up-right" }); return true; },
  link(el) { toast(`The app opens ${el.dataset.what}`, { icon: "arrow-up-right" }); return true; },
  "claude-menu"() { S.menu = S.menu === "claude" ? null : "claude"; return true; },
  fold(el) { toggle(el.dataset.key, el.dataset.def === "1"); return true; },
  all(el) { if (S.all.has(el.dataset.key)) S.all.delete(el.dataset.key); else S.all.add(el.dataset.key); return true; },
  entry(el) { S.entry = S.entry === el.dataset.id ? null : el.dataset.id; return true; },
  "entry-check"() { toast("The app checks the Docker images again", { icon: "rotate-cw" }); return true; },
  "entry-ignore"(el) { toast(`Ignored: ${el.dataset.name}`, { icon: "eye-off" }); return true; },
  status() { S.view = S.view === "status" ? "thing" : "status"; },
  more() { S.menu = S.menu === "more" ? null : "more"; return true; },
  menu(el) { S.menu = null; toast(el.dataset.what === "settings" ? "The app opens the Settings window" : "The app quits", { icon: "info" }); return true; },
  ignored() { S.menu = null; if (S.scenario === "clear") S.scenario = "updates"; S.list = "ignored"; S.search = null; return true; },
  back() { S.list = "things"; return true; },
  showagain(el) { const i = IGNORED.findIndex((g) => g.id === el.dataset.id); const g = IGNORED.splice(i, 1)[0]; toast(`${g.name} shows again after the next scan`, { icon: "eye" }); return true; },
  scan() { if (S.scanning) return true; S.scanning = true; setTimeout(() => { S.scanning = false; render(true); }, 2600); return true; },
  search() { S.search = S.search === null ? "" : null; S.focusSearch = S.search !== null; S.list = "things"; if (S.search === null) selectFirst(); return true; },
  update() { toast("The app installs Flare 0.5.0 and opens again", { icon: "circle-arrow-up" }); S.update = false; return true; },
  surface() { S.surface = S.surface === "panel" ? "window" : "panel"; S.menu = null; return true; },
};

root.addEventListener("click", (e) => {
  const el = e.target.closest("[data-act]");
  if (!el) { if (S.menu) { S.menu = null; render(true); } return; }
  const act = el.dataset.act;
  if (act !== "more" && act !== "claude-menu" && act !== "copy" && act !== "surface" && act !== "menu" && act !== "ignored") S.menu = null;
  const keep = ACT[act](el);
  render(!!keep);
});
root.addEventListener("input", (e) => {
  if (e.target.id !== "q") return;
  S.search = e.target.value; selectFirst(); render();
});
document.addEventListener("keydown", (e) => {
  const typing = document.activeElement && document.activeElement.id === "q";
  const inPage = document.activeElement && document.activeElement.closest && document.activeElement.closest(".controls");
  if (inPage) return;
  const k = e.key;
  if (k === "Escape") { if (S.menu) S.menu = null; else if (S.search !== null) { S.search = null; selectFirst(); } else if (S.view === "status") S.view = "thing"; else return; render(true); return; }
  if (k === "ArrowDown" || k === "ArrowUp") { e.preventDefault(); move(k === "ArrowDown" ? 1 : -1); render(); return; }
  if (k === "Enter") { const b = root.querySelector(".actions .primary"); if (b) { e.preventDefault(); b.click(); } return; }
  if (typing) return;
  if (k === "/" || ((e.metaKey || e.ctrlKey) && k === "f")) { e.preventDefault(); if (S.search === null) ACT.search(); else S.focusSearch = true; render(true); return; }
  if (k === "1" || k === "2" || k === "3") { ACT.tab({ dataset: { tab: ["urgent", "high", "low"][Number(k) - 1] } }); render(); return; }
  if ((e.metaKey || e.ctrlKey) && k === "i") { e.preventDefault(); ACT.ignore(); render(); return; }
  if ((e.metaKey || e.ctrlKey) && k === "k") { e.preventDefault(); ACT.check(); render(true); return; }
  if ((e.metaKey || e.ctrlKey) && k === "z") { if (S.undo) { e.preventDefault(); ACT.undo(); render(); } }
});

// The controls of the page, outside the panel.
document.querySelectorAll("[data-pick]").forEach((b) => b.addEventListener("click", () => {
  S[b.dataset.pick] = b.dataset.value;
  if (b.dataset.pick === "scenario") { S.view = "thing"; S.list = "things"; S.search = null; S.menu = null; S.tab = "urgent"; selectFirst(); }
  render();
}));

// A box with data-fit holds a drawing of a fixed size. A wide box gives the
// stage its whole width; a narrow one shows the drawing smaller, and the
// stage then drops the empty desk at the left of the panel.
function fit() {
  document.querySelectorAll("[data-fit]").forEach((box) => {
    const inner = box.firstElementChild, hgt = Number(box.dataset.h), stage = box.classList.contains("stage-box");
    let w = Number(box.dataset.fit);
    if (stage) w = box.clientWidth >= w ? box.clientWidth : (S.surface === "window" ? 888 : 808);
    const s = Math.min(1, box.clientWidth / w);
    inner.style.transform = `scale(${s})`; inner.style.transformOrigin = "top left"; inner.style.width = w + "px";
    box.style.height = Math.round(hgt * s) + "px";
  });
}
window.addEventListener("resize", fit);

// A plain name after # opens one state, for a link or a picture:
// #repo, #mono, #docker, #browser, #tool, #status, #ignored, #clear, #first,
// #problem, #fixed, #menu, #claude, #search, #high, #low, #toast, #allflaws,
// with -light, -dark or -window added. For pictures, #bare shows only the
// desk with the panel, and #gallery shows only the other windows.
function route() {
  const parts = location.hash.replace("#", "").split("-").filter(Boolean);
  const named = (n) => THINGS.find((t) => t.name === n).id;
  parts.forEach((p) => {
    if (p === "light" || p === "dark") S.scheme = p;
    else if (p === "window") S.surface = "window";
    else if (p === "clear" || p === "first" || p === "problem") S.scenario = p;
    else if (p === "repo") S.sel = named("web");
    else if (p === "mono") S.sel = named("platform");
    else if (p === "docker") { S.sel = named("Docker images"); S.entry = "d3"; }
    else if (p === "browser") S.sel = named("Example Browser");
    else if (p === "tool") S.sel = named("node 26");
    else if (p === "status") S.view = "status";
    else if (p === "ignored") S.list = "ignored";
    else if (p === "fixed") { S.sel = named("Example Editor"); S.check[S.sel] = "fixed"; }
    else if (p === "menu") S.menu = "more";
    else if (p === "search") { S.search = "ex"; selectFirst(); }
    else if (p === "high" || p === "low") { S.tab = p; selectFirst(); }
    else if (p === "toast") { S.toast = { text: "macOS ignored", undo: true, icon: "eye-off" }; }
    else if (p === "bare") document.body.classList.add("bare");
    else if (p === "gallery") document.body.classList.add("only-gallery");
    else if (p === "claude") S.menu = "claude";
    else if (p === "allflaws") S.all.add("flaws:" + S.sel);
  });
}

S.scheme = document.documentElement.dataset.theme || (window.matchMedia && window.matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark");
selectFirst();
route();
render();
fit();
