/** Domain identity is independent of display names and dock geometry. */
export type ResourceKind = "Project" | "Stage" | "Milestone" | "Phase" | "Plan" | "Task";
export type ProjectScope = { namespace: string; name: string; uid: string };
export type ResourceKey = {
  project: ProjectScope;
  kind: ResourceKind;
  name: string;
  uid: string;
};
export type DispatchKey = {
  owner: ResourceKey;
  jobName: string;
  jobUid: string;
  podName?: string;
  podUid?: string;
  container?: string;
  attempt?: number;
  verificationIteration?: number;
};
export type WorkbenchSelection = { resource: ResourceKey; dispatch?: DispatchKey };

export function sameProject(a: ProjectScope, b: ProjectScope): boolean {
  return a.namespace === b.namespace && a.uid === b.uid;
}

export function resourceID(key: ResourceKey): string {
  return JSON.stringify([key.project.namespace, key.project.uid, key.kind, key.uid]);
}

export function projectSelection(project: ProjectScope): WorkbenchSelection {
  return { resource: { project, kind: "Project", name: project.name, uid: project.uid } };
}

/** A dispatch selection cannot silently borrow another resource's logs. */
export function selectDispatch(dispatch: DispatchKey): WorkbenchSelection {
  if (!dispatch.jobUid || Boolean(dispatch.podName) !== Boolean(dispatch.podUid)) {
    throw new Error("Dispatch source lacks immutable identity");
  }
  return { resource: dispatch.owner, dispatch };
}

const kinds: ResourceKind[] = ["Project", "Stage", "Milestone", "Phase", "Plan", "Task"];

/** URL scope survives Back/Forward; layouts and stream buffers stay local. */
export function selectionURL(selection: WorkbenchSelection, base: string): URL {
  const url = new URL(base);
  const { resource: r, dispatch: d } = selection;
  for (const key of ["project", "namespace", "projectUid", "kind", "resource", "uid", "job", "jobUid", "pod", "podUid", "container"]) url.searchParams.delete(key);
  const fields = { project: r.project.name, namespace: r.project.namespace, projectUid: r.project.uid, kind: r.kind, resource: r.name, uid: r.uid,
    job: d?.jobName, jobUid: d?.jobUid, pod: d?.podName, podUid: d?.podUid, container: d?.container };
  for (const [key, value] of Object.entries(fields)) if (value) url.searchParams.set(key, value);
  url.pathname = "/workbench";
  url.hash = "";
  return url;
}

/** Unqualified legacy links must be resolved against inventory, never guessed. */
export function selectionFromURL(url: URL): WorkbenchSelection | null {
  const get = (key: string) => url.searchParams.get(key) ?? "";
  const project = { name: get("project"), namespace: get("namespace"), uid: get("projectUid") };
  const kind = get("kind") as ResourceKind;
  const resource = { project, kind, name: get("resource"), uid: get("uid") };
  if (!project.name || !project.namespace || !project.uid || !kinds.includes(kind) || !resource.name || !resource.uid) return null;
  if (kind === "Project" && resource.uid !== project.uid) return null;
  if (!get("job") && !get("jobUid") && !get("pod") && !get("podUid")) return { resource };
  if (!get("job") || !get("jobUid") || Boolean(get("pod")) !== Boolean(get("podUid"))) return null;
  return selectDispatch({ owner: resource, jobName: get("job"), jobUid: get("jobUid"), podName: get("pod") || undefined, podUid: get("podUid") || undefined, ...(get("container") ? { container: get("container") } : {}) });
}
