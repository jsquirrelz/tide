import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import BudgetPane from "./BudgetPane";
import { adaptProject } from "./readModel";
import fixture from "./__fixtures__/project.json";
import type { ProjectDetail } from "../lib/api";
const selected=adaptProject(fixture as ProjectDetail).root;
const accounting={scopeUid:selected.key.uid,projectUid:selected.key.project.uid,namespace:selected.key.project.namespace,fetchedAt:"2026-09-14T00:00:00Z",recordedCents:300,reservedCents:200,explicitCapCents:1000,explicitCapHeadroomCents:500,unknownCostDispatches:1,tokensSpent:42,reservationCount:2,limits:[{kind:"absolute",capCents:1000,source:"Project",headroomCents:500},{kind:"rolling",capCents:null,source:"unavailable"}]};
afterEach(()=>{vi.unstubAllGlobals();});
it("hides accounting on Project replacement and rejects mismatched identity",async()=>{
 let resolveLate:(value:unknown)=>void=()=>{};
 const pending=new Promise(resolve=>{resolveLate=resolve;});
 vi.stubGlobal("fetch",vi.fn().mockResolvedValueOnce({ok:true,json:async()=>accounting}).mockReturnValueOnce(pending));
 const view=render(<BudgetPane selected={selected}/>);
 await screen.findByText("$2.00");
 expect(screen.getByText("$5.00")).toBeInTheDocument();
 expect(screen.getByText("Rolling cap · unavailable")).toBeInTheDocument();
 expect(screen.getByText("Unknown")).toBeInTheDocument();
 view.rerender(<BudgetPane selected={{...selected,key:{...selected.key,project:{...selected.key.project,uid:"replacement"}}}}/>);
 expect(screen.queryByText("$2.00")).not.toBeInTheDocument();
 resolveLate({ok:true,json:async()=>accounting});
 await screen.findByText("Accounting belongs to another run");
 expect(screen.queryByText("$2.00")).not.toBeInTheDocument();
});
it("rejects an obsolete response after a newer Project snapshot",async()=>{
 let resolveOld:(value:unknown)=>void=()=>{};
 const pending=new Promise(resolve=>{resolveOld=resolve;});
 vi.stubGlobal("fetch",vi.fn().mockReturnValueOnce(pending).mockResolvedValueOnce({ok:true,json:async()=>({...accounting,projectUid:"replacement",reservedCents:400})}));
 const view=render(<BudgetPane selected={selected}/>);
 view.rerender(<BudgetPane selected={{...selected,key:{...selected.key,project:{...selected.key.project,uid:"replacement"}}}}/>);
 await screen.findByText("$4.00");
 resolveOld({ok:true,json:async()=>accounting});
 await waitFor(()=>expect(screen.getByText("$4.00")).toBeInTheDocument());
 expect(screen.queryByText("$2.00")).not.toBeInTheDocument();
});

it("binds ancestor navigation to exact scope identity and revokes rows on scope change",async()=>{
 const onSelect=vi.fn();
 const envelopes=[{scope:{kind:"Stage",name:"ancestor",uid:"ancestor-uid"},allocatedCents:1000,settledCents:300,reservedCents:200,headroomCents:500,conditions:[{type:"BudgetExhausted",message:"operator resume required"}]}];
 vi.stubGlobal("fetch",vi.fn().mockResolvedValueOnce({ok:true,json:async()=>({...accounting,envelopes})}).mockReturnValueOnce(new Promise(()=>{})));
 const view=render(<BudgetPane selected={selected} onSelect={onSelect}/>);
 fireEvent.click(await screen.findByRole("button",{name:"Stage/ancestor"}));
 expect(onSelect).toHaveBeenCalledWith({resource:{project:selected.key.project,kind:"Stage",name:"ancestor",uid:"ancestor-uid"}});
 expect(screen.getByText(/Budget hold active/)).toBeInTheDocument();
 view.rerender(<BudgetPane selected={{...selected,key:{...selected.key,uid:"another-scope"}}} onSelect={onSelect}/>);
 expect(screen.queryByRole("button",{name:"Stage/ancestor"})).not.toBeInTheDocument();
 expect(screen.getByText("Loading Project accounting…")).toBeInTheDocument();
});
it("keeps incomplete charge attribution and unavailable envelope evidence explicit", async () => {
  const partial = {
    ...accounting,
    attribution: { roles: { executor: 119, taskCheck: 12 }, unattributedCents: 169 },
    envelopes: [],
    ancestorCoverage: "Stage envelope headroom unavailable",
  };
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, json: async () => partial }));
  render(<BudgetPane selected={selected} />);
  await screen.findByText("Stage envelope headroom unavailable");
  expect(screen.queryByText(/No envelope in this scope/)).not.toBeInTheDocument();
  expect(screen.getByText("Task check")).toBeInTheDocument();
  expect(screen.getByText("$1.19")).toBeInTheDocument();
  expect(screen.getByText("$0.12")).toBeInTheDocument();
  expect(screen.getByText("Unattributed")).toBeInTheDocument();
  expect(screen.getByText("$1.69")).toBeInTheDocument();
});

it("labels proposal reviews and merges separately from authors", async () => {
  const round = {
    ...accounting,
    recordedCents: 259,
    attribution: { roles: { planner: 74, planningReview: 148, reducer: 37 }, unattributedCents: 0 },
  };
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, json: async () => round }));
  render(<BudgetPane selected={selected} />);
  await screen.findByText("Proposal review");
  expect(screen.getByText("Planner").nextElementSibling).toHaveTextContent("$0.74");
  expect(screen.getByText("Proposal review").nextElementSibling).toHaveTextContent("$1.48");
  expect(screen.getByText("Proposal merge").nextElementSibling).toHaveTextContent("$0.37");
});
