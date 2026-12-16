import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import AgentRoster from "./AgentRoster";
import { resourceID, type ResourceKind } from "./identity";
import type { WorkbenchScope } from "./legacy";

const project = { namespace: "ns", name: "run", uid: "project-uid" };
function scope(kind: ResourceKind, uid: string, parent?: WorkbenchScope, name = uid): WorkbenchScope {
 return { key: { project, kind, name, uid }, nativeKind: kind, title: name, state: "Running", parentID: parent ? resourceID(parent.key) : undefined, source: { kind, name, uid, parentUid: parent?.key.uid, state: "Running", conditions: [], dependsOn: [] } };
}
const root = scope("Project", project.uid, undefined, project.name);
const left = scope("Stage", "left", root), inner = scope("Stage", "inner", left), task = scope("Task", "left-task", inner, "same-name");
const right = scope("Stage", "right", root), peer = scope("Task", "right-task", right, "same-name");
const scopes = [root, left, inner, task, right, peer];
function job(owner: WorkbenchScope, role: string) {
 const uid = `${owner.key.uid}-${role}`;
 return { uid, name: uid, namespace: project.namespace, role, activity: role, owner: { kind: owner.nativeKind, name: owner.key.name, uid: owner.key.uid }, attempt: 1, state: "Running", createdAt: "2026-10-04T10:00:00Z", pods: [{ name: `${uid}-pod`, uid: `${uid}-pod-uid`, phase: "Running", containers: [role === "reporter" ? "reporter" : "subagent", "sidecar"] }] };
}
const jobs = [job(root, "reporter"), job(left, "planner"), job(left, "reporter"), job(task, "executor"), job(task, "verifier"), job(right, "planner"), job(peer, "executor"), job(peer, "verifier")];
const inventory = { projectUid: project.uid, namespace: project.namespace, fetchedAt: "2026-10-04T10:00:00Z", coverage: "current retained Jobs and Pods", dispatches: jobs };
beforeEach(() => { vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, json: async () => inventory })); });
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const rows = () => document.querySelectorAll(".tide-agent-table tbody tr");
function roster(selected: WorkbenchScope, onSelect = vi.fn(), members = scopes) {
 return <AgentRoster project={selected.key.project} selection={{ resource: selected.key }} onSelect={onSelect} {...{ scopes: members }} />;
}
it("shows only the selected Task's two original Jobs rather than all eight Project Jobs", async () => {
 render(roster(task));
 await screen.findByRole("table");
 expect(rows()).toHaveLength(2);
 expect(screen.queryByText("Stage/left")).not.toBeInTheDocument();
 expect(screen.getAllByText("Task/same-name")).toHaveLength(2);
});

