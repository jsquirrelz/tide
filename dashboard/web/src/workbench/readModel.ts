import type { ProjectDetail, RunCause, RunState } from "../lib/api";
import { resourceID, type ResourceKey, type ResourceKind } from "./identity";

export type WorkbenchScope = {
  key: ResourceKey;
  parentID?: string;
  title: string;
  /** The raw readiness reason; `run` is what it means for the person watching. */
  state: string;
  run?: RunState;
  cause?: RunCause;
  nativeKind: ResourceKind;
  source: ProjectDetail | NativeScope;
};
export type WorkbenchReadModel = {
  disclosure: string;
  root: WorkbenchScope;
  scopes: WorkbenchScope[];
  identityGaps: string[];
};

/** The workbench reads only Stage Projects; a legacy-topology Project is refused. */
export function adaptProject(detail: ProjectDetail): WorkbenchReadModel {
  if (detail.topologyMode !== "stages") throw new Error("Legacy topology is unsupported: the workbench reads only Projects with spec.topologyMode: stages");
  if (!detail.uid) throw new Error("Project UID unavailable; refresh from a compatible dashboard server");
  const project = { name: detail.name, namespace: detail.namespace, uid: detail.uid };
  const root: WorkbenchScope = { key: { project, kind: "Project", name: detail.name, uid: detail.uid }, title: detail.name, state: detail.phase, nativeKind: "Project", source: detail };
  return { disclosure: "Stage project: Project → Stage → optional nested Stages → Tasks", root, scopes: [root], identityGaps: [] };
}

export type NativeScope = {
  kind: ResourceKind; name: string; uid: string; parentUid?: string;
  title?: string;
  planningPrerequisites?: StagePrerequisite[];
  executionDependencies?: StagePrerequisite[];
  state: string; runState?: RunState; cause?: RunCause; activity?: string; rung?: string;
  conditions: { type: string; status: string; reason: string; message: string; lastTransitionTime: string }[];
};
export type StagePrerequisite = {
  target: { kind: ResourceKind; name: string; uid: string };
  revision: number;
  evidence: "plan" | "accepted";
};
export type ScopeInventory = { projectUid: string; namespace: string; scopes: NativeScope[] };

/** The server's UID membership is authoritative. */
export function mergeScopeInventory(model: WorkbenchReadModel, inventory: ScopeInventory): WorkbenchReadModel {
  const project = model.root.key.project;
  if (inventory.projectUid !== project.uid || inventory.namespace !== project.namespace) throw new Error("Scope inventory belongs to a different run");
  const root = inventory.scopes.find(s => s.kind === "Project" && s.uid === project.uid && s.name === project.name);
  if (!root) throw new Error("Scope inventory has no matching Project root");
  const observedRoot = { ...model.root, state: root.state, run: root.runState, cause: root.cause };
  const byUID = new Map([[project.uid, observedRoot]]);
  const pending = inventory.scopes.filter(s => s !== root);
  while (pending.length) {
    let added = false;
    for (let i = pending.length - 1; i >= 0; i--) {
      const native = pending[i], parent = native.parentUid ? byUID.get(native.parentUid) : undefined;
      if (!parent || !native.uid || byUID.has(native.uid)) continue;
      byUID.set(native.uid, { key: { project, kind: native.kind, name: native.name, uid: native.uid }, parentID: resourceID(parent.key), title: native.title || native.name, state: native.state, run: native.runState, cause: native.cause, nativeKind: native.kind, source: native });
      pending.splice(i, 1); added = true;
    }
    if (!added) break;
  }
  return { ...model, root: observedRoot, scopes: [...byUID.values()], identityGaps: pending.map(s => `${s.kind}/${s.name}`) };
}
