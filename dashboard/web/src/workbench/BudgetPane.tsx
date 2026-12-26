import { Fragment, useEffect, useState } from "react";
import type { ResourceKind, WorkbenchSelection } from "./identity";
import type { WorkbenchScope } from "./readModel";

type BudgetLimit = { kind: "absolute" | "rolling"; capCents: number | null; source: string; headroomCents?: number };
type Envelope = { scope: { kind: ResourceKind; name: string; title?: string; uid: string }; allocatedCents: number; settledCents: number; reservedCents: number; headroomCents: number; conditions: { type: string; message: string }[] };
const roleLabels = {
  planner: "Planner", planningReview: "Proposal review", reducer: "Proposal merge",
  planning: "Planning (role unavailable)", executor: "Executor", taskCheck: "Task check", outcome: "Stage outcome",
};
type Attribution = { roles: Partial<Record<keyof typeof roleLabels, number>>; unattributedCents: number };
type Accounting = { attribution?: Attribution; scopeUid: string; envelopes?: Envelope[]; ancestorCoverage?: string; limits?: BudgetLimit[]; projectUid: string; namespace: string; fetchedAt: string; recordedCents: number; reservedCents: number; unknownCostDispatches: number; tokensSpent: number; windowStart?: string; explicitCapCents: number; explicitCapHeadroomCents?: number; reservationCount: number };
const dollars = (cents: number) => new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" }).format(cents / 100);
export default function BudgetPane({ selected, onSelect }: { selected: WorkbenchScope; onSelect?: (selection: WorkbenchSelection) => void }) {
 const project=selected.key.project;
 const identity=JSON.stringify([project.namespace,project.name,project.uid,selected.key.uid]);
 const [snapshot,setSnapshot]=useState<{identity:string;data?:Accounting;error?:string}>();
 useEffect(()=>{
  let active=true;
  const controller=new AbortController();
  let timer:ReturnType<typeof setTimeout>;
  async function read(){
   try {
    const response=await fetch(`/api/v1/projects/${encodeURIComponent(project.name)}/budget?${new URLSearchParams({namespace:project.namespace,projectUid:project.uid,scopeUid:selected.key.uid})}`,{signal:controller.signal});
    if(!response.ok)throw Error(`Project accounting unavailable (HTTP ${response.status}); retrying`);
    const data=await response.json() as Accounting;
    if(data.projectUid!==project.uid||data.namespace!==project.namespace||data.scopeUid!==selected.key.uid)throw Error("Accounting belongs to another run");
    if(active)setSnapshot({identity,data});
   }catch(error){if(active)setSnapshot({identity,error:error instanceof Error?error.message:String(error)});}
   finally{if(active)timer=setTimeout(read,5000);}
  }
  void read();return()=>{active=false;controller.abort();clearTimeout(timer);};
  // Serialized identity includes the namespace, name and immutable Project and scope UIDs.
  // eslint-disable-next-line react-hooks/exhaustive-deps
 },[identity]);
 const current=snapshot?.identity===identity?snapshot:undefined;
 const data=current?.data;
 return <>
  <h3>{selected.title}</h3>
  {current?.error&&<p role="status">{current.error}</p>}
  {!current&&<p>Loading Project accounting…</p>}
  {data&&<><dl className="tide-budget-totals" aria-label="Project accounting"><dt>Project recorded charges</dt><dd>{dollars(data.recordedCents)}</dd><dt>Project reserved</dt><dd>{dollars(data.reservedCents)}</dd><dt>Explicit Project cap</dt><dd>{data.explicitCapCents>0?dollars(data.explicitCapCents):"Not set"}</dd><dt>Headroom against explicit cap</dt><dd>{data.explicitCapHeadroomCents===undefined?"No explicit cap":dollars(data.explicitCapHeadroomCents)}</dd><dt>Unknown-cost dispatches</dt><dd>{data.unknownCostDispatches}</dd><dt>Tokens charged</dt><dd>{data.tokensSpent.toLocaleString()}</dd></dl><p className="tide-muted">{data.reservationCount} outstanding reservations · updated {new Date(data.fetchedAt).toLocaleTimeString()}{data.windowStart?` · charge window from ${new Date(data.windowStart).toLocaleString()}`:""}</p></>}
  {data?.attribution && <section aria-label="Recorded charges by role">
    <h4>Recorded charges by role</h4>
    <dl className="tide-budget-totals">
      {Object.entries(data.attribution.roles).map(([role, cents]) => (
        <Fragment key={role}><dt>{roleLabels[role as keyof typeof roleLabels] ?? role}</dt><dd>{dollars(cents)}</dd></Fragment>
      ))}
      <dt>Unattributed</dt><dd>{dollars(data.attribution.unattributedCents)}</dd>
    </dl>
    <p className="tide-muted">Each charge appears once. Roles come from current executions and retained receipts. Charges without matching evidence remain unattributed.</p>
  </section>}
  {data && !data.attribution && <p className="tide-muted">Role attribution unavailable for this snapshot.</p>}
  {data&&<section aria-label="Resolved Project limits"><h4>Project limits</h4>{data.limits?<dl className="tide-budget-totals">{data.limits.map(limit=><Fragment key={limit.kind}><dt>{limit.kind==="absolute"?"Absolute cap":"Rolling cap"} · {limit.source}</dt><dd>{limit.capCents===null?"Unknown":limit.capCents===0?"Unlimited":dollars(limit.capCents)}{limit.headroomCents!==undefined&&` · ${dollars(limit.headroomCents)} headroom`}</dd></Fragment>)}</dl>:<p>Installation limits unavailable from this server.</p>}</section>}
  {data&&<section aria-label="Budget ancestors"><h4>Scope and ancestor envelopes</h4>{data.ancestorCoverage&&<p className="tide-muted">{data.ancestorCoverage}</p>}{!data.ancestorCoverage&&!data.envelopes?.length&&<p className="tide-muted">No envelope in this scope’s native ancestor chain.</p>}{data.envelopes?.map(envelope=><div key={envelope.scope.uid}><button disabled={!onSelect} onClick={()=>onSelect?.({resource:{project,kind:envelope.scope.kind,name:envelope.scope.name,uid:envelope.scope.uid}})}>{envelope.scope.kind}/{envelope.scope.title||envelope.scope.name}</button><span className="tide-muted"> · {envelope.scope.uid===selected.key.uid?"Selected scope":"Ancestor"}</span><dl className="tide-budget-totals"><dt>Allocation</dt><dd>{dollars(envelope.allocatedCents)}</dd><dt>Executor settled</dt><dd>{dollars(envelope.settledCents)}</dd><dt>Executor reserved</dt><dd>{dollars(envelope.reservedCents)}</dd><dt>Headroom</dt><dd>{dollars(envelope.headroomCents)}</dd></dl>{envelope.conditions.map(condition=><p role="status" key={condition.type}>Budget hold active · {condition.message||condition.type}. Raising the allocation does not resume dispatch automatically.</p>)}</div>)}</section>}
  <p className="tide-muted">Project charges include all roles and may retain conservative charges for unknown costs. Reservations include retained dispatches awaiting settlement. Headroom is not permission to dispatch: ancestor limits and other holds may be stricter. Installation limits reflect dashboard configuration, supplied from the same Helm values as the manager.</p>
  <p className="tide-muted">Envelopes cover leaf-executor settled costs and reservations. Planner, verifier, reducer and auxiliary planning costs remain in Project accounting. Ancestor and descendant totals overlap. Ancestor envelopes follow native spec references, including for auxiliary scopes whose Explorer parent differs.</p>
 </>;
}
