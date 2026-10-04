import { useEffect, useState } from "react";
import ExecutionCanvas from "./ExecutionCanvas";
import type { ProjectScope, ResourceKind, WorkbenchSelection } from "./identity";

type Task = { kind: ResourceKind; name: string; uid: string; state: string; attempt: number; winner?: boolean; reduceStrategy?: string };
export type ExecutionGraph = { projectUid: string; namespace: string; topologyMode?: string; fetchedAt: string; tasks: Task[]; edges: { fromUid: string; toUid: string }[]; waves: string[][]; cycle: string[]; emptyReferences: string[] | null; collidingNames: string[] | null };
export default function ExecutionWorkflow({project,onSelect,selectedUid}:{project:ProjectScope;selectedUid?:string;onSelect:(selection:WorkbenchSelection)=>void}){
 const identity=JSON.stringify([project.namespace,project.name,project.uid]);
 const [snapshot,setSnapshot]=useState<{identity:string;data?:ExecutionGraph;error?:string}>();
 useEffect(()=>{
  let active=true;const controller=new AbortController();let timer:ReturnType<typeof setTimeout>;
  async function read(){try{
   const response=await fetch(`/api/v1/projects/${encodeURIComponent(project.name)}/workflow?${new URLSearchParams({namespace:project.namespace,projectUid:project.uid})}`,{signal:controller.signal});
   if(!response.ok)throw Error(`Execution graph unavailable (HTTP ${response.status})`);
   const data=await response.json() as ExecutionGraph;
   if(data.projectUid!==project.uid||data.namespace!==project.namespace)throw Error("Execution graph belongs to another run");
   if(active)setSnapshot({identity,data});
  }catch(error){if(active)setSnapshot({identity,error:error instanceof Error?error.message:String(error)});}
  finally{if(active)timer=setTimeout(read,5000);}}
  void read();return()=>{active=false;controller.abort();clearTimeout(timer);};
  // Serialized identity represents this exact Project incarnation.
  // eslint-disable-next-line react-hooks/exhaustive-deps
 },[identity]);
 const current=snapshot?.identity===identity?snapshot:undefined,data=current?.data;
 const tasks=new Map(data?.tasks.map(t=>[t.uid,t]));
 function choose(uid:string){const task=tasks.get(uid);return task?<button onClick={()=>onSelect({resource:{project,kind:task.kind,name:task.name,uid:task.uid}})}>{task.name}<small>{task.state||"Unknown"} · attempt {task.attempt}{task.winner?" · winner":""}{task.reduceStrategy?` · reducer: ${task.reduceStrategy}`:""}</small></button>:<span>Unavailable Task identity</span>;}
 return <section aria-label="Expanded execution graph">
  {current?.error&&<p role="status">{current.error}</p>}{!current&&<p>Loading expanded execution graph…</p>}
  {data&&<><p className="tide-muted">{data.topologyMode==="stages"?"Derived from current Stage and Task accepted execution prerequisites":"Derived from current Task, Plan and Phase prerequisites"} · refreshed {new Date(data.fetchedAt).toLocaleTimeString()}. Waves show dependency layers; holds and limits still govern dispatch.</p>
   {!!data.tasks.length && <><ExecutionCanvas selectedUid={selectedUid} key={identity} graph={data} project={project} onSelect={onSelect} /><p className="tide-muted">Drag to pan; use zoom and fit controls. Task selection is also available in the lists below.</p></>}
   {data.cycle.length>0?<><p role="status">Dependency cycle prevents wave derivation.</p><ul>{data.cycle.map(uid=><li key={uid}>{choose(uid)}</li>)}</ul></>:<ol className="tide-workflow-list" aria-label="Derived execution waves">{data.waves.map((wave,i)=><li key={i}><strong>Wave {i} · {wave.length} Task{wave.length===1?"":"s"}</strong><ul>{wave.map(uid=><li key={uid}>{choose(uid)}</li>)}</ul></li>)}</ol>}
   {!data.tasks.length&&<p>No current Tasks in this Project.</p>}
   <details><summary>{data.edges.length} expanded dependency edges</summary><ul className="tide-workflow-list" aria-label="Expanded Task dependencies">{data.edges.map(edge=><li key={`${edge.fromUid}/${edge.toUid}`}>{choose(edge.toUid)} requires {choose(edge.fromUid)}</li>)}</ul></details>
   {!!data.emptyReferences?.length&&<p role="status">{data.topologyMode==="stages"?"Scopes with no observed current Task members:":"References with no Task members (missing or empty scope):"} {data.emptyReferences.join(", ")}</p>}
   {!!data.collidingNames?.length&&<p role="status">Names matching multiple scope kinds; all matching Task members are included: {data.collidingNames.join(", ")}</p>}
  </>}
 </section>;
}
