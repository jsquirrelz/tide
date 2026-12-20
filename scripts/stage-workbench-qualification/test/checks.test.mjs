import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import {
  activityOrdered, compareLineSequence, createRecorder, createRequestGate, diffInventory, dollarsToCents, duplicateCount, eventStreamBudget, expectedHandoffText, fakeUid,
  MAX_EVENT_STREAMS, openEventStreams,
  isMutatingMethod, missingObservations, parseArgs, projectLinkURL, requestTargetsProject, roleFromLabel, sha256Hex, streamMatches,
  logSourceCandidates, selectionSettled, snapshotLoaded, sumByRole, timestampsOrdered, workbenchURL,
} from "../lib/checks.mjs";

const example = JSON.parse(readFileSync(new URL("../observations.example.json", import.meta.url), "utf8"));
const project = example.project;
const args = (...extra) => ["--dashboard-url", "http://127.0.0.1:49775", "--debug-port", "49772", "--observations", "o.json", "--out", "out", ...extra];

test("parseArgs accepts loopback endpoints only", () => {
  assert.deepEqual(parseArgs(args()), { origin: "http://127.0.0.1:49775", debugPort: 49772, observations: "o.json", out: "out" });
  assert.throws(() => parseArgs(args().map(a => a.replace("127.0.0.1", "10.0.0.5"))), /loopback/);
  assert.throws(() => parseArgs(args().map(a => a === "49772" ? "70000" : a)), /TCP port/);
  assert.throws(() => parseArgs(args().slice(0, 6)), /missing --out/);
  assert.throws(() => parseArgs(["--out"]), /pairs/);
});

test("only GET and HEAD are reads", () => {
  for (const m of ["GET", "get", "HEAD"]) assert.equal(isMutatingMethod(m), false);
  for (const m of ["POST", "PUT", "PATCH", "DELETE", "OPTIONS"]) assert.equal(isMutatingMethod(m), true);
});

test("recorder fails unobservable values and empty reports", () => {
  const r = createRecorder();
  assert.equal(r.verdict(), "FAIL");
  assert.equal(r.equal("same", { a: 1, b: [2] }, { b: [2], a: 1 }), true);
  assert.equal(r.verdict(), "PASS");
  r.check("missing", { observed: undefined, expected: 1, pass: true });
  assert.equal(r.results.at(-1).verdict, "FAIL");
  assert.equal(r.results.at(-1).observed, "unobservable");
  assert.deepEqual(r.counts(), { passed: 1, failed: 1 });
  assert.equal(r.verdict(), "FAIL");
});

test("dollarsToCents parses BudgetPane currency exactly", () => {
  assert.equal(dollarsToCents("$0.18"), 18);
  assert.equal(dollarsToCents("$1,234.05"), 123405);
  assert.equal(dollarsToCents("-$0.01"), -1);
  for (const bad of ["18", "$1.5", "", undefined, "Not set", "$1,23.00"]) assert.equal(dollarsToCents(bad), null);
});

test("roleFromLabel inverts the rendered role labels", () => {
  assert.equal(roleFromLabel("Proposal merge"), "reducer");
  assert.equal(roleFromLabel("Task check"), "taskCheck");
  assert.equal(roleFromLabel("future-role"), "future-role");
});

test("workbenchURL builds exact deep links in the identity.ts field set", () => {
  const url = new URL(workbenchURL("http://127.0.0.1:1", project, example.a13.targets[1], { job: "j", jobUid: "ju", pod: "p", podUid: "pu", container: "subagent" }));
  assert.equal(url.pathname, "/workbench");
  assert.deepEqual(Object.fromEntries(url.searchParams), {
    project: project.name, namespace: project.namespace, projectUid: project.uid, kind: "Task", resource: "first", uid: example.a13.targets[1].uid,
    job: "j", jobUid: "ju", pod: "p", podUid: "pu", container: "subagent",
  });
  const root = new URL(workbenchURL("http://127.0.0.1:1", project));
  assert.equal(root.searchParams.get("kind"), "Project");
  assert.equal(root.searchParams.get("uid"), project.uid);
  assert.equal(root.searchParams.has("job"), false);
  const link = new URL(projectLinkURL("http://127.0.0.1:1", project, "stale"));
  assert.deepEqual([...link.searchParams.keys()], ["project", "namespace", "projectUid"]);
});

