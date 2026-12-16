import { useEffect, useState } from "react";
import ApprovalHandoff, { type ApprovalCommand } from "./ApprovalHandoff";
import NativeScopeInspection, { type NativeInspection } from "./NativeScopeInspection";
import type { WorkbenchScope } from "./legacy";

type Inspection = { topologyMode?: "legacy" | "stages"; stage?: NativeInspection; approvalHandoff?: ApprovalCommand; projectUid: string; namespace: string; scope: { uid: string; name: string; kind: string }; generation: number; resourceVersion: string; state: string; conditions: { type: string; status: string; reason: string; message: string; observedGeneration?: number }[]; approvalRequested: boolean; boundaryPolicy?: string; boundaryPolicySource?: string; verificationSource: string; verification: { phase?: string; version?: number; gateCommand?: string; commands?: string[]; requiredArtifacts?: string[]; maxIterations: number; onExhaustion?: string } };
export default function ScopeInspector({selected}:{selected:WorkbenchScope}){
 const project=selected.key.project,identity=JSON.stringify([project.namespace,project.uid,selected.key.uid]);
 const [snapshot,setSnapshot]=useState<{identity:string;data?:Inspection;error?:string}>();
 useEffect(()=>{
  let active=true;const controller=new AbortController();let timer:ReturnType<typeof setTimeout>;
  async function read(){try{
   const response=await fetch(`/api/v1/projects/${encodeURIComponent(project.name)}/inspector?${new URLSearchParams({namespace:project.namespace,projectUid:project.uid,scopeUid:selected.key.uid})}`,{signal:controller.signal});
   if(!response.ok)throw Error(`Scope inspection unavailable (HTTP ${response.status})`);
   const data=await response.json() as Inspection;
   if(data.projectUid!==project.uid||data.namespace!==project.namespace||data.scope.uid!==selected.key.uid||data.scope.kind!==selected.key.kind||data.scope.name!==selected.key.name)throw Error("Inspection belongs to another scope");
   if(active)setSnapshot({identity,data});
  }catch(error){if(active)setSnapshot({identity,error:error instanceof Error?error.message:String(error)});}
  finally{if(active)timer=setTimeout(read,5000);}}
  void read();return()=>{active=false;controller.abort();clearTimeout(timer);};
  // Serialized identity binds both the Project and selected scope.
  // eslint-disable-next-line react-hooks/exhaustive-deps
 },[identity]);
 const current=snapshot?.identity===identity?snapshot:undefined,data=current?.data;
 return <section aria-label="Scope inspector">
  {!current&&<p>Loading scope inspection…</p>}{current?.error&&<p role="status">{current.error}</p>}
  {data&&<>
   <dl className="tide-budget-totals"><dt>Native state</dt><dd>{data.state||"Unknown"}</dd><dt>Spec generation</dt><dd>{data.generation}</dd><dt>Configured gate policy</dt><dd>{data.boundaryPolicy??"No level gate"}</dd></dl>
   {data.boundaryPolicySource&&<p className="tide-muted">Policy source: {data.boundaryPolicySource}. Rescope, wave pauses and other holds can impose additional gates.</p>}
   {data.topologyMode !== "stages" && <>
    <p>Approval signal: {data.approvalRequested?"present; awaiting controller consumption":"not present"}</p>
    <p className="tide-muted">Legacy approval is a one-shot annotation, not bound to a plan revision. Generation identifies spec changes; it is not an artifact revision or proof of acceptance.</p>
   </>}
   <ApprovalHandoff key={`${identity}:${data.resourceVersion}:${data.approvalHandoff?.command ?? ""}`} handoff={data.approvalHandoff} />
   <details open={data.conditions.some(c=>c.status==="True")}><summary>{data.conditions.length} native conditions</summary><ul className="tide-workflow-list">{data.conditions.map(c=><li key={c.type}><strong>{c.type} · {c.status}</strong><small>{c.reason}{c.observedGeneration!==undefined&&c.observedGeneration<data.generation?" · from an older spec generation":""}</small><p>{c.message}</p></li>)}</ul></details>
   {data.stage ? <NativeScopeInspection data={data.stage} kind={data.scope.kind} /> : <>
   <h4>Resolved authored verification contract</h4><p className="tide-muted">Source: {data.verificationSource}</p>
   <dl className="tide-budget-totals"><dt>Contract state / version</dt><dd>{data.verification.phase||"Not set"} / {data.verification.version??"Not set"}</dd><dt>Authored max iterations</dt><dd>{data.verification.maxIterations}</dd></dl>
   {data.verification.gateCommand?<pre>{data.verification.gateCommand}</pre>:<p>No primary check command in the resolved authored contract.</p>}
   {!!data.verification.commands?.length&&<ul>{data.verification.commands.map((command,i)=><li key={i}><code>{command}</code></li>)}</ul>}
   {!!data.verification.requiredArtifacts?.length&&<><h4>Required artifacts</h4><ul>{data.verification.requiredArtifacts.map(path=><li key={path}>{path}</li>)}</ul></>}
   <p className="tide-muted">Commands and required paths define checks; they do not prove a successful result. Installation verification settings may change enablement and repeat limits.</p></>}
   <details><summary>Immutable identity</summary><pre>{`${project.namespace}/${data.scope.kind}/${data.scope.name}\nUID ${data.scope.uid}\nResource version ${data.resourceVersion}`}</pre></details>
  </>}
 </section>;
}
