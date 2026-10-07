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

const scopeFields = ["kind", "resource", "uid"];
const dispatchFields = ["job", "jobUid", "pod", "podUid", "container"];
const identityFields = ["project", "namespace", "projectUid", ...scopeFields, ...dispatchFields];

export type WorkbenchURLResolution =
  | { status: "unscoped" }
  | { status: "pending" }
  | { status: "invalid"; error: string }
  | { status: "resolved"; selection: WorkbenchSelection; normalize: boolean };

type ProjectInventory = {
  projects: { name: string; namespace: string; uid?: string }[];
  loading: boolean;
  error: Error | null;
};

function malformedFields(url: URL): boolean {
  return identityFields.some(key => url.searchParams.has(key) &&
    (url.searchParams.getAll(key).length !== 1 || !url.searchParams.get(key)?.trim()));
}

/** Resolve old Project links once, using the current successful inventory. */
export function resolveWorkbenchURL(url: URL, inventory: ProjectInventory): WorkbenchURLResolution {
  const has = (key: string) => url.searchParams.has(key);
  const invalid = (error: string): WorkbenchURLResolution => ({ status: "invalid", error });
  if (!identityFields.some(has)) return { status: "unscoped" };
  if (malformedFields(url) || !has("project")) return invalid("Workbench link has incomplete or repeated Project identity");
  if ([...scopeFields, ...dispatchFields].some(has)) {
    const selection = selectionFromURL(url);
    return selection ? { status: "resolved", selection, normalize: false }
      : invalid("Workbench link has incomplete or invalid resource/dispatch identity");
  }
  if (inventory.loading) return { status: "pending" };
  if (inventory.error) return invalid(`Project inventory unavailable: ${inventory.error.message}`);
  if (!inventory.projects.length) return invalid("Project inventory is empty; this run cannot be resolved");
  const name = url.searchParams.get("project")!;
  const namespace = url.searchParams.get("namespace");
  const matches = inventory.projects.filter(p => p.name === name && (!namespace || p.namespace === namespace));
  if (!matches.length) return invalid(`Project run ${namespace ? `${namespace}/` : ""}${name} not found in inventory`);
  if (matches.length !== 1) return invalid("Project name is ambiguous in inventory; specify its namespace and exact run identity");
  const project = matches[0];
  if (!project.uid || !project.namespace) return invalid("Project UID unavailable in inventory; this run cannot be resolved");
  const uid = url.searchParams.get("projectUid");
  if (uid && uid !== project.uid) return invalid("Project UID does not match the run in inventory; its identity has not been reassigned");
  return { status: "resolved", selection: projectSelection({ name: project.name, namespace: project.namespace, uid: project.uid }), normalize: true };
}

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
  if (malformedFields(url)) return null;
  const get = (key: string) => url.searchParams.get(key) ?? "";
  const project = { name: get("project"), namespace: get("namespace"), uid: get("projectUid") };
  const kind = get("kind") as ResourceKind;
  const resource = { project, kind, name: get("resource"), uid: get("uid") };
  if (!project.name || !project.namespace || !project.uid || !kinds.includes(kind) || !resource.name || !resource.uid) return null;
  if (kind === "Project" && (resource.uid !== project.uid || resource.name !== project.name)) return null;
  if (!dispatchFields.some(key => url.searchParams.has(key))) return { resource };
  if (!get("job") || !get("jobUid") || Boolean(get("pod")) !== Boolean(get("podUid"))) return null;
  return selectDispatch({ owner: resource, jobName: get("job"), jobUid: get("jobUid"), podName: get("pod") || undefined, podUid: get("podUid") || undefined, ...(get("container") ? { container: get("container") } : {}) });
}
