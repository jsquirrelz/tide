// Functions serialized into the page with Function.prototype.toString. Each
// one is self-contained and returns counts, identities and rendered figures;
// log text never leaves the browser.

/**
 * Every selector, label or route the drivers rely on, with the frontend or
 * router file that defines it. test/contract.test.mjs keeps this list honest.
 */
export const SOURCE_CONTRACT = [
  { use: "workbench route", file: "dashboard/web/src/main.tsx", token: 'window.location.pathname === "/workbench"' },
  { use: "Scope selection status", file: "dashboard/web/src/workbench/Workbench.tsx", token: 'aria-label="Scope selection"' },
  { use: "absent selection text", file: "dashboard/web/src/workbench/Workbench.tsx", token: '"Resource absent from this snapshot"' },
  { use: "Project selector", file: "dashboard/web/src/workbench/Workbench.tsx", token: 'aria-label="Project and namespace"' },
  { use: "run summary", file: "dashboard/web/src/workbench/Workbench.tsx", token: 'className="tide-run-summary"' },
  { use: "Refresh button", file: "dashboard/web/src/workbench/Workbench.tsx", token: ">Refresh</button>" },
  { use: "link/snapshot alert", file: "dashboard/web/src/workbench/Workbench.tsx", token: 'role="alert" className="tide-error"' },
  { use: "pane pin label", file: "dashboard/web/src/workbench/Workbench.tsx", token: 'aria-label={`${p.pin ? "Unpin" : "Pin"} ${p.type} scope`}' },
  { use: "pane scope label", file: "dashboard/web/src/workbench/Workbench.tsx", token: 'className="tide-panel__scope"' },
  { use: "Project UID mismatch text", file: "dashboard/web/src/workbench/identity.ts", token: "Project UID does not match the run in inventory" },
  { use: "Project replaced text", file: "dashboard/web/src/workbench/useProjectSnapshot.ts", token: "Project identity changed; select the current run from the Project browser" },
  { use: "pane sections", file: "dashboard/web/src/workbench/DockLayout.tsx", token: 'aria-label={p.type} className="tide-panel"' },
  { use: "pane body", file: "dashboard/web/src/workbench/DockLayout.tsx", token: 'className="tide-panel__body"' },
  { use: "mobile pane access", file: "dashboard/web/src/workbench/DockLayout.tsx", token: 'aria-label="Pane access"' },
  { use: "Layout menu", file: "dashboard/web/src/workbench/DockLayout.tsx", token: 'aria-expanded={menu}>Layout</button>' },
  { use: "Review preset", file: "dashboard/web/src/workbench/DockLayout.tsx", token: '["Default", "Monitor", "Debug", "Review"]' },
  { use: "Review preset panes", file: "dashboard/web/src/workbench/layout.ts", token: '["explorer", "workflow", "evidence", "budget", "deliverables", "activity"]' },
  { use: "scope tree", file: "dashboard/web/src/workbench/ScopeExplorer.tsx", token: 'role="tree" aria-label="Stage scopes"' },
  { use: "tree items", file: "dashboard/web/src/workbench/ScopeExplorer.tsx", token: 'role="treeitem"' },
  { use: "agent table", file: "dashboard/web/src/workbench/AgentRoster.tsx", token: 'className="tide-agent-table"' },
  { use: "Pod source button", file: "dashboard/web/src/workbench/AgentRoster.tsx", token: "title={pod.name}" },
  { use: "archived Job cell", file: "dashboard/web/src/workbench/AgentRoster.tsx", token: "<>Archived Job<small>Live logs unavailable</small></>" },
  { use: "row role", file: "dashboard/web/src/workbench/AgentRoster.tsx", token: "<small>Role: {row.role}</small>" },
  { use: "log console", file: "dashboard/web/src/workbench/LogConsole.tsx", token: 'className="tide-log-console"' },
  { use: "log stream state", file: "dashboard/web/src/workbench/LogConsole.tsx", token: 'aria-label="Log stream state"' },
  { use: "log viewport", file: "dashboard/web/src/workbench/LogConsole.tsx", token: 'className="tide-log-viewport"' },
  { use: "retained line count", file: "dashboard/web/src/workbench/LogConsole.tsx", token: "{lines.length} retained lines" },
  { use: "Reconnect button", file: "dashboard/web/src/workbench/LogConsole.tsx", token: "stream.reconnect(); }}>Reconnect</button>" },
  { use: "Follow checkbox", file: "dashboard/web/src/workbench/LogConsole.tsx", token: "onChange={e => setFollow(e.target.checked)} />Follow</label>" },
  { use: "terminal state text", file: "dashboard/web/src/workbench/LogConsole.tsx", token: '"source-error" ? "Source error"' },
  { use: "Activity state", file: "dashboard/web/src/workbench/ActivityPane.tsx", token: 'aria-label="Activity state"' },
  { use: "Activity list", file: "dashboard/web/src/workbench/ActivityPane.tsx", token: 'aria-label="Domain activity"' },
  { use: "Pause activity", file: "dashboard/web/src/workbench/ActivityPane.tsx", token: '"Follow activity" : "Pause activity"' },
  { use: "event log button", file: "dashboard/web/src/workbench/ActivityPane.tsx", token: "View {source.container} logs" },
  { use: "Project accounting", file: "dashboard/web/src/workbench/BudgetPane.tsx", token: 'aria-label="Project accounting"' },
  { use: "accounting labels", file: "dashboard/web/src/workbench/BudgetPane.tsx", token: "<dt>Project recorded charges</dt>" },
  { use: "unknown-cost label", file: "dashboard/web/src/workbench/BudgetPane.tsx", token: "<dt>Unknown-cost dispatches</dt>" },
  { use: "role charges", file: "dashboard/web/src/workbench/BudgetPane.tsx", token: 'aria-label="Recorded charges by role"' },
  { use: "unattributed label", file: "dashboard/web/src/workbench/BudgetPane.tsx", token: "<dt>Unattributed</dt>" },
  { use: "envelopes", file: "dashboard/web/src/workbench/BudgetPane.tsx", token: 'aria-label="Budget ancestors"' },
  { use: "budget hold", file: "dashboard/web/src/workbench/BudgetPane.tsx", token: "Budget hold active" },
  { use: "approval handoff", file: "dashboard/web/src/workbench/ApprovalHandoff.tsx", token: 'aria-label="Approval command"' },
  { use: "approval actor", file: "dashboard/web/src/workbench/ApprovalHandoff.tsx", token: 'aria-label="Approval actor"' },
  { use: "exact command", file: "dashboard/web/src/workbench/ApprovalHandoff.tsx", token: 'aria-label="Exact approval command"' },
  { use: "revision approval text", file: "dashboard/web/src/workbench/NativeScopeInspection.tsx", token: "<p>Revision approval: {" },
  { use: "artifact provenance", file: "dashboard/web/src/components/ArtifactViewer.tsx", token: 'aria-label="Artifact provenance"' },
  { use: "artifact tabs", file: "dashboard/web/src/components/ArtifactViewer.tsx", token: 'aria-label="Artifact files"' },
  { use: "artifact state", file: "dashboard/web/src/components/ArtifactViewer.tsx", token: 'data-testid="artifact-state-available"' },
  { use: "projects API", file: "cmd/dashboard/router.go", token: 'r.Get("/projects/{name}", ph.Get)' },
  { use: "dispatches API", file: "cmd/dashboard/router.go", token: 'r.Get("/projects/{name}/dispatches", dispatchesHandler.Get)' },
  { use: "scopes API", file: "cmd/dashboard/router.go", token: 'r.Get("/projects/{name}/scopes", dispatchesHandler.GetScopes)' },
  { use: "activity API", file: "cmd/dashboard/router.go", token: 'r.Get("/projects/{name}/activity", dispatchesHandler.GetActivity)' },
  { use: "budget API", file: "cmd/dashboard/router.go", token: 'r.Get("/projects/{name}/budget", dispatchesHandler.GetBudget)' },
  { use: "inspector API", file: "cmd/dashboard/router.go", token: 'r.Get("/projects/{name}/inspector", dispatchesHandler.GetInspector)' },
  { use: "artifacts API", file: "cmd/dashboard/router.go", token: 'r.Get("/nodes/{kind}/{name}/artifacts", ah.Get)' },
  { use: "dispatch-log SSE", file: "cmd/dashboard/router.go", token: 'r.Get("/projects/{name}/dispatch-log", dispatchLogs.ServeHTTP)' },
  { use: "SSE terminal ended", file: "cmd/dashboard/api/dispatch_logs.go", token: 'writeSSEEvent(w, f, "ended", "{}")' },
  { use: "missing Pod error", file: "cmd/dashboard/api/dispatch_logs.go", token: '"pod identity unavailable or changed"' },
  { use: "inventory conflict 409", file: "cmd/dashboard/api/dispatches.go", token: "writeError(w, http.StatusConflict, errDispatchMembershipChanged.Error())" },
  { use: "inventory unavailable 503", file: "cmd/dashboard/api/dispatches.go", token: '"dispatch inventory recheck unavailable"' },
  { use: "legacy plan link", file: "dashboard/web/src/App.tsx", token: "window.location.hash.match(/^#\\/plan\\/([^/]+)/)" },
  { use: "legacy graph node", file: "dashboard/web/src/components/TideNodeShell.tsx", token: "data-testid={`tide-node-${kind}`}" },
  { use: "legacy node label", file: "dashboard/web/src/components/TideNodeShell.tsx", token: "const base = `${KIND_LABEL[kind]} ${name}, status ${status}`;" },
  { use: "legacy node clickable", file: "dashboard/web/src/components/TideNodeShell.tsx", token: 'data-clickable={clickable ? "true" : "false"}' },
  { use: "legacy planning view", file: "dashboard/web/src/components/PlanningDAGView.tsx", token: 'data-testid="planning-dag-view"' },
  { use: "legacy execution view", file: "dashboard/web/src/components/ExecutionDAGView.tsx", token: 'data-testid="execution-dag-view"' },
  { use: "legacy node panel", file: "dashboard/web/src/components/NodeDetailPanel.tsx", token: 'data-testid="node-detail-panel"' },
  { use: "legacy panel heading", file: "dashboard/web/src/components/NodeDetailPanel.tsx", token: "{kind}/{name}" },
  { use: "legacy artifact error state", file: "dashboard/web/src/components/ArtifactViewer.tsx", token: 'testId="artifact-state-error"' },
  { use: "Project picker", file: "dashboard/web/src/components/ProjectPicker.tsx", token: 'data-testid="project-picker-trigger"' },
  { use: "Project picker option", file: "dashboard/web/src/components/ProjectPicker.tsx", token: "const id = `${p.namespace}/${p.name}`;" },
  { use: "legacy disclosure", file: "dashboard/web/src/workbench/legacy.ts", token: '"Legacy project: execution retains Milestone → Phase → Plan hierarchy"' },
  { use: "explorer disclosure", file: "dashboard/web/src/workbench/Workbench.tsx", token: '<p className="tide-muted">{model.disclosure}</p>' },
  { use: "projects list API", file: "cmd/dashboard/router.go", token: 'r.Get("/projects", ph.List)' },
  { use: "plans API", file: "cmd/dashboard/router.go", token: 'r.Get("/plans/{name}", plansHandler.Get)' },
];

