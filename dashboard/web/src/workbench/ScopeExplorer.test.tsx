import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import ScopeExplorer, { scopeTree } from "./ScopeExplorer";
import { resourceID } from "./identity";
import type { WorkbenchScope } from "./legacy";
const project = { name: "p", namespace: "ns", uid: "p-uid" };
const root: WorkbenchScope = { key: { project, kind: "Project", name: "p", uid: "p-uid" }, title: "p", state: "Running", nativeKind: "Project", source: { kind: "Project", name: "p", uid: "p-uid", state: "Running", conditions: [], dependsOn: [] } };
const child: WorkbenchScope = { ...root, key: { project, kind: "Plan", name: "plan", uid: "plan-uid" }, title: "plan", parentID: resourceID(root.key), nativeKind: "Plan" };
const task: WorkbenchScope = { ...child, key: { project, kind: "Task", name: "task", uid: "task-uid" }, title: "task", parentID: resourceID(child.key), nativeKind: "Task" };
it("derives containment order and descendant counts independently of source order", () => {
 expect(scopeTree([task, root, child]).map(row => [row.scope.title, row.depth, row.descendants])).toEqual([["p",1,2],["plan",2,1],["task",3,0]]);
});
it("supports roving focus, parent navigation, collapse and a flat active view", () => {
 render(<ScopeExplorer scopes={[task,root,child]} selection={{resource:root.key}} search="" onSelect={vi.fn()} />);
 const items=screen.getAllByRole("treeitem");items[0].focus();
 fireEvent.keyDown(items[0],{key:"ArrowRight"});expect(items[1]).toHaveFocus();
 fireEvent.keyDown(items[1],{key:"ArrowLeft"});expect(screen.getAllByRole("treeitem")).toHaveLength(2);
 fireEvent.keyDown(items[1],{key:"ArrowLeft"});expect(items[0]).toHaveFocus();
 fireEvent.click(screen.getByRole("checkbox"));
 expect(screen.getAllByRole("treeitem")).toHaveLength(1);
 expect(screen.getByRole("treeitem")).toHaveAttribute("aria-level","1");
});
