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
 * `phoenixBaseURL` absent/"" when PHOENIX_BASE_URL is unset — App.tsx's
 * one-shot fetch degrades to "" on any failure, which PhoenixTraceLink
 * treats as hidden.
 */
export type DashboardConfig = {
  telemetryEnabled?: boolean;
  phoenixBaseURL?: string;
};

/**
 * Mirrors cmd/dashboard/api/projects.go::projectSummary.
 *
 * Plan 14-07: `blockingConditions` mirrors the new `blockingConditions` field
 * added to projectSummary in plan 14-06. The backend always serializes `[]`
 * (never null) per the UI-SPEC empty-array contract; the field is typed
 * optional here so the frontend degrades gracefully when receiving a legacy
 * payload that omits it (the `?? []` default in buildPlanningGraph handles it).
 */
export type ProjectSummary = {
	/** Omitted by older servers; those projects retain legacy semantics. */
	topologyMode?: "legacy" | "stages";
  /** Native Kubernetes identity; absent only in older server payloads. */
  uid?: string;
  name: string;
  namespace: string;
  phase: string;
  activeMilestoneCount: number;
  budget: BudgetSummary;
  /** True blocking conditions on the Project CR (BudgetBlocked, BillingHalt).
   *  Backend always sends [] not null; optional here for legacy-payload safety. */
  blockingConditions?: ProjectBlockingCondition[];
};

/**
 * Mirrors cmd/dashboard/api/projects.go::envelopeSummary (plan 62-11).
 * Cents internally; USD display goes through the `dollars()` convention
 * (ProjectSettingsPanel.tsx precedent) — never render raw cents.
 */
export type EnvelopeSummary = {
  allocatedCents: number;
  settledCents: number;
  reservedCents: number;
};

/**
 * Mirrors cmd/dashboard/api/projects.go::childRef.
 *
 * Plan 46-03/46-05: `traceSpanId` mirrors the additive `traceSpanId` field
 * childRef gained (the milestone/phase/plan's own `{Level}TraceSpanID`
 * status field) — optional/absent when the node's span hasn't been emitted
 * yet (PhoenixTraceLink renders nothing in that case).
 *
 * Plan 62-11 (OVR-01/02/03): `blockingConditions` mirrors the node-scoped
 * whitelist (RescopeHold, BudgetExhausted — Milestone/Phase/Plan) in the SAME
 * `{type, reason, message, age}` shape as the project-level array; absent
 * (never []) when nothing whitelisted matched. `envelope` carries the budget
 * envelope figures for Milestone/Phase only, present only when an envelope is
 * actually set (envelopes are sparse per OVR-03) — absent object, never a
 * zeroed `{0,0,0}`.
 */
