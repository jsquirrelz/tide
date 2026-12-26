import { useEffect, useState, useRef, type ReactNode } from "react";
import { useProjects } from "../lib/projects";
import { projectSelection, resourceID, sameProject, resolveWorkbenchURL, selectionURL, type WorkbenchSelection } from "./identity";
import { useProjectSnapshot, type ProjectSnapshot } from "./useProjectSnapshot";
import DockLayout from "./DockLayout";
import AgentRoster from "./AgentRoster";
import LogConsole from "./LogConsole";
import WorkflowPane from "./WorkflowPane";
import ActivityPane from "./ActivityPane";
import BudgetPane from "./BudgetPane";
import ArtifactViewer from "../components/ArtifactViewer";
import ScopeExplorer from "./ScopeExplorer";
import ScopeInspector from "./ScopeInspector";
import TelemetryPane from "./TelemetryPane";
import ProjectSettingsPanel from "../components/ProjectSettingsPanel";
import type { Pane } from "./layout";
import RunStateLabel, { RunCauseNote, runAge, runGroups, runLabel } from "./RunState";
import type { ProjectSummary } from "../lib/api";
import "./workbench.css";

/** What is happening now, or happened last, is the run to open first. */
function latestRun(projects: ProjectSummary[]): ProjectSummary | undefined {
  const active = (p: ProjectSummary) => Date.parse(p.lastActivityAt ?? "") || 0;
  return projects.filter(p => p.uid && p.topologyMode === "stages")
    .reduce<ProjectSummary | undefined>((latest, p) => latest && active(latest) >= active(p) ? latest : p, undefined);
}

