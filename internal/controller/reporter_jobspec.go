/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package controller / reporter_jobspec.go — builds the short-lived
// tide-reporter reader Job that materializes child CRDs from the PVC-side
// out.json into the project namespace (Option C, Phase 09 Plan 06).
//
// Build pattern mirrors internal/controller/push_helpers.go buildCloneJob:
// deterministic-named, project-namespace-scoped, PVC-subPath-mounted,
// owner-referenced to the completion-triggering parent. Diverges from
// buildCloneJob in three ways:
//
//  1. SA is "tide-reporter" (NOT "tide-push") — least-privilege create+get
//     on the five TIDE CRD Kinds only (reporter-rbac.yaml, plan 09-04).
//  2. NO EnvFrom git-creds Secret — reporter needs no PAT.
//  3. SecurityContext: RunAsNonRoot + drop ALL capabilities (mirrors
//     internal/dispatch/podjob/jobspec.go:368-375 hardened subagent context).
//  4. Job + pod template carry tideproject.k8s/role=reporter label so the
//     dispatch-completion handler can discriminate reader Jobs from dispatch
//     Jobs (T-09-13 re-fire mitigation).
package controller

const (
	// reporterSAName is the dedicated least-privilege SA for the reader Job pod
	// (plan 09-04 creates this SA in the project namespace via reporter-rbac.yaml).

	// reporterContainerName is the single container name in the reader Job spec.

	// reporterWorkspaceVolume is the volume name for the per-Project PVC mount.
	// Mirrors pushWorkspaceVolume (push_helpers.go) for consistency.

	// ReporterRoleLabel is the value of the tideproject.k8s/role label on reader
	// Jobs. Callers use this constant to discriminate reader Jobs from dispatch Jobs
	// in the Job-completion handler (T-09-13 mitigation).
	ReporterRoleLabel = "reporter"

	// ReporterOTLPHeadersSecretName is the fixed name of the per-project-namespace
	// Secret the reporter Job's OTEL_EXPORTER_OTLP_HEADERS env references via
	// secretKeyRef. Mirrors the fixed-name tide-signing-key cross-namespace
	// mirror convention (internal/dispatch/podjob/jobspec.go:345) — operators
	// mirror the tide-system tide-otlp-headers Secret into each Project
	// namespace under this same name (docs/INSTALL.md § Enable tracing).
	ReporterOTLPHeadersSecretName = "tide-otlp-headers"

	// ReporterOTLPHeadersSecretKey is the data key inside
	// ReporterOTLPHeadersSecretName, matching the OTEL_EXPORTER_OTLP_HEADERS
	// env var name the tide-system Secret already uses.
	ReporterOTLPHeadersSecretKey = "OTEL_EXPORTER_OTLP_HEADERS"
)

