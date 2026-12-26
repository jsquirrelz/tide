/**
 * Typed REST client for the dashboard backend (cmd/dashboard, plan 04-10).
 *
 * All endpoints are GET-only (DASH-05 zero-mutation contract). Both helpers
 * throw on non-2xx HTTP status — callers should surface the error via
 * <ErrorBoundary> or the toast emitter; the full-screen ERR1/ERR2 takeover
 * surfaces land in plan 04-16.
 *
 * Wire shape matches cmd/dashboard/api/projects.go (D-D2): plain JSON, no
 * envelope. The TypeScript types here mirror the Go struct fields verbatim
 * so any backend rename surfaces as a compile-time error in this file.
 */
import type { ProjectBlockingCondition } from "../components/ConditionBadge";

export type BudgetSummary = {
  capCents: number;
  currentSpend: number;
  withinBudget: boolean;
};

/**
 * Mirrors cmd/dashboard/api/config.go::configResponse (plan 38-05 +
 * plan 46-03's additive `phoenixBaseURL`). Both fields optional here:
 * `telemetryEnabled` for legacy-payload safety (TelemetryView.tsx's
 * existing inline-typed fetch predates this shared type and is untouched),
 * `phoenixBaseURL` absent/"" when PHOENIX_BASE_URL is unset — the
 * telemetry pane's one-shot fetch degrades to "" on any failure, which
 * PhoenixTraceLink treats as hidden.
 */
export type DashboardConfig = {
  telemetryEnabled?: boolean;
  phoenixBaseURL?: string;
};

/** Mirrors cmd/dashboard/api/run_state.go::runState. */
export type RunState = "Failed" | "NeedsYou" | "Running" | "Waiting" | "Accepted" | "Superseded";

/** The scope that stopped a run and what its controller reported about it. */
export type RunCause = {
  kind: "Project" | "Stage" | "Task";
  name: string;
  uid: string;
  title?: string;
  reason: string;
  message: string;
};

/**
 * Mirrors cmd/dashboard/api/projects.go::projectSummary.
 *
 * Plan 14-07: `blockingConditions` mirrors the new `blockingConditions` field
 * added to projectSummary in plan 14-06. The backend always serializes `[]`
 * (never null) per the UI-SPEC empty-array contract; the field is typed
 * optional here so the frontend degrades gracefully when receiving a payload
 * that omits it.
 *
 * `topologyMode` is "legacy" for a Project without spec.topologyMode: stages;
 * the server refuses every read of such a Project, so the workbench labels it
 * unsupported instead of opening it.
 */
export type ProjectSummary = {
  topologyMode?: "legacy" | "stages";
  /** Native Kubernetes identity; absent only in older server payloads. */
  uid?: string;
  name: string;
  namespace: string;
  phase: string;
  budget: BudgetSummary;
  /** True blocking conditions on the Project CR (BudgetBlocked, BillingHalt).
   *  Backend always sends [] not null; optional here for legacy-payload safety. */
  blockingConditions?: ProjectBlockingCondition[];
  /** List entries only; absent when the server could not read the run's scopes. */
  runState?: RunState;
  cause?: RunCause;
  lastActivityAt?: string;
};

/**
 * Mirrors cmd/dashboard/api/projects.go::projectDetail.
 *
 * Plan 46-03/46-05: `traceId`/`traceSpanId` mirror the additive trace-
 * identity fields projectDetail gained — `traceId` is the deterministic
 * run TraceID (derived from the Project's own UID), `traceSpanId` is the
 * Project-level span. Both optional/absent when telemetry is off or the
 * span hasn't emitted yet.
 */
export type ProjectDetail = ProjectSummary & {
  traceId?: string;
  traceSpanId?: string;
};

type APIErrorBody = { error?: string };

async function readError(res: Response): Promise<string> {
  try {
    const body = (await res.json()) as APIErrorBody;
    if (body.error) return body.error;
  } catch {
    // body wasn't JSON; fall through to status-text only.
  }
  return `HTTP ${res.status}`;
}

function withNamespace(url: string, namespace?: string): string {
  if (!namespace) return url;
  const sep = url.includes("?") ? "&" : "?";
  return `${url}${sep}namespace=${encodeURIComponent(namespace)}`;
}

/**
 * GET /api/v1/projects[?namespace=foo]
 *
 * Returns an empty array (not null / 404) when no projects exist —
 * matches the backend's UI-SPEC §13 E1 empty-state contract.
 */
export async function fetchProjects(
  namespace?: string,
): Promise<ProjectSummary[]> {
  const url = withNamespace("/api/v1/projects", namespace);
  const res = await fetch(url);
  if (!res.ok) {
    throw new Error(`fetchProjects failed: ${await readError(res)}`);
  }
  return (await res.json()) as ProjectSummary[];
}

/**
 * GET /api/v1/projects/{name}[?namespace=foo]
 *
 * Returns a Stage Project's detail. Throws on 404 / 422 (legacy topology) /
 * 500.
 */
export async function fetchProject(
  name: string,
  namespace?: string,
): Promise<ProjectDetail> {
  const url = withNamespace(
    `/api/v1/projects/${encodeURIComponent(name)}`,
    namespace,
  );
  const res = await fetch(url);
  if (!res.ok) {
    throw new Error(`fetchProject(${name}) failed: ${await readError(res)}`);
  }
  return (await res.json()) as ProjectDetail;
}

