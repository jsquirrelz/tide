// A15: the live dispatch inventory served by the 2d8d0440 handler matches the
// run's Jobs, Pods and retained archive across roles, retries and expiry, and
// every exact log stream delivers its frames in order without gaps.
import { activityOrdered, compareLineSequence, diffInventory, requestTargetsProject, streamMatches, timestampsOrdered, workbenchURL } from "./lib/checks.mjs";
import { clickButton, readActivity, readLog, readRoster, readSelection, showPane } from "./lib/probes.mjs";
import { delay, runProcedure } from "./lib/session.mjs";

await runProcedure("a15", async ({ session, recorder, observations: obs, shot, origin, viewports }) => {
  const project = obs.project;
  const expected = obs.a15.dispatches;
  const root = { kind: "Project", name: project.name, uid: project.uid };
  const pollCycles = obs.a15.pollCycles ?? 4;
  const ownInventory = r => requestTargetsProject(r.url, project);

  await session.viewport(viewports[0]);

  session.phase("inventory");
  await session.navigate(workbenchURL(origin, project, root));
  await session.waitFor(() => session.responses("/dispatches").filter(ownInventory).filter(r => r.status !== null).length >= pollCycles, 5000 * pollCycles + 15000);
  const statuses = session.responses("/dispatches").filter(ownInventory).map(r => r.status);
  recorder.check("inventory:no-conflict", { observed: statuses, expected: `>= ${pollCycles} reads, all HTTP 200 (no 409 conflict, no 503)`, pass: statuses.length >= pollCycles && statuses.every(s => s === 200) });
  const inventory = await session.latestJSON("/dispatches", ownInventory);
  if (!inventory) { recorder.unobservable("inventory:api", "no /dispatches response body"); return; }
  recorder.equal("inventory:identity", { projectUid: inventory.projectUid, namespace: inventory.namespace }, { projectUid: project.uid, namespace: project.namespace });
  const problems = diffInventory(inventory.dispatches, expected);
  recorder.check("inventory:api-matches-cluster", { observed: problems.length ? problems : `${inventory.dispatches.length} rows matched`, expected: `${expected.length} Jobs with exact owners, roles, attempts and Pods`, pass: problems.length === 0 });
  const roles = [...new Set(inventory.dispatches.map(d => d.role))].sort();
  const requiredRoles = obs.a15.requiredRoles ?? [...new Set(expected.map(d => d.role))].sort();
  recorder.check("inventory:roles", { observed: roles, expected: requiredRoles, pass: requiredRoles.length > 0 && requiredRoles.every(r => roles.includes(r)) });
  const retries = rows => rows.filter(d => (d.attempt ?? 1) > 1).map(d => `${d.role}:${d.attempt}`).sort();
  recorder.equal("inventory:retries", retries(inventory.dispatches), retries(expected));
  const archived = expected.filter(d => d.archived).length;
  // dispatches.go reports archive coverage in prose; expired Jobs need the settled-history form.
  recorder.check("inventory:coverage", { observed: inventory.coverage, expected: archived ? "includes settled Jobs with retained receipts" : "history readable", pass: !/unavailable|could not be reconciled/i.test(inventory.coverage) && (!archived || inventory.coverage.includes("plus settled Jobs with retained receipts")) });
  recorder.equal("inventory:expired-archived", inventory.dispatches.filter(d => d.archived).length, archived);
  const livePods = expected.filter(d => !d.archived).flatMap(d => (d.pods ?? []).map(p => p.name)).sort();
  for (const v of viewports) {
    await session.viewport(v);
    if (v.mobile) await session.run(showPane, "agents");
    const roster = (await session.waitFor(async () => { const r = await session.run(readRoster); return r.rows.length === expected.length ? r : undefined; }, 12000)) ?? await session.run(readRoster);
    const page = await session.run(readSelection);
    const count = /^(\d+) dispatch/.exec(roster.summary ?? "")?.[1];
    recorder.check(`roster:${v.width}`, {
      observed: { count: count && Number(count), rows: roster.rows.length, archived: roster.rows.filter(r => r.archived).length, pods: roster.rows.flatMap(r => r.pods).sort(), width: page.width, scrollWidth: page.scrollWidth },
      expected: { count: expected.length, rows: expected.length, archived, pods: livePods, scrollWidth: v.width },
      pass: Number(count) === expected.length && roster.rows.length === expected.length && roster.rows.filter(r => r.archived).length === archived && JSON.stringify(roster.rows.flatMap(r => r.pods).sort()) === JSON.stringify(livePods) && page.scrollWidth === v.width && roster.rows.filter(r => r.archived).every(r => r.pods.length === 0),
    });
    await shot(`inventory-${v.width}`);
  }
  await session.viewport(viewports[0]);

  session.phase("streams");
  const timeout = obs.a15.streamTimeoutMs ?? 30000;
  let captured = false;
  for (const d of expected.filter(x => !x.archived && x.log)) {
    const pod = d.pods?.find(p => p.name === (d.log.pod ?? d.pods?.[0]?.name));
    if (!pod) { recorder.unobservable(`stream:${d.jobName}`, "no Pod recorded for this dispatch"); continue; }
    const source = { job: d.jobName, jobUid: d.jobUid, pod: pod.name, podUid: pod.uid, container: d.log.container };
    const id = `stream:${d.role}:${pod.name}/${source.container}`;
    const match = url => streamMatches(url, project, source);
    await session.navigate(workbenchURL(origin, project, d.owner, source));
    const terminal = d.log.terminal !== false;
    const stream = await session.waitFor(() => session.streams(match).find(r => r.status === 200 && (!terminal || r.messages.some(m => m.event !== "message"))), timeout);
    if (!stream) { recorder.unobservable(id, `no ${terminal ? "terminated " : ""}exact stream within ${timeout} ms`); continue; }
    await delay(terminal ? 300 : 2000);
    const frames = stream.messages.filter(m => m.event === "message").map(m => m.data);
    const ends = stream.messages.filter(m => m.event !== "message").map(m => m.event);
    const log = await session.run(readLog);
    const order = timestampsOrdered(frames);
    recorder.check(`${id}:ordered`, { observed: order, expected: { ordered: true }, pass: frames.length > 0 && order.ordered });
    recorder.check(`${id}:rendered`, { observed: { retained: log.retained, frames: frames.length, duplicates: log.duplicates }, expected: "every received frame retained once", pass: log.retained === frames.length && log.duplicates === 0 });
    if (terminal) {
      const seq = compareLineSequence(frames, d.log);
      recorder.check(`${id}:complete`, { observed: seq, expected: { lines: d.log.lines, sha256: d.log.sha256 ?? "per-line digests" }, pass: seq.match });
      recorder.check(`${id}:ended`, { observed: { events: ends, state: log.state }, expected: { events: ["ended"], state: "… · Ended" }, pass: ends.length === 1 && ends[0] === "ended" && !!log.state?.includes("· Ended") });
    } else {
      recorder.check(`${id}:live`, { observed: { frames: frames.length, state: log.state }, expected: "connected and growing; completeness is checked after exit", pass: frames.length > 0 && !!log.state?.includes("· connected") });
    }
    if (!captured) { await shot("first-stream"); captured = true; }
  }

  session.phase("activity");
  await session.navigate(workbenchURL(origin, project, root));
  const body = await session.waitFor(() => session.latestJSON("/activity", ownInventory), 15000);
  const shown = await session.waitFor(async () => { const a = await session.run(readActivity); return a.count !== null ? a : undefined; }, 15000);
  if (!body || !shown) { recorder.unobservable("activity:list", "no activity response or list"); return; }
  recorder.check("activity:ordered", { observed: activityOrdered(body.events), expected: { ordered: true }, pass: activityOrdered(body.events).ordered });
  // Pause freezes the rendered snapshot so it can be compared with the last response.
  const paused = await session.run(clickButton, "Pause activity");
  await delay(400);
  const latest = await session.latestJSON("/activity", ownInventory);
  const now = await session.run(readActivity);
  recorder.check("activity:paused", { observed: now.state, expected: "Paused snapshot", pass: paused && !!now.state?.startsWith("Paused snapshot") });
  recorder.equal("activity:rendered", now.times, latest.events.map(e => e.time), "every retained event rendered once, in API order");
  if (obs.a15.eventUids) {
    const have = new Set(latest.events.map(e => e.uid));
    const lost = obs.a15.eventUids.filter(uid => !have.has(uid));
    recorder.check("activity:expected-events", { observed: lost.length ? { missing: lost } : `${obs.a15.eventUids.length} present`, expected: "every recorded Event UID present", pass: lost.length === 0 });
  }
  await shot("activity");
});
