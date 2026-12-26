import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import ExecutionWorkflow from "./ExecutionWorkflow";
const project={name:"p",namespace:"ns",uid:"p-uid"};
const graph={projectUid:project.uid,namespace:project.namespace,fetchedAt:"2026-09-14T00:00:00Z",tasks:[{kind:"Task",name:"a",uid:"a-uid",state:"Succeeded",attempt:1},{kind:"Task",name:"b",uid:"b-uid",state:"Pending",attempt:2}],edges:[{fromUid:"a-uid",toUid:"b-uid"}],waves:[["a-uid"],["b-uid"]],cycle:[],emptyReferences:["missing"],collidingNames:[]};
afterEach(()=>{vi.unstubAllGlobals();});
it("renders derived waves and selects exact Task identities",async()=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue({ok:true,json:async()=>graph}));const onSelect=vi.fn();
 render(<ExecutionWorkflow project={project} onSelect={onSelect}/>);
 await screen.findByText("Wave 1 · 1 Task");
 fireEvent.click(screen.getAllByRole("button",{name:/^b Pending/})[0]);
 expect(onSelect).toHaveBeenCalledWith({resource:{project,kind:"Task",name:"b",uid:"b-uid"}});
 expect(screen.getByText(/Scopes with no observed current Task members/)).toBeInTheDocument();
});
it("names Tasks by their plan title and shows their run state",async()=>{
 const tasks=[{...graph.tasks[0],title:"market",state:"TaskExecutorFailed",runState:"Failed"},{...graph.tasks[1],title:"quotes"}];
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue({ok:true,json:async()=>({...graph,tasks})}));const onSelect=vi.fn();
 render(<ExecutionWorkflow project={project} onSelect={onSelect}/>);
 await screen.findByText("Wave 1 · 1 Task");
 fireEvent.click(screen.getAllByRole("button",{name:"market Failed · attempt 1"})[0]);
 expect(onSelect).toHaveBeenCalledWith({resource:{project,kind:"Task",name:"a",uid:"a-uid"}});
 expect(screen.getAllByRole("button",{name:/^quotes Pending · attempt 2/}).length).toBeGreaterThan(0);
});
it("shows cycles without a wave schedule and hides an obsolete Project graph",async()=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValueOnce({ok:true,json:async()=>({...graph,waves:[],cycle:["a-uid","b-uid"]})}).mockReturnValueOnce(new Promise(()=>{})));
 const view=render(<ExecutionWorkflow project={project} onSelect={vi.fn()}/>);
 await screen.findByText("Dependency cycle prevents wave derivation.");
 expect(screen.queryByLabelText("Derived execution waves")).not.toBeInTheDocument();
 view.rerender(<ExecutionWorkflow project={{...project,uid:"replacement"}} onSelect={vi.fn()}/>);
 expect(screen.queryByText("Dependency cycle prevents wave derivation.")).not.toBeInTheDocument();
});
