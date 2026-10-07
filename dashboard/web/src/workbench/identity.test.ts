import { describe, expect, it } from "vitest";
import { projectSelection, resourceID, sameProject, selectionFromURL, selectionURL, selectDispatch, resolveWorkbenchURL } from "./identity";
import { adaptLegacyProject, mergeScopeInventory } from "./legacy";
import type { ProjectDetail } from "../lib/api";

const project = { namespace: "team-a", name: "demo", uid: "project-1" };
const inventory = { projects: [project], loading: false, error: null };
const link = (query: string) => new URL(`https://tide.local/workbench?${query}`);

describe("inventory-backed workbench links", () => {
  it.each(["project=demo&namespace=team-a", "project=demo&namespace=team-a&projectUid=project-1", "project=demo", "project=demo&projectUid=project-1"])("resolves the intended live Project: %s", query => {
    expect(resolveWorkbenchURL(link(query), inventory)).toEqual({ status: "resolved", selection: projectSelection(project), normalize: true });
  });

  it("waits for a successful current fetch instead of binding retained rows", () => {
    expect(resolveWorkbenchURL(link("project=demo"), { ...inventory, loading: true }).status).toBe("pending");
    expect(resolveWorkbenchURL(link("project=demo"), { ...inventory, error: new Error("HTTP 503") })).toMatchObject({ status: "invalid", error: expect.stringMatching(/inventory unavailable.*HTTP 503/i) });
  });

  it("requires namespace to disambiguate names even when a UID is supplied", () => {
    const duplicate = { ...project, namespace: "team-b", uid: "project-2" };
    const both = { ...inventory, projects: [project, duplicate] };
    expect(resolveWorkbenchURL(link("project=demo&projectUid=project-1"), both)).toMatchObject({ status: "invalid", error: expect.stringMatching(/ambiguous.*namespace/i) });
    expect(resolveWorkbenchURL(link("project=demo&namespace=team-b"), both)).toMatchObject({ status: "resolved", selection: projectSelection(duplicate) });
    expect(resolveWorkbenchURL(link("project=demo&namespace=team-a"), { ...inventory, projects: [project, project] })).toMatchObject({ status: "invalid", error: expect.stringMatching(/ambiguous/i) });
  });

  it.each([
    ["project=demo&namespace=team-a&projectUid=old", inventory.projects, /UID.*match/i],
    ["project=missing", inventory.projects, /not found/i],
    ["project=demo&namespace=missing", inventory.projects, /not found/i],
    ["project=demo", [], /inventory.*empty/i],
    ["project=demo", [{ ...project, uid: undefined }], /UID unavailable/i],
  ])("rejects unavailable or replaced identity: %s", (query, projects, error) => {
    expect(resolveWorkbenchURL(link(query), { ...inventory, projects })).toMatchObject({ status: "invalid", error: expect.stringMatching(error) });
  });

  it.each(["", "layout=review"])("distinguishes genuinely unscoped entry: %s", query => {
    expect(resolveWorkbenchURL(link(query), inventory)).toEqual({ status: "unscoped" });
  });

  it.each([
    "project=demo&kind=Task", "project=demo&resource=t", "project=demo&uid=t1", "project=demo&job=j", "project=demo&jobUid=j1",
    "project=demo&pod=p", "project=demo&podUid=p1", "project=demo&container=subagent", "namespace=team-a", "projectUid=p1", "project=",
    "project=demo&namespace=", "project=demo&projectUid=", "project=demo&project=other",
  ])("does not downgrade malformed identity to Project resolution: %s", query => {
    expect(resolveWorkbenchURL(link(query), inventory).status).toBe("invalid");
  });

  it("preserves exact Stage, Task and dispatch identity without depending on inventory", () => {
    for (const kind of ["Stage", "Task"] as const) {
      const selection = { resource: { project, kind, name: "scope", uid: "scope-1" } };
      expect(resolveWorkbenchURL(selectionURL(selection, link("layout=review").href), { projects: [], loading: true, error: null })).toEqual({ status: "resolved", selection, normalize: false });
      const dispatch = selectDispatch({ owner: selection.resource, jobName: "job", jobUid: "job-1", podName: "pod", podUid: "pod-1", container: "subagent" });
      expect(resolveWorkbenchURL(selectionURL(dispatch, link("").href), { ...inventory, error: new Error("503") })).toEqual({ status: "resolved", selection: dispatch, normalize: false });
    }
  });

  it.each(["kind=Unknown", "kind=", "resource=other", "uid=other", "container=subagent", "job=j&jobUid=", "pod=p&podUid=p1", "job=j&jobUid=j1&pod=p", "job=j&jobUid=j1&pod=p&podUid=p1&container="])("rejects malformed exact scope and dispatch: %s", query => {
    const url = selectionURL(projectSelection(project), link("").href);
    for (const [key, value] of new URLSearchParams(query)) url.searchParams.set(key, value);
    expect(selectionFromURL(url)).toBeNull();
    expect(resolveWorkbenchURL(url, inventory).status).toBe("invalid");
  });
});
const fixture: ProjectDetail = {
  ...project, phase: "Running", activeMilestoneCount: 1,
  budget: { capCents: 1000, currentSpend: 123, withinBudget: true },
  milestones: [{ name: "m", namespace: "team-a", uid: "m-1", parent: "demo", parentUid: "project-1", phase: "Running" }],
  phases: [{ name: "ph", namespace: "team-a", uid: "ph-1", parent: "m", parentUid: "m-1", phase: "WaitingApproval" }],
  plans: [{ name: "pl", namespace: "team-a", uid: "pl-1", parent: "ph", parentUid: "ph-1", phase: "Pending" }],
};

