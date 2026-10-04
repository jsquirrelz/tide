import type { ChildRef, ProjectDetail } from "../lib/api";
import { resourceID, type ResourceKey, type ResourceKind } from "./identity";

export type WorkbenchScope = {
  key: ResourceKey;
  parentID?: string;
  title: string;
  state: string;
  /** Legacy kinds retain their policies and native evidence paths. */
  nativeKind: ResourceKind;
  source: ProjectDetail | ChildRef | NativeScope;
};
export type WorkbenchReadModel = {
  mode: "legacy" | "stages";
  disclosure: string;
  root: WorkbenchScope;
  scopes: WorkbenchScope[];
  identityGaps: string[];
};
export type LegacyReadModel = WorkbenchReadModel & { mode: "legacy" };

/** New native Projects never borrow the mandatory legacy hierarchy. */
export function adaptProject(detail: ProjectDetail): WorkbenchReadModel {
  if (detail.topologyMode !== "stages") return adaptLegacyProject(detail);
  if (!detail.uid) throw new Error("Project UID unavailable; refresh from a compatible dashboard server");
  const project = { name: detail.name, namespace: detail.namespace, uid: detail.uid };
  const root: WorkbenchScope = { key: { project, kind: "Project", name: detail.name, uid: detail.uid }, title: detail.name, state: detail.phase, nativeKind: "Project", source: detail };
  return { mode: "stages", disclosure: "Stage project: Project → Stage → optional nested Stages → Tasks", root, scopes: [root], identityGaps: [] };
}

/** No fixed-depth object is rewritten or promoted to a native Stage. */
export function adaptLegacyProject(detail: ProjectDetail): LegacyReadModel {
  if (!detail.uid) throw new Error("Project UID unavailable; refresh from a compatible dashboard server");
  const project = { name: detail.name, namespace: detail.namespace, uid: detail.uid };
  const root: WorkbenchScope = { key: { project, kind: "Project", name: detail.name, uid: detail.uid }, title: detail.name, state: detail.phase, nativeKind: "Project", source: detail };
  const scopes = [root];
  const identityGaps: string[] = [];
  let parents = new Map([[detail.uid, root]]);
  for (const [kind, children] of [["Milestone", detail.milestones], ["Phase", detail.phases], ["Plan", detail.plans]] as const) {
    const next = new Map<string, WorkbenchScope>();
    for (const child of children) {
      const parent = child.parentUid ? parents.get(child.parentUid) : undefined;
      if (!child.uid || child.namespace !== project.namespace || !parent || parent.key.name !== child.parent || next.has(child.uid)) {
        identityGaps.push(`${kind}/${child.name}`);
        continue;
      }
      const scope: WorkbenchScope = { key: { project, kind, name: child.name, uid: child.uid }, parentID: resourceID(parent.key), title: child.name, state: child.phase, nativeKind: kind, source: child };
      next.set(child.uid, scope);
      scopes.push(scope);
    }
    parents = next;
  }
  return { mode: "legacy", disclosure: "Legacy project: execution retains Milestone → Phase → Plan hierarchy", root, scopes, identityGaps };
}

export type NativeScope = {
  kind: ResourceKind; name: string; uid: string; parentUid?: string;
  title?: string;
  planningPrerequisites?: StagePrerequisite[];
  executionDependencies?: StagePrerequisite[];
  state: string; activity?: string; rung?: string;
  conditions: { type: string; status: string; reason: string; message: string; lastTransitionTime: string }[];
  dependsOn: string[];
};
export type StagePrerequisite = {
  target: { kind: ResourceKind; name: string; uid: string };
  revision: number;
  evidence: "plan" | "accepted";
};
export type ScopeInventory = { projectUid: string; namespace: string; scopes: NativeScope[] };

/** The server's UID membership is authoritative; legacy projections add budget detail only. */
export function mergeScopeInventory(model: WorkbenchReadModel, inventory: ScopeInventory): WorkbenchReadModel {
  const project = model.root.key.project;
  if (inventory.projectUid !== project.uid || inventory.namespace !== project.namespace) throw new Error("Scope inventory belongs to a different run");
  const root = inventory.scopes.find(s => s.kind === "Project" && s.uid === project.uid && s.name === project.name);
  if (!root) throw new Error("Scope inventory has no matching Project root");
  const observedRoot = { ...model.root, state: root.state };
  const byUID = new Map([[project.uid, observedRoot]]);
  const original = new Map(model.scopes.map(s => [s.key.uid, s]));
  const pending = inventory.scopes.filter(s => s !== root);
  while (pending.length) {
    let added = false;
    for (let i = pending.length - 1; i >= 0; i--) {
      const native = pending[i], parent = native.parentUid ? byUID.get(native.parentUid) : undefined;
      if (!parent || !native.uid || byUID.has(native.uid)) continue;
      const old = original.get(native.uid);
      byUID.set(native.uid, { key: { project, kind: native.kind, name: native.name, uid: native.uid }, parentID: resourceID(parent.key), title: native.title || native.name, state: native.state, nativeKind: native.kind, source: { ...(old?.source ?? {}), ...native } });
      pending.splice(i, 1); added = true;
    }
    if (!added) break;
  }
  return { ...model, root: observedRoot, scopes: [...byUID.values()], identityGaps: pending.map(s => `${s.kind}/${s.name}`) };
}