export function readSelection() {
  const q = new URLSearchParams(location.search);
  const title = item => (item.querySelector("span")?.textContent ?? "").replace(/^[▸▾] /, "");
  const items = [...document.querySelectorAll('[role="treeitem"]')];
  return {
    href: location.pathname + location.search,
    url: Object.fromEntries(q),
    status: document.querySelector('[aria-label="Scope selection"]')?.textContent ?? null,
    selected: items.filter(i => i.getAttribute("aria-selected") === "true").map(title),
    titles: items.map(title),
    alert: document.querySelector('[role="alert"]')?.textContent ?? null,
    run: document.querySelector(".tide-run-summary strong")?.textContent ?? null,
    absentNotice: [...document.querySelectorAll(".tide-panel__body p")].some(p => p.textContent.startsWith("The selected resource is absent")),
    scopeLabels: [...document.querySelectorAll(".tide-panel:not([hidden]) .tide-panel__scope")].map(b => b.textContent),
    width: innerWidth,
    scrollWidth: document.documentElement.scrollWidth,
  };
}

export function readRoster() {
  const body = document.querySelector('section.tide-panel[aria-label="agents"] .tide-panel__body');
  const table = body?.querySelector(".tide-agent-table");
  return {
    present: !!body,
    summary: body?.querySelector("p")?.textContent ?? null,
    status: body?.querySelector('[role="status"]')?.textContent ?? null,
    rows: table ? [...table.querySelectorAll("tbody tr")].map(tr => ({
      owner: tr.cells[0].querySelector("button small")?.textContent ?? null,
      role: (tr.cells[0].querySelector(":scope > small")?.textContent ?? "").replace(/^Role: /, ""),
      archived: tr.cells[2].textContent.startsWith("Archived Job"),
      pods: [...tr.cells[2].querySelectorAll("button[title]")].map(b => b.title),
      selected: tr.getAttribute("aria-selected") === "true",
    })) : [],
  };
}