export type ChildRef = {
  parentUid?: string;
  /** Native Kubernetes identity; absent only in older server payloads. */
  uid?: string;
  name: string;
  namespace: string;
  phase: string;
  parent: string;
  traceSpanId?: string;
  blockingConditions?: ProjectBlockingCondition[];
  envelope?: EnvelopeSummary;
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
  milestones: ChildRef[];
  phases: ChildRef[];
  plans: ChildRef[];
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
 * Returns the project + embedded planning-DAG children (Milestones, Phases,
 * Plans). Throws on 404 / 500.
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

/** Mirrors cmd/dashboard/api/plans.go::planTaskCard (plan 04-17). */
export type PlanTaskCard = {
  /** Native Kubernetes identity; absent only in older server payloads. */
  uid?: string;
  name: string;
  phase: string;
  waveIndex: number;
  attempt: number;
  dependsOn: string[];
};

/**
 * Mirrors cmd/dashboard/api/plans.go::planDetail (plan 04-17).
 *
 * Plan 53-07: `loopIteration`/`verifyMaxIterations`/`loopDecision` mirror
 * the additive plan-check loop summary fields (Phase 53 D-07 / OBS-04) —
 * emitted only once the plan-check loop has actually run; a loop without a
 * recorded verdict emits the first two without `loopDecision` (each field
 * is independently omitempty — WR-01). `verifyMaxIterations` is the
 * EFFECTIVE resolved bound (see TaskDetailJSON note). All absent renders
 * no "Plan check" line (53-08).
 */
export type PlanDetail = {
  /** Native Kubernetes identity; absent only in older server payloads. */
  uid?: string;
  name: string;
  namespace: string;
  phase: string;
  phaseRef: string;
  tasks: PlanTaskCard[];
  activeDispatchWave: number | null;
  loopIteration?: number;
  verifyMaxIterations?: number;
  loopDecision?: string;
};

/** Mirrors cmd/dashboard/api/tasks.go::taskCondition (plan 04-17). */
export type TaskCondition = {
  type: string;
  reason: string;
  age: string;
};

/**
 * Mirrors cmd/dashboard/api/tasks.go::taskLoopEvaluation (plan 53-07).
 * The bounded current-iteration verdict summary — never an iteration-history
 * array (LOOP-03).
 */
export type TaskLoopEvaluation = {
  decision: string;
  findingsCount: number;
  highSeverityCount: number;
};

/**
 * Mirrors cmd/dashboard/api/tasks.go::taskDetail (plan 04-17).
 *
 * Suffixed `JSON` to disambiguate from the React-layer `TaskDetailData`
 * type exported by components/TaskDetailDrawer.tsx — they differ only in
 * the typing of `status` (raw `string` here, `StatusValue` union there).
 * The `useTaskDetail()` hook in lib/tasks.ts performs the runtime
 * coercion via the canonical STATUS_TABLE from StatusBadge.
 *
 * Plan 46-03/46-05: `traceId`/`traceSpanId` mirror the additive trace-
 * identity fields taskDetail gained. Both are coupled server-side — a
 * broken Task->Plan->Phase->Milestone->Project resolution chain degrades
 * both to absent together, since a spanId with no traceId to anchor it is
 * not a usable Phoenix link.
 *
 * Plan 53-07: `hasVerification`/`loopIteration`/`verifyMaxIterations`/
 * `loopExitReason`/`lastEvaluation`/`loopRunId`/`attemptId` mirror the
 * additive Task loop summary fields (Phase 53 D-07 / OBS-04) byte-for-byte
 * against the Go json tags. `verifyMaxIterations` carries the EFFECTIVE
 * bound governing the loop (controller-stamped
 * Status.LoopStatus.effectiveMaxIterations, falling back to the authored
 * Spec value pre-engagement — WR-01) — a DIFFERENT field/source from
 * `attemptMax` above (which stays sourced from Caps.Iterations; the
 * Phase-51 infra-vs-quality firewall holds on the wire).
 */
export type TaskDetailJSON = {
  name: string;
  projectName: string;
  planName: string;
  status: string;
  namespace: string;
  attempt: number;
  attemptMax: number;
  podName: string;
  exitCode: number | null;
  waveIndex: number;
  scheduledAt: string;
  envelopePath: string;
  elapsedText: string;
  conditions: TaskCondition[];
  traceId?: string;
  traceSpanId?: string;
  hasVerification?: boolean;
  loopIteration?: number;
  verifyMaxIterations?: number;
  loopExitReason?: string;
  lastEvaluation?: TaskLoopEvaluation;
  loopRunId?: string;
  attemptId?: string;
};

/**
 * GET /api/v1/plans/{name}[?namespace=foo] (plan 04-17).
 *
 * Returns the plan + child task cards (name, phase, waveIndex, attempt,
 * dependsOn[]) sorted server-side by (waveIndex ASC, name ASC) for
 * deterministic ExecutionDAGView rendering. Throws on 404 / 500.
 */
export async function fetchPlan(
  name: string,
  namespace?: string,
): Promise<PlanDetail> {
  const url = withNamespace(
    `/api/v1/plans/${encodeURIComponent(name)}`,
    namespace,
  );
  const res = await fetch(url);
  if (!res.ok) {
    throw new Error(`fetchPlan(${name}) failed: ${await readError(res)}`);
  }
  return (await res.json()) as PlanDetail;
}

/**
 * GET /api/v1/tasks/{name}[?namespace=foo] (plan 04-17).
 *
 * Returns the rich task detail the drawer renders: status, attempt,
 * attemptMax, podName, exitCode, waveIndex, scheduledAt, envelopePath,
 * elapsedText, conditions[]. Throws on 404 / 500.
 */
export async function fetchTask(
  name: string,
  namespace?: string,
): Promise<TaskDetailJSON> {
  const url = withNamespace(
    `/api/v1/tasks/${encodeURIComponent(name)}`,
    namespace,
  );
  const res = await fetch(url);
  if (!res.ok) {
    throw new Error(`fetchTask(${name}) failed: ${await readError(res)}`);
  }
  return (await res.json()) as TaskDetailJSON;
}

/**
 * The artifact-fetch state discriminator (R-04). The backend NEVER returns
 * an empty `files` list to mean "nothing here" — it returns one of these
 * explicit states so the UI can render honest, differentiated copy:
 *
 *   available — files present on the run branch
 *   absent    — pre-v1.0.7 run, or this node's planner hasn't committed yet
 *   no-git    — the Project has no `spec.git`; nothing to fetch, ever
 *   error     — fetch/creds/network failure reading the run branch
 *
 * The UI derives a fifth *display* state, `materializing` = (state absent AND
 * node gate-parked), locally — it is not a wire value (see ArtifactViewer).
 */
export type ArtifactState = "available" | "absent" | "no-git" | "error";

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
 * Returns the planning artifacts THIS node's planner produced (Pitfall 9
 * semantic lock — never the parent artifact that specified it), wrapped in
 * the R-04 state discriminator. Throws on non-2xx HTTP; a reachable backend
 * that cannot read the branch returns `state: "error"` with a 2xx, so most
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
    milestone: string;
    phase: string;
    plan: string;
    task: string;
  };
  budget: {
    absoluteCapCents: number;
    rollingWindowCapCents: number;
    costSpentCents: number;
  };
  gates: {
    milestone: string;
    phase: string;
    plan: string;
    task: string;
    pauseBetweenWaves: boolean;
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
