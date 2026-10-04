import { useEffect, useState } from "react";
import { selectDispatch, type ProjectScope, type ResourceKind, type WorkbenchSelection } from "./identity";

type Dispatch = {
  uid: string; name: string; namespace: string; role: string; activity: string;
  owner: { kind: ResourceKind; name: string; uid: string; parentUid?: string };
  attempt?: number; state: string; createdAt: string; startedAt?: string; completedAt?: string;
  pods: { name: string; uid: string; phase: string; containers: string[] }[];
};
type Inventory = { projectUid: string; namespace: string; fetchedAt: string; coverage: string; dispatches: Dispatch[] };

export default function AgentRoster({ project, selection, onSelect }: { project: ProjectScope; selection: WorkbenchSelection; onSelect: (selection: WorkbenchSelection) => void }) {
  const identity = JSON.stringify([project.namespace, project.name, project.uid]);
  const [snapshot, setSnapshot] = useState<{ identity: string; data?: Inventory; error?: string } | null>(null);
  useEffect(() => {
    let active = true;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function read() {
      try {
        const params = new URLSearchParams({ namespace: project.namespace, projectUid: project.uid });
        const response = await fetch(`/api/v1/projects/${encodeURIComponent(project.name)}/dispatches?${params}`, { signal: controller.signal });
        if (!response.ok) throw new Error(`Dispatch inventory unavailable (HTTP ${response.status})`);
        const data = await response.json() as Inventory;
        if (data.projectUid !== project.uid || data.namespace !== project.namespace) throw new Error("Dispatch inventory belongs to a different run");
        if (active) setSnapshot({ identity, data });
      } catch (error) {
        if (active) setSnapshot({ identity, error: error instanceof Error ? error.message : String(error) });
      } finally { if (active) timer = setTimeout(read, 5000); }
    }
    void read();
    return () => { active = false; controller.abort(); clearTimeout(timer); };
    // Project fields are represented by the stable identity string.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [identity]);
  if (snapshot?.identity !== identity) return <p>Loading dispatch inventory…</p>;
  if (!snapshot.data) return <p role="status">{snapshot.error}</p>;
  const { data } = snapshot;
  function choose(row: Dispatch, pod?: Dispatch["pods"][number]) {
    const container = pod?.containers.includes("subagent") ? "subagent" : pod?.containers.includes("reporter") ? "reporter" : pod?.containers.length === 1 ? pod.containers[0] : undefined;
    onSelect(selectDispatch({ owner: { project, kind: row.owner.kind, name: row.owner.name, uid: row.owner.uid }, jobName: row.name, jobUid: row.uid, attempt: row.attempt, podName: pod?.name, podUid: pod?.uid, container }));
  }
  return <>
    <p>{data.dispatches.length} dispatches · <time dateTime={data.fetchedAt}>{new Date(data.fetchedAt).toLocaleTimeString()}</time></p>
    <p className="tide-muted">{data.coverage}</p>
    {data.dispatches.length === 0 ? <p>No retained dispatch Jobs in this Project.</p> : <table className="tide-agent-table"><thead><tr><th>Activity / owner</th><th>State / attempt</th><th>Source</th></tr></thead><tbody>{data.dispatches.map(row => <tr key={row.uid} aria-selected={selection.dispatch?.jobUid === row.uid}><td><button onClick={() => choose(row)}>{row.activity}<small>{row.owner.kind}/{row.owner.name}</small></button><small>Role: {row.role}</small></td><td>{row.state}<small>Attempt {row.attempt ?? "unavailable"}</small><time dateTime={row.startedAt ?? row.createdAt}>{new Date(row.startedAt ?? row.createdAt).toLocaleTimeString()}</time></td><td>{row.pods.length ? row.pods.map(pod => <button key={pod.uid} onClick={() => choose(row, pod)} title={pod.name}>{pod.phase || "Unknown"} Pod<small>{pod.name}</small></button>) : "Pod unavailable"}</td></tr>)}</tbody></table>}
  </>;
}
