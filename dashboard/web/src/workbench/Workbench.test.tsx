import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import Workbench from "./Workbench";
import { projectSelection, selectionURL, type ProjectScope, type WorkbenchSelection } from "./identity";
import { adaptLegacyProject } from "./legacy";
import type { ProjectSummary } from "../lib/api";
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
const summary = (p: ProjectScope): ProjectSummary => ({ ...p, phase: "Running", activeMilestoneCount: 0, budget: { capCents: 100, currentSpend: 0, withinBudget: true } });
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
    scope, state: "current", source: "test", data: adaptLegacyProject({ ...summary(scope), milestones: [], phases: [], plans: [] }),
  }) : null);
});

describe("workbench inventory entry and navigation", () => {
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

  it.each(["project=demo", "project=demo&namespace=team-a&projectUid=project-a"])("resolves the supported legacy Project entry: %s", query => {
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
