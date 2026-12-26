import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import Workbench from "./Workbench";
import { projectSelection, selectionURL, type ProjectScope, type WorkbenchSelection } from "./identity";
import { adaptProject } from "./readModel";
import type { ProjectSummary, RunCause, RunState } from "../lib/api";
import { layoutKey } from "./layout";

const controlled = vi.hoisted(() => ({
  inventory: { projects: [] as ProjectSummary[], loading: true, error: null as Error | null, refetch: vi.fn() },
  snapshot: vi.fn(),
}));
vi.mock("../lib/projects", () => ({ useProjects: () => controlled.inventory }));
vi.mock("./useProjectSnapshot", () => ({ useProjectSnapshot: (scope: ProjectScope | null) => controlled.snapshot(scope) }));
vi.mock("./ScopeExplorer", () => ({ default: ({ selection }: { selection: WorkbenchSelection }) => <p>Explorer {selection.resource.uid}</p> }));
vi.mock("./WorkflowPane", () => ({ default: ({ selectedUid }: { selectedUid: string }) => <p>Workflow {selectedUid}</p> }));
vi.mock("./AgentRoster", () => ({ default: ({ selection }: { selection: WorkbenchSelection }) => <p>Agents {selection.resource.uid}</p> }));
vi.mock("./LogConsole", () => ({ default: ({ selection }: { selection: WorkbenchSelection }) => <output aria-label="Bound logs">{JSON.stringify(selection)}</output> }));
vi.mock("./ActivityPane", () => ({ default: () => <p>Activity</p> }));
vi.mock("./BudgetPane", () => ({ default: () => <p>Budget</p> }));

const a = { name: "demo", namespace: "team-a", uid: "project-a" };
const b = { name: "second", namespace: "team-b", uid: "project-b" };
const summary = (p: ProjectScope): ProjectSummary => ({ ...p, topologyMode: "stages", phase: "Running", budget: { capCents: 100, currentSpend: 0, withinBudget: true } });
const href = (query: string) => `/workbench?${query}`;
function inventory(projects = [a, b], loading = false, error: Error | null = null) {
  controlled.inventory = { projects: projects.map(summary), loading, error, refetch: controlled.inventory.refetch };
}
function snapshotScopes() {
  return controlled.snapshot.mock.calls.map(([scope]) => scope).filter(Boolean);
}

beforeEach(() => {
  localStorage.clear();
  window.history.replaceState({}, "", "/workbench");
  controlled.inventory = { projects: [], loading: true, error: null, refetch: vi.fn() };
  controlled.snapshot.mockReset().mockImplementation((scope: ProjectScope | null) => scope ? ({
    scope, state: "current", source: "test", data: adaptProject(summary(scope)),
  }) : null);
});

