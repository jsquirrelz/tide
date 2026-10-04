import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import WorkflowPane, { declaredDependencies } from "./WorkflowPane";
import type { WorkbenchScope } from "./legacy";

const project = { namespace: "ns", name: "project", uid: "project-uid" };
function scope(kind: "Milestone" | "Plan" | "Task", name: string, uid: string, dependsOn: string[] = []): WorkbenchScope {
  return { key: { project, kind, name, uid }, title: name, nativeKind: kind, state: "Pending", source: { kind, name, uid, state: "Pending", conditions: [], dependsOn } };
}
const scopes = [scope("Milestone", "planning", "m", ["shared"]), scope("Plan", "shared", "pl"), scope("Task", "shared", "t"), scope("Task", "consumer", "c", ["shared", "missing"])];
it("separates planning and execution declarations without guessing ambiguous identities", () => {
  const edges = declaredDependencies(scopes);
  expect(edges.map(e => e.type)).toEqual(["planning", "execution", "execution"]);
  expect(edges[1].targets.map(t => t.key.uid)).toEqual(["pl", "t"]);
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

it("resolves Stage prerequisite UIDs and retains their revision and evidence kind", () => {
  const target: WorkbenchScope = { key: { project, kind: "Stage", name: "upstream", uid: "current-stage" }, title: "Upstream", nativeKind: "Stage", state: "Admitted", source: { kind: "Stage", name: "upstream", uid: "current-stage", state: "Admitted", conditions: [], dependsOn: [] } };
  const consumer: WorkbenchScope = { ...target, key: { ...target.key, name: "consumer", uid: "consumer" }, source: { kind: "Stage", name: "consumer", uid: "consumer", state: "Pending", conditions: [], dependsOn: [], planningPrerequisites: [{ target: { kind: "Stage", name: "upstream", uid: "current-stage" }, revision: 3, evidence: "plan" }], executionDependencies: [{ target: { kind: "Stage", name: "upstream", uid: "deleted-stage" }, revision: 2, evidence: "accepted" }] } };
  const declarations = declaredDependencies([target, consumer]);
  expect(declarations).toHaveLength(2);
  expect(declarations[0]).toMatchObject({ type: "planning", revision: 3, evidence: "plan", targets: [target] });
  expect(declarations[1]).toMatchObject({ type: "execution", revision: 2, evidence: "accepted", targets: [] });
});
