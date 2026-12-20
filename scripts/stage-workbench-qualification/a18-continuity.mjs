// A18: legacy links stay usable beside Stage Projects of the same release. Old
// #/plan/<name> links and the legacy graph open each recorded Milestone, Phase,
// Plan and Task; workbench links resolve legacy scopes by UID; the Project list
// keeps both topologies with their exact identities.
import { eventStreamBudget, MAX_EVENT_STREAMS, projectLinkURL, workbenchURL } from "./lib/checks.mjs";
import { chooseLegacyProject, clickLegacyNode, readLegacy, readSelection, showPane } from "./lib/probes.mjs";
import { runProcedure } from "./lib/session.mjs";

const DISCLOSURE = "Legacy project: execution retains Milestone → Phase → Plan hierarchy";

await runProcedure("a18", async ({ session, recorder, observations: obs, shot, origin, viewports }) => {
  const { legacyProjects, stageProjects } = obs.a18;
  const legacy = () => session.run(readLegacy);
  const selection = () => session.run(readSelection);
  const label = (p, t) => `${p.name}:${t.kind}/${t.name}`;
  const names = (view, kind) => [...new Set(view.nodes.filter(n => n.kind === kind).map(n => n.name))].sort();
  const pick = async p => {
    const clicked = await session.run(chooseLegacyProject, `${p.namespace}/${p.name}`);
    return (await session.waitFor(async () => { const v = await legacy(); return v.picker === p.name ? v : undefined; }, 10000)) ? clicked : 0;
  };
  // Each legacy pane once opened its own stream to one URL; six same-origin
  // streams stalled navigations. The page holds one per URL, within the bound.
  const streamBudget = id => {
    const open = session.openStreams();
    recorder.check(`event-streams:${id}`, { observed: open, expected: `at most ${MAX_EVENT_STREAMS}, one per stream URL`, pass: eventStreamBudget(open) });
  };

  await session.viewport(viewports[0]);

  session.phase("inventory");
  await session.navigate(new URL("/", origin).href);
  const listed = await session.waitFor(() => session.latestJSON("/projects"), 15000);
  if (!listed) recorder.unobservable("coexistence:inventory", "no /api/v1/projects response body");
  else {
    const find = p => listed.find(x => x.name === p.name && x.namespace === p.namespace);
    for (const p of legacyProjects) {
      const row = find(p);
      recorder.check(`coexistence:legacy:${p.name}`, { observed: row && { uid: row.uid, topologyMode: row.topologyMode ?? "" }, expected: { uid: p.uid, topologyMode: "not stages" }, pass: !!row && row.uid === p.uid && row.topologyMode !== "stages" });
    }
    for (const p of stageProjects) {
      const row = find(p);
      recorder.check(`coexistence:stages:${p.name}`, { observed: row && { uid: row.uid, topologyMode: row.topologyMode }, expected: { uid: p.uid, topologyMode: "stages" }, pass: !!row && row.uid === p.uid && row.topologyMode === "stages" });
    }
  }

  for (const p of legacyProjects) {
    session.phase(`legacy-dashboard:${p.name}`);
    await session.navigate(new URL("/", origin).href);
    const chosen = await pick(p);
    recorder.check(`legacy:${p.name}:picker-selected-one`, { observed: chosen, expected: 1, pass: chosen === 1 });
    const wanted = kind => p.scopes.filter(s => s.kind === kind).map(s => s.name).sort();
    const graph = (await session.waitFor(async () => { const v = await legacy(); return wanted("Plan").every(n => names(v, "plan").includes(n)) ? v : undefined; }, 20000)) ?? await legacy();
    for (const kind of ["Milestone", "Phase", "Plan"]) {
      const shown = names(graph, kind.toLowerCase());
      recorder.check(`legacy:${p.name}:graph:${kind}`, { observed: shown, expected: `includes ${wanted(kind).join(", ")}`, pass: wanted(kind).length > 0 && wanted(kind).every(n => shown.includes(n)) });
    }
    // Each recorded node opens its own panel and an artifact state that is not an error.
    for (const s of p.scopes.filter(x => ["Milestone", "Phase", "Plan"].includes(x.kind))) {
      const kind = s.kind.toLowerCase();
      const clicked = await session.run(clickLegacyNode, kind, s.name);
      const v = (await session.waitFor(async () => { const x = await legacy(); return x.panel?.heading === `${kind}/${s.name}` && x.panel.artifact && x.panel.artifact !== "artifact-state-loading" ? x : undefined; }, 15000)) ?? await legacy();
      recorder.check(`legacy-panel:${label(p, s)}`, { observed: { clicked, panel: v.panel }, expected: { clicked: 1, heading: `${kind}/${s.name}`, artifact: "a state other than error" }, pass: clicked === 1 && v.panel?.heading === `${kind}/${s.name}` && !!v.panel.artifact && v.panel.artifact !== "artifact-state-error" });
    }
    streamBudget(`legacy-panels:${p.name}`);
    await shot(`legacy-graph-${p.name}`);
    for (const plan of p.plans) {
      const link = new URL(`/#/plan/${encodeURIComponent(plan.name)}`, origin).href;
      // From "/" or an open #/plan/ hash, navigating to the link is a same-document
      // hash change; about:blank first makes it the fresh load the check names.
      await session.navigate("about:blank");
      await session.navigate(link);
      await pick(p);
      const v = (await session.waitFor(async () => { const x = await legacy(); return plan.tasks.every(t => names(x, "task").includes(t)) ? x : undefined; }, 20000)) ?? await legacy();
      const reads = session.responses(`/plans/${encodeURIComponent(plan.name)}`).map(r => r.status);
      streamBudget(`legacy-link:#/plan/${plan.name}`);
      recorder.check(`legacy-link:#/plan/${plan.name}`, { observed: { hash: v.hash, tasks: names(v, "task"), reads }, expected: { hash: `#/plan/${encodeURIComponent(plan.name)}`, tasks: plan.tasks, reads: "HTTP 200" }, pass: v.hash === `#/plan/${encodeURIComponent(plan.name)}` && plan.tasks.length > 0 && plan.tasks.every(t => names(v, "task").includes(t)) && reads.length > 0 && reads.every(x => x === 200) });
    }
  }

  for (const p of legacyProjects) {
    session.phase(`workbench-legacy:${p.name}`);
    const root = { kind: "Project", name: p.name, uid: p.uid };
    await session.navigate(projectLinkURL(origin, p));
    const resolved = (await session.waitFor(async () => { const v = await selection(); return v.url.projectUid && v.status?.includes(`Project/${p.name}`) ? v : undefined; }, 15000)) ?? await selection();
    recorder.check(`link:name-only:${p.name}`, { observed: { projectUid: resolved.url.projectUid ?? null, status: resolved.status }, expected: { projectUid: p.uid }, pass: resolved.url.projectUid === p.uid && !!resolved.status?.includes(`Resource UID ${p.uid}`) });
    const note = (await session.waitFor(async () => (await legacy()).explorerNote, 10000)) ?? null;
    recorder.equal(`workbench:${p.name}:disclosure`, note, DISCLOSURE);
    for (const t of [root, ...p.scopes]) {
      await session.navigate(workbenchURL(origin, p, t));
      const s = (await session.waitFor(async () => { const v = await selection(); return v.titles.length && v.status?.includes(`${t.kind}/${t.name}`) && v.selected.length ? v : undefined; }, 15000)) ?? await selection();
      const id = `deep-link:${label(p, t)}`;
      recorder.check(`${id}:url`, { observed: s.url, expected: { kind: t.kind, resource: t.name, uid: t.uid, projectUid: p.uid }, pass: s.url.kind === t.kind && s.url.resource === t.name && s.url.uid === t.uid && s.url.projectUid === p.uid });
      recorder.check(`${id}:status`, { observed: s.status, expected: `contains ${t.kind}/${t.name} and Resource UID ${t.uid}, not absent`, pass: !!s.status?.includes(`${t.kind}/${t.name}`) && s.status.includes(`Resource UID ${t.uid}`) && !s.status.includes("absent") });
      recorder.check(`${id}:tree`, { observed: s.selected, expected: [t.name], pass: s.selected.length === 1 && s.selected[0] === t.name });
    }
  }

  session.phase("workbench-stages");
  for (const p of stageProjects) {
    await session.navigate(workbenchURL(origin, p));
    const s = (await session.waitFor(async () => { const v = await selection(); return v.titles.length && v.status?.includes(`Project/${p.name}`) ? v : undefined; }, 15000)) ?? await selection();
    const note = (await legacy()).explorerNote;
    recorder.check(`workbench:${p.name}:stages`, { observed: { uid: s.url.uid, selected: s.selected, note }, expected: { uid: p.uid, selected: [p.name], note: "not the legacy disclosure" }, pass: s.url.uid === p.uid && s.selected[0] === p.name && note !== DISCLOSURE && !!s.status?.includes(`Resource UID ${p.uid}`) });
  }

  session.phase("widths");
  const p = legacyProjects.find(x => x.scopes.some(s => s.kind === "Task") && x.plans.length);
  const task = p.scopes.find(s => s.kind === "Task");
  for (const v of viewports) {
    await session.viewport(v);
    await session.navigate(workbenchURL(origin, p, task));
    if (v.mobile) await session.run(showPane, "explorer");
    const s = (await session.waitFor(async () => { const x = await selection(); return x.url.uid === task.uid && x.selected.length ? x : undefined; }, 15000)) ?? await selection();
    recorder.check(`width:${v.width}`, { observed: { width: s.width, scrollWidth: s.scrollWidth, uid: s.url.uid, selected: s.selected }, expected: { width: v.width, scrollWidth: v.width, uid: task.uid }, pass: s.width === v.width && s.scrollWidth === v.width && s.url.uid === task.uid && s.selected[0] === task.name });
    streamBudget(`workbench:${v.width}`);
    await shot(`workbench-legacy-task-${v.width}`);
    await session.navigate(new URL(`/#/plan/${encodeURIComponent(p.plans[0].name)}`, origin).href);
    await pick(p);
    await session.waitFor(async () => { const x = await legacy(); return p.plans[0].tasks.every(t => names(x, "task").includes(t)); }, 15000);
    await shot(`legacy-plan-${v.width}`);
  }
});