test("fakeUid is deterministic, UUID-shaped and never the input", () => {
  const uid = project.uid;
  assert.equal(fakeUid(uid), fakeUid(uid));
  assert.notEqual(fakeUid(uid), uid);
  assert.match(fakeUid(uid), /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-8[0-9a-f]{3}-[0-9a-f]{12}$/);
});

test("requestTargetsProject requires the exact name and namespace", () => {
  const base = "http://127.0.0.1:1/api/v1";
  assert.equal(requestTargetsProject(`${base}/projects/${project.name}?namespace=${project.namespace}`, project), true);
  assert.equal(requestTargetsProject(`${base}/projects/${project.name}/budget?namespace=${project.namespace}&projectUid=x`, project), true);
  assert.equal(requestTargetsProject(`${base}/nodes/stage/s/artifacts?project=${project.name}&namespace=${project.namespace}`, project), true);
  assert.equal(requestTargetsProject(`${base}/projects/${project.name}/budget?namespace=other`, project), false);
  assert.equal(requestTargetsProject(`${base}/projects/${project.name}-s/budget?namespace=${project.namespace}`, project), false);
  assert.equal(requestTargetsProject(`${base}/projects`, project), false);
});

test("streamMatches binds one exact, unrepeated source identity", () => {
  const d = example.a14.liveDispatch;
  const source = { job: d.job, jobUid: d.jobUid, pod: d.pod, podUid: d.podUid, container: d.container };
  const q = new URLSearchParams({ namespace: project.namespace, projectUid: project.uid, ...source });
  const href = `http://127.0.0.1:1/api/v1/projects/${project.name}/dispatch-log?${q}`;
  assert.equal(streamMatches(href, project, source), true);
  assert.equal(streamMatches(href + "&podUid=" + d.podUid, project, source), false);
  assert.equal(streamMatches(href, project, { ...source, podUid: fakeUid(d.podUid) }), false);
});

test("compareLineSequence reports gaps, reordering and digest mismatches", () => {
  const lines = ["2026-12-16T10:00:00Z a", "2026-12-16T10:00:01Z b", "2026-12-16T10:00:02Z c"];
  const lineDigests = lines.map(sha256Hex);
  assert.equal(compareLineSequence(lines, { lines: 3, lineDigests }).match, true);
  assert.equal(compareLineSequence(lines, { lines: 3, sha256: sha256Hex(lines.join("\n")) }).match, true);
  assert.deepEqual(compareLineSequence([lines[0], lines[2]], { lines: 3, lineDigests }).firstMismatch, 1);
  assert.equal(compareLineSequence(lines.slice(0, 2), { lines: 3, lineDigests }).reason, "gap: stream ended early");
  assert.equal(compareLineSequence([...lines, lines[2]], { lines: 3, lineDigests }).reason, "extra frames");
  assert.equal(compareLineSequence(lines, { lines: 3, sha256: "0".repeat(64) }).match, false);
  assert.equal(compareLineSequence(lines, undefined).match, false);
  assert.equal(compareLineSequence(lines, { lines: 3 }).reason, "no expected digest");
  const report = JSON.stringify(compareLineSequence(lines, { lines: 3, lineDigests }));
  assert.equal(report.includes(" a"), false, "line text never appears in a report");
});

test("timestampsOrdered, duplicateCount and activityOrdered", () => {
  assert.deepEqual(timestampsOrdered(["2026-12-16T10:00:00.1Z x", "2026-12-16T10:00:00.1Z y", "2026-12-16T10:00:01Z z"]), { ordered: true, unparsable: 0 });
  assert.equal(timestampsOrdered(["2026-12-16T10:00:01Z x", "2026-12-16T10:00:00Z y"]).firstViolation, 1);
  assert.equal(timestampsOrdered(["no timestamp"]).ordered, false);
  assert.equal(duplicateCount(["a", "b", "a", "a"]), 2);
  assert.deepEqual(activityOrdered([{ time: "2026-12-16T10:00:02Z" }, { time: "2026-12-16T10:00:02Z" }, { time: "2026-12-16T10:00:01Z" }]), { ordered: true });
  assert.equal(activityOrdered([{ time: "2026-12-16T10:00:01Z" }, { time: "2026-12-16T10:00:02Z" }]).ordered, false);
});

