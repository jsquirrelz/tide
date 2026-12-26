import { useEffect, useState } from "react";
import { resourceID, sameProject, selectDispatch, type ProjectScope, type ResourceKind, type WorkbenchSelection } from "./identity";
import type { WorkbenchScope } from "./readModel";

type Dispatch = {
  uid: string; name: string; namespace: string; role: string; activity: string;
  owner: { kind: ResourceKind; name: string; uid: string; parentUid?: string };
  attempt?: number; state: string; createdAt: string | null; startedAt?: string; completedAt?: string;
  requestedAt?: string; archived?: boolean; settledCents?: number;
  pods: { name: string; uid: string; phase: string; containers: string[] }[];
};
type Inventory = { projectUid: string; namespace: string; fetchedAt: string; coverage: string; dispatches: Dispatch[] };

function DispatchTime({ label, value }: { label: string; value?: string | null }) {
  if (!value || !Number.isFinite(Date.parse(value))) return null;
  return <small>{label} <time dateTime={value}>{new Date(value).toLocaleTimeString()}</time></small>;
}

export default function AgentRoster({ project, selection, scopes, onSelect }: { project: ProjectScope; selection: WorkbenchSelection; scopes: WorkbenchScope[]; onSelect: (selection: WorkbenchSelection) => void }) {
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
  const root = scopes.find(scope => sameProject(scope.key.project, project) && scope.key.kind === "Project" && scope.key.uid === project.uid);
  const members = new Map<string, WorkbenchScope>();
  if (root) members.set(resourceID(root.key), root);
  // Only validated containment rooted in this Project contributes membership.
  // Orphans, cycles and foreign runs cannot inflate the roster.
  let added = true;
  while (added) {
    added = false;
    for (const scope of scopes) {
      const id = resourceID(scope.key), parent = scope.parentID ? members.get(scope.parentID) : undefined;
      if (!scope.key.uid || !sameProject(scope.key.project, project) || members.has(id) || !parent || parent.key.kind === "Task") continue;
      members.set(id, scope); added = true;
    }
  }
  const selectedID = resourceID(selection.resource);
  if (!sameProject(selection.resource.project, project) || !members.has(selectedID)) return <p role="status">The selected resource is absent from this snapshot. Its identity has not been reassigned.</p>;
  const owners = new Set([selectedID]);
  if (selection.resource.kind !== "Task") {
    added = true;
    while (added) {
      added = false;
      for (const [id, scope] of members) {
        if (!owners.has(id) && scope.parentID && owners.has(scope.parentID)) { owners.add(id); added = true; }
      }
    }
  }
  const jobs = new Set<string>();
  const dispatches = data.dispatches.filter(row => {
    const ownerID = resourceID({ project, ...row.owner });
    if (!row.uid || row.namespace !== project.namespace || !owners.has(ownerID) || jobs.has(row.uid)) return false;
    jobs.add(row.uid); return true;
  });
  function choose(row: Dispatch, pod?: Dispatch["pods"][number]) {
    const container = pod?.containers.includes("subagent") ? "subagent" : pod?.containers.includes("reporter") ? "reporter" : pod?.containers.length === 1 ? pod.containers[0] : undefined;
    onSelect(selectDispatch({ owner: { project, kind: row.owner.kind, name: row.owner.name, uid: row.owner.uid }, jobName: row.name, jobUid: row.uid, attempt: row.attempt, podName: pod?.name, podUid: pod?.uid, container }));
  }
  return <>
    <p>{dispatches.length} {dispatches.length === 1 ? "dispatch" : "dispatches"} · <time dateTime={data.fetchedAt}>{new Date(data.fetchedAt).toLocaleTimeString()}</time></p>
    <p className="tide-muted">{data.coverage}</p>
    {dispatches.length === 0 ? <p>No retained dispatch Jobs in this scope.</p> : (
      <table className="tide-agent-table">
        <thead><tr><th>Activity / owner</th><th>State / attempt</th><th>Source</th></tr></thead>
        <tbody>{dispatches.map(row => (
          <tr key={row.uid} aria-selected={selection.dispatch?.jobUid === row.uid}>
            <td>
              <button onClick={() => choose(row)}>{row.activity}<small>{row.owner.kind}/{members.get(resourceID({ project, ...row.owner }))?.title ?? row.owner.name}</small></button>
              <small>Role: {row.role}</small>
            </td>
            <td>
              {row.state}<small>Attempt {row.attempt ?? "unavailable"}</small>
              {row.archived ? <>
                <DispatchTime label="Requested" value={row.requestedAt} />
                <DispatchTime label="Finished" value={row.completedAt} />
              </> : <DispatchTime label={row.startedAt ? "Started" : "Created"} value={row.startedAt ?? row.createdAt} />}
              {row.settledCents != null && <small>Settled ${(row.settledCents / 100).toFixed(2)}</small>}
            </td>
            <td>{row.archived ? <>Archived Job<small>Live logs unavailable</small></> : row.pods.length ? row.pods.map(pod => (
              <button key={pod.uid} onClick={() => choose(row, pod)} title={pod.name}>
                {pod.phase || "Unknown"} Pod<small>{pod.name}</small>
              </button>
            )) : "Pod unavailable"}</td>
          </tr>
        ))}</tbody>
      </table>
    )}
  </>;
}
