// Pure helpers shared by the A13–A16 workbench drivers. Nothing here touches
// the network, the filesystem or a browser, so `node --test` covers it offline.
import { createHash } from "node:crypto";

export const VIEWPORTS = [
  { width: 1440, height: 960, mobile: false },
  { width: 1280, height: 800, mobile: false },
  { width: 390, height: 844, mobile: true },
];

/** Pixels a log must scroll past its viewport for scroll:log-viewport to observe it. */
export const LOG_OVERFLOW_PX = 40;

const LOOPBACK = new Set(["127.0.0.1", "localhost", "[::1]"]);

/** Parses `--flag value` pairs. Both endpoints must stay on loopback. */
export function parseArgs(argv) {
  const flags = {};
  for (let i = 0; i < argv.length; i += 2) {
    const key = argv[i], value = argv[i + 1];
    if (!key?.startsWith("--") || value === undefined || value.startsWith("--")) throw new Error(`expected --flag value pairs, got ${key ?? "nothing"}`);
    flags[key.slice(2)] = value;
  }
  for (const key of ["dashboard-url", "debug-port", "observations", "out"]) {
    if (!flags[key]) throw new Error(`missing --${key}`);
  }
  const url = new URL(flags["dashboard-url"]);
  if (url.protocol !== "http:" || !LOOPBACK.has(url.hostname)) throw new Error("--dashboard-url must be an http loopback port-forward");
  const debugPort = Number(flags["debug-port"]);
  if (!Number.isInteger(debugPort) || debugPort <= 0 || debugPort > 65535) throw new Error("--debug-port must be a TCP port");
  return { origin: url.origin, debugPort, observations: flags.observations, out: flags.out };
}

/** Anything but GET or HEAD is a write. EventSource streams are GETs. */
export function isMutatingMethod(method) {
  return !["GET", "HEAD"].includes(String(method).toUpperCase());
}

/**
 * Every check records what was observed and what was expected. A check whose
 * value could not be observed (undefined) fails rather than passing silently.
 */
export function createRecorder() {
  const results = [];
  const record = (id, { observed, expected, pass, note }) => {
    const unobservable = observed === undefined;
    const entry = { id, verdict: !unobservable && pass === true ? "PASS" : "FAIL", observed: unobservable ? "unobservable" : observed };
    if (expected !== undefined) entry.expected = expected;
    if (note) entry.note = note;
    results.push(entry);
    return entry.verdict === "PASS";
  };
  return {
    results,
    check: record,
    equal: (id, observed, expected, note) => record(id, { observed, expected, pass: deepEqual(observed, expected), note }),
    fail: (id, reason) => record(id, { observed: reason, pass: false }),
    unobservable: (id, reason) => record(id, { observed: undefined, pass: false, note: reason }),
    verdict: () => results.length > 0 && results.every(r => r.verdict === "PASS") ? "PASS" : "FAIL",
    counts: () => ({ passed: results.filter(r => r.verdict === "PASS").length, failed: results.filter(r => r.verdict === "FAIL").length }),
  };
}

export function deepEqual(a, b) {
  return JSON.stringify(canonical(a)) === JSON.stringify(canonical(b));
}

function canonical(value) {
  if (Array.isArray(value)) return value.map(canonical);
  if (value && typeof value === "object") return Object.fromEntries(Object.keys(value).sort().map(k => [k, canonical(value[k])]));
  return value;
}

/** Parses the en-US currency strings BudgetPane renders back into exact cents. */
export function dollarsToCents(text) {
  const match = /^(-)?\$([0-9]{1,3}(?:,[0-9]{3})*|[0-9]+)\.([0-9]{2})$/.exec(String(text ?? "").trim());
  if (!match) return null;
  const cents = Number(match[2].replaceAll(",", "")) * 100 + Number(match[3]);
  return match[1] ? -cents : cents;
}

/** Mirrors roleLabels in dashboard/web/src/workbench/BudgetPane.tsx. */
export const ROLE_LABELS = {
  planner: "Planner", planningReview: "Proposal review", reducer: "Proposal merge",
  planning: "Planning (role unavailable)", executor: "Executor", taskCheck: "Task check", outcome: "Stage outcome",
};

export function roleFromLabel(label) {
  return Object.entries(ROLE_LABELS).find(([, text]) => text === label)?.[0] ?? label;
}

