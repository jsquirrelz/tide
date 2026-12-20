// A13: selection, identity and history navigation. Deep links to Project,
// Stage and Task by UID; every roster role and activity event; Back/Forward;
// selection and pins across reload; same-name replacement never shown as old.
import { fakeUid, projectLinkURL, workbenchURL } from "./lib/checks.mjs";
import { clickActivity, clickButton, clickRosterRow, clickTreeItem, readActivity, readSelection, showPane } from "./lib/probes.mjs";
import { delay, runProcedure } from "./lib/session.mjs";

await runProcedure("a13", async ({ session, recorder, observations: obs, shot, origin, viewports }) => {
  const project = obs.project;
  const root = { kind: "Project", name: project.name, uid: project.uid };
  const targets = obs.a13.targets;
  const label = t => `${t.kind}/${t.name}`;
  const titleOf = t => t.title ?? t.name;
  const selection = () => session.run(readSelection);
  const loaded = async () => { const s = await selection(); return s.titles.length > 0 && s.status && !/Scope inventory unavailable|Resolving Project link/.test(s.status) ? s : undefined; };
  const selectedAs = async t => { const s = await selection(); return s.url.uid === t.uid && s.status?.includes(label(t)) && s.selected.length <= 1 ? s : undefined; };
  const settle = async t => (await session.waitFor(() => selectedAs(t), 15000)) ?? await selection();

  await session.viewport(viewports[0]);

  session.phase("deep-links");
  for (const t of [root, ...targets]) {
    await session.navigate(workbenchURL(origin, project, t));
    const s = (await session.waitFor(async () => { const v = await loaded(); return v && v.status.includes(label(t)) ? v : undefined; })) ?? await selection();
    const id = `deep-link:${label(t)}`;
    recorder.check(`${id}:url`, { observed: s.url, expected: { kind: t.kind, resource: t.name, uid: t.uid, projectUid: project.uid }, pass: s.url.kind === t.kind && s.url.resource === t.name && s.url.uid === t.uid && s.url.projectUid === project.uid });
    recorder.check(`${id}:status`, { observed: s.status, expected: `contains ${label(t)} and Resource UID ${t.uid}, not absent`, pass: !!s.status?.includes(label(t)) && s.status.includes(`Resource UID ${t.uid}`) && !s.status.includes("absent") });
    recorder.check(`${id}:tree`, { observed: s.selected, expected: [titleOf(t)], pass: s.selected.length === 1 && s.selected[0] === titleOf(t) });
    recorder.check(`${id}:panes-follow`, { observed: s.scopeLabels, expected: `every unpinned pane labelled ${t.name}`, pass: s.scopeLabels.length > 0 && s.scopeLabels.every(x => x === t.name) });
  }

  session.phase("titles");
  await session.navigate(workbenchURL(origin, project, root));
  await session.waitFor(loaded);
  const scopes = await session.waitFor(() => session.latestJSON("/scopes"), 15000);
  const shownTitles = (await selection()).titles;
  if (!scopes) recorder.unobservable("titles:every-scope", "no /scopes response body");
  else {
    const expected = scopes.scopes.map(s => s.kind === "Project" ? s.name : s.title || s.name).sort();
    recorder.equal("titles:every-scope", [...shownTitles].sort(), expected, "tree titles come from native titles, identities from UIDs");
  }
  for (const change of obs.a13.titleChanges ?? []) {
    const t = targets.find(x => x.uid === change.uid) ?? { kind: change.kind, name: change.name, uid: change.uid };
    await session.navigate(workbenchURL(origin, project, t));
    const s = await settle(t);
    recorder.check(`titles:changed:${change.uid}`, { observed: { selected: s.selected, uid: s.url.uid }, expected: { selected: [change.title], uid: change.uid }, pass: s.selected[0] === change.title && s.url.uid === change.uid });
  }

  session.phase("history");
  await session.navigate(workbenchURL(origin, project, root));
  await session.waitFor(loaded);
  const visited = [root];
  for (const t of targets) {
    const clicked = await session.run(clickTreeItem, titleOf(t));
    const s = await settle(t);
    recorder.check(`history:select:${label(t)}`, { observed: { matches: clicked, uid: s.url.uid }, expected: { matches: 1, uid: t.uid }, pass: clicked === 1 && s.url.uid === t.uid });
    visited.push(t);
  }
  for (let i = visited.length - 2; i >= 0; i--) {
    await session.run(() => history.back());
    const s = await settle(visited[i]);
    recorder.check(`history:back-to:${label(visited[i])}`, { observed: { uid: s.url.uid, selected: s.selected }, expected: { uid: visited[i].uid, selected: [titleOf(visited[i])] }, pass: s.url.uid === visited[i].uid && s.selected[0] === titleOf(visited[i]) });
  }
  for (let i = 1; i < visited.length; i++) {
    await session.run(() => history.forward());
    const s = await settle(visited[i]);
    recorder.check(`history:forward-to:${label(visited[i])}`, { observed: { uid: s.url.uid, selected: s.selected }, expected: { uid: visited[i].uid, selected: [titleOf(visited[i])] }, pass: s.url.uid === visited[i].uid && s.selected[0] === titleOf(visited[i]) });
  }

  session.phase("roles");
  await session.navigate(workbenchURL(origin, project, root));
  await session.waitFor(loaded);
  const inventory = await session.waitFor(() => session.latestJSON("/dispatches"), 15000);
  if (!inventory) recorder.unobservable("roles:inventory", "no /dispatches response body");
  else {
    const rowCount = () => session.run(() => document.querySelectorAll(".tide-agent-table tbody tr").length);
    await session.waitFor(async () => (await rowCount()) === inventory.dispatches.length, 10000);
    // Roster rows keep inventory order at the Project root; a different count breaks that mapping.
    const aligned = recorder.equal("roles:rows", await rowCount(), inventory.dispatches.length);
    const roles = new Set();
    for (let i = 0; aligned && i < inventory.dispatches.length; i++) {
      const row = inventory.dispatches[i];
      roles.add(row.role);
      const clicked = await session.run(clickRosterRow, i);
      const s = (await session.waitFor(async () => { const v = await selection(); return v.url.jobUid === row.uid ? v : undefined; }, 8000)) ?? await selection();
      recorder.check(`roles:${row.role}:${row.name}`, { observed: { clicked, jobUid: s.url.jobUid, owner: s.url.uid, kind: s.url.kind }, expected: { jobUid: row.uid, owner: row.owner.uid, kind: row.owner.kind }, pass: clicked && s.url.jobUid === row.uid && s.url.uid === row.owner.uid && s.url.kind === row.owner.kind });
      await session.run(() => history.back());
      const back = await settle(root);
      recorder.check(`roles:${row.name}:back`, { observed: { uid: back.url.uid, jobUid: back.url.jobUid ?? null }, expected: { uid: root.uid, jobUid: null }, pass: back.url.uid === root.uid && !back.url.jobUid });
      await session.waitFor(async () => (await rowCount()) === inventory.dispatches.length, 8000);
    }
    recorder.check("roles:covered", { observed: [...roles].sort(), expected: "every role in the inventory selected once", pass: roles.size > 0 });
  }

  session.phase("events");
  const paused = await session.run(clickButton, "Pause activity");
  await delay(400);
  const activity = await session.latestJSON("/activity");
  const shown = await session.run(readActivity);
  if (!paused || !activity) recorder.unobservable("events:snapshot", `pause ${paused}, activity body ${!!activity}`);
  else {
    recorder.equal("events:snapshot", shown.times, activity.events.map(e => e.time), "paused list matches the last activity response");
    const limit = Math.min(activity.events.length, obs.a13.maxEvents ?? activity.events.length);
    for (let i = 0; i < limit; i++) {
      const e = activity.events[i];
      const clicked = await session.run(clickActivity, i, "scope");
      const s = (await session.waitFor(async () => { const v = await selection(); return v.url.uid === e.scope.uid ? v : undefined; }, 8000)) ?? await selection();
      recorder.check(`events:${i}:${e.reason}:scope`, { observed: { clicked, uid: s.url.uid, kind: s.url.kind }, expected: { uid: e.scope.uid, kind: e.scope.kind }, pass: clicked && s.url.uid === e.scope.uid && s.url.kind === e.scope.kind });
      // ActivityPane renders "View … logs" only for a complete source identity.
      if (e.dispatch?.jobUid && e.dispatch.podName && e.dispatch.podUid && e.dispatch.container) {
        const logs = await session.run(clickActivity, i, "logs");
        const d = (await session.waitFor(async () => { const v = await selection(); return v.url.podUid === e.dispatch.podUid ? v : undefined; }, 8000)) ?? await selection();
        recorder.check(`events:${i}:${e.reason}:source`, { observed: { clicked: logs, jobUid: d.url.jobUid, podUid: d.url.podUid, container: d.url.container }, expected: { jobUid: e.dispatch.jobUid, podUid: e.dispatch.podUid, container: e.dispatch.container }, pass: logs && d.url.jobUid === e.dispatch.jobUid && d.url.podUid === e.dispatch.podUid && d.url.container === e.dispatch.container });
        await session.run(() => history.back());
        await settle({ kind: e.scope.kind, name: e.scope.name, uid: e.scope.uid });
      }
    }
  }

  session.phase("refresh");
  const [first, last] = [targets[0], targets.at(-1)];
  await session.navigate(workbenchURL(origin, project, first));
  await settle(first);
  const pinned = await session.run(clickButton, "Pin budget scope");
  await session.run(clickTreeItem, titleOf(last));
  await settle(last);
  await session.reload();
  const r = await settle(last);
  const pin = await session.run(() => [...document.querySelectorAll(".tide-panel__scope")].map(b => b.textContent).find(t => t.startsWith("Pinned · ")) ?? null);
  recorder.check("refresh:selection", { observed: { uid: r.url.uid, selected: r.selected, status: r.status }, expected: { uid: last.uid, selected: [titleOf(last)] }, pass: r.url.uid === last.uid && r.selected[0] === titleOf(last) && !!r.status?.includes(label(last)) });
  recorder.check("refresh:pin", { observed: { pinned, label: pin }, expected: `Pinned · ${project.namespace}/${project.name} · ${first.name}`, pass: pinned && pin === `Pinned · ${project.namespace}/${project.name} · ${first.name}` });
  await shot("refresh-1440");

  session.phase("identity-collision", { allowStatuses: [409] });
  const absent = async (t, uid, id) => {
    await session.navigate(workbenchURL(origin, project, { ...t, uid }));
    const s = (await session.waitFor(async () => { const v = await selection(); return v.status?.includes("Resource absent from this snapshot") ? v : undefined; }, 15000)) ?? await selection();
    recorder.check(id, { observed: { status: s.status, selected: s.selected, uid: s.url.uid }, expected: { status: "Resource absent from this snapshot", selected: [], uid }, pass: !!s.status?.includes("Resource absent from this snapshot") && s.selected.length === 0 && s.url.uid === uid && s.absentNotice });
  };
  const task = targets.find(t => t.kind === "Task");
  await absent(task, fakeUid(task.uid), `collision:synthetic:${label(task)}`);
  await shot("collision-synthetic");
  const { replaced } = obs.a13;
  const alerted = async () => (await session.waitFor(async () => { const v = await selection(); return v.alert ? v : undefined; }, 15000)) ?? await selection();
  if (replaced.kind === "Project") {
    // Stage and Task names are digests of their Project UID, so a Project name is
    // the only scope name a run reuses. Its old UID must never reach the new run.
    await session.navigate(workbenchURL(origin, { ...project, uid: replaced.oldUid }));
    const o = await alerted();
    recorder.check(`collision:replaced-old:Project/${replaced.name}`, { observed: { alert: o.alert, selected: o.selected }, expected: "Project identity changed", pass: !!o.alert?.includes("Project identity changed") && o.selected.length === 0 });
    await shot("collision-replaced-old");
    await session.navigate(projectLinkURL(origin, project, replaced.oldUid));
    const l = await alerted();
    recorder.check(`collision:replaced-old-link:Project/${replaced.name}`, { observed: { alert: l.alert, url: l.url }, expected: "Project UID does not match the run in inventory", pass: !!l.alert?.includes("Project UID does not match the run in inventory") && l.url.projectUid === replaced.oldUid });
  } else {
    await absent(replaced, replaced.oldUid, `collision:replaced-old:${replaced.kind}/${replaced.name}`);
    await shot("collision-replaced-old");
  }
  const current = replaced.kind === "Project" ? root : { kind: replaced.kind, name: replaced.name, uid: replaced.newUid };
  await session.navigate(workbenchURL(origin, project, current));
  const n = await settle(current);
  recorder.check(`collision:replaced-new:${replaced.kind}/${replaced.name}`, { observed: { uid: n.url.uid, status: n.status, selected: n.selected }, expected: { uid: replaced.newUid, selected: 1 }, pass: n.url.uid === replaced.newUid && n.selected.length === 1 && !n.status?.includes("absent") && n.status?.includes(`Resource UID ${replaced.newUid}`) });
  const staleProject = fakeUid(project.uid);
  await session.navigate(projectLinkURL(origin, project, staleProject));
  const p1 = (await session.waitFor(async () => { const v = await selection(); return v.alert ? v : undefined; }, 15000)) ?? await selection();
  recorder.check("collision:project-link-stale-uid", { observed: { alert: p1.alert, url: p1.url }, expected: "Project UID does not match the run in inventory", pass: !!p1.alert?.includes("Project UID does not match the run in inventory") && p1.url.projectUid === staleProject });
  await session.navigate(workbenchURL(origin, { ...project, uid: staleProject }));
  const p2 = (await session.waitFor(async () => { const v = await selection(); return v.alert ? v : undefined; }, 15000)) ?? await selection();
  recorder.check("collision:project-exact-stale-uid", { observed: { alert: p2.alert, selected: p2.selected }, expected: "Project identity changed", pass: !!p2.alert?.includes("Project identity changed") && p2.selected.length === 0 });
  await shot("collision-project");

  session.phase("widths");
  for (const v of viewports) {
    await session.viewport(v);
    await session.navigate(workbenchURL(origin, project, task));
    if (v.mobile) await session.run(showPane, "explorer");
    const s = await settle(task);
    recorder.check(`width:${v.width}`, { observed: { width: s.width, scrollWidth: s.scrollWidth, uid: s.url.uid, selected: s.selected }, expected: { width: v.width, scrollWidth: v.width, uid: task.uid }, pass: s.width === v.width && s.scrollWidth === v.width && s.url.uid === task.uid && s.selected[0] === titleOf(task) });
    await shot(`task-${v.width}`);
  }
});
