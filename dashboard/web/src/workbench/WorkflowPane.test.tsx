import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import WorkflowPane, { declaredDependencies } from "./WorkflowPane";
import { resourceID } from "./identity";
import type { WorkbenchScope } from "./readModel";

const project = { namespace: "ns", name: "project", uid: "project-uid" };
type Prerequisite = { target: { kind: "Stage" | "Task"; name: string; uid: string }; revision: number; evidence: "plan" | "accepted" };
function scope(kind: "Stage" | "Task", name: string, uid: string, planning: Prerequisite[] = [], execution: Prerequisite[] = []): WorkbenchScope {
  return { key: { project, kind, name, uid }, title: name, nativeKind: kind, state: "Pending", source: { kind, name, uid, state: "Pending", conditions: [], planningPrerequisites: planning, executionDependencies: execution } };
}
const on = (kind: "Stage" | "Task", name: string, uid: string, evidence: "plan" | "accepted" = "accepted"): Prerequisite => ({ target: { kind, name, uid }, revision: 1, evidence });
const scopes = [
  scope("Stage", "planning", "s", [on("Stage", "shared", "shared-stage", "plan")]),
  scope("Stage", "shared", "shared-stage"),
  scope("Task", "shared", "t"),
  scope("Task", "consumer", "c", [], [on("Task", "shared", "t"), on("Task", "missing", "gone")]),
];
it("separates planning and execution declarations and binds targets by UID, never by name", () => {
  const edges = declaredDependencies(scopes);
  expect(edges.map(e => e.type)).toEqual(["planning", "execution", "execution"]);
  expect(edges[0].targets.map(t => t.key.uid)).toEqual(["shared-stage"]);
  expect(edges[1].targets.map(t => t.key.uid)).toEqual(["t"]);
  expect(edges[2].targets).toEqual([]);
});
it("selects exact dependency targets and exposes unresolved declarations", () => {
  const onSelect = vi.fn();
  render(<WorkflowPane scopes={scopes} onSelect={onSelect} />);
  fireEvent.click(screen.getByRole("button", { name: "Execution" }));
  expect(screen.getByText("Unresolved: missing")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: /shared Task/ }));
  expect(onSelect).toHaveBeenCalledWith({ resource: scopes[2].key });
});

it("leaves replaced work out of the diagram and lists, and says so", () => {
  const stage = { ...scopes[1], run: "Running" as const };
  const parentID = resourceID(stage.key);
  const current = { ...scope("Task", "task-new", "new"), title: "market", parentID, run: "Running" as const };
  const old = { ...scope("Task", "task-old", "old", [], [on("Task", "gone", "gone")]), title: "quotes", parentID, run: "Superseded" as const };
  const view = render(<WorkflowPane scopes={[stage, current, old]} onSelect={vi.fn()} />);
  expect(screen.getByRole("list", { name: "Containment relationships" })).toHaveTextContent("market");
  expect(screen.getByRole("list", { name: "Containment relationships" })).not.toHaveTextContent("quotes");
  expect(screen.getByText("1 replaced scope is not shown. The Explorer can list it.")).toBeInTheDocument();
  view.rerender(<WorkflowPane scopes={[stage, current, old]} selectedUid="old" onSelect={vi.fn()} />);
  expect(screen.getByRole("list", { name: "Containment relationships" })).toHaveTextContent("quotes");
  view.rerender(<WorkflowPane scopes={[stage, current, old]} onSelect={vi.fn()} />);
  fireEvent.click(screen.getByRole("button", { name: "Execution" }));
  expect(screen.queryByText("Unresolved: gone")).not.toBeInTheDocument();
});

it("resolves Stage prerequisite UIDs and retains their revision and evidence kind", () => {
  const target: WorkbenchScope = { key: { project, kind: "Stage", name: "upstream", uid: "current-stage" }, title: "Upstream", nativeKind: "Stage", state: "Admitted", source: { kind: "Stage", name: "upstream", uid: "current-stage", state: "Admitted", conditions: [] } };
  const consumer: WorkbenchScope = { ...target, key: { ...target.key, name: "consumer", uid: "consumer" }, source: { kind: "Stage", name: "consumer", uid: "consumer", state: "Pending", conditions: [], planningPrerequisites: [{ target: { kind: "Stage", name: "upstream", uid: "current-stage" }, revision: 3, evidence: "plan" }], executionDependencies: [{ target: { kind: "Stage", name: "upstream", uid: "deleted-stage" }, revision: 2, evidence: "accepted" }] } };
  const declarations = declaredDependencies([target, consumer]);
  expect(declarations).toHaveLength(2);
  expect(declarations[0]).toMatchObject({ type: "planning", revision: 3, evidence: "plan", targets: [target] });
  expect(declarations[1]).toMatchObject({ type: "execution", revision: 2, evidence: "accepted", targets: [] });
});
