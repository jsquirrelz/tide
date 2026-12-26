import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import ScopeExplorer, { scopeTree } from "./ScopeExplorer";
import { resourceID } from "./identity";
import type { WorkbenchScope } from "./readModel";
const project = { name: "p", namespace: "ns", uid: "p-uid" };
const root: WorkbenchScope = { key: { project, kind: "Project", name: "p", uid: "p-uid" }, title: "p", state: "Running", nativeKind: "Project", source: { kind: "Project", name: "p", uid: "p-uid", state: "Running", conditions: [] } };
const child: WorkbenchScope = { ...root, key: { project, kind: "Stage", name: "stage", uid: "stage-uid" }, title: "stage", parentID: resourceID(root.key), nativeKind: "Stage" };
const task: WorkbenchScope = { ...child, key: { project, kind: "Task", name: "task", uid: "task-uid" }, title: "task", parentID: resourceID(child.key), nativeKind: "Task" };
it("derives containment order and descendant counts independently of source order", () => {
 expect(scopeTree([task, root, child]).map(row => [row.scope.title, row.depth, row.descendants])).toEqual([["p",1,2],["stage",2,1],["task",3,0]]);
});
it("supports roving focus, parent navigation, collapse and a flat active view", () => {
 render(<ScopeExplorer scopes={[task,root,child]} selection={{resource:root.key}} search="" onSelect={vi.fn()} />);
 const items=screen.getAllByRole("treeitem");items[0].focus();
 fireEvent.keyDown(items[0],{key:"ArrowRight"});expect(items[1]).toHaveFocus();
 fireEvent.keyDown(items[1],{key:"ArrowLeft"});expect(screen.getAllByRole("treeitem")).toHaveLength(2);
 fireEvent.keyDown(items[1],{key:"ArrowLeft"});expect(items[0]).toHaveFocus();
 fireEvent.click(screen.getByRole("checkbox"));
 expect(screen.getAllByRole("treeitem").map(item=>[item.textContent,item.getAttribute("aria-level")])).toEqual([["stageStage · Running · 1 descendants","1"],["taskTask · Running","1"]]);
});
it("keeps stopped work in the unfinished view and drops accepted work", () => {
 const failed={...task,run:"Failed" as const,state:"TaskExecutorFailed"},done={...task,key:{...task.key,name:"done",uid:"done-uid"},title:"done",run:"Accepted" as const,state:"Accepted"};
 render(<ScopeExplorer scopes={[root,{...child,run:"Failed",state:"StageAcceptancePending"},failed,done]} selection={{resource:root.key}} search="" onSelect={vi.fn()} />);
 fireEvent.click(screen.getByRole("checkbox"));
 expect(screen.getAllByRole("treeitem").map(item=>item.textContent)).toEqual([expect.stringMatching(/stageStage.*Failed/),expect.stringMatching(/taskTask.*Failed/)]);
});
it("folds replaced work away until it is asked for or selected", () => {
 const old={...task,key:{...task.key,name:"old",uid:"old-uid"},title:"old",run:"Superseded" as const};
 const scopes=[root,child,task,old];
 const view=render(<ScopeExplorer scopes={scopes} selection={{resource:root.key}} search="" onSelect={vi.fn()} />);
 expect(screen.queryByRole("treeitem",{name:/old/})).not.toBeInTheDocument();
 expect(screen.getAllByRole("treeitem")[0]).toHaveTextContent("2 descendants");
 fireEvent.click(screen.getByRole("checkbox",{name:"Show 1 replaced"}));
 expect(screen.getByRole("treeitem",{name:/old/})).toHaveTextContent("Replaced");
 fireEvent.click(screen.getByRole("checkbox",{name:"Show 1 replaced"}));
 view.rerender(<ScopeExplorer scopes={scopes} selection={{resource:old.key}} search="" onSelect={vi.fn()} />);
 expect(screen.getByRole("treeitem",{name:/old/})).toHaveAttribute("aria-selected","true");
});
it("preserves keyboard collapse and parent focus through equivalent snapshot refreshes", () => {
 const view=render(<ScopeExplorer scopes={[root,child,task]} selection={{resource:task.key}} search="" onSelect={vi.fn()} />);
 const parent=screen.getAllByRole("treeitem")[1]; parent.focus();
 fireEvent.keyDown(parent,{key:"ArrowLeft"});
 expect(parent).toHaveAttribute("aria-expanded","false");
 view.rerender(<ScopeExplorer scopes={[task,child,root].map(s=>({...s,key:{...s.key},title:`${s.title} refreshed`,state:"Accepted"}))} selection={{resource:{...task.key}}} search="" onSelect={vi.fn()} />);
 expect(screen.getAllByRole("treeitem")).toHaveLength(2);
 expect(parent).toHaveAttribute("aria-expanded","false");
 expect(parent).toHaveFocus();
 expect(screen.getAllByRole("treeitem").filter(el=>el.tabIndex===0)).toEqual([parent]);
});
it("reveals a newly selected resource without moving keyboard focus", () => {
 const second={...task,key:{...task.key,name:"second",uid:"second-uid"},title:"second"};
 const scopes=[root,child,task,second];
 const view=render(<ScopeExplorer scopes={scopes} selection={{resource:task.key}} search="" onSelect={vi.fn()} />);
 const parent=screen.getAllByRole("treeitem")[1];parent.focus();fireEvent.keyDown(parent,{key:"ArrowLeft"});
 view.rerender(<ScopeExplorer scopes={scopes} selection={{resource:second.key}} search="" onSelect={vi.fn()} />);
 expect(screen.getAllByRole("treeitem")).toHaveLength(4);
 expect(screen.getByRole("treeitem",{name:/second/})).toHaveAttribute("aria-selected","true");
 expect(parent).toHaveFocus();
});
it("reveals selected ancestry arriving after an incomplete snapshot", () => {
 const sibling={...task,key:{...task.key,name:"sibling",uid:"sibling-uid"},title:"sibling"};
 const view=render(<ScopeExplorer scopes={[root,child,sibling]} selection={{resource:task.key}} search="" onSelect={vi.fn()} />);
 const parent=screen.getAllByRole("treeitem")[1];parent.focus();fireEvent.keyDown(parent,{key:"ArrowLeft"});
 expect(parent).toHaveAttribute("aria-expanded","false");
 view.rerender(<ScopeExplorer scopes={[root,child,sibling,task]} selection={{resource:task.key}} search="" onSelect={vi.fn()} />);
 expect(screen.getAllByRole("treeitem")).toHaveLength(4);
 expect(parent).toHaveAttribute("aria-expanded","true");
 expect(parent).toHaveFocus();
});
