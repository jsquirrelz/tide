import { useEffect, useRef, useState } from "react";
import { selectDispatch, type DispatchKey, type WorkbenchSelection, type ResourceKind } from "./identity";

type DomainEvent = { dispatch?: Omit<DispatchKey, "owner">; uid: string; scope: { kind: ResourceKind; name: string; title?: string; uid: string }; reason: string; message: string; source: string; type: string; time: string; count: number };
type Inventory = { projectUid: string; namespace: string; coverage: string; events: DomainEvent[] };
export default function ActivityPane({ selection, onSelect }: { selection: WorkbenchSelection; onSelect: (value: WorkbenchSelection) => void }) {
  const project = selection.resource.project;
  const identity = JSON.stringify([project.namespace, project.name, project.uid]);
  const [snapshot, setSnapshot] = useState<{ identity: string; data?: Inventory; error?: string }>();
  const [paused, setPaused] = useState(false);
  const [scopeOnly, setScopeOnly] = useState(false);
  const [search, setSearch] = useState("");
  const [announce, setAnnounce] = useState(true);
  const endOfActivity = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    if (paused) return;
    let active = true;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function read() {
      try {
        const response = await fetch(`/api/v1/projects/${encodeURIComponent(project.name)}/activity?${new URLSearchParams({ namespace: project.namespace, projectUid: project.uid })}`, { signal: controller.signal });
        if (!response.ok) throw new Error(`Activity unavailable (HTTP ${response.status})`);
        const data = await response.json() as Inventory;
        if (data.projectUid !== project.uid || data.namespace !== project.namespace) throw new Error("Activity belongs to another run");
        if (active) setSnapshot({ identity, data });
      } catch (error) { if (active) setSnapshot({ identity, error: error instanceof Error ? error.message : String(error) }); }
      finally { if (active) timer = setTimeout(read, 5000); }
    }
    void read();
    return () => { active = false; controller.abort(); clearTimeout(timer); };
    // The serialized identity represents this Project incarnation.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [identity, paused]);
  const current = snapshot?.identity === identity ? snapshot : undefined;
  const state = `${paused ? "Paused snapshot" : current?.error ? "Unavailable" : current?.data ? "Following" : "Loading domain events"}${current?.error ? ` · ${paused ? "Unavailable · " : ""}${current.error.slice(0, 400)}` : ""}`;
  const events = (current?.data?.events ?? []).filter(e => (!scopeOnly || e.scope.uid === selection.resource.uid) && `${e.reason} ${e.message} ${e.scope.name} ${e.scope.title ?? ""} ${e.dispatch?.jobName ?? ""} ${e.dispatch?.podName ?? ""} ${e.dispatch?.container ?? ""}`.toLowerCase().includes(search.toLowerCase()));
  return <>
    <div className="tide-toolbar" role="group" aria-label="Activity controls">
      <button onClick={() => setPaused(value => !value)}>{paused ? "Follow activity" : "Pause activity"}</button>
      <label><input type="checkbox" checked={scopeOnly} onChange={e => setScopeOnly(e.target.checked)} />Selected scope</label>
      <input aria-label="Search activity" value={search} onChange={e => setSearch(e.target.value)} placeholder="Search events…" />
      <label><input type="checkbox" checked={announce} onChange={event => setAnnounce(event.target.checked)} />Announce activity state</label>
      {events.length > 0 && <button onClick={() => endOfActivity.current?.focus()}>Skip events</button>}
    </div>
    <p className="tide-muted tide-wrap" role="status" aria-label="Activity state" aria-live={announce ? "polite" : "off"} aria-atomic="true">{state} · {project.namespace}/{project.name}<span className="sr-only"> · Project UID {project.uid}</span></p>
    <p className="tide-muted">{paused ? "Refresh paused" : "Refreshes every 5 seconds"} · up to 500 retained events</p>
    {!current && <p>{paused ? "Resume to load this Project’s events." : "Loading domain events…"}</p>}
    {current?.data && <>
      <p className="tide-muted">{current.data.coverage}</p>
      {!events.length && <p>No retained events match this view.</p>}
      <ol className="tide-workflow-list" aria-label="Domain activity">
        {events.map(e => {
          const resource = { project, kind: e.scope.kind, name: e.scope.name, uid: e.scope.uid };
          const source = e.dispatch;
          return <li key={e.uid}>
            <time dateTime={e.time}>{new Date(e.time).toLocaleTimeString()}</time>
            <strong> {e.type} · {e.reason}</strong>
            <p>{e.message}</p>
            <button onClick={() => onSelect({ resource })}>{e.scope.kind}/{e.scope.title || e.scope.name}</button>
            {source && <>
              <small>Job/{source.jobName}{source.podName && ` · Pod/${source.podName}`}</small>
              {source.jobUid && source.podName && source.podUid && source.container &&
                <button onClick={() => onSelect(selectDispatch({ ...source, owner: resource }))}>
                  View {source.container} logs
                </button>}
            </>}
            <small>{e.source || "Source unavailable"} · {e.count} occurrence{e.count === 1 ? "" : "s"}</small>
          </li>;
        })}
      </ol>
      {events.length > 0 && <p className="tide-muted" ref={endOfActivity} tabIndex={-1}>End of activity</p>}
    </>}
  </>;
}
