import { render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import ScopeInspector from "./ScopeInspector";
import { adaptProject } from "./readModel";
import fixture from "./__fixtures__/project.json";
import NativeScopeInspection from "./NativeScopeInspection";
import type { ProjectDetail } from "../lib/api";
const selected=adaptProject(fixture as ProjectDetail).root;
const inspection={projectUid:selected.key.project.uid,namespace:selected.key.project.namespace,scope:{uid:selected.key.uid,name:selected.key.name,kind:selected.key.kind},generation:5,resourceVersion:"8",state:"AwaitingApproval",approvalRequested:true,boundaryPolicy:"approve",boundaryPolicySource:"Project.spec.gates.task",topologyMode:"stages",verificationSource:"Stage policy",stage:{scope:{kind:"Stage",name:"outcome",uid:"stage-uid"},policy:{policy:{},sources:{}},policyDigest:"policy",approvalMatches:false,admissionMatches:false,commands:["go test ./..."],requiredArtifacts:["REPORT.md"]},conditions:[{type:"VerifyHalt",status:"True",reason:"Exhausted",message:"review required",observedGeneration:4}]};
afterEach(()=>{vi.unstubAllGlobals();});
it("shows the independent Stage outcome receipt, charge and provenance alongside the planner",()=>{
 const data={scope:{kind:"Stage",name:"outcome",uid:"stage-uid"},policy:{policy:{},sources:{}},policyDigest:"policy",approvalMatches:false,admissionMatches:false,commands:[],requiredArtifacts:[],outcome:{id:"own-outcome",state:"Completed",attempt:1,jobUID:"own-outcome-job",settled:true,settledCostCents:1,input:{commit:"input-commit",path:"stage-outcome-input.json",sha256:"input-hash"},output:{commit:"output-commit",path:"out.json",sha256:"output-hash"}}};
 render(<NativeScopeInspection data={data} kind="Stage"/>);
 expect(screen.getByRole("region",{name:"Independent outcome receipt"})).toHaveTextContent("Completed");
 expect(screen.getByText("own-outcome-job")).toBeInTheDocument();
 expect(screen.getByText(/exact charge: 1 cents/)).toBeInTheDocument();
 expect(screen.getByText("own-outcome")).toBeInTheDocument();
 expect(screen.getByText(/stage-outcome-input.json/)).toHaveTextContent("input-commit");
 expect(screen.getByText(/out.json/)).toHaveTextContent("output-commit");
});
it("lists resolved Stage checks and flags conditions from an older spec generation",async()=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue({ok:true,json:async()=>inspection}));
 render(<ScopeInspector selected={selected}/>);
 await screen.findByText("go test ./...");
 expect(screen.getByText(/from an older spec generation/)).toBeInTheDocument();
 expect(screen.getByText("REPORT.md")).toBeInTheDocument();
 expect(screen.queryByText(/Approval signal|not bound to a plan revision/)).not.toBeInTheDocument();
});
it("revokes prior inspection when scope identity changes",async()=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValueOnce({ok:true,json:async()=>inspection}).mockReturnValueOnce(new Promise(()=>{})));
 const view=render(<ScopeInspector selected={selected}/>);
 await screen.findByText("go test ./...");
 view.rerender(<ScopeInspector selected={{...selected,key:{...selected.key,uid:"new-scope"}}}/>);
 expect(screen.queryByText("go test ./...")).not.toBeInTheDocument();
 expect(screen.getByText("Loading scope inspection…")).toBeInTheDocument();
});
it("shows Stage revision, inherited policy and executor failure without legacy approval semantics",async()=>{
 const selectedTask: typeof selected={...selected,key:{...selected.key,kind:"Task",name:"native-task",uid:"native-task-uid"},nativeKind:"Task"};
 const native={...inspection,scope:{kind:"Task",name:"native-task",uid:"native-task-uid"},topologyMode:"stages",state:"TaskAcceptancePending",approvalRequested:true,stage:{scope:{kind:"Stage",name:"outcome",uid:"stage-uid"},plan:{revision:3,digest:"digest",childMode:"tasks",acceptance:[{id:"result",description:"Required outcome",checkRefs:[]}]},policy:{policy:{approval:{mode:"required"},verification:{enabled:true},integration:{enabled:true}},sources:{"approval.mode":{kind:"Project",name:"root",uid:"root-uid"}}},policyDigest:"policy-digest",approval:{actor:"reviewer",approvedAt:"2026-12-15T22:03:00Z",key:{revision:3,planDigest:"digest"},artifactHash:"artifact",effectivePolicyDigest:"policy-digest"},approvalMatches:true,admissionMatches:true,executor:{id:"executor-attempt",jobUID:"executor-job",state:"Failed",attempt:1,settled:true,settledCostCents:10,input:{commit:"input",path:"task-input.json",sha256:"input-hash"}},commands:["test -f result.txt"],requiredArtifacts:["result.txt"]}};
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue({ok:true,json:async()=>native}));
 render(<ScopeInspector selected={selectedTask}/>);
 await screen.findByText("Required outcome");
 expect(screen.getByText("Failed")).toBeInTheDocument();
 expect(screen.getByText(/exact charge: 10 cents/)).toBeInTheDocument();
 expect(screen.queryByText(/Legacy approval|Approval signal|awaiting controller consumption/)).not.toBeInTheDocument();
 expect(screen.getByText("Revision approval: matching")).toBeInTheDocument();
 expect(screen.getByText(/independent check attempt has not been recorded/)).toBeInTheDocument();
});