export function readLog() {
  const consoleEl = document.querySelector(".tide-log-console");
  const pre = consoleEl?.querySelector(".tide-log-viewport");
  const follow = [...(consoleEl?.querySelectorAll("label") ?? [])].find(l => l.textContent.trim() === "Follow")?.querySelector("input");
  const text = pre?.textContent ?? "";
  const lines = text && text !== "No matching output" ? text.split("\n") : [];
  const retained = /^(\d+) retained lines$/.exec([...(consoleEl?.querySelectorAll("p.tide-muted") ?? [])].map(p => p.textContent).find(t => / retained lines$/.test(t)) ?? "");
  return {
    present: !!consoleEl,
    state: document.querySelector('.tide-log-console [aria-label="Log stream state"], [aria-label="Log stream state"]')?.textContent ?? null,
    label: pre?.getAttribute("aria-label") ?? null,
    retained: retained ? Number(retained[1]) : null,
    shown: lines.length,
    duplicates: lines.length - new Set(lines).size,
    follow: follow ? follow.checked : null,
    scrollTop: pre?.scrollTop ?? null,
    scrollable: pre ? pre.scrollHeight - pre.clientHeight : null,
  };
}

export function readActivity() {
  const list = document.querySelector('ol[aria-label="Domain activity"]');
  return {
    state: document.querySelector('[aria-label="Activity state"]')?.textContent ?? null,
    count: list ? list.children.length : null,
    times: list ? [...list.querySelectorAll(":scope > li > time")].map(t => t.getAttribute("datetime")) : [],
  };
}

