// A14: late responses, disconnects, missing Pods and scroll retention in one
// live procedure. Responses are delayed or aborted with Fetch interception;
// live streams are dropped at the loopback relay. The browser never sends a write.
import { createRequestGate, fakeUid, LOG_OVERFLOW_PX, logSourceCandidates, requestTargetsProject, streamMatches, workbenchURL } from "./lib/checks.mjs";
import { clickButton, paneScroll, readActivity, readBudget, readLog, readRoster, readSelection, scrollFirstPane, scrollLogTo, setControl, showPane } from "./lib/probes.mjs";
import { delay, runProcedure } from "./lib/session.mjs";

await runProcedure("a14", async ({ session, recorder, observations: obs, shot, origin, network, viewports }) => {
  const A = obs.project, B = obs.a14.otherProject;
  const rootOf = p => ({ kind: "Project", name: p.name, uid: p.uid });
  const selection = () => session.run(readSelection);
  const rosterLoaded = async () => { const r = await session.run(readRoster); return r.rows.length > 0 ? r : undefined; };
  const sourceOf = d => ({ job: d.job, jobUid: d.jobUid, pod: d.pod, podUid: d.podUid, container: d.container });
  const logURL = (d, override = {}) => workbenchURL(origin, A, d.owner, { ...sourceOf(d), ...override });

  // Fetch interception: the gate decides per paused request. Releasing reopens it.
  const gate = createRequestGate();
  const held = gate.held;
  session.on((method, params) => {
    if (method !== "Fetch.requestPaused") return;
    const action = gate.decide(params.request.url);
    if (action === "hold") held.push(params);
    else if (action === "fail") session.call("Fetch.failRequest", { requestId: params.requestId, errorReason: "ConnectionReset" }).catch(() => {});
    else session.call("Fetch.continueRequest", { requestId: params.requestId }).catch(() => {});
  });
  const release = async () => { for (const p of gate.release()) await session.call("Fetch.continueRequest", { requestId: p.requestId }).catch(() => {}); };

  await session.viewport(viewports[0]);

  session.phase("late-cross-project");
  await session.navigate(workbenchURL(origin, A, rootOf(A)));
  await session.waitFor(rosterLoaded);
  const podsA = new Set(((await session.latestJSON("/dispatches", r => requestTargetsProject(r.url, A)))?.dispatches ?? []).flatMap(d => d.pods.map(p => p.uid)));
  await session.call("Fetch.enable", { patterns: [{ urlPattern: "*/api/v1/*", requestStage: "Request" }] });
  gate.hold(url => requestTargetsProject(url, A));
  await session.waitFor(() => held.length >= 2, 15000);
  const heldIds = held.map(p => p.networkId).filter(Boolean);
  recorder.check("late:held-project-a", { observed: held.map(p => new URL(p.request.url).pathname), expected: ">= 2 delayed Project A reads", pass: held.length >= 2 });
  const switched = await session.run(setControl, 'select[aria-label="Project and namespace"]', JSON.stringify([B.namespace, B.uid]), "change");
  const onB = await session.waitFor(async () => {
    const [s, a, r] = await Promise.all([selection(), session.run(readActivity), session.run(readRoster)]);
    return s.url.projectUid === B.uid && a.state?.includes(B.uid) && r.rows.length > 0 ? { s, a, r } : undefined;
  }, 20000);
  recorder.check("late:switched-to-b", { observed: { switched, loaded: !!onB }, expected: { switched: true, loaded: true }, pass: switched && !!onB });
  await release();
  await delay(3000);
  // Switching Projects aborts the old reads; a late reply is either canceled
  // by the client or delivered and discarded. Neither may reach Project B's view.
  const outcomes = heldIds.map(id => { const x = session.requests.get(id); return x?.failed ?? (x?.status ? `HTTP ${x.status}` : "pending"); });
  recorder.check("late:held-reads-resolved", { observed: outcomes, expected: "each canceled or delivered after the switch", pass: outcomes.length > 0 && outcomes.every(o => o !== "pending") });
  const [s, a, r, b] = await Promise.all([selection(), session.run(readActivity), session.run(readRoster), session.run(readBudget)]);
  recorder.check("late:run-summary", { observed: s.run, expected: `${B.namespace}/${B.name}`, pass: s.run === `${B.namespace}/${B.name}` });
  recorder.check("late:selection-identity", { observed: { projectUid: s.url.projectUid, status: s.status }, expected: { projectUid: B.uid, status: `Project UID ${B.uid}` }, pass: s.url.projectUid === B.uid && !!s.status?.includes(`Project UID ${B.uid}`) && !s.status.includes(A.uid) });
  recorder.check("late:activity-identity", { observed: a.state, expected: `Project UID ${B.uid}`, pass: !!a.state?.includes(B.uid) && !a.state.includes(A.uid) });
  const podsB = (await session.latestJSON("/dispatches", x => requestTargetsProject(x.url, B)))?.dispatches.flatMap(d => d.pods.map(p => p.uid)) ?? [];
  const crossed = podsB.filter(uid => podsA.has(uid));
  recorder.check("late:roster-no-project-a-sources", { observed: { rows: r.rows.length, sharedPodUids: crossed }, expected: { sharedPodUids: [] }, pass: r.rows.length > 0 && crossed.length === 0 && podsA.size > 0 });
  recorder.check("late:no-cross-run-error", { observed: { alert: s.alert, budgetStatus: b.status }, expected: "no 'another run'/'different run' error", pass: !/another run|different run/.test(`${s.alert ?? ""} ${b.status.join(" ")}`) });
  await shot("late-cross-project");
  await session.run(() => history.back());
  const backA = (await session.waitFor(async () => { const v = await selection(); return v.url.projectUid === A.uid && v.run === `${A.namespace}/${A.name}` ? v : undefined; }, 15000)) ?? await selection();
  // The roster remounts per Project run, so rows mean A's reads were answered rather than still held.
  const rosterA = await session.waitFor(rosterLoaded, 15000);
  recorder.check("late:back-to-a", { observed: { projectUid: backA.url.projectUid, run: backA.run, rosterRows: rosterA?.rows.length ?? 0 }, expected: { projectUid: A.uid, run: `${A.namespace}/${A.name}`, rosterRows: ">= 1" }, pass: backA.url.projectUid === A.uid && backA.run === `${A.namespace}/${A.name}` && !!rosterA });

  session.phase("abort-and-delay");
  await session.waitFor(rosterLoaded);
  for (const [suffix, surfaced, label] of [["/dispatches", async () => { const x = await session.run(readRoster); return x.status && /Failed to fetch|unavailable/i.test(x.status) ? x.status : undefined; }, "roster"],
    ["/activity", async () => { const x = await session.run(readActivity); return x.state?.startsWith("Unavailable") ? x.state : undefined; }, "activity"]]) {
    const before = gate.failures;
    gate.failOnce(url => requestTargetsProject(url, A) && new URL(url).pathname.endsWith(suffix));
    const shown = await session.waitFor(surfaced, 15000);
    recorder.check(`abort:${label}:surfaced`, { observed: shown ?? (gate.failures > before ? "abort not surfaced" : undefined), expected: "an unavailable state, not stale success", pass: !!shown });
    const recovered = label === "roster" ? await session.waitFor(rosterLoaded, 15000) : await session.waitFor(async () => { const x = await session.run(readActivity); return x.state?.startsWith("Following") ? x : undefined; }, 15000);
    recorder.check(`abort:${label}:recovered`, { observed: !!recovered, expected: true, pass: !!recovered });
  }
  const before = await session.waitFor(async () => { const x = await session.run(readBudget); return x.accounting ? x : undefined; }, 15000);
  gate.hold(url => requestTargetsProject(url, A) && new URL(url).pathname.endsWith("/budget"));
  await session.waitFor(() => held.length >= 1, 12000);
  await delay(6000);
  const during = await session.run(readBudget);
  recorder.check("delay:budget-retained", { observed: { held: held.length, before: before?.accounting, during: during.accounting, status: during.status }, expected: "last accounting stays rendered while the next read is delayed", pass: held.length >= 1 && !!before && !!during.accounting && during.status.length === 0 });
  await release();
  await session.call("Fetch.disable");

  session.phase("sse-disconnect");
  const live = obs.a14.liveDispatch;
  await session.navigate(logURL(live));
  const matchLive = url => streamMatches(url, A, sourceOf(live));
  const connected = await session.waitFor(async () => { const l = await session.run(readLog); return l.state?.includes("· connected") && session.streams(matchLive).some(x => x.status === 200) ? l : undefined; }, 20000);
  const initial = await session.run(readLog);
  recorder.check("sse:live-before-disconnect", { observed: initial.state, expected: "connected (the Pod must be running)", pass: !!connected });
  const firstStream = session.streams(matchLive).at(-1)?.requestId;
  // Offline emulation leaves an established EventSource connected; the relay resets the socket itself.
  const severed = network.disconnect();
  const dropped = await session.waitFor(async () => { const l = await session.run(readLog); return /reconnecting|offline/.test(l.state ?? "") ? l.state : undefined; }, 10000);
  recorder.check("sse:disconnect-surfaced", { observed: dropped ?? (await session.run(readLog)).state, expected: "reconnecting or offline", pass: !!dropped, note: `${severed} connections reset at the loopback relay` });
  await delay(2000);
  network.reconnect();
  const reopened = await session.waitFor(() => session.streams(matchLive).find(x => x.requestId !== firstStream && x.status === 200), 45000);
  recorder.check("sse:auto-reconnected", { observed: reopened ? { status: reopened.status } : "no new exact stream", expected: { status: 200 }, pass: !!reopened });
  await delay(3000);
  const afterAuto = await session.run(readLog);
  recorder.check("sse:no-duplicate-lines-after-reconnect", { observed: { retained: afterAuto.retained, duplicates: afterAuto.duplicates }, expected: { duplicates: 0 }, pass: afterAuto.retained !== null && afterAuto.duplicates === 0, note: "the server re-sends its 200-line tail on every new stream" });
  const beforeManual = new Set(session.streams(matchLive).map(x => x.requestId));
  const pressed = await session.run(clickButton, "Reconnect");
  const manual = await session.waitFor(() => session.streams(matchLive).find(x => !beforeManual.has(x.requestId) && x.status === 200), 15000);
  await delay(2500);
  // A running Pod keeps writing; sample until the DOM and the frame count agree.
  let sample;
  for (let i = 0; i < 3; i++) {
    sample = { retained: (await session.run(readLog)).retained, frames: manual?.messages.filter(m => m.event === "message").length };
    if (sample.retained === sample.frames) break;
    await delay(500);
  }
  recorder.check("sse:manual-reconnect-retails", { observed: { pressed, ...sample }, expected: "retained lines equal frames on the new stream", pass: pressed && !!manual && sample.retained === sample.frames });
  await shot("sse-reconnected");

  session.phase("missing-pod");
  const missing = obs.a14.missingPod;
  const matchMissing = url => streamMatches(url, A, sourceOf(missing));
  await session.navigate(logURL(missing));
  const errorState = await session.waitFor(async () => { const l = await session.run(readLog); return l.state?.includes("Source error") ? l.state : undefined; }, 20000);
  recorder.check("missing-pod:source-error", { observed: errorState ?? (await session.run(readLog)).state, expected: "Source error · … identity unavailable or changed", pass: !!errorState && /identity unavailable or changed|unavailable/.test(errorState) });
  await delay(8000);
  const attempts = session.streams(matchMissing).length;
  recorder.check("missing-pod:no-retry-loop", { observed: attempts, expected: 1, pass: attempts === 1 });
  const usable = await session.run(readSelection);
  recorder.check("missing-pod:workbench-usable", { observed: { podUid: usable.url.podUid, status: usable.status }, expected: { podUid: missing.podUid }, pass: usable.url.podUid === missing.podUid && !!usable.status?.includes(missing.pod) });
  await shot("missing-pod");
  const fake = fakeUid(live.podUid);
  await session.navigate(logURL(live, { podUid: fake }));
  const mismatch = await session.waitFor(async () => { const l = await session.run(readLog); return l.state?.includes("Source error") ? l.state : undefined; }, 20000);
  recorder.check("missing-pod:replaced-uid-refused", { observed: mismatch ?? (await session.run(readLog)).state, expected: "Source error · pod identity unavailable or changed", pass: !!mismatch?.includes("pod identity unavailable or changed") });

  session.phase("scroll");
  for (const v of viewports) {
    await session.viewport(v);
    await session.navigate(workbenchURL(origin, A, rootOf(A)));
    await session.waitFor(rosterLoaded);
    let placed = await session.run(scrollFirstPane);
    for (const pane of v.mobile && !placed ? ["activity", "agents", "workflow", "budget"] : []) {
      await session.run(showPane, pane);
      await delay(1200);
      placed = await session.run(scrollFirstPane);
      if (placed) break;
    }
    if (!placed) { recorder.unobservable(`scroll:${v.width}:pane`, "no visible pane overflowed at this width"); continue; }
    await session.run(clickButton, "Refresh");
    await delay(6500);
    const after = await session.run(paneScroll, placed.pane);
    recorder.check(`scroll:${v.width}:${placed.pane}`, { observed: { before: placed.scrollTop, after, range: placed.range }, expected: "within 2px across Refresh and one 5s poll", pass: after !== null && Math.abs(after - placed.scrollTop) <= 2 });
    await shot(`scroll-${v.width}`);
  }
  await session.viewport(viewports[0]);
  // The held executor's log overflows at every width (contract.test.mjs); any exact Project A source whose log overflows will do.
  const candidates = logSourceCandidates(await session.latestJSON("/dispatches", r => requestTargetsProject(r.url, A)), live);
  let overflowing;
  for (const source of candidates) {
    await session.navigate(logURL(source));
    if (await session.waitFor(async () => (await session.run(readLog)).scrollable > LOG_OVERFLOW_PX, 10000)) { overflowing = source; break; }
  }
  if (!overflowing) recorder.unobservable("scroll:log-viewport", `none of ${candidates.length} Project A log sources overflowed its viewport`);
  else {
    const top = await session.run(scrollLogTo, 0);
    await delay(300);
    const unfollowed = await session.run(readLog);
    await session.run(clickButton, "Refresh");
    await delay(6500);
    const logAfter = await session.run(readLog);
    recorder.check("scroll:log-viewport", { observed: { pod: overflowing.pod, scrollable: unfollowed.scrollable, set: top, after: logAfter.scrollTop, follow: logAfter.follow }, expected: { after: 0, follow: false }, pass: unfollowed.scrollable > LOG_OVERFLOW_PX && top === 0 && logAfter.scrollTop === 0 && logAfter.follow === false });
  }
}, { proxy: true });
