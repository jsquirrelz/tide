import { expect, it } from "vitest";
import { scopeGraphLayout } from "./ScopeGraph";
import type { WorkbenchScope } from "./legacy";

const project = { namespace: "ns", name: "p", uid: "project" };
function scope(uid: string): WorkbenchScope {
  return { key: { project, kind: "Milestone", name: "same-name", uid }, title: uid, nativeKind: "Milestone", state: "Running", source: { kind: "Milestone", name: "same-name", uid, state: "Running", conditions: [], dependsOn: [] } };
}
it("keeps independent branches parallel and joins after both prerequisites", () => {
  const graph = scopeGraphLayout(["root", "left", "right", "join"].map(scope), [{ from: "root", to: "left" }, { from: "root", to: "right" }, { from: "left", to: "join" }, { from: "right", to: "join" }, { from: "left", to: "join" }, { from: "missing", to: "join" }]);
  expect(graph.edges).toHaveLength(4);
  expect(graph.positions.get("left")!.x).toBe(graph.positions.get("right")!.x);
  expect(graph.positions.get("left")!.y).not.toBe(graph.positions.get("right")!.y);
  expect(graph.positions.get("join")!.x).toBeGreaterThan(graph.positions.get("left")!.x);
  expect(graph.unresolved).toEqual([]);
});
it("retains cycle members and their blocked descendants without ordering them as ready", () => {
  const graph = scopeGraphLayout(["a", "b", "child", "independent"].map(scope), [{ from: "a", to: "b" }, { from: "b", to: "a" }, { from: "b", to: "child" }]);
  expect(graph.unresolved).toEqual(["a", "b", "child"]);
  expect(graph.positions.size).toBe(4);
  expect(graph.positions.get("a")!.x).toBeGreaterThan(graph.positions.get("independent")!.x);
  expect(graph.edges).toHaveLength(3);
});