/**
 * The artifact-fetch state discriminator (R-04). The backend NEVER returns
 * an empty `files` list to mean "nothing here" — it returns one of these
 * explicit states so the UI can render honest, differentiated copy:
 *
 *   available — pinned artifact references resolved in the retained workspace
 *   absent    — this scope has no retained artifact references yet
 *   error     — the retained workspace or an acceptance record could not be read
 *
 * The UI derives a fifth *display* state, `materializing` = (state absent AND
 * node gate-parked), locally — it is not a wire value (see ArtifactViewer).
 */
export type ArtifactState = "available" | "absent" | "error";

/** Mirrors cmd/dashboard/api/artifacts.go::artifactFile (plan 37-07). */
export type ArtifactFile = {
  name: string;
  path: string;
  content: string;
  sizeBytes: number;
  reference?: { commit: string; path: string; sha256: string; sourceUID: string; executionID?: string };
  evidence?: string;
  encoding?: "base64";
};

/**
 * Mirrors cmd/dashboard/api/artifacts.go::nodeArtifacts (plan 37-07).
 *
 * `files` is always serialized as `[]` (never null) per the repo empty-array
 * convention; consumers still default with `?? []` for legacy-payload safety.
 * `branch`/`commitSHA` are present only when `state === "available"`; `error`
 * carries the operator-facing message only when `state === "error"`.
 */
export type NodeArtifacts = {
  projectUid?: string; scopeUid?: string; namespace?: string;
  source?: "retained-workspace";
  scopeState?: string;
  state: ArtifactState;
  branch?: string;
  commitSHA?: string;
  files: ArtifactFile[];
  error?: string;
};

/**
 * GET /api/v1/nodes/{kind}/{name}/artifacts?project={project}[&namespace=foo]
 * (plan 37-07 registers this exact route).
 *
 * Returns the pinned artifacts THIS Stage scope recorded, wrapped in the R-04
 * state discriminator. Throws on non-2xx HTTP; a reachable backend
 * that cannot read the retained workspace returns `state: "error"` with a 2xx, so most
 * failure surfaces arrive as data, not exceptions.
 */
export async function fetchNodeArtifacts(
  kind: string,
  name: string,
  project: string,
  namespace?: string,
  options?: { projectUid?: string; scopeUid?: string; signal?: AbortSignal },
): Promise<NodeArtifacts> {
  const base = `/api/v1/nodes/${encodeURIComponent(kind)}/${encodeURIComponent(
    name,
  )}/artifacts?project=${encodeURIComponent(project)}`;
  let url = withNamespace(base, namespace);
  if (options?.projectUid) url += `&projectUid=${encodeURIComponent(options.projectUid)}&scopeUid=${encodeURIComponent(options.scopeUid ?? "")}`;
  const res = await fetch(url, { signal: options?.signal });
  if (!res.ok) {
    throw new Error(
      `fetchNodeArtifacts(${kind}/${name}) failed: ${await readError(res)}`,
    );
  }
  const result = await res.json() as NodeArtifacts;
  if (options?.projectUid && (result.projectUid !== options.projectUid || result.scopeUid !== options.scopeUid || result.namespace !== namespace)) throw new Error("Artifacts belong to another scope");
  return result;
}

/**
 * Mirrors cmd/dashboard/api/settings.go::projectSettings (plan 37-07).
 *
 * The backend redacts secrets: only secret NAMES cross the wire, never
 * values. Nested objects mirror the corresponding Go structs field-for-field
 * so any backend rename surfaces as a compile-time error here.
 */
export type ProjectSettings = {
  projectUid?: string;
  namespace?: string;
  outcomePrompt: string;
  repo: {
    repoURL: string;
    baseRef: string;
    branchName: string;
  };
  models: {
    stage: string;
    task: string;
  };
  budget: {
    absoluteCapCents: number;
    rollingWindowCapCents: number;
    costSpentCents: number;
  };
  /** Secret ref NAMES only — values are redacted server-side (never sent). */
  secrets: { purpose: string; name: string }[];
  rawSpecYAML: string;
};

/**
 * GET /api/v1/projects/{name}/settings[?namespace=foo] (plan 37-07).
 *
 * Returns the redacted Project spec the settings panel renders (DASH-03).
 * Throws on 404 / 500.
 */
export async function fetchProjectSettings(
  name: string,
  namespace?: string,
  options?: { projectUid?: string; signal?: AbortSignal },
): Promise<ProjectSettings> {
  const query = new URLSearchParams();
  if (namespace) query.set("namespace", namespace);
  if (options?.projectUid) query.set("projectUid", options.projectUid);
  const res = await fetch(`/api/v1/projects/${encodeURIComponent(name)}/settings?${query}`, { signal: options?.signal });
  if (!res.ok) throw new Error(`fetchProjectSettings(${name}) failed: ${await readError(res)}`);
  const result = await res.json() as ProjectSettings;
  if (options?.projectUid && (result.projectUid !== options.projectUid || result.namespace !== namespace)) throw new Error("Settings belong to another Project run");
  return result;
}