/** Mirrors selectionURL in dashboard/web/src/workbench/identity.ts. */
export function workbenchURL(origin, project, resource, dispatch) {
  const url = new URL("/workbench", origin);
  const r = resource ?? { kind: "Project", name: project.name, uid: project.uid };
  const fields = {
    project: project.name, namespace: project.namespace, projectUid: project.uid,
    kind: r.kind, resource: r.name, uid: r.uid,
    job: dispatch?.job, jobUid: dispatch?.jobUid, pod: dispatch?.pod, podUid: dispatch?.podUid, container: dispatch?.container,
  };
  for (const [key, value] of Object.entries(fields)) if (value) url.searchParams.set(key, value);
  return url.href;
}

/** A name-only Project link, resolved by the workbench against inventory. */
export function projectLinkURL(origin, project, projectUid) {
  const url = new URL("/workbench", origin);
  url.searchParams.set("project", project.name);
  url.searchParams.set("namespace", project.namespace);
  if (projectUid) url.searchParams.set("projectUid", projectUid);
  return url.href;
}

/** A deterministic UID that differs from the input, for same-name collisions. */
export function fakeUid(uid) {
  const hex = createHash("sha256").update("stage-workbench-qualification:" + uid).digest("hex");
  const candidate = `${hex.slice(0, 8)}-${hex.slice(8, 12)}-4${hex.slice(13, 16)}-8${hex.slice(17, 20)}-${hex.slice(20, 32)}`;
  return candidate === uid ? fakeUid(candidate) : candidate;
}

const LOADING_SELECTION = /Scope inventory unavailable|Resolving Project link/;

/** A readSelection() result whose Project snapshot has rendered: tree items exist and the status is not a loading state. */
export function snapshotLoaded(s) {
  return !!s && s.titles.length > 0 && !!s.status && !LOADING_SELECTION.test(s.status);
}

/**
 * The workbench has settled on a target: its snapshot rendered, the URL names
 * the target's UID, the status announces kind/name and at most one tree item
 * is selected. The URL and announcement alone appear before the snapshot loads.
 */
export function selectionSettled(s, target) {
  return snapshotLoaded(s) && s.url.uid === target.uid && s.status.includes(`${target.kind}/${target.name}`) && s.selected.length <= 1;
}

/**
 * Decides each request Fetch interception pauses. A hold or a failure is set
 * for one step; release() hands back every held request and reopens the gate,
 * so no rule outlives the step that set it.
 */
export function createRequestGate() {
  let rule = () => "continue";
  const gate = {
    held: [],
    failures: 0,
    decide: url => rule(url),
    hold(match) { rule = url => match(url) ? "hold" : "continue"; },
    failOnce(match) {
      let used = false;
      rule = url => {
        if (used || !match(url)) return "continue";
        used = true;
        gate.failures++;
        return "fail";
      };
    },
    release() { rule = () => "continue"; return gate.held.splice(0); },
  };
  return gate;
}

/**
 * Exact log sources to try, the given one first, then each Pod of the
 * /dispatches response with the container AgentRoster.tsx binds by default.
 */
export function logSourceCandidates(inventory, first, limit = 8) {
  const out = [first];
  for (const d of inventory?.dispatches ?? []) {
    if (d.archived) continue;
    for (const pod of d.pods ?? []) {
      const c = pod.containers ?? [];
      const container = c.includes("subagent") ? "subagent" : c.includes("reporter") ? "reporter" : c.length === 1 ? c[0] : undefined;
      if (!container || out.some(x => x.podUid === pod.uid)) continue;
      out.push({ owner: { kind: d.owner.kind, name: d.owner.name, uid: d.owner.uid }, job: d.name, jobUid: d.uid, pod: pod.name, podUid: pod.uid, container });
    }
  }
  return out.slice(0, limit);
}

/** True when an API request reads this exact Project run (name + namespace). */
export function requestTargetsProject(href, project) {
  const url = new URL(href);
  const namespace = url.searchParams.get("namespace");
  if (namespace !== project.namespace) return false;
  const parts = url.pathname.split("/").map(decodeURIComponent);
  if (parts[1] === "api" && parts[2] === "v1" && parts[3] === "projects" && parts[4] === project.name) return true;
  return parts[1] === "api" && parts[2] === "v1" && parts[3] === "nodes" && url.searchParams.get("project") === project.name;
}