export default function Workbench() {
  const { projects, error: listError, loading, refetch } = useProjects();
  const [urlHref, setURLHref] = useState(() => window.location.href);
  const resolution = resolveWorkbenchURL(new URL(urlHref), { projects, loading, error: listError });
  const selection = resolution.status === "resolved" ? resolution.selection : null;
  const linkError = resolution.status === "invalid" ? resolution.error : null;
  const [refresh, setRefresh] = useState(0);
  const [search, setSearch] = useState("");
  const [announceSelection, setAnnounceSelection] = useState(true);
  const scope = selection?.resource.project ?? null;
  const snapshot = useProjectSnapshot(scope, refresh);
  const model = snapshot?.data;
  const scopes = model?.scopes ?? [];
  const selectedScope = selection && scopes.find(s => resourceID(s.key) === resourceID(selection.resource));
  const selectionSummary = selection ? `${selection.resource.project.namespace}/${selection.resource.project.name} · ${selection.resource.kind}/${selectedScope?.title ?? selection.resource.name} · ${selectedScope ? runLabel(selectedScope.run, selectedScope.state) : model ? "Resource absent from this snapshot" : "Scope inventory unavailable"}${selection.dispatch?.podName ? ` · Pod ${selection.dispatch.podName}/${selection.dispatch.container ?? "container not selected"}` : ""}` : resolution.status === "pending" ? "Resolving Project link" : "No Project selected";
  const tasks = scopes.filter(s => s.nativeKind === "Task" && s.run !== "Superseded");
  const replacedTasks = scopes.filter(s => s.nativeKind === "Task").length - tasks.length;
  const taskStates = tasks.reduce<Record<string, number>>((counts, task) => { const state = runLabel(task.run, task.state).toLowerCase(); counts[state] = (counts[state] ?? 0) + 1; return counts; }, {});
  const taskTotals = [`${tasks.length} ${tasks.length === 1 ? "Task" : "Tasks"}`, ...Object.entries(taskStates).sort(([a], [b]) => a.localeCompare(b)).map(([state, count]) => `${count} ${state}`), ...(replacedTasks ? [`${replacedTasks} replaced`] : [])].join(" · ");
  const runCounts = (["Failed", "NeedsYou", "Running"] as const).map(run => ({ run, count: projects.filter(p => p.runState === run).length })).filter(({ count }) => count).map(({ run, count }) => `${count} ${runLabel(run, "").toLowerCase()}`).join(" · ");
  function select(next: WorkbenchSelection, replace = false) {
    const url = selectionURL(next, window.location.href);
    window.history[replace ? "replaceState" : "pushState"]({}, "", url);
    setURLHref(url.href);
  }
  useEffect(() => { const back = () => setURLHref(window.location.href); window.addEventListener("popstate", back); return () => window.removeEventListener("popstate", back); }, []);
  useEffect(() => {
    // An earlier inventory response must not rewrite a later history entry.
    if (window.location.href !== urlHref) return;
    if (resolution.status === "resolved" && resolution.normalize) {
      select(resolution.selection, true);
      return;
    }
    if (resolution.status !== "unscoped" || loading || listError) return;
    const first = latestRun(projects);
    if (first?.uid) select(projectSelection({ name: first.name, namespace: first.namespace, uid: first.uid }), true);
  }, [urlHref, projects, loading, listError, resolution]);


  function paneBody(pane: Pane, setPin: (pin?: WorkbenchSelection) => void) {
    const current = pane.pin ?? selection;
    if (!current) return <p>{resolution.status === "pending" ? "Loading Project inventory to resolve this link…" : "Select a Project run to inspect its work."}</p>;
    return <PaneSnapshot key={pane.id} current={current} pinned={!!pane.pin} shared={snapshot} refresh={refresh}>
      {ownSnapshot => paneContent(pane, current, ownSnapshot, setPin)}
    </PaneSnapshot>;
  }

  function paneContent(pane: Pane, current: WorkbenchSelection, ownSnapshot: ProjectSnapshot | null, setPin: (pin?: WorkbenchSelection) => void) {
    const scope = current.resource.project;
    const model = ownSnapshot?.data;
    const scopes = model?.scopes ?? [];
    if (!model) return <p>{ownSnapshot?.error ?? "Loading Project snapshot…"}</p>;
    if (pane.type === "agents") return <AgentRoster project={current.resource.project} selection={current} scopes={scopes} onSelect={select} />;
    if (pane.type === "logs") return <LogConsole selection={current} onSelect={next => pane.pin ? setPin(next) : select(next)} />;
    if (pane.type === "activity") return <ActivityPane selection={current} onSelect={select} />;
    if (pane.type === "settings") {
      const detail = model.root.source as import("../lib/api").ProjectDetail;
      return <><h3>Project settings · {scope.namespace}/{scope.name}</h3><ProjectSettingsPanel key={JSON.stringify([scope.namespace, scope.uid])} projectName={scope.name} projectUid={scope.uid} namespace={scope.namespace} statusPhase={detail.phase} budgetSpentCents={detail.budget.currentSpend} budgetCapCents={detail.budget.capCents} conditions={detail.blockingConditions ?? []} /></>;
    }
    const selected = scopes.find(s => resourceID(s.key) === resourceID(current.resource));
    if (!selected) return <p>The selected resource is absent from this snapshot. Its identity has not been reassigned.</p>;
    if (pane.type === "telemetry") return <TelemetryPane root={model.root} selected={selected} />;
    if (pane.type === "explorer") return <><p className="tide-muted">{model.disclosure}</p><ScopeExplorer key={JSON.stringify([scope.namespace, scope.uid])} scopes={scopes} selection={current} search={search} onSelect={select} />{model.identityGaps.length > 0 && <p role="status">Identity unavailable for {model.identityGaps.length} retained resources.</p>}</>;
    if (pane.type === "workflow") return <WorkflowPane selectedUid={current.resource.uid} scopes={scopes} onSelect={select} />;
    if (pane.type === "budget") return <BudgetPane selected={selected} onSelect={select} />;
    if (pane.type === "evidence" || pane.type === "deliverables") return <>
      <h3>{selected.title} · {pane.type === "evidence" ? "Evidence" : "Produced artifacts"}</h3>
      {selected.cause && <RunCauseNote run={selected.run} cause={selected.cause} project={scope} onSelect={select} />}
      <p className="tide-muted tide-wrap">{selected.nativeKind} {selected.key.name}{pane.type === "deliverables" && <> · <RunStateLabel run={selected.run} state={selected.state} /></>}</p>
      <p className="tide-muted">Stage records pin artifact commits, content hashes, scope UIDs and attempts. File presence does not establish revision approval, acceptance, export, sharing, or deployment.</p>
      {pane.type === "evidence" && <ScopeInspector selected={selected} />}
      <ArtifactViewer key={resourceID(selected.key)} kind={selected.nativeKind.toLowerCase()} name={selected.key.name} project={scope.name} projectUid={scope.uid} scopeUid={selected.key.uid} namespace={scope.namespace} gateParked={["AwaitingApproval", "WaitingApproval"].includes(selected.state)} />
      {pane.type === "deliverables" && <p className="tide-muted">Export, sharing and deployment require separate recorded evidence; no browser action executes them.</p>}
    </>;
    const pending: Record<string, string> = { agents: "Dispatch inventory is not connected yet. Task counts are not presented as an all-role agent roster.", logs: "Select an exact dispatch after the dispatch inventory is connected. No log source is currently bound.", activity: "Domain-event subscription is not connected yet. No events are synthesized from logs.", deliverables: "Revision-bound artifact and delivery evidence is not connected yet.", settings: "Read-only Project settings are not connected yet.", telemetry: "Optional telemetry integration is not connected to this pane yet." };
    return <p className="tide-muted">{pending[pane.type]}</p>;
  }

  return <main className="tide-workbench" aria-label="TIDE workbench">
    <a className="tide-skip" href="#pane-0">Skip to panes</a>
    <header className="tide-toolbar"><a href="/" className="tide-wordmark">TIDE</a><label>Project <select aria-label="Project and namespace" value={scope ? JSON.stringify([scope.namespace, scope.uid]) : ""} onChange={e => { const p = projects.find(p => JSON.stringify([p.namespace, p.uid]) === e.target.value); if (p?.uid) select(projectSelection({ name: p.name, namespace: p.namespace, uid: p.uid })); }}><option value="">Select a run</option>{runGroups(projects).map(group => <optgroup key={group.label} label={`${group.label} (${group.projects.length})`}>{group.projects.map(p => <option key={`${p.namespace}/${p.uid ?? p.name}`} value={JSON.stringify([p.namespace, p.uid])} disabled={!p.uid || p.topologyMode !== "stages"}>{[`${p.namespace}/${p.name}`, !p.uid ? "UID unavailable" : p.topologyMode !== "stages" ? "legacy topology unsupported" : runAge(p.lastActivityAt)].filter(Boolean).join(" · ")}</option>)}</optgroup>)}</select></label>{runCounts && <span aria-label="Runs by state">{runCounts}</span>}<input aria-label="Search scopes" placeholder="Search scopes…" value={search} onChange={e => setSearch(e.target.value)} /><button onClick={() => { refetch(); setRefresh(n => n + 1); }}>Refresh</button><span className="tide-freshness">{snapshot?.fetchedAt ? `Snapshot ${new Date(snapshot.fetchedAt).toLocaleTimeString()} · updates every 5s` : loading ? "Loading inventory" : "No snapshot"}</span></header>
    {resolution.status === "pending" && <p role="status" aria-label="Project link resolution">Loading Project inventory to resolve this link…</p>}
    {(linkError || listError || snapshot?.error) && <p role="alert" className="tide-error">{linkError ?? listError?.message ?? snapshot?.error}</p>}
    <div className="tide-run-summary"><strong>{scope ? `${scope.namespace}/${scope.name}` : "No Project selected"}</strong>{model ? <RunStateLabel run={model.root.run} state={model.root.state} /> : <span>Scope inventory unavailable</span>}<span aria-label="Task state totals">{model ? taskTotals : ""}</span><span>{snapshot?.state === "current" ? "Read-only snapshot" : snapshot?.state ?? "Read-only"}</span></div>
    {model?.root.cause && scope && <RunCauseNote run={model.root.run} cause={model.root.cause} project={scope} onSelect={select} />}
    <div className="tide-run-summary"><label><input type="checkbox" checked={announceSelection} onChange={event => setAnnounceSelection(event.target.checked)} />Announce scope selection</label><span className="tide-wrap" role="status" aria-label="Scope selection" aria-live={announceSelection ? "polite" : "off"} aria-atomic="true">{selectionSummary}{selection && <span className="sr-only"> · Project UID {selection.resource.project.uid} · Resource UID {selection.resource.uid}{selection.dispatch?.podUid && ` · Pod UID ${selection.dispatch.podUid}`}</span>}</span></div>
    <DockLayout render={paneBody} scopeLabel={(p, setPin) => <button className="tide-panel__scope" aria-label={`${p.pin ? "Unpin" : "Pin"} ${p.type} scope`} disabled={!selection} title={p.pin ? `Pinned: ${p.pin.resource.project.namespace}/${p.pin.resource.name}` : "Following shared selection"} onClick={() => setPin(p.pin ? undefined : selection ?? undefined)}>{p.pin ? `Pinned · ${p.pin.resource.project.namespace}/${p.pin.resource.project.name} · ${scopes.find(s => resourceID(s.key) === resourceID(p.pin!.resource))?.title ?? p.pin.resource.name}` : selectedScope?.title ?? selection?.resource.name ?? "No scope"}</button>} />
  </main>;
}

/** A pin owns its read lifecycle; shared Project switches cannot cancel it. */
export function PaneSnapshot({ current, pinned, shared, refresh, children }: {
  current: WorkbenchSelection; pinned: boolean; shared: ProjectSnapshot | null;
  refresh: number; children: (snapshot: ProjectSnapshot | null) => ReactNode;
}) {
  const own = useProjectSnapshot(pinned ? current.resource.project : null, refresh);
  const matchingShared = shared && sameProject(shared.scope, current.resource.project) ? shared : null;
  const initial = useRef<ProjectSnapshot | null>(null);
  if (pinned && matchingShared?.data) initial.current = matchingShared;
  const fallback = initial.current && sameProject(initial.current.scope, current.resource.project) ? initial.current : null;
  // Reuse the matching shared snapshot while the pin's first request is pending.
  // A pin's error must remain visible rather than falling back to stale shared data.
  const snapshot = pinned ? own?.state === "loading" && fallback ? fallback : own : matchingShared;
  return <>{children(snapshot)}</>;
}
