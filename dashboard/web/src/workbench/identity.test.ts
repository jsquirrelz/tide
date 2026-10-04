import { describe, expect, it } from "vitest";
import { projectSelection, resourceID, sameProject, selectionFromURL, selectionURL, selectDispatch } from "./identity";
import { adaptLegacyProject, mergeScopeInventory } from "./legacy";
import type { ProjectDetail } from "../lib/api";

const project = { namespace: "team-a", name: "demo", uid: "project-1" };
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
