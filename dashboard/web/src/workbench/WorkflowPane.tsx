import { useState } from "react";
import ScopeGraph from "./ScopeGraph";
import ExecutionWorkflow from "./ExecutionWorkflow";
import { resourceID, type WorkbenchSelection } from "./identity";
import type { WorkbenchScope } from "./legacy";

type Declaration = { dependent: WorkbenchScope; name: string; type: "planning" | "execution"; targets: WorkbenchScope[]; revision?: number; evidence?: "plan" | "accepted" };

export function declaredDependencies(scopes: WorkbenchScope[]) {
  const byName = new Map<string, WorkbenchScope[]>();
  for (const scope of scopes) byName.set(scope.key.name, [...(byName.get(scope.key.name) ?? []), scope]);
  return scopes.flatMap<Declaration>(scope => {
    const source = scope.source;
    if (scope.nativeKind === "Stage" || ("executionDependencies" in source && source.executionDependencies)) {
      const declarations: Declaration[] = [];
      for (const [type, prerequisites] of [["planning", "planningPrerequisites" in source ? source.planningPrerequisites : []], ["execution", "executionDependencies" in source ? source.executionDependencies : []]] as const) {
        for (const prerequisite of prerequisites ?? []) declarations.push({ dependent: scope, name: prerequisite.target.name, type, revision: prerequisite.revision, evidence: prerequisite.evidence,
          targets: scopes.filter(target => target.key.uid === prerequisite.target.uid && target.key.name === prerequisite.target.name && target.nativeKind === prerequisite.target.kind),
        });
      }
      return declarations;
    }
    return "dependsOn" in source ? source.dependsOn.map(name => ({
    dependent: scope, name,
    type: scope.nativeKind === "Milestone" ? "planning" as const : "execution" as const,
    targets: (byName.get(name) ?? []).filter(s => s.nativeKind !== "Project"),
    })) : [];
  });
}

export default function WorkflowPane({ scopes, onSelect, selectedUid }: { scopes: WorkbenchScope[]; selectedUid?: string; onSelect: (selection: WorkbenchSelection) => void }) {
  const [view, setView] = useState<"containment" | "planning" | "execution">("containment");
  const dependencies = declaredDependencies(scopes).filter(d => d.type === view);
  const byID = new Map(scopes.map(s => [resourceID(s.key), s]));
  const containment = scopes.flatMap(s => { const parent = s.parentID ? byID.get(s.parentID) : undefined; return parent ? [{ from: parent.key.uid, to: s.key.uid }] : []; });
  const planningLinks = dependencies.filter(d => d.targets.length === 1).map(d => ({ from: d.targets[0].key.uid, to: d.dependent.key.uid }));
  const planningUIDs = new Set(planningLinks.flatMap(e => [e.from, e.to]));
  const planningScopes = scopes.filter(s => s.nativeKind === "Milestone" || s.nativeKind === "Stage" || planningUIDs.has(s.key.uid));
  const graphKey = scopes[0] ? JSON.stringify(scopes[0].key.project) : "empty";
  const choose = (scope: WorkbenchScope, showState = true) => <button onClick={() => onSelect({ resource: scope.key })}>{scope.title}<small>{scope.nativeKind}{showState && ` · ${scope.state || "Unknown"}`}</small></button>;
  return <>
    <div role="group" aria-label="Workflow relationship"><button aria-pressed={view === "containment"} onClick={() => setView("containment")}>Containment</button><button aria-pressed={view === "planning"} onClick={() => setView("planning")}>Planning</button><button aria-pressed={view === "execution"} onClick={() => setView("execution")}>Execution</button></div>
    {view === "containment" ? <><p className="tide-muted">Native ownership · does not imply dispatch order</p><ScopeGraph key={graphKey + "containment"} relationship="Containment" scopes={scopes} links={containment} selectedUid={selectedUid} onSelect={onSelect} /><ol className="tide-workflow-list" aria-label="Containment relationships">{scopes.filter(s => s.parentID).map(s => <li key={resourceID(s.key)}><span>{scopes.find(parent => resourceID(parent.key) === s.parentID)?.title} → </span>{choose(s)}</li>)}</ol></> : <>
      {view === "planning" && <ScopeGraph key={graphKey + "planning"} relationship="Planning" scopes={planningScopes} links={planningLinks} selectedUid={selectedUid} onSelect={onSelect} />}
      {view === "planning" && dependencies.some(d => d.targets.length !== 1) && <p role="status">Unresolved or ambiguous prerequisites are listed below and omitted from the diagram.</p>}
      {view === "execution" && scopes[0] && <ExecutionWorkflow selectedUid={selectedUid} project={scopes[0].key.project} onSelect={onSelect} />}
      <p className="tide-muted">{view === "planning" ? "Declared planning prerequisites" : "Declared execution prerequisites; scope references apply to their Tasks"}</p>
      {!dependencies.length && <p>No declared {view} dependencies in this snapshot.</p>}
      <ol className="tide-workflow-list" aria-label={`${view} dependencies`}>{dependencies.map((d, i) => <li key={`${resourceID(d.dependent.key)}:${i}`}>{choose(d.dependent, false)}<span> requires </span>{d.targets.length ? d.targets.map(target => <span key={resourceID(target.key)}>{choose(target, false)}</span>) : <span role="status">Unresolved: {d.name}</span>}{d.revision !== undefined && <small>Revision {d.revision} · {d.evidence} evidence required</small>}{d.targets.length > 1 && <small>Ambiguous name across {d.targets.length} scopes. Inspect each matching scope.</small>}</li>)}</ol>
    </>}
  </>;
}