test("diffInventory names every disagreement with the recorded cluster state", () => {
  const expected = example.a15.dispatches;
  const rows = expected.map(e => ({ uid: e.jobUid, name: e.jobName, role: e.role, attempt: e.attempt, archived: e.archived || undefined, settledCents: e.settledCents, owner: e.owner, pods: e.pods }));
  assert.deepEqual(diffInventory(rows, expected), []);
  assert.deepEqual(diffInventory(rows.slice(1), expected), [`missing Job ${expected[0].jobName} (${expected[0].jobUid})`]);
  assert.match(diffInventory([...rows, rows[0]], expected)[0], /duplicate Job UID/);
  assert.match(diffInventory([...rows, { ...rows[0], uid: "extra", name: "extra" }], expected)[0], /unexpected Job extra/);
  const wrong = structuredClone(rows);
  wrong[0].owner = { ...wrong[0].owner, uid: "other" };
  wrong[0].attempt = 3;
  wrong[1].archived = false;
  wrong[0].pods[0].phase = "Running";
  const problems = diffInventory(wrong, expected);
  assert.equal(problems.length, 4);
  assert.ok(problems.some(p => p.includes("owner")) && problems.some(p => p.includes("attempt 3")) && problems.some(p => p.includes("archived false")) && problems.some(p => p.includes("phase Running")));
});

test("sumByRole and expectedHandoffText", () => {
  assert.deepEqual(sumByRole([{ role: "executor", cents: 1 }, { role: "executor", cents: 2 }, { role: "planner", cents: 1 }]), { executor: 3, planner: 1 });
  assert.equal(expectedHandoffText("'tide' 'approve'", true, "o'brien"), "'tide' 'approve' '--actor' 'o'\"'\"'brien'");
  assert.equal(expectedHandoffText("'tide' 'approve'", false, "ignored"), "'tide' 'approve'");
});

test("the example observations satisfy every procedure; gaps are named", () => {
  for (const p of ["a13", "a14", "a15", "a16", "a18"]) assert.deepEqual(missingObservations(example, p), [], p);
  const partial = structuredClone(example);
  delete partial.a13.replaced;
  partial.a13.targets = partial.a13.targets.filter(t => t.kind !== "Task");
  delete partial.a14.missingPod;
  assert.deepEqual(missingObservations(partial, "a13"), ["a13.replaced.kind", "a13.replaced.name", "a13.replaced.oldUid", "a13.replaced.newUid", "a13.targets[kind=Task]"]);
  assert.deepEqual(missingObservations(partial, "a14"), ["a14.missingPod.podUid"]);
  assert.deepEqual(missingObservations({}, "a16").slice(0, 3), ["project.name", "project.namespace", "project.uid"]);
  const legacyless = structuredClone(example);
  legacyless.a18.legacyProjects[0].plans = [];
  legacyless.a18.stageProjects = [];
  assert.deepEqual(missingObservations(legacyless, "a18"), ["a18.legacyProjects[plans,Task]", "a18.stageProjects[0]"]);
});

test("a replaced Project must be the observed run under its current UID", () => {
  const replaced = uid => ({ ...example, a13: { ...example.a13, replaced: { kind: "Project", name: project.name, oldUid: fakeUid(project.uid), newUid: uid } } });
  assert.deepEqual(missingObservations(replaced(project.uid), "a13"), []);
  assert.deepEqual(missingObservations(replaced(fakeUid(project.uid)), "a13"), ["a13.replaced[kind=Project]=project"]);
});

test("selectionSettled waits for a loaded snapshot, not just the URL and announcement", () => {
  const task = { kind: "Task", name: "task-5d81", uid: "971d786c" };
  const stage = { kind: "Stage", name: "stage-8bbf", uid: "e5e9d4c8" };
  const view = (uid, status, selected, titles = ["wb-replaced", "Project outcome", "task-5d81"]) => ({ url: { uid }, status, selected, titles });
  // Observed live at width:1440 right after navigation: URL and announcement match, snapshot still loading.
  const loading = view(task.uid, "tide-rb-17aeee1b/wb-replaced · Task/task-5d81 · Scope inventory unavailable · Resource UID 971d786c", [], []);
  assert.equal(snapshotLoaded(loading), false);
  assert.equal(selectionSettled(loading, task), false);
  assert.equal(selectionSettled(view(task.uid, "ns/p · Task/task-5d81 · Resolving Project link", [], ["x"]), task), false);
  const loaded = view(task.uid, "tide-rb-17aeee1b/wb-replaced · Task/task-5d81 · Accepted · Resource UID 971d786c", ["task-5d81"]);
  assert.equal(snapshotLoaded(loaded), true);
  assert.equal(selectionSettled(loaded, task), true);
  assert.equal(selectionSettled(loaded, stage), false);
  assert.equal(selectionSettled(view(task.uid, loaded.status, ["a", "b"]), task), false);
  assert.equal(selectionSettled(undefined, task), false);
});