describe("workbench scoped identity", () => {
  it("distinguishes reused names and namespaces while tolerating display-name changes", () => {
    expect(sameProject(project, { ...project, uid: "replacement" })).toBe(false);
    expect(sameProject(project, { ...project, namespace: "team-b" })).toBe(false);
    const key = projectSelection(project).resource;
    expect(resourceID(key)).toBe(resourceID({ ...key, name: "new title" }));
  });

  it("round trips an exact dispatch without putting layout or other pane preferences in domain state", () => {
    const selection = selectDispatch({ owner: { project, kind: "Task", name: "task / 1", uid: "task-1" }, jobName: "job-1", jobUid: "j1", podName: "pod-1", podUid: "p1" });
    const url = selectionURL(selection, "https://tide.local/?layout=review#old");
    expect(url.pathname).toBe("/workbench");
    expect(url.searchParams.get("layout")).toBe("review");
    expect(selectionFromURL(url)).toEqual(selection);
    expect(selectionFromURL(new URL("https://tide.local/?project=demo"))).toBeNull();
    url.searchParams.delete("podUid");
    expect(selectionFromURL(url)).toBeNull();
  });

  it("preserves original evidence, policies, states, and native kinds", () => {
    const model = adaptLegacyProject(fixture);
    expect(model.scopes.map(s => s.nativeKind)).toEqual(["Project", "Milestone", "Phase", "Plan"]);
    expect(model.scopes[2].state).toBe("WaitingApproval");
    expect(model.scopes[3].source).toBe(fixture.plans[0]);
    expect(model.root.source).toBe(fixture);
    expect(model.identityGaps).toEqual([]);
    expect(model.scopes[2].parentID).toBe(resourceID(model.scopes[1].key));
  });

  it("does not attach a retained subtree to a replacement parent or another namespace", () => {
    const bad = structuredClone(fixture);
    bad.milestones[0].uid = "replacement-milestone";
    bad.milestones.push({ ...fixture.milestones[0], namespace: "team-b" });
    const model = adaptLegacyProject(bad);
    expect(model.scopes.map(s => s.key.uid)).toEqual(["project-1", "replacement-milestone"]);
    expect(model.identityGaps).toEqual(["Milestone/m", "Phase/ph", "Plan/pl"]);
  });

  it("never synthesizes a UID from a legacy name", () => {
    expect(() => adaptLegacyProject({ ...fixture, uid: undefined })).toThrow(/UID unavailable/);
    const model = adaptLegacyProject({ ...fixture, milestones: [{ ...fixture.milestones[0], uid: undefined }] });
    expect(model.scopes).toHaveLength(1);
    expect(model.identityGaps).toHaveLength(3);
  });
});

it("includes auxiliary Task ownership and rejects unrooted scope cycles", () => {
  const row = (kind: "Project" | "Task", name: string, uid: string, parentUid?: string) => ({ kind, name, uid, parentUid, state: "Running", conditions: [], dependsOn: [] });
  const model = mergeScopeInventory(adaptLegacyProject(fixture), { projectUid: project.uid, namespace: project.namespace, scopes: [row("Task", "candidate", "candidate", "seed"), row("Task", "seed", "seed", project.uid), row("Project", project.name, project.uid), row("Task", "cycle", "cycle", "cycle")] });
  expect(model.scopes.map(s => s.key.uid)).toEqual([project.uid, "seed", "candidate"]);
  expect(model.scopes[2].parentID).toBe(resourceID(model.scopes[1].key));
  expect(model.identityGaps).toEqual(["Task/cycle"]);
  expect(() => mergeScopeInventory(model, { projectUid: "old", namespace: project.namespace, scopes: [] })).toThrow(/different run/);
});
