// A16: accounting, attribution, artifacts and operator handoffs. Budget panels
// match Project status and role receipts to the cent, every charge is
// attributed or explicitly unattributed, artifact provenance resolves to the
// recorded commits and digests, and approval text matches controller state.
import { dollarsToCents, expectedHandoffText, requestTargetsProject, roleFromLabel, sumByRole, workbenchURL } from "./lib/checks.mjs";
import { clickButton, readArtifacts, readBudget, readHandoff, readSelection, setControl, showPane } from "./lib/probes.mjs";
import { delay, runProcedure } from "./lib/session.mjs";

await runProcedure("a16", async ({ session, recorder, observations: obs, shot, origin, viewports }) => {
  const project = obs.project;
  const status = obs.a16.projectStatus;
  const root = { kind: "Project", name: project.name, uid: project.uid };
  const actor = obs.a16.actor ?? "qualification-observer";
  const budgetFor = uid => async () => {
    const b = await session.run(readBudget);
    const s = await session.run(readSelection);
    return b.accounting && s.url.uid === uid ? b : undefined;
  };

  await session.viewport(viewports[0]);

  session.phase("accounting");
  await session.navigate(workbenchURL(origin, project, root));
  const menu = await session.run(clickButton, "Layout");
  const review = menu && await session.waitFor(() => session.run(clickButton, "Review"), 5000);
  await session.run(clickButton, "Layout");
  const panes = await session.run(() => [...document.querySelectorAll("section.tide-panel")].map(s => s.getAttribute("aria-label")));
  recorder.equal("layout:review", { review: !!review, panes }, { review: true, panes: ["explorer", "workflow", "evidence", "budget", "deliverables", "activity"] });
  const b = (await session.waitFor(budgetFor(root.uid), 20000)) ?? await session.run(readBudget);
  const a = b.accounting ?? {};
  const shown = {
    recordedCents: dollarsToCents(a["Project recorded charges"]),
    reservedCents: dollarsToCents(a["Project reserved"]),
    explicitCapCents: a["Explicit Project cap"] === "Not set" ? 0 : dollarsToCents(a["Explicit Project cap"]),
    unknownCostDispatches: a["Unknown-cost dispatches"] === undefined ? null : Number(a["Unknown-cost dispatches"]),
    tokensSpent: a["Tokens charged"] === undefined ? null : Number(a["Tokens charged"].replaceAll(",", "")),
  };
  const want = { recordedCents: status.costSpentCents, unknownCostDispatches: status.unknownCostDispatches, tokensSpent: status.tokensSpent };
  if (status.reservedCents !== undefined) want.reservedCents = status.reservedCents;
  if (status.explicitCapCents !== undefined) want.explicitCapCents = status.explicitCapCents;
  for (const [key, value] of Object.entries(want)) recorder.check(`accounting:dom:${key}`, { observed: shown[key], expected: value, pass: shown[key] === value });
  const api = await session.latestJSON("/budget", r => requestTargetsProject(r.url, project) && new URL(r.url).searchParams.get("scopeUid") === root.uid);
  if (!api) recorder.unobservable("accounting:api", "no /budget response body for the Project scope");
  else for (const key of Object.keys(want)) recorder.check(`accounting:api:${key}`, { observed: api[key], expected: want[key], pass: api[key] === want[key] });

  session.phase("attribution");
  if (!b.roles) recorder.unobservable("attribution:roles", b.attributionUnavailable ? "Role attribution unavailable for this snapshot" : "no role section rendered");
  else {
    const roles = {};
    let unattributed = null;
    for (const [labelText, text] of Object.entries(b.roles)) {
      if (labelText === "Unattributed") unattributed = dollarsToCents(text);
      else roles[roleFromLabel(labelText)] = dollarsToCents(text);
    }
    const receipts = sumByRole(obs.a16.receipts);
    const total = Object.values(receipts).reduce((x, y) => x + y, 0);
    for (const role of new Set([...Object.keys(roles), ...Object.keys(receipts)])) {
      recorder.check(`attribution:role:${role}`, { observed: roles[role] ?? null, expected: receipts[role] ?? null, pass: (roles[role] ?? null) === (receipts[role] ?? null) });
    }
    recorder.check("attribution:unattributed", { observed: unattributed, expected: status.costSpentCents - total, pass: unattributed === status.costSpentCents - total });
    const sum = Object.values(roles).reduce((x, y) => x + y, 0) + (unattributed ?? NaN);
    recorder.check("attribution:every-charge-once", { observed: sum, expected: status.costSpentCents, pass: sum === status.costSpentCents, note: "role totals plus Unattributed equal Project recorded charges" });
  }
  await shot("accounting-1440");

  for (const scope of obs.a16.scopes) {
    const id = `${scope.kind}/${scope.name}`;
    session.phase(`scope:${id}`);
    await session.navigate(workbenchURL(origin, project, scope));
    const sb = (await session.waitFor(budgetFor(scope.uid), 20000)) ?? await session.run(readBudget);

    for (const env of scope.envelopes ?? []) {
      const row = sb.envelopes?.find(e => e.scope === `${env.kind}/${env.name}`);
      const t = row?.totals ?? {};
      const observed = row ? {
        relation: row.relation, allocatedCents: dollarsToCents(t.Allocation), settledCents: dollarsToCents(t["Executor settled"]),
        reservedCents: dollarsToCents(t["Executor reserved"]), headroomCents: dollarsToCents(t.Headroom), holds: row.holds,
      } : undefined;
      const expected = { relation: env.uid === scope.uid ? "Selected scope" : "Ancestor", allocatedCents: env.allocatedCents, settledCents: env.settledCents, reservedCents: env.reservedCents, headroomCents: env.headroomCents, holds: env.holds ?? 0 };
      recorder.equal(`envelope:${id}:${env.kind}/${env.name}`, observed, expected);
    }
    if (scope.envelopes) recorder.equal(`envelope:${id}:count`, sb.envelopes?.length, scope.envelopes.length, "overlapping ancestor envelopes listed once each");

    for (const pane of scope.artifacts ? ["evidence", "deliverables"] : []) {
      const loaded = await session.waitFor(async () => { const x = await session.run(readArtifacts, pane); return x.state && x.state !== "artifact-state-loading" ? x : undefined; }, 20000);
      const files = [];
      const tabCount = loaded?.tabs.length ?? 0;
      for (let i = 0; i < Math.max(tabCount, loaded?.provenance ? 1 : 0); i++) {
        if (tabCount) await session.run((p, n) => document.querySelectorAll(`section.tide-panel[aria-label="${p}"] [role="tab"]`)[n]?.click(), pane, i);
        await delay(200);
        const p = (await session.run(readArtifacts, pane)).provenance ?? {};
        files.push({ path: p.Path, commit: p.Commit, sha256: p["SHA-256"], sourceUID: p["Source UID"] });
      }
      recorder.check(`artifacts:${id}:${pane}:state`, { observed: loaded?.state, expected: "artifact-state-available", pass: loaded?.state === "artifact-state-available" });
      for (const want of scope.artifacts) {
        const got = files.find(f => f.path === want.path);
        recorder.equal(`artifacts:${id}:${pane}:${want.path}`, got, { path: want.path, commit: want.commit, sha256: want.sha256, sourceUID: want.sourceUID });
      }
      const reads = session.responses("/artifacts").filter(r => new URL(r.url).searchParams.get("scopeUid") === scope.uid).map(r => r.status);
      recorder.check(`artifacts:${id}:${pane}:http`, { observed: reads, expected: "every artifact read HTTP 200", pass: reads.length > 0 && reads.every(x => x === 200) });
    }

    if (scope.handoff) {
      const h = await session.waitFor(async () => { const x = await session.run(readHandoff, "evidence"); return x.present ? x : undefined; }, 20000);
      if (!h) { recorder.unobservable(`handoff:${id}`, "no Approval command section in the evidence pane"); continue; }
      if (scope.handoff.command) {
        // Writes are caught by this phase's read-only check; typing only prepares text.
        const typed = scope.handoff.actorRequired ? await session.run(setControl, 'input[aria-label="Approval actor"]', actor, "input") : true;
        await delay(300);
        const after = await session.run(readHandoff, "evidence");
        const text = expectedHandoffText(scope.handoff.command, !!scope.handoff.actorRequired, actor);
        recorder.check(`handoff:${id}:command`, { observed: { typed, command: after.command }, expected: text, pass: typed && after.command === text });
      } else {
        recorder.check(`handoff:${id}:unavailable`, { observed: { command: h.command, reason: h.reason }, expected: { command: null, reason: scope.handoff.unavailableReason }, pass: h.command === null && h.reason === scope.handoff.unavailableReason });
      }
      if (scope.revisionApproval) recorder.check(`handoff:${id}:revision-approval`, { observed: h.revisionApproval, expected: scope.revisionApproval, pass: h.revisionApproval === scope.revisionApproval });
    }
    await shot(`scope-${scope.kind}-${scope.name}`.replace(/[^A-Za-z0-9._-]/g, "_"));
  }

  session.phase("widths");
  await session.navigate(workbenchURL(origin, project, root));
  for (const v of viewports) {
    await session.viewport(v);
    if (v.mobile) await session.run(showPane, "budget");
    const wb = (await session.waitFor(budgetFor(root.uid), 15000)) ?? await session.run(readBudget);
    const page = await session.run(readSelection);
    const recorded = dollarsToCents(wb.accounting?.["Project recorded charges"]);
    recorder.check(`width:${v.width}`, { observed: { recorded, width: page.width, scrollWidth: page.scrollWidth }, expected: { recorded: status.costSpentCents, scrollWidth: v.width }, pass: recorded === status.costSpentCents && page.scrollWidth === v.width });
    await shot(`budget-${v.width}`);
  }
});