test("createRequestGate scopes every hold and failure to the step that set it", () => {
  const gate = createRequestGate();
  const a = "http://127.0.0.1:1/api/v1/projects/a?namespace=n";
  const b = "http://127.0.0.1:1/api/v1/projects/b?namespace=n";
  assert.equal(gate.decide(a), "continue");
  gate.hold(url => url === a);
  assert.equal(gate.decide(a), "hold");
  assert.equal(gate.decide(b), "continue");
  gate.held.push({ requestId: "1" });
  // Releasing continues what was held and reopens the gate: Back to A must load.
  assert.deepEqual(gate.release(), [{ requestId: "1" }]);
  assert.deepEqual(gate.held, []);
  assert.equal(gate.decide(a), "continue");
  gate.failOnce(url => url === a);
  assert.equal(gate.decide(b), "continue");
  assert.equal(gate.decide(a), "fail");
  assert.equal(gate.decide(a), "continue");
  assert.equal(gate.failures, 1);
});

test("logSourceCandidates puts the live source first and names each Pod's log container once", () => {
  const live = { owner: { kind: "Task", name: "t4", uid: "u4" }, job: "j4", jobUid: "ju4", pod: "p4", podUid: "pu4", container: "subagent" };
  const dispatches = [
    { name: "j1", uid: "ju1", owner: { kind: "Plan", name: "pl", uid: "u1" }, pods: [{ name: "p1", uid: "pu1", containers: ["tide-credproxy", "subagent"] }] },
    { name: "j4", uid: "ju4", owner: live.owner, pods: [{ name: "p4", uid: "pu4", containers: ["subagent"] }] },
    { name: "j2", uid: "ju2", owner: { kind: "Task", name: "t2", uid: "u2" }, archived: true, pods: [] },
    { name: "j3", uid: "ju3", owner: { kind: "Task", name: "t3", uid: "u3" }, pods: [{ name: "p3", uid: "pu3", containers: ["reporter", "sidecar"] }, { name: "p5", uid: "pu5", containers: ["a", "b"] }] },
  ];
  assert.deepEqual(logSourceCandidates({ dispatches }, live), [
    live,
    { owner: { kind: "Plan", name: "pl", uid: "u1" }, job: "j1", jobUid: "ju1", pod: "p1", podUid: "pu1", container: "subagent" },
    { owner: { kind: "Task", name: "t3", uid: "u3" }, job: "j3", jobUid: "ju3", pod: "p3", podUid: "pu3", container: "reporter" },
  ]);
  assert.equal(logSourceCandidates({ dispatches }, live, 2).length, 2);
  assert.deepEqual(logSourceCandidates(undefined, live), [live]);
});

test("openEventStreams counts only the current document's unfinished EventSource requests", () => {
  const o = "http://127.0.0.1:49775";
  const req = (url, extra = {}) => ({ type: "EventSource", url: o + url, doc: 2, finished: false, failed: null, ...extra });
  const requests = [
    req("/api/v1/projects/p/events"),
    req("/api/v1/projects/p/events", { doc: 1 }),
    req("/api/v1/tasks/t/log?namespace=ns"),
    req("/api/v1/tasks/u/log", { finished: true }),
    req("/api/v1/tasks/v/log", { failed: "canceled" }),
    req("/api/v1/projects/p", { type: "Fetch" }),
  ];
  assert.deepEqual(openEventStreams(requests, 2), ["/api/v1/projects/p/events", "/api/v1/tasks/t/log?namespace=ns"]);
  assert.deepEqual(openEventStreams(requests, 3), []);
});

test("eventStreamBudget allows one connection per stream URL within the bound", () => {
  assert.equal(MAX_EVENT_STREAMS, 4);
  assert.equal(eventStreamBudget([]), true);
  assert.equal(eventStreamBudget(["/a", "/b", "/c", "/d"]), true);
  assert.equal(eventStreamBudget(["/a", "/b", "/c", "/d", "/e"]), false);
  // The A18 defect: planning graph, plan view and task detail each on /events.
  assert.equal(eventStreamBudget(["/events", "/events", "/events"]), false);
});