export function readBudget() {
  const pane = document.querySelector('section.tide-panel[aria-label="budget"] .tide-panel__body');
  const pairs = dl => {
    const out = {};
    if (!dl) return null;
    for (const dt of dl.querySelectorAll(":scope > dt")) out[dt.textContent] = dt.nextElementSibling?.textContent ?? null;
    return out;
  };
  const ancestors = pane?.querySelector('section[aria-label="Budget ancestors"]');
  return {
    present: !!pane,
    accounting: pairs(pane?.querySelector('dl[aria-label="Project accounting"]')),
    roles: pairs(pane?.querySelector('section[aria-label="Recorded charges by role"] dl')),
    attributionUnavailable: !!pane && pane.textContent.includes("Role attribution unavailable for this snapshot."),
    status: [...(pane?.querySelectorAll(':scope > p[role="status"]') ?? [])].map(p => p.textContent),
    envelopes: ancestors ? [...ancestors.querySelectorAll(":scope > div")].map(div => ({
      scope: div.querySelector("button")?.textContent ?? null,
      relation: div.querySelector("span.tide-muted")?.textContent.replace(/^ · /, "") ?? null,
      totals: pairs(div.querySelector("dl")),
      holds: div.querySelectorAll('p[role="status"]').length,
    })) : null,
  };
}

export function readArtifacts(pane) {
  const body = document.querySelector(`section.tide-panel[aria-label="${pane}"] .tide-panel__body`);
  const stateEl = body?.querySelector('[data-testid^="artifact-state-"]');
  const pairs = {};
  const dl = body?.querySelector('dl[aria-label="Artifact provenance"]');
  for (const dt of dl?.querySelectorAll(":scope > dt") ?? []) pairs[dt.textContent] = dt.nextElementSibling?.textContent ?? null;
  return {
    state: stateEl?.getAttribute("data-testid") ?? null,
    tabs: [...(body?.querySelectorAll('[role="tablist"][aria-label="Artifact files"] [role="tab"]') ?? [])].map(t => ({ text: t.textContent, selected: t.getAttribute("aria-selected") === "true" })),
    provenance: dl ? pairs : null,
  };
}

export function readHandoff(pane) {
  const section = document.querySelector(`section.tide-panel[aria-label="${pane}"] section[aria-label="Approval command"]`);
  const approval = [...(document.querySelectorAll(`section.tide-panel[aria-label="${pane}"] p`) ?? [])].map(p => p.textContent).find(t => t.startsWith("Revision approval: "));
  return {
    present: !!section,
    command: section?.querySelector('pre[aria-label="Exact approval command"]')?.textContent ?? null,
    reason: section?.querySelector("p.tide-muted")?.textContent ?? null,
    actorInput: !!section?.querySelector('input[aria-label="Approval actor"]'),
    revisionApproval: approval ? approval.slice("Revision approval: ".length) : null,
  };
}

/** Scrolls the first visible, scrollable pane body to its midpoint. */
export function scrollFirstPane() {
  for (const section of document.querySelectorAll("section.tide-panel")) {
    const body = section.querySelector(".tide-panel__body");
    if (!body || !body.offsetWidth || body.scrollHeight - body.clientHeight < 40) continue;
    body.scrollTop = Math.floor((body.scrollHeight - body.clientHeight) / 2);
    return { pane: section.getAttribute("aria-label"), scrollTop: body.scrollTop, range: body.scrollHeight - body.clientHeight };
  }
  return null;
}