it("includes nested descendants but excludes ancestors and sibling branches", async () => {
 const view = render(roster(left));
 await screen.findByRole("table");
 expect(rows()).toHaveLength(4);
 expect(screen.queryByText("Project/run")).not.toBeInTheDocument();
 expect(screen.queryByText("Stage/right")).not.toBeInTheDocument();
 view.rerender(roster(inner));
 expect(rows()).toHaveLength(2);
 view.rerender(roster(root));
 expect(rows()).toHaveLength(8);
 expect(fetch).toHaveBeenCalledTimes(1);
});
it("includes legacy descendants through the same immutable containment", async () => {
 const milestone = scope("Milestone", "milestone", root), phase = scope("Phase", "phase", milestone), plan = scope("Plan", "plan", phase), legacyTask = scope("Task", "legacy-task", plan);
 const members = [root, milestone, phase, plan, legacyTask];
 vi.mocked(fetch).mockResolvedValue({ ok: true, json: async () => ({ ...inventory, dispatches: [job(root, "reporter"), job(milestone, "planner"), job(phase, "planner"), job(plan, "planner"), job(legacyTask, "executor"), job(legacyTask, "verifier")] }) } as Response);
 const view = render(roster(phase, vi.fn(), members));
 await screen.findByRole("table");
 expect(rows()).toHaveLength(4);
 view.rerender(roster(legacyTask, vi.fn(), members));
 expect(rows()).toHaveLength(2);
});
it("deduplicates Jobs and excludes wrong namespaces, kinds, missing UIDs and orphan ownership", async () => {
 const orphan = scope("Stage", "orphan");
 const foreign = { ...scope("Stage", "foreign", root), key: { ...scope("Stage", "foreign", root).key, project: { ...project, uid: "other-run" } } };
 const executor = job(task, "executor");
 vi.mocked(fetch).mockResolvedValue({ ok: true, json: async () => ({ ...inventory, dispatches: [...jobs, executor, { ...executor, uid: "foreign-namespace", namespace: "other" }, { ...executor, uid: "wrong-kind", owner: { ...executor.owner, kind: "Stage" } }, { ...executor, uid: "" }, job(orphan, "planner"), job(foreign, "planner")] }) } as Response);
 render(roster(root, vi.fn(), [...scopes, orphan, foreign]));
 await screen.findByRole("table");
 expect(rows()).toHaveLength(8);
});
it("does not fall back to Project rows for missing or foreign selections", async () => {
 const missing = scope("Task", "missing", inner, task.key.name);
 const view = render(roster(missing));
 await screen.findByRole("status");
 expect(rows()).toHaveLength(0);
 view.rerender(<AgentRoster project={project} selection={{ resource: { ...task.key, project: { ...project, namespace: "other" } } }} scopes={scopes} onSelect={vi.fn()} />);
 expect(rows()).toHaveLength(0);
});
it("selects exact Job and Pod identities without widening the owner scope", async () => {
 const select = vi.fn(), view = render(roster(task, select));
 await screen.findByRole("table");
 fireEvent.click(screen.getAllByRole("button", { name: /Running Pod/ })[0]);
 const next = select.mock.calls[0][0];
 expect(next.resource.uid).toBe(task.key.uid);
 expect(next.dispatch).toMatchObject({ jobUid: jobs[3].uid, podUid: jobs[3].pods[0].uid, container: "subagent" });
 view.rerender(<AgentRoster project={project} selection={next} scopes={scopes} onSelect={select} />);
 expect(rows()).toHaveLength(2);
 expect(rows()[0]).toHaveAttribute("aria-selected", "true");
});
it("rejects inventory from another run", async () => {
 vi.mocked(fetch).mockResolvedValue({ ok: true, json: async () => ({ ...inventory, projectUid: "other" }) } as Response);
 render(roster(root));
 expect(await screen.findByRole("status")).toHaveTextContent("different run");
 expect(rows()).toHaveLength(0);
});
it("aborts obsolete reads and ignores their late responses", async () => {
 let finish!: (response: Response) => void;
 const pending = new Promise<Response>(resolve => { finish = resolve; });
 const otherProject = { ...project, uid: "second-run", name: "second" };
 const otherRoot = { ...root, key: { ...root.key, uid: otherProject.uid, name: otherProject.name, project: otherProject } };
 vi.mocked(fetch).mockReturnValueOnce(pending).mockResolvedValueOnce({ ok: true, json: async () => ({ ...inventory, projectUid: otherProject.uid, dispatches: [] }) } as Response);
 const view = render(roster(task));
 const signal = vi.mocked(fetch).mock.calls[0][1]?.signal;
 view.rerender(roster(otherRoot, vi.fn(), [otherRoot]));
 expect(signal?.aborted).toBe(true);
 await screen.findByText("No retained dispatch Jobs in this scope.");
 await act(async () => { finish({ ok: true, json: async () => inventory } as Response); });
 expect(rows()).toHaveLength(0);
 expect(screen.getByText("No retained dispatch Jobs in this scope.")).toBeInTheDocument();
});

it("uses the archived execution times and never presents an expired Pod as a log source", async () => {
 const archived = { ...job(task, "executor"), state: "Completed", archived: true, createdAt: null, requestedAt: "2026-10-04T10:01:00Z", completedAt: "2026-10-04T10:02:00Z", settledCents: 37, pods: [] };
 vi.mocked(fetch).mockResolvedValue({ ok: true, json: async () => ({ ...inventory, dispatches: [archived] }) } as Response);
 render(roster(task));
 await screen.findByRole("table");
 const row = rows()[0];
 expect(row).toHaveTextContent("Live logs unavailable");
 expect(row).toHaveTextContent("Settled $0.37");
 expect(Array.from(row.querySelectorAll("time"), el => el.dateTime)).toEqual([archived.requestedAt, archived.completedAt]);
 expect(screen.queryByRole("button", { name: /Pod/ })).not.toBeInTheDocument();
});