describe("workbench inventory entry and navigation", () => {
  it("announces the current pane percentage and reachable keyboard bounds", () => {
    inventory();
    render(<Workbench />);
    const first = screen.getByRole("separator", { name: "Column 1 width" });
    const second = screen.getByRole("separator", { name: "Column 2 width" });
    const top = screen.getByRole("separator", { name: "Top pane height" });
    expect(first.getAttribute("aria-valuetext")).toBe("23%");
    expect(first.getAttribute("aria-valuemax")).toBe("50");
    fireEvent.keyDown(first, { key: "End" });
    expect(first.getAttribute("aria-valuetext")).toBe("50%");
    expect(second.getAttribute("aria-valuetext")).toBe("18%");
    expect(second.getAttribute("aria-valuemax")).toBe("32");
    fireEvent.keyDown(top, { key: "Home" });
    expect(top.getAttribute("aria-valuetext")).toBe("25%");
    fireEvent.keyDown(top, { key: "ArrowDown", shiftKey: true });
    expect(top.getAttribute("aria-valuetext")).toBe("30%");
  });

  it("changes its announcement for a same-name resource with a different immutable UID", () => {
    inventory();const resource={project:a,kind:"Task" as const,name:"same-name",uid:"first-uid"};
    window.history.replaceState({},"",selectionURL({resource},window.location.href));render(<Workbench />);
    const status=screen.getByRole("status",{name:"Scope selection"});const first=status.textContent;
    act(()=>{window.history.pushState({},"",selectionURL({resource:{...resource,uid:"second-uid"}},window.location.href));window.dispatchEvent(new PopStateEvent("popstate"));});
    expect(status.textContent).not.toBe(first);expect(status).toHaveTextContent("second-uid");
  });
  it("announces exact selection and native state independently of run totals and snapshot freshness", () => {
    inventory();window.history.replaceState({},"",selectionURL(projectSelection(a),window.location.href));
    const view=render(<Workbench />);
    const status=screen.getByRole("status",{name:"Scope selection"});
    expect(status).toHaveAttribute("aria-live","polite");expect(status).toHaveAttribute("aria-atomic","true");expect(status).toHaveTextContent("team-a/demo");expect(status).toHaveTextContent("Project/demo");expect(status).toHaveTextContent("Running");
    const text=status.textContent;
    controlled.snapshot.mockImplementation((scope: ProjectScope|null)=>scope?({scope,state:"current",fetchedAt:Date.now(),data:adaptProject({...summary(scope),budget:{capCents:100,currentSpend:13,withinBudget:true}})}):null);
    view.rerender(<Workbench />);expect(status.textContent).toBe(text);expect(status).not.toHaveTextContent(/Snapshot|Tasks|scopes/);
    controlled.snapshot.mockImplementation((scope: ProjectScope|null)=>scope?({scope,state:"current",data:adaptProject({...summary(scope),phase:"Complete"})}):null);
    view.rerender(<Workbench />);expect(status).toHaveTextContent("Complete");expect(status.textContent).not.toBe(text);
    const checkbox=screen.getByRole("checkbox",{name:"Announce scope selection"});checkbox.focus();expect(checkbox).toHaveFocus();fireEvent.click(checkbox);expect(status).toHaveAttribute("aria-live","off");
    const requests=controlled.snapshot.mock.calls.length;expect(new URL(window.location.href).searchParams.get("projectUid")).toBe(a.uid);expect(requests).toBeGreaterThan(0);
    fireEvent.change(screen.getByRole("combobox",{name:"Project and namespace"}),{target:{value:JSON.stringify([b.namespace,b.uid])}});
    expect(status).toHaveTextContent("team-b/second");expect(status).toHaveAttribute("aria-live","off");expect(checkbox).not.toBeChecked();
  });
  it("describes an absent exact resource and bound Pod without inventing native state", () => {
    inventory();const resource={project:a,kind:"Task" as const,name:"exact-task",uid:"exact-uid"};const selection={resource,dispatch:{owner:resource,jobName:"job",jobUid:"job-uid",podName:"exact-pod",podUid:"pod-uid",container:"checkout"}};
    window.history.replaceState({},"",selectionURL(selection,window.location.href));render(<Workbench />);
    const status=screen.getByRole("status",{name:"Scope selection"});expect(status).toHaveTextContent("Task/exact-task");expect(status).toHaveTextContent(/absent from.*snapshot/i);expect(status).toHaveTextContent("exact-pod/checkout");expect(status).not.toHaveTextContent("Running");
  });
  it("waits for inventory, resolves the exact Project and normalizes without adding a history entry", async () => {
    window.history.replaceState({}, "", href("project=demo&namespace=team-a&layout=review"));
    const length = window.history.length;
    const view = render(<Workbench />);
    expect(screen.getByRole("status", { name: "Project link resolution" })).toHaveTextContent(/loading.*inventory/i);
    expect(snapshotScopes()).toEqual([]);
    inventory();
    view.rerender(<Workbench />);
    await screen.findByText("Explorer project-a");
    expect(new URL(window.location.href).searchParams.get("projectUid")).toBe(a.uid);
    expect(new URL(window.location.href).searchParams.get("layout")).toBe("review");
    expect(new URL(window.location.href).searchParams.get("kind")).toBe("Project");
    expect(window.history.length).toBe(length);
    expect(snapshotScopes().every(scope => scope.uid === a.uid)).toBe(true);
  });

  it.each(["project=demo", "project=demo&namespace=team-a&projectUid=project-a"])("resolves an unqualified Project link against inventory: %s", query => {
    inventory();
    window.history.replaceState({}, "", href(query));
    render(<Workbench />);
    expect(screen.getByText("Explorer project-a")).toBeInTheDocument();
  });

  it("does not bind retained rows while loading or failed; a successful retry resolves the link", () => {
    inventory([a], true);
    window.history.replaceState({}, "", href("project=demo"));
    const view = render(<Workbench />);
    expect(snapshotScopes()).toEqual([]);
    inventory([a], false, new Error("HTTP 503"));
    view.rerender(<Workbench />);
    expect(screen.getByRole("alert")).toHaveTextContent(/inventory unavailable.*503/i);
    expect(snapshotScopes()).toEqual([]);
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    expect(controlled.inventory.refetch).toHaveBeenCalledOnce();
    inventory([a]);
    view.rerender(<Workbench />);
    expect(screen.getByText("Explorer project-a")).toBeInTheDocument();
  });

  it.each([
    ["project=demo&projectUid=project-a", [a, { ...b, name: a.name }], /ambiguous/i],
    ["project=demo&namespace=team-a&projectUid=old", [a], /UID.*match/i],
    ["project=demo&kind=Task", [a], /resource\/dispatch identity/i],
    ["project=demo&container=subagent", [a], /resource\/dispatch identity/i],
    ["project=missing", [a], /not found/i],
  ])("explains invalid links without requesting another run: %s", (query, projects, message) => {
    inventory(projects);
    window.history.replaceState({}, "", href(query));
    render(<Workbench />);
    expect(screen.getByRole("alert")).toHaveTextContent(message);
    expect(snapshotScopes()).toEqual([]);
    expect(screen.getByRole("combobox", { name: "Project and namespace" })).toHaveValue("");
  });

  it("keeps a normalized run bound when a same-name replacement appears", () => {
    inventory([a]);
    window.history.replaceState({}, "", href("project=demo&namespace=team-a"));
    const view = render(<Workbench />);
    expect(screen.getByText("Explorer project-a")).toBeInTheDocument();
    inventory([{ ...a, uid: "replacement" }]);
    view.rerender(<Workbench />);
    expect(snapshotScopes().some(scope => scope.uid === "replacement")).toBe(false);
    expect(new URL(window.location.href).searchParams.get("projectUid")).toBe(a.uid);
  });

  it.each(["Stage", "Task"] as const)("preserves exact %s/dispatch links during inventory failure", kind => {
    inventory([b], false, new Error("Inventory disconnected"));
    const resource = { project: a, kind, name: "scope", uid: "scope-uid" };
    const selection: WorkbenchSelection = { resource, dispatch: { owner: resource, jobName: "job", jobUid: "job-uid", podName: "pod", podUid: "pod-uid", container: "subagent" } };
    const url = selectionURL(selection, window.location.href);
    window.history.replaceState({}, "", url);
    render(<Workbench />);
    expect(screen.getByLabelText("Bound logs")).toHaveTextContent(JSON.stringify(selection));
    expect(window.location.href).toBe(url.href);
    expect(snapshotScopes().every(scope => scope.uid === a.uid)).toBe(true);
  });

  it("supports explicit Project recovery from a link error", () => {
    inventory();
    window.history.replaceState({}, "", href("project=demo&projectUid=old"));
    render(<Workbench />);
    expect(screen.getByRole("alert")).toBeInTheDocument();
    fireEvent.change(screen.getByRole("combobox", { name: "Project and namespace" }), { target: { value: JSON.stringify([b.namespace, b.uid]) } });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.getByText("Explorer project-b")).toBeInTheDocument();
  });

  it("switches Project then restores exact identity through Back/Forward without resetting pins, search or geometry", async () => {
    inventory();
    window.history.replaceState({}, "", href("project=demo&namespace=team-a&layout=review"));
    render(<Workbench />);
    fireEvent.click(screen.getByRole("button", { name: "Pin explorer scope" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Search scopes" }), { target: { value: "retained search" } });
    fireEvent.keyDown(screen.getByRole("separator", { name: "Column 1 width" }), { key: "ArrowRight" });
    const dock = document.querySelector(".tide-dock");
    const geometry = dock!.getAttribute("style");
    const persisted = localStorage.getItem(layoutKey);
    fireEvent.change(screen.getByRole("combobox", { name: "Project and namespace" }), { target: { value: JSON.stringify([b.namespace, b.uid]) } });
    expect(screen.getByText("Workflow project-b")).toBeInTheDocument();
    expect(screen.getByText("Explorer project-a")).toBeInTheDocument();
    await act(async () => { window.history.back(); });
    await waitFor(() => expect(screen.getByText("Workflow project-a")).toBeInTheDocument());
    expect(new URL(window.location.href).searchParams.get("projectUid")).toBe(a.uid);
    expect(new URL(window.location.href).searchParams.get("layout")).toBe("review");
    expect(screen.getByRole("button", { name: "Unpin explorer scope" })).toHaveTextContent("Pinned · team-a/demo");
    expect(screen.getByRole("textbox", { name: "Search scopes" })).toHaveValue("retained search");
    expect(document.querySelector(".tide-dock")).toBe(dock);
    expect(dock!.getAttribute("style")).toBe(geometry);
    expect(localStorage.getItem(layoutKey)).toBe(persisted);
    await act(async () => { window.history.forward(); });
    await waitFor(() => expect(screen.getByText("Workflow project-b")).toBeInTheDocument());
    expect(screen.getByText("Explorer project-a")).toBeInTheDocument();
  });

  it("resolves a Project-only history entry and never lets an earlier pending entry rewrite a later exact selection", () => {
    inventory([a], true);
    window.history.replaceState({}, "", href("project=demo"));
    const view = render(<Workbench />);
    act(() => {
      window.history.pushState({}, "", selectionURL(projectSelection(b), window.location.href));
      window.dispatchEvent(new PopStateEvent("popstate"));
    });
    inventory();
    view.rerender(<Workbench />);
    expect(screen.getByText("Workflow project-b")).toBeInTheDocument();
    expect(new URL(window.location.href).searchParams.get("projectUid")).toBe(b.uid);
    act(() => {
      window.history.replaceState({}, "", href("project=demo&namespace=team-a"));
      window.dispatchEvent(new PopStateEvent("popstate"));
    });
    expect(screen.getByText("Workflow project-a")).toBeInTheDocument();
    expect(new URL(window.location.href).searchParams.get("projectUid")).toBe(a.uid);
  });

  it("groups runs by state in the server's order and counts the ones to look at", () => {
    const run = (name: string, runState?: RunState, topologyMode: "stages" | "legacy" = "stages"): ProjectSummary => ({ ...summary({ name, namespace: "ns", uid: name + "-uid" }), topologyMode, runState });
    controlled.inventory = { ...controlled.inventory, loading: false, projects: [run("quotes", "Failed"), run("planner", "Failed"), run("held", "NeedsYou"), run("ledger", "Running"), run("done", "Accepted"), run("old", undefined, "legacy")] };
    render(<Workbench />);
    const picker = screen.getByRole("combobox", { name: "Project and namespace" });
    expect([...picker.querySelectorAll("optgroup")].map(group => [group.label, group.children.length])).toEqual([["Failed (2)", 2], ["Needs you (1)", 1], ["Running (1)", 1], ["Accepted (1)", 1], ["State unavailable (1)", 1]]);
    expect(screen.getByLabelText("Runs by state")).toHaveTextContent("2 failed · 1 needs you · 1 running");
  });

  it("opens the most recently active run whatever order the inventory has", () => {
    const at = (p: ProjectScope, lastActivityAt: string): ProjectSummary => ({ ...summary(p), runState: "Failed", lastActivityAt });
    const active = { ...summary({ name: "live", namespace: "ns", uid: "live-uid" }), runState: "Running" as const, lastActivityAt: "2026-12-26T14:30:00Z" };
    controlled.inventory = { ...controlled.inventory, loading: false, projects: [at(a, "2026-12-25T18:00:00Z"), at(b, "2026-12-26T05:35:00Z"), active] };
    render(<Workbench />);
    expect(screen.getByText("Explorer live-uid")).toBeInTheDocument();
  });

  it("leads with the run's state and cause, and leaves replaced Tasks out of its totals", () => {
    inventory();
    const cause: RunCause = { kind: "Task", name: "task-hash", uid: "engine-uid", title: "engine", reason: "TaskExecutorFailed", message: "Attempt 2 failed" };
    controlled.snapshot.mockImplementation((scope: ProjectScope | null) => {
      if (!scope) return null;
      const model = adaptProject(summary(scope));
      const task = (uid: string, title: string, run: RunState) => ({ ...model.root, key: { project: scope, kind: "Task" as const, name: `task-${uid}`, uid }, nativeKind: "Task" as const, title, state: "raw", run });
      const root = { ...model.root, state: "RootStagesPending", run: "Failed" as const, cause };
      return { scope, state: "current", data: { ...model, root, scopes: [root, task("engine-uid", "engine", "Failed"), task("m", "market", "Accepted"), task("old", "market", "Superseded")] } };
    });
    window.history.replaceState({}, "", selectionURL(projectSelection(a), window.location.href));
    render(<Workbench />);
    expect(screen.getByLabelText("Task state totals")).toHaveTextContent("2 Tasks · 1 accepted · 1 failed · 1 replaced");
    expect(screen.getByRole("status", { name: "Why this run stopped" })).toHaveTextContent("engineAttempt 2 failed");
    fireEvent.click(screen.getByRole("button", { name: "Show Task" }));
    expect(screen.getByText("Explorer engine-uid")).toBeInTheDocument();
    expect(screen.getByRole("status", { name: "Scope selection" })).toHaveTextContent("Task/engine · Failed");
    expect(screen.getByRole("button", { name: "Pin explorer scope" })).toHaveTextContent("engine");
  });

  it("auto-selects only genuinely unscoped entry after successful inventory loading", () => {
    inventory([a], true);
    const view = render(<Workbench />);
    expect(snapshotScopes()).toEqual([]);
    inventory([a], false, new Error("HTTP 503"));
    view.rerender(<Workbench />);
    expect(snapshotScopes()).toEqual([]);
    inventory([a]);
    view.rerender(<Workbench />);
    expect(screen.getByText("Explorer project-a")).toBeInTheDocument();
  });
});