/** True when a dispatch-log URL names exactly this source identity. */
export function streamMatches(href, project, source) {
  const url = new URL(href);
  if (url.pathname !== `/api/v1/projects/${encodeURIComponent(project.name)}/dispatch-log`) return false;
  const want = { namespace: project.namespace, projectUid: project.uid, job: source.job, jobUid: source.jobUid, pod: source.pod, podUid: source.podUid, container: source.container };
  return Object.entries(want).every(([k, v]) => url.searchParams.getAll(k).length === 1 && url.searchParams.get(k) === v);
}

/**
 * The SPA's bound on same-origin event streams a page holds at once
 * (MAX_SSE_CONNECTIONS in dashboard/web/src/lib/sse.ts). Chrome allows six
 * HTTP/1.1 connections per origin; past it, navigations and fetches stall.
 */
export const MAX_EVENT_STREAMS = 4;

/**
 * EventSource requests of the given document that neither finished nor
 * failed: each holds one same-origin connection.
 */
export function openEventStreams(requests, doc) {
  return requests.filter(r => r.type === "EventSource" && r.doc === doc && !r.finished && !r.failed).map(r => new URL(r.url).pathname + new URL(r.url).search);
}

/** Within the bound, and never two connections for one stream URL. */
export function eventStreamBudget(open, max = MAX_EVENT_STREAMS) {
  return open.length <= max && new Set(open).size === open.length;
}

export function sha256Hex(text) {
  return createHash("sha256").update(text).digest("hex");
}

/**
 * Compares received log frames with the run's expected tail. Expectation
 * carries `lines` and either `lineDigests` (per-line SHA-256) or `sha256` of
 * the lines joined by "\n". Only digests and indices are reported.
 */
export function compareLineSequence(frames, expected) {
  const observed = { count: frames.length, sha256: sha256Hex(frames.join("\n")) };
  if (!expected || !Number.isInteger(expected.lines)) return { match: false, observed, reason: "no expected line count" };
  if (Array.isArray(expected.lineDigests)) {
    const digests = frames.map(sha256Hex);
    const limit = Math.max(digests.length, expected.lineDigests.length);
    for (let i = 0; i < limit; i++) {
      if (digests[i] !== expected.lineDigests[i]) return { match: false, observed, firstMismatch: i, reason: i >= digests.length ? "gap: stream ended early" : i >= expected.lineDigests.length ? "extra frames" : "out of order or altered frame" };
    }
    return { match: expected.lines === frames.length, observed };
  }
  if (typeof expected.sha256 !== "string") return { match: false, observed, reason: "no expected digest" };
  return { match: observed.count === expected.lines && observed.sha256 === expected.sha256, observed };
}

/** Kubernetes `--timestamps` prefixes each line with an RFC 3339 instant. */
export function timestampsOrdered(lines) {
  let previous = -Infinity, unparsable = 0;
  for (let i = 0; i < lines.length; i++) {
    const t = Date.parse(lines[i].split(" ", 1)[0]);
    if (!Number.isFinite(t)) { unparsable++; continue; }
    if (t < previous) return { ordered: false, firstViolation: i, unparsable };
    previous = t;
  }
  return { ordered: unparsable === 0, unparsable };
}

export function duplicateCount(lines) {
  return lines.length - new Set(lines).size;
}

/** Newest first, as cmd/dashboard/api/activity.go sorts. */
export function activityOrdered(events) {
  for (let i = 1; i < events.length; i++) if (Date.parse(events[i].time) > Date.parse(events[i - 1].time)) return { ordered: false, firstViolation: i };
  return { ordered: true };
}

/**
 * Lists every disagreement between the dispatch inventory response and the
 * cluster/archive state the run recorded. An empty list means an exact match.
 */
