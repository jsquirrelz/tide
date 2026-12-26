import type { ProjectSummary, RunCause, RunState } from "../lib/api";
import type { ProjectScope, WorkbenchSelection } from "./identity";

/** Each state has its own mark, so colour is never the only difference. */
const presentation: Record<RunState, { label: string; mark: string }> = {
  Failed: { label: "Failed", mark: "✕" },
  NeedsYou: { label: "Needs you", mark: "!" },
  Running: { label: "Running", mark: "●" },
  Waiting: { label: "Waiting", mark: "○" },
  Accepted: { label: "Accepted", mark: "✓" },
  Superseded: { label: "Replaced", mark: "–" },
};

/** The state in plain words, or whatever the server reported when it derived none. */
export function runLabel(run: RunState | undefined, state: string): string {
  return run ? presentation[run]?.label ?? run : state || "Unknown";
}

export default function RunStateLabel({ run, state }: { run?: RunState; state: string }) {
  return <span className="tide-run" data-run={run} title={state || undefined}>{run && <span className="tide-run__mark" aria-hidden="true">{presentation[run]?.mark ?? "○"} </span>}{runLabel(run, state)}</span>;
}

export function runAge(time: string | undefined, now = Date.now()): string {
  const minutes = Math.floor((now - Date.parse(time ?? "")) / 60_000);
  if (!Number.isFinite(minutes)) return "";
  if (minutes < 1) return "just now";
  if (minutes < 60) return `${minutes}m ago`;
  return minutes < 48 * 60 ? `${Math.floor(minutes / 60)}h ago` : `${Math.floor(minutes / 1440)}d ago`;
}

/** Groups keep the server's order: stopped runs first, each by latest activity. */
export function runGroups(projects: ProjectSummary[]): { label: string; projects: ProjectSummary[] }[] {
  const groups = new Map<string, ProjectSummary[]>();
  for (const project of projects) {
    const label = runLabel(project.runState, "State unavailable");
    groups.set(label, [...(groups.get(label) ?? []), project]);
  }
  return [...groups].map(([label, members]) => ({ label, projects: members }));
}

/** What stopped, what its controller said to do about it, and the way there. */
export function RunCauseNote({ run, cause, project, onSelect }: { run?: RunState; cause: RunCause; project: ProjectScope; onSelect: (selection: WorkbenchSelection) => void }) {
  return <div className="tide-cause" data-run={run} role="status" aria-label="Why this run stopped">
    <RunStateLabel run={run} state={cause.reason} />
    <span className="tide-wrap"><strong>{cause.title || cause.name}</strong><span>{cause.message || cause.reason}</span></span>
    <button onClick={() => onSelect({ resource: { project, kind: cause.kind, name: cause.name, uid: cause.uid } })}>Show {cause.kind}</button>
  </div>;
}
