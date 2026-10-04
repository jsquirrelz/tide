import { useLayoutEffect, useRef, useState } from "react";
import { useSSEStream } from "../lib/sse";
import type { DispatchKey, WorkbenchSelection } from "./identity";

export function appendLog(lines: string[], incoming: string): string[] {
  const line = incoming.length > 16384 ? `${incoming.slice(0, 16384)} [line truncated]` : incoming;
  const next = [...lines, line].slice(-1000);
  let length = next.reduce((sum, value) => sum + value.length, 0);
  while (length > 524288 && next.length > 1) length -= next.shift()!.length;
  return next;
}

function BoundLog({ dispatch }: { dispatch: DispatchKey }) {
  const [lines, setLines] = useState<string[]>([]);
  const [paused, setPaused] = useState<string[] | null>(null);
  const [follow, setFollow] = useState(true);
  const [search, setSearch] = useState("");
  const [error, setError] = useState("");
  const viewport = useRef<HTMLPreElement>(null);
  const project = dispatch.owner.project;
  const params = new URLSearchParams({ namespace: project.namespace, projectUid: project.uid, job: dispatch.jobName, jobUid: dispatch.jobUid, pod: dispatch.podName!, podUid: dispatch.podUid!, container: dispatch.container! });
  const stream = useSSEStream(`/api/v1/projects/${encodeURIComponent(project.name)}/dispatch-log?${params}`, {
    terminalEventTypes: ["ended", "source-error", "idle-timeout"],
    retainEvents: false,
    onMessage: event => setLines(current => appendLog(current, String(event.data))),
    onTerminal: (type, event) => { if (type === "source-error") { try { setError(JSON.parse(String(event.data)).error ?? "Source unavailable"); } catch { setError("Source unavailable"); } } },
  });
  const shown = paused ?? lines;
  useLayoutEffect(() => { if (follow && !paused && viewport.current) viewport.current.scrollTop = viewport.current.scrollHeight; }, [lines, follow, paused]);
  const state = stream.terminalEvent === "ended" ? "Ended" : stream.terminalEvent === "source-error" ? "Source error" : stream.terminalEvent === "idle-timeout" ? "Closed after idle timeout" : stream.state;
  return <div className="tide-log-console">
    <div className="tide-log-tools"><button onClick={() => setPaused(paused ? null : [...lines])}>{paused ? "Resume display" : "Pause display"}</button><label><input type="checkbox" checked={follow} onChange={e => setFollow(e.target.checked)} />Follow</label><input aria-label="Search log lines" placeholder="Search logs…" value={search} onChange={e => setSearch(e.target.value)} /><button onClick={() => { setError(""); setLines([]); setPaused(null); stream.reconnect(); }}>Reconnect</button></div>
    <p className="tide-muted">{state}{paused ? " · display paused; bounded buffer continues" : ""} · {lines.length} retained lines</p>
    {error && <p role="status">{error}</p>}
    <pre ref={viewport} className="tide-log-viewport" tabIndex={0} aria-label={`Logs from ${dispatch.podName}/${dispatch.container}`} onScroll={e => { const el = e.currentTarget; if (el.scrollHeight - el.scrollTop - el.clientHeight > 24) setFollow(false); }}>{shown.filter(line => line.toLowerCase().includes(search.toLowerCase())).join("\n") || "No matching output"}</pre>
    <small className="tide-muted">Session buffer: up to 1,000 lines / 524,288 characters. Long lines are marked truncated. Reconnect starts a new tail.</small>
  </div>;
}

export default function LogConsole({ selection, onSelect }: { selection: WorkbenchSelection; onSelect: (selection: WorkbenchSelection) => void }) {
  const dispatch = selection.dispatch;
  const [container, setContainer] = useState("");
  if (!dispatch?.podName || !dispatch.podUid) return <p>Select an exact Pod in Agents to bind this log pane.</p>;
  const identity = JSON.stringify([dispatch.owner.project.namespace, dispatch.owner.project.uid, dispatch.jobUid, dispatch.podUid, dispatch.container]);
  return <>
    <p className="tide-muted tide-wrap">{dispatch.owner.project.namespace}/{dispatch.jobName}<br />{dispatch.podName}/{dispatch.container ?? "container not selected"} · {dispatch.podUid}</p>
    <form className="tide-log-tools" onSubmit={e => { e.preventDefault(); if (container.trim()) onSelect({ ...selection, dispatch: { ...dispatch, container: container.trim() } }); }}><label>Container <input aria-label="Log container" placeholder={dispatch.container ?? "Choose container"} value={container} onChange={e => setContainer(e.target.value)} /></label><button type="submit">Bind</button></form>
    {dispatch.container ? <BoundLog key={identity} dispatch={dispatch} /> : <p>Enter a container name to open its exact source.</p>}
  </>;
}