// ReporterOptions carries everything the four planner-completion handlers
// supply when constructing the per-parent reader Job (plan 09-06).
//
// ReporterImage is the image ref for the tide-reporter container
// (Helm value images.tideReporter.repository:tag). When empty, the spawn
// site should skip creating the Job (mirrors the TidePushImage skip in
// boundary_push.go:80-88) — but BuildReporterJob itself always returns a
// valid Job so callers control the skip.
type ReporterOptions struct {
	// ReporterImage is the image ref for the tide-reporter container.
	// PROD_OVERRIDE_REQUIRED: set via TIDE_REPORTER_IMAGE env from Helm value
	// images.tideReporter.repository:tag. The :v0.1.0-dev tag tracks main
	// and is NOT a release-stable placeholder.
	ReporterImage string

	// TraceParent is the W3C traceparent for the spawning level's OWN
	// just-synthesized span — the reporter's future Phase 44 message spans
	// nest under THIS level's dispatch, not the grandparent (Phase 43 PROP-01).
	// Consumed starting Phase 44; carried as an Arg, not Env, matching this
	// file's 100% Args-based convention (Pitfall 3).
	TraceParent string

	// OTLPEndpoint is the manager's own OTEL_EXPORTER_OTLP_ENDPOINT value,
	// forwarded so the reporter's otelinit.NewTracerProvider resolves the
	// SAME collector the manager uses (Phase 44 TRACE-03/D-06). Unlike
	// TraceParent this IS carried as Env (not Args) — it targets the
	// reporter's own TracerProvider bootstrap, mirroring how the manager
	// itself reads it via os.Getenv, not a CLI flag. When empty, no Env is
	// set at all and the reporter's otelinit falls back to its no-op
	// provider (materialization-mode posture, D-06).
	OTLPEndpoint string

	// OTLPHeadersSecret carries the per-project-namespace headers-Secret
	// NAME to reference (never the decoded value) so the reporter Job's own
	// TracerProvider authenticates to the SAME auth-enabled collector the
	// manager uses (Phase 47 PHX-02/D-08). Emitted as a
	// valueFrom.secretKeyRef against the fixed-name
	// ReporterOTLPHeadersSecretName Secret (key ReporterOTLPHeadersSecretKey)
	// mirrored into the project namespace — the same fixed-name convention
	// as tide-signing-key. The pinned otlptracegrpc v1.43.0 honors
	// OTEL_EXPORTER_OTLP_HEADERS automatically once resolved (no
	// reporter-binary change needed). Only emitted when OTLPEndpoint is also
	// non-empty (headers without an endpoint are meaningless). The
	// secretKeyRef is Optional: the Job spec exposes only the Secret NAME —
	// reading the token requires `get` on Secrets in that namespace, so
	// Job-read RBAC alone never sees the credential (corrects the T-47-02
	// rationale, which claimed RBAC equivalence with a strictly larger
	// literal-value exposure). A missing mirror degrades the reporter to an
	// unauthenticated export (dark traces) instead of blocking child-CRD
	// materialization with CreateContainerConfigError, matching the Phase
	// 44 D-10 exit-0/dark-pipe posture.
	OTLPHeadersSecret string

	// TraceOnly selects the Phase 44 trace-only Job shape (spawned by plan
	// 44-05 for completed Task dispatch Jobs) instead of the materialization
	// reporter shape: a distinct name keyed on TraceOnlyJobKey and a minimal
	// Args set with no parent-CR flags (trace-only mode makes no K8s API
	// calls, so the least-privilege tide-reporter SA is reused unwidened —
	// T-44-06). Zero value (false) is the existing materialization shape,
	// byte-identical to pre-Phase-44 behavior.
	TraceOnly bool

	// TraceOnlyJobKey is the completed dispatch Job's UID, keying the
	// trace-only Job's deterministic name ("tide-reporter-trace-<key>") so
	// it can never collide with the materialization reporter's
	// "tide-reporter-<parentUID>" name — a failed-then-retried planner Job's
	// trace-only spawn can never block a later materialization spawn. Only
	// consulted when TraceOnly is true.
	TraceOnlyJobKey string

	// Attempt is the 1-based planner attempt number this materialization
	// reporter reads for (Phase 52 live-proof DEFECT-B). The plan level is
	// the one level whose planner re-dispatches (52-09's findings-seeded
	// re-plan), and an attempt-blind "tide-reporter-<parentUID>" name lets
	// attempt N>1's spawn find attempt 1's completed reporter Job (still
	// inside its 300s TTL) and skip the Create as idempotent success — the
	// re-planned attempt's children are then never materialized and the
	// plan-check loop dead-stalls in Running. Attempts > 1 get a
	// "-<attempt>" name suffix; 0 (unset) and 1 keep the historical
	// unsuffixed name, so every non-re-planned level is byte-identical.
	// Ignored by the trace-only shape.
	Attempt int

	// SkipMessageSpans (ADAPT-01/Phase 45): set true when the manager's
	// pkgdispatch.SelfInstruments(image) lookup reports the dispatching
	// image emits OpenInference spans natively — the reporter skips
	// tracesynth.go's events.jsonl-based synthesis entirely. Zero value
	// (false) is the existing behavior, byte-identical pre-Phase-45: every
	// image resolves false today except tide-langgraph-verifier (Phase 54
	// D-03 re-key; default-safe unchanged).
	SkipMessageSpans bool

	// SessionID (46 D-05/OBS-02) is TIDE's own run identity — the Project
	// UID — stamped on every reporter-emitted LLM span via otelai.SessionID.
	// MUST be byte-identical to what the same level's AGENT span carries:
	// Phoenix's ProjectSession groups on an exact session.id string match.
	// Carried as an Arg (--session-id=), not Env, matching TraceParent's
	// precedent (Pitfall 3 — this file is 100% Args-based).
	SessionID string

	// MetadataJSON (46 D-05/OBS-03) is the manager-pre-JSON-encoded metadata
	// map (level kind, gate profile, failure-halt state, etc.) stamped
	// opaquely on every reporter-emitted LLM span via otelai.MetadataJSON —
	// this file never marshals it; the manager owns the encoding. Empty
	// string omits the Arg entirely (no attribute stamped, never a
	// fabricated empty value).
	MetadataJSON string

	// Tags (46 D-05/OBS-03) are low-cardinality categorical values (e.g.
	// level/gate/profile enums — no commas possible) rendered as a single
	// comma-joined Arg (--tags=) and split on comma by the reporter. Stamped
	// as a native attribute.STRINGSLICE via otelai.Tags, never JSON-encoded
	// (Pitfall 4). Empty slice omits the Arg entirely.
	Tags []string

	// AttemptID (50 D-01/D-05) is the Execution-loop attempt identity
	// ({taskUID}-{attempt}, matching podjob.JobName's tuple) — stamped as
	// loop.run_id context on every reporter-emitted LLM span so Phoenix
	// groups each tool/action iteration under its attempt. Carried as an
	// --attempt-id Arg, not Env, per this file's 100% Args-based convention
	// (Pitfall 3). Empty string omits the Arg entirely (no attribute
	// stamped, never a fabricated empty value).
	AttemptID string

	// LoopRunID (50 D-01/D-05) is the parent Task-loop run (taskUID), stable
	// across all repair attempts of one Task — accepted for signature
	// symmetry with AttemptID and future use, not yet stamped onto any
	// per-call LLM span attribute this phase. Carried as a --loop-run-id
	// Arg, not Env, per this file's 100% Args-based convention. Empty
	// string omits the Arg entirely.
	LoopRunID string

	// FanoutMaxShapeTask (Phase 56 D-11/T-56-04-03) is the resolved
	// per-shape fan-out ceiling this reporter must enforce when a planner
	// child carries a tidepool block — resolved via
	// resolveTaskFanoutMaxShape/ResolveTidepoolRails at the SAME call site
	// that stamps the identical value into the planner's own prompt
	// (EnvelopeIn.FanoutMaxShape), so the prompt's promise and this
	// enforcement env can never drift. Carried as Env (TIDE_FANOUT_MAXSHAPE_TASK,
	// consumed by cmd/tide-reporter's resolveFanoutMaxShapeTask), not an Arg
	// — it configures the reporter's materialization behavior, mirroring
	// OTLPEndpoint's Env placement rather than the per-span Args above.
	// Zero/unset omits the Env entirely; cmd/tide-reporter falls back to its
	// own compiled DefaultMaxShapeCeilingTask.
	FanoutMaxShapeTask int

	// RequireChildren (Plan 57-19 winner-carrier guardrail) selects
	// materialization-mode's hard-fail posture: a run with this set that
	// finds ZERO ChildCRDs in the envelope is a hard invariant failure
	// (exitInvariant), not a green zero-materialize — the guardrail that
	// closes the 57-18 false-green (a tidepool winner that carried neither
	// a non-empty branch nor materialized children must never report a
	// green integration of nothing). Inert in trace-only mode (that shape
	// early-returns before materialization and never emits this Arg — see
	// BuildReporterJob's trace-only branch). Zero value (false) is the
	// existing ordinary-planner-level zero-children-is-fine behavior,
	// byte-identical pre-Plan-57-19.
	RequireChildren bool

	// WinnerCarrySiblingUID (Plan 57-22 DEFECT 2 fix,
	// .planning/debug/tidepool-winner-reporter-jobname-collision-57-15-lap3.md)
	// selects the winner-carry Job-naming branch: when non-empty,
	// BuildReporterJob names the Job via
	// WinnerCarryReporterJobNameFor(UID(this)) instead of
	// ReporterJobNameFor(parent.GetUID(), opts.Attempt) — so
	// ensureRungWinnerCarried's materializing reporter for a tidepool rung
	// winner can never collide with an ordinary ancestor-planner's own
	// reporter Job for the same parent Plan (the collision that silently
	// short-circuited winner-carry to a false carryDone). Empty (the
	// default) keeps every non-winner-carry caller's naming byte-identical.
	WinnerCarrySiblingUID string

	// WriteRoundPrompt (Plan 59-14, FAN-04 RESULT.md "Root cause #1") selects
	// the round-prompt-writer Job shape: a distinct, minimal Job that Gets
	// the round's own seed Task by RoundTaskName and writes its inline
	// candidate prompt to generate-filter/<round>/prompt.md via the SAME
	// ExpandTidepool/WithPromptWriter write machinery Plan 59-13 already
	// proved — closing the residual gap that plan's own SUMMARY documented:
	// a MANAGER-triggered round (triggerGenerateFilterRound/
	// triggerFilterRegeneration/expandConfigDeclaredTidepool, none of which
	// have PVC access) never had anything write its prompt file. Named via
	// RoundPromptWriterJobNameFor — a distinct namespace from every other
	// reporter Job shape, so it can never collide with a materialization,
	// trace-only, or winner-carry reporter Job for the same parent. Its Args
	// carry NO --parent-name/--parent-kind (this mode materializes nothing;
	// it only resolves+writes one Task's own prompt). Zero value (false) is
	// the existing behavior, byte-identical pre-59-14.
	WriteRoundPrompt bool

	// RoundTaskName (Plan 59-14) is the round's own seed Task's
	// metadata.name — the writer Job's --round-task-name Arg. Only
	// consulted when WriteRoundPrompt is true.
	RoundTaskName string
}