export function diffInventory(rows, expected) {
  const problems = [];
  const byUid = new Map();
  for (const row of rows) {
    if (byUid.has(row.uid)) problems.push(`duplicate Job UID ${row.uid}`);
    byUid.set(row.uid, row);
  }
  const wanted = new Set(expected.map(e => e.jobUid));
  for (const row of rows) if (!wanted.has(row.uid)) problems.push(`unexpected Job ${row.name} (${row.uid})`);
  for (const e of expected) {
    const row = byUid.get(e.jobUid);
    if (!row) { problems.push(`missing Job ${e.jobName} (${e.jobUid})`); continue; }
    const at = `Job ${e.jobName}`;
    if (row.name !== e.jobName) problems.push(`${at}: name ${row.name}`);
    if (row.owner?.uid !== e.owner.uid || row.owner?.kind !== e.owner.kind || row.owner?.name !== e.owner.name) problems.push(`${at}: owner ${row.owner?.kind}/${row.owner?.name} (${row.owner?.uid})`);
    if (e.role !== undefined && row.role !== e.role) problems.push(`${at}: role ${row.role}, expected ${e.role}`);
    if (e.attempt !== undefined && row.attempt !== e.attempt) problems.push(`${at}: attempt ${row.attempt}, expected ${e.attempt}`);
    if (Boolean(row.archived) !== Boolean(e.archived)) problems.push(`${at}: archived ${Boolean(row.archived)}, expected ${Boolean(e.archived)}`);
    if (e.settledCents !== undefined && row.settledCents !== e.settledCents) problems.push(`${at}: settled ${row.settledCents}, expected ${e.settledCents}`);
    const pods = [...(row.pods ?? [])].sort((a, b) => a.uid.localeCompare(b.uid));
    const want = [...(e.pods ?? [])].sort((a, b) => a.uid.localeCompare(b.uid));
    if (pods.length !== want.length) { problems.push(`${at}: ${pods.length} Pods, expected ${want.length}`); continue; }
    pods.forEach((pod, i) => {
      const w = want[i];
      if (pod.uid !== w.uid || pod.name !== w.name) problems.push(`${at}: Pod ${pod.name} (${pod.uid}), expected ${w.name} (${w.uid})`);
      if (w.phase !== undefined && pod.phase !== w.phase) problems.push(`${at}: Pod ${pod.name} phase ${pod.phase}, expected ${w.phase}`);
      if (w.containers && !deepEqual([...pod.containers].sort(), [...w.containers].sort())) problems.push(`${at}: Pod ${pod.name} containers ${pod.containers}`);
    });
  }
  return problems;
}

export function sumByRole(receipts) {
  const roles = {};
  for (const r of receipts) roles[r.role] = (roles[r.role] ?? 0) + r.cents;
  return roles;
}

/** Mirrors the command ApprovalHandoff.tsx renders once an actor is typed. */
export function expectedHandoffText(command, actorRequired, actor) {
  return command + (actorRequired ? " '--actor' '" + actor.replace(/'/g, "'\"'\"'") + "'" : "");
}

const required = {
  common: ["project.name", "project.namespace", "project.uid"],
  a13: ["a13.targets", "a13.replaced.kind", "a13.replaced.name", "a13.replaced.oldUid", "a13.replaced.newUid"],
  a14: ["a14.otherProject.name", "a14.otherProject.namespace", "a14.otherProject.uid", "a14.liveDispatch.jobUid", "a14.liveDispatch.podUid", "a14.missingPod.podUid"],
  a15: ["a15.dispatches"],
  a16: ["a16.projectStatus.costSpentCents", "a16.receipts", "a16.scopes"],
  a18: ["a18.legacyProjects", "a18.stageProjects"],
};

/** Names every observation field a procedure needs that the run did not record. */
export function missingObservations(obs, procedure) {
  const get = path => path.split(".").reduce((v, k) => v?.[k], obs);
  const missing = [...required.common, ...required[procedure]].filter(path => get(path) === undefined || get(path) === null);
  if (procedure === "a13" && Array.isArray(obs?.a13?.targets) && !obs.a13.targets.some(t => t.kind === "Task")) missing.push("a13.targets[kind=Task]");
  if (procedure === "a13" && Array.isArray(obs?.a13?.targets) && !obs.a13.targets.some(t => t.kind === "Stage")) missing.push("a13.targets[kind=Stage]");
  if (procedure === "a18" && Array.isArray(obs?.a18?.legacyProjects) && !obs.a18.legacyProjects.some(p => p.plans?.length && p.scopes?.some(s => s.kind === "Task"))) missing.push("a18.legacyProjects[plans,Task]");
  if (procedure === "a18" && Array.isArray(obs?.a18?.stageProjects) && !obs.a18.stageProjects.length) missing.push("a18.stageProjects[0]");
  // A replaced Project is the run itself under its current UID; anything else is a different run.
  const replaced = obs?.a13?.replaced;
  if (procedure === "a13" && replaced?.kind === "Project" && (replaced.name !== obs.project?.name || replaced.newUid !== obs.project?.uid || replaced.oldUid === replaced.newUid)) missing.push("a13.replaced[kind=Project]=project");
  return missing;
}