export function paneScroll(pane) {
  const body = document.querySelector(`section.tide-panel[aria-label="${pane}"] .tide-panel__body`);
  return body && body.offsetWidth ? body.scrollTop : null;
}

/** Clicks the visible button whose accessible label or text matches exactly. */
export function clickButton(name, scope) {
  const root = scope ? document.querySelector(scope) : document;
  const button = [...(root?.querySelectorAll("button") ?? [])].find(b => !b.disabled && b.offsetParent !== null && (b.getAttribute("aria-label") ?? b.textContent.trim()) === name);
  button?.click();
  return !!button;
}

/** Mobile pane buttons render lowercase types, capitalised by CSS. */
export function showPane(type) {
  const button = [...document.querySelectorAll('nav[aria-label="Pane access"] button')].find(b => b.textContent.trim().toLowerCase() === type);
  button?.click();
  return !!button;
}

export function clickTreeItem(title) {
  const matches = [...document.querySelectorAll('[role="treeitem"]')].filter(i => (i.querySelector("span")?.textContent ?? "").replace(/^[▸▾] /, "") === title);
  if (matches.length !== 1) return matches.length;
  matches[0].click();
  return 1;
}

export function clickRosterRow(index) {
  const button = document.querySelectorAll('section.tide-panel[aria-label="agents"] .tide-agent-table tbody tr')[index]?.cells[0].querySelector("button");
  button?.click();
  return !!button;
}

export function clickActivity(index, which) {
  const li = document.querySelectorAll('ol[aria-label="Domain activity"] > li')[index];
  const button = [...(li?.querySelectorAll("button") ?? [])].find(b => which === "logs" ? / logs$/.test(b.textContent) : !/ logs$/.test(b.textContent));
  button?.click();
  return !!button;
}

/** React tracks the native value setter; set through it, then dispatch. */
export function setControl(selector, value, eventName) {
  const el = document.querySelector(selector);
  if (!el) return false;
  const proto = el instanceof HTMLSelectElement ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
  Object.getOwnPropertyDescriptor(proto, "value").set.call(el, value);
  el.dispatchEvent(new Event(eventName, { bubbles: true }));
  return el.value === value;
}

export function scrollLogTo(top) {
  const pre = document.querySelector(".tide-log-console .tide-log-viewport");
  if (!pre) return null;
  pre.scrollTop = top;
  pre.dispatchEvent(new Event("scroll"));
  return pre.scrollTop;
}

/** Legacy dashboard (App.tsx): graph nodes by kind and name, the open node panel and the picker. */
export function readLegacy() {
  const nodes = [...document.querySelectorAll('[data-testid^="tide-node-"]')].map(n => {
    const match = /^(project|milestone|phase|plan|task) (.+?), status /.exec(n.getAttribute("aria-label") ?? "");
    return { kind: n.getAttribute("data-kind"), name: match ? match[2] : null, view: n.closest('[data-testid$="-dag-view"]')?.getAttribute("data-testid") ?? null };
  });
  const panel = document.querySelector('[data-testid="node-detail-panel"]');
  return {
    hash: location.hash,
    nodes,
    picker: document.querySelector('[data-testid="project-picker-trigger"]')?.textContent?.trim() ?? null,
    panel: panel ? { heading: panel.querySelector("h2")?.textContent?.trim() ?? null, artifact: panel.querySelector('[data-testid^="artifact-state-"]')?.getAttribute("data-testid") ?? null } : null,
    explorerNote: document.querySelector('section.tide-panel[aria-label="explorer"] p.tide-muted')?.textContent ?? null,
  };
}

/** Opens the legacy Project picker and chooses one namespace/name entry; returns the matches clicked. */
export async function chooseLegacyProject(id) {
  document.querySelector('[data-testid="project-picker-trigger"]')?.click();
  await new Promise(resolve => setTimeout(resolve, 300));
  const options = [...document.querySelectorAll('[role="option"]')].filter(o => o.getAttribute("aria-label") === id);
  if (options.length === 1) options[0].click();
  return options.length;
}

/** Clicks the one clickable legacy graph node of this kind and name. */
export function clickLegacyNode(kind, name) {
  const nodes = [...document.querySelectorAll('[data-testid="tide-node-' + kind + '"][data-clickable="true"]')].filter(n => (n.getAttribute("aria-label") ?? "").startsWith(kind + " " + name + ", status "));
  if (nodes.length === 1) nodes[0].click();
  return nodes.length;
}
