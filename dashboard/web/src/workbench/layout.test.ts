import { describe, expect, it } from "vitest";
import { parseLayout, preset } from "./layout";

describe("saved workbench layout recovery", () => {
  it("accepts every preset with exactly six distinct pane slots", () => {
    for (const name of ["Default", "Monitor", "Debug", "Review"]) expect(parseLayout(JSON.parse(JSON.stringify(preset(name))))).toEqual(preset(name));
  });
  it("rejects malformed, obsolete, collapsed, or unusable layouts", () => {
    const base = preset();
    for (const value of [null, {}, { ...base, version: 0 }, { ...base, top: Infinity }, { ...base, columns: [0, 50, 50] }, { ...base, columns: [30, 30, 30] }, { ...base, panes: base.panes.map(p => ({ ...p, hidden: true })) }, { ...base, panes: base.panes.map(p => ({ ...p, id: "duplicate" })) }, { ...base, panes: [null, ...base.panes.slice(1)] }]) expect(parseLayout(value)).toBeNull();
  });
});


describe("retained pane pin identity", () => {
  const project = { namespace: "stage-first", name: "original-run", uid: "original-project-uid" };
  const pin = { resource: { project, kind: "Task" as const, name: "original-task", uid: "original-task-uid" }, dispatch: { owner: { project, kind: "Task" as const, name: "original-task", uid: "original-task-uid" }, jobName: "original-check", jobUid: "original-job-uid", podName: "original-pod", podUid: "original-pod-uid", container: "subagent", attempt: 2, verificationIteration: 1 } };
  it("retains exact pins through local and named-layout serialization", () => {
    const value = { ...preset(), panes: preset().panes.map(p => p.id === "pane-3" ? { ...p, pin } : p) };
    const restored = parseLayout(JSON.parse(JSON.stringify(value)));
    expect(restored).toEqual(value);
    expect(restored?.panes[3].pin).not.toBe(pin);
    expect(restored?.panes[3].pin?.resource.project).not.toBe(project);
  });
  it("preserves pane identity through presets while geometry changes", () => {
    const value = { ...preset(), panes: preset().panes.map(p => p.id === "pane-3" ? { ...p, pin } : p) };
    for (const name of ["Default", "Monitor", "Debug", "Review"]) expect(parseLayout(JSON.parse(JSON.stringify(preset(name, value))))?.panes.find(p => p.id === "pane-3")?.pin).toEqual(pin);
  });
  it("rejects malformed or reassigned stored pins without fetching another source", () => {
    const wrong = [null, {}, { resource: {} }, { ...pin, resource: { ...pin.resource, kind: "Unknown" } }, { ...pin, resource: { ...pin.resource, kind: "Project" } }, { ...pin, dispatch: { ...pin.dispatch, owner: { ...pin.resource, uid: "different-task-uid" } } }, { ...pin, dispatch: { ...pin.dispatch, owner: { ...pin.resource, project: {} } } }, { ...pin, dispatch: { ...pin.dispatch, owner: { ...pin.resource, name: "different-task-name" } } }, { ...pin, dispatch: { ...pin.dispatch, podUid: undefined } }, { ...pin, dispatch: { ...pin.dispatch, jobUid: "" } }, { ...pin, dispatch: { ...pin.dispatch, attempt: -1 } }];
    for (const pin of wrong) {
      const value = { ...preset(), panes: preset().panes.map(p => p.id === "pane-3" ? { ...p, pin } : p) };
      expect(parseLayout(value), JSON.stringify(pin)).toBeNull();
    }
  });
});
