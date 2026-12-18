#!/usr/bin/env bash
# Post-helmify augmentation for charts/tide/.
#
# Helmify regenerates charts/tide/ from kubebuilder's Kustomize output on every
# `make helm-controller` invocation, overwriting values.yaml, Chart.yaml, and
# deployment.yaml. This script applies the hand-maintained augmentations that
# helmify cannot infer:
#
#   1. Chart.yaml — TIDE-specific metadata (description, appVersion = 0.1.0-dev)
#   2. values.yaml — ghcr.io/jsquirrelz/* image refs + Phase 1 tunables
#      (plannerConcurrency, executorConcurrency, maxConcurrentReconciles,
#       leaderElection block)
#   3. templates/deployment.yaml — deduplicate the webhook container port
#      (helmify emits both `webhook` and `webhook-server` on 9443; keep the
#      latter since the helmified Service uses port 9443 and the standard
#      controller-runtime name is `webhook-server`)
#   4. templates/configmap.yaml — hand-authored ConfigMap that mounts at
#      /etc/tide/config.yaml (helmify cannot generate this because there is
#      no ConfigMap in the Kustomize base; the dev-loop deployment references
#      `tide-config` ConfigMap as optional)
#
# Idempotent: running this script multiple times produces the same output.
# Source-of-truth files live under hack/helm/, version-controlled separately
# from charts/tide/ so a clean `make helm` always produces the same result.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
HACK_DIR="${REPO_ROOT}/hack/helm"
CHART_DIR="${REPO_ROOT}/charts/tide"

# 1. Chart.yaml
cp "${HACK_DIR}/tide-chart.yaml" "${CHART_DIR}/Chart.yaml"

# 2. values.yaml
cp "${HACK_DIR}/tide-values.yaml" "${CHART_DIR}/values.yaml"

# 3. Deduplicate webhook port in deployment.yaml.
#    Pattern: helmify emits two consecutive port entries with containerPort: 9443
#    (one named `webhook`, one named `webhook-server`). Strip the `webhook` block.
DEPLOY="${CHART_DIR}/templates/deployment.yaml"
if [ -f "${DEPLOY}" ]; then
  # Use awk to remove the first 9443/webhook block while keeping webhook-server.
  awk '
    BEGIN { skip = 0 }
    # Match "- containerPort: 9443" lines and look ahead for the next line.
    /^[[:space:]]*- containerPort: 9443[[:space:]]*$/ && !skip {
      buf = $0
      getline next1
      getline next2
      # If next1 is "name: webhook" (NOT webhook-server), skip the 3-line block.
      if (next1 ~ /^[[:space:]]*name: webhook[[:space:]]*$/) {
        skip = 1
        next
      } else {
        # Emit the buffered + next lines unchanged.
        print buf
        print next1
        print next2
        next
      }
    }
    { print }
  ' "${DEPLOY}" > "${DEPLOY}.tmp"
  mv "${DEPLOY}.tmp" "${DEPLOY}"
fi

# 4. ConfigMap template (hand-authored — helmify cannot generate this).
#
# leaderElection.enabled below uses `hasKey`, never Sprig `default`: default
# coerces boolean false to its fallback, so `| default true` rendered `true`
# for an operator who set false. The key is inert today — internal/config does
# not parse it and --leader-elect on the Deployment is authoritative — but a
# mirror that lies is a landmine for whoever wires the parser later.
cat > "${CHART_DIR}/templates/configmap.yaml" <<'EOF'
# Runtime config ConfigMap (Plan 11 / D-E1).
#
# Mounted at /etc/tide/config.yaml in the controller Deployment (see
# templates/deployment.yaml — volumes[].configMap.name: tide-config). The
# manager binary parses this file via internal/config.Load (CTRL-04 / Plan 04).
# Values are sourced from Helm values.yaml; the `optional: true` on the
# volume mount means the dev-loop deployment (kubectl apply -k config/default)
# falls back to internal/config built-in defaults when this ConfigMap is absent.
#
# The ConfigMap name matches the volume's configMap.name reference produced by
# helmify ("tide-config", not release-prefixed) so the helmify-emitted
# Deployment template and this hand-authored ConfigMap reference each other
# without an additional helmify rewrite step.
apiVersion: v1
kind: ConfigMap
metadata:
  name: tide-config
  labels:
    {{- include "tide.labels" . | nindent 4 }}
data:
  config.yaml: |
    plannerConcurrency: {{ .Values.plannerConcurrency | default 4 }}
    executorConcurrency: {{ .Values.executorConcurrency | default 4 }}
    maxConcurrentReconciles:
      project: {{ .Values.maxConcurrentReconciles.project | default 1 }}
      milestone: {{ .Values.maxConcurrentReconciles.milestone | default 1 }}
      phase: {{ .Values.maxConcurrentReconciles.phase | default 2 }}
      plan: {{ .Values.maxConcurrentReconciles.plan | default 4 }}
      wave: {{ .Values.maxConcurrentReconciles.wave | default 8 }}
      task: {{ .Values.maxConcurrentReconciles.task | default 16 }}
      stage: {{ .Values.maxConcurrentReconciles.stage | default 8 }}
    leaderElection:
      enabled: {{ if hasKey .Values.leaderElection "enabled" }}{{ .Values.leaderElection.enabled }}{{ else }}true{{ end }}
EOF

# 4b. NOTES.txt — post-install summary + telemetry nudge (Phase 38 TELEM-02/D-12).
#     Hand-authored like configmap.yaml above: helmify does not emit NOTES.txt,
#     and this script owning the file means a future augment run regenerates it
#     instead of deleting it (Pitfall 3). The conditional warning fires when the
#     prometheus.enabled umbrella key (Phase 38 D-14) is false — the default.
cat > "${CHART_DIR}/templates/NOTES.txt" <<'EOF'
{{- /* charts/tide/templates/NOTES.txt — rendered post-install (Phase 38 TELEM-02 / D-12).
Owned by hack/helm/augment-tide-chart.sh (step 4b) — edit the heredoc there,
not only this file, or the next augment run reverts the change (Pitfall 3). */ -}}
TIDE {{ .Chart.AppVersion }} installed in {{ .Release.Namespace }}.

Dashboard:  kubectl -n {{ .Release.Namespace }} port-forward svc/{{ include "tide.fullname" . }}-dashboard 8080:80
Docs:       https://github.com/jsquirrelz/tide/blob/main/docs/INSTALL.md

{{- if not .Values.prometheus.enabled }}

WARNING: run telemetry beyond the budget tally is unavailable —
prometheus.enabled is false.
Token spend over time, dispatch counts, and per-level durations will be dark.
Enable: see the "Enable telemetry" step in docs/INSTALL.md.
{{- end }}

{{- if not .Values.otel.exporter.endpoint }}

WARNING: tracing is dark — otel.exporter.endpoint is empty.
Run trace trees (five levels, plus redacted LLM message spans) are not
exported anywhere, and the dashboard's Phoenix deep links stay hidden.
Enable: see the "Enable tracing" step in docs/INSTALL.md.
{{- end }}
EOF

# Phase 2 additions (Plan 12):
# 5. signing-secret.yaml — HMAC signing key auto-generated on first install via Helm
#    lookup + resource-policy: keep (D-C3 / Blocker #1 fix). Data key TIDE_SIGNING_KEY
#    matches the env var name so envFrom: [{secretRef: ...}] auto-populates it on the
#    Manager Deployment and credproxy sidecar (T-02-12-02/T-02-12-03 mitigations).
cp "${HACK_DIR}/signing-secret.yaml" "${CHART_DIR}/templates/signing-secret.yaml"

# 5a. verify-posture-configmap.yaml — sticky install-time verify-tier posture
#     marker (Phase 53 CFG-02/D-05), the exact lookup + if-not +
#     resource-policy: keep idiom as signing-secret.yaml above, applied to a
#     ConfigMap instead of a Secret. See the file itself for the full
#     semantics; the --verify-levels-json arg (8h below) reads it back.
cp "${HACK_DIR}/verify-posture-configmap.yaml" "${CHART_DIR}/templates/verify-posture-configmap.yaml"

# 6. serviceaccount-subagent.yaml — NEW template for the tide-subagent ServiceAccount
#    (Warning #9 fix — separate file from Phase 1's serviceaccount.yaml which is NOT
#    modified). Zero RoleBindings on tide-subagent SA per D-A4 / T-02-12-04.
cp "${HACK_DIR}/serviceaccount-subagent.yaml" "${CHART_DIR}/templates/serviceaccount-subagent.yaml"

# 6a. push-rbac.yaml — NEW template for the tide-push ServiceAccount + Role +
#     RoleBinding (Phase 3 plan 03-09 / D-B1 / T-304 mitigation). Dedicated SA,
#     distinct from tide-subagent, scoped to `secrets get` only in the controller
#     namespace. Documents cross-namespace caveat in its own comment block.
cp "${HACK_DIR}/push-rbac.yaml" "${CHART_DIR}/templates/push-rbac.yaml"

# 6b. reporter-rbac.yaml — NEW template for the tide-reporter ServiceAccount + Role +
#     RoleBinding (Phase 9 plan 09-04 / T-09-07 mitigation). Dedicated SA for the
#     in-namespace reader Job (Option C). Least-privilege: create+get on 5 TIDE CRD
#     Kinds only. Per-namespace fan-out via .Values.projectNamespaces range.
cp "${HACK_DIR}/reporter-rbac.yaml" "${CHART_DIR}/templates/reporter-rbac.yaml"

# 7. projects-pvc.yaml — Single shared tide-projects ReadWriteMany PVC (Blocker #2/#3
#    fix — single-shared-PVC + subPath architecture, RESEARCH.md OQ#2 RESOLVED).
#    resource-policy: keep preserves in-flight workspace state across helm uninstall.
cp "${HACK_DIR}/projects-pvc.yaml" "${CHART_DIR}/templates/projects-pvc.yaml"

# 7a. per-namespace-rolebinding.yaml — Phase 5 D-X4 / AUTH-02 catch-up. Helm template
#     ranges .Values.projectNamespaces; emits one RoleBinding per listed namespace
#     binding the controller-manager SA (in .Release.Namespace) to the consolidated
#     manager-role ClusterRole shipped from Phase 1. Empty default → zero RoleBindings
#     emitted; opt-in for multi-Project installs.
cp "${HACK_DIR}/per-namespace-rolebinding.yaml" "${CHART_DIR}/templates/per-namespace-rolebinding.yaml"

# 9. egress-proxy.yaml — Phase 57 D-10 default egress.backend="proxy" renderer
#    (ConfigMap ACL + Deployment + Service, one file). Hand-authored because
#    this Deployment has no kustomize source for helmify to discover — it is
#    a NEW project-owned component (images/tide-egress-proxy), not a
#    controller-manager augmentation. Guarded by subagent.egress.enabled +
#    a fail-closed backend check; renders nothing when egress is disabled
#    (the default posture).
cp "${HACK_DIR}/egress-proxy.yaml" "${CHART_DIR}/templates/egress-proxy.yaml"

# 9a. dispatch-egress-networkpolicy.yaml — Phase 57 D-10. Deny-all-except-
#     {proxy,DNS} NetworkPolicy for executor/planner/verifier dispatch pods.
#     Same hand-authored rationale as egress-proxy.yaml above: zero egress
#     NetworkPolicy precedent exists anywhere in this repo (the only prior
#     NetworkPolicy, config/network-policy/allow-metrics-traffic.yaml, is
#     ingress-only and manager-scoped) — authored fresh, not helmified.
cp "${HACK_DIR}/dispatch-egress-networkpolicy.yaml" "${CHART_DIR}/templates/dispatch-egress-networkpolicy.yaml"

# 8. Phase 2 Deployment augmentation: envFrom (TIDE_SIGNING_KEY secret), Phase 2 CLI
#    args (--credproxy-image, --default-file-touch-mode, --rate-limit-default-rpm,
#    --rate-limit-default-burst) plus Phase 14 args (--budget-reserve-per-dispatch-cents
#    and the conditional --pricing-overrides-json) and the 260913-ppr chart-tier
#    cap args (--budget-default-absolute-cap-cents / -rolling-window-cap-cents),
#    which carry the budget.defaults.* keys values.yaml has documented since
#    Phase 4 but nothing consumed. The Phase 13 D-01 --subagent-image
#    stub flag is deliberately NOT injected (it forced the stub in every v1.0.0 install;
#    the subagent default now flows via CLAUDE_SUBAGENT_IMAGE env — see 8e below). Also
#    the tide-projects PVC volume + volumeMount at /workspaces (no subPath).
#    Idempotent: Python checks for the presence of the Phase 2 markers before inserting.
if [ -f "${DEPLOY}" ]; then
  python3 - "${DEPLOY}" <<'PYEOF'
import sys, re

path = sys.argv[1]
with open(path) as f:
    content = f.read()

# ── 8a: envFrom block ────────────────────────────────────────────────────────
# Insert after the last `env:` list item in the manager container, just before
# the `image:` line. Only if not already present.
ENVFROM_MARKER = "envFrom:"
ENVFROM_BLOCK = """        envFrom:
        - secretRef:
            name: {{ .Values.signingKey.secretName | default "tide-signing-key" }}
"""
if ENVFROM_MARKER not in content:
    # Insert envFrom just before the `image:` line (first occurrence after `env:`).
    content = re.sub(
        r'(\n        image: )',
        '\n' + ENVFROM_BLOCK.rstrip('\n') + r'\1',
        content,
        count=1,
    )

# ── 8b: Phase 2 CLI args ─────────────────────────────────────────────────────
# Replace the helmify-generated `args: {{- toYaml ... }}` one-liner with a fully
# templated args block that appends Phase 2 flags after the Phase 1 args list.
# This avoids YAML structure issues from appending list items after a toYaml block.
ARGS_MARKER = "# phase2-args-injected"
PHASE2_ARGS_REPLACEMENT = """args:
          {{- toYaml .Values.controllerManager.manager.args | nindent 10 }}
          {{- if or (not (kindIs "bool" .Values.stageAdmissionEnabled)) (not (kindIs "bool" .Values.stageDispatchEnabled)) }}
          {{- fail "stageAdmissionEnabled and stageDispatchEnabled must be booleans" }}
          {{- end }}
          {{- if and (or .Values.stageAdmissionEnabled .Values.stageDispatchEnabled) (empty .Values.controllerManager.manager.env.watchNamespace) }}
          {{- fail "Stage runtime requires controllerManager.manager.env.watchNamespace" }}
          {{- end }}
          - --stage-admission-enabled={{ .Values.stageAdmissionEnabled }}
          - --stage-dispatch-enabled={{ .Values.stageDispatchEnabled }}
          - --credproxy-image={{ .Values.images.credProxy.repository }}:{{ .Values.images.credProxy.tag | default .Chart.AppVersion }}
          {{- /* leaderElection.enabled was dead config: it reached the ConfigMap
               but internal/config never parsed it and --leader-elect was never
               rendered, so the manager's flag default (true) always won and
               setting it false silently did nothing. Wired here so the knob
               means what it says; the replicas guard at the top of this file
               is what keeps the now-reachable setting from double-dispatching.
               hasKey, never `default`: Sprig's default coerces boolean false
               to the fallback, which would re-create exactly the silent
               always-true behaviour this fixes (RESEARCH.md Pitfall 2). */}}
          {{- $leaderElect := true }}
          {{- if hasKey .Values.leaderElection "enabled" }}
          {{- $leaderElect = .Values.leaderElection.enabled }}
          {{- end }}
          - --leader-elect={{ $leaderElect }}
          - --default-file-touch-mode={{ .Values.planAdmission.fileTouchMode | default "warn" }}
          - --rate-limit-default-rpm={{ .Values.rateLimits.defaults.requestsPerMinute | default 60 }}
          - --rate-limit-default-burst={{ .Values.rateLimits.defaults.burst | default 10 }}
          - --budget-reserve-per-dispatch-cents={{ .Values.budget.reservePerDispatchCents | default 100 }}
          - --budget-default-absolute-cap-cents={{ .Values.budget.defaults.absoluteCapCents | default 0 }}
          - --budget-default-rolling-window-cap-cents={{ .Values.budget.defaults.rollingWindowCapCents | default 0 }}
          {{- if .Values.pricing.overrides }}
          - --pricing-overrides-json={{ .Values.pricing.overrides | toJson }}
          {{- end }}
          # phase2-args-injected"""
if ARGS_MARKER not in content:
    content = re.sub(
        r'args: \{\{- toYaml \.Values\.controllerManager\.manager\.args \| nindent 8 \}\}',
        PHASE2_ARGS_REPLACEMENT,
        content,
        count=1,
    )

# ── 8h: Phase 53 (CFG-01/CFG-02/D-01/D-04/D-05) — verify-levels-json arg ─────
# Adds the conditional --verify-levels-json manager arg carrying the chart's
# subagent.verify.levels map (D-01's structured-JSON transport, mirroring
# --pricing-overrides-json). Emission is gated on the D-05 sticky posture:
# subagent.verify.posture "enabled"/"disabled" forces the tier on/off
# unconditionally; "auto" (default) follows the install-time posture marker
# ConfigMap (tide-verify-posture, hack/helm/verify-posture-configmap.yaml) —
# ON when the marker records posture "enabled" (fresh-install lineage
# survives every later upgrade) OR this render IS a fresh install (about to
# create that marker); OFF for a pre-existing install upgrading in place
# with no marker (CFG-02's least-surprise contract). `default "auto"` is
# safe here because posture is a STRING enum, never a boolean — Sprig's
# `default` silently coerces boolean false to empty (RESEARCH.md Pitfall 2;
# never apply `default` to a boolean values key). Anchored after the
# pricing-overrides-json conditional (the literal phase2-args-injected
# marker line, 10-space indent — deployment.yaml is generated, so the whole
# posture decision stays inline here rather than a hand-placed _helpers.tpl
# helper).
ARGS53_MARKER = "# phase53-verify-args-injected"
ARGS53_BLOCK = """          {{- $verifyPosture := .Values.subagent.verify.posture | default "auto" }}
          {{- /* Fail-closed posture validation (WR-06): every value outside the
               enum used to silently resolve to "auto" — a "disable"/"off"/
               "Disabled" typo turned the spend-bearing verifier tier ON, the
               opposite of the operator's intent. Render-fail loudly instead,
               mirroring ParseVerifyLevelDefaults' reject-unknown-loudly
               discipline one layer down (T-53-03). */}}
          {{- if not (has $verifyPosture (list "auto" "enabled" "disabled")) }}
          {{- fail (printf "subagent.verify.posture must be auto|enabled|disabled, got %q" $verifyPosture) }}
          {{- end }}
          {{- $verifyMarker := lookup "v1" "ConfigMap" .Release.Namespace "tide-verify-posture" }}
          {{- /* dig, not a direct .data.posture deref: a hand-recreated/patched
               marker ConfigMap with no `data` map (T-53-10 anticipates operators
               hand-editing this object) would nil-pointer the render and brick
               every subsequent helm upgrade. dig degrades any missing layer to
               "" — same $verifyMarkerOn result for absent marker, empty marker,
               and malformed marker. */}}
          {{- $verifyMarkerOn := eq (dig "data" "posture" "" ($verifyMarker | default dict)) "enabled" }}
          {{- $verifyOn := false }}
          {{- if eq $verifyPosture "enabled" }}
          {{- $verifyOn = true }}
          {{- else if eq $verifyPosture "disabled" }}
          {{- $verifyOn = false }}
          {{- else if or $verifyMarkerOn .Release.IsInstall }}
          {{- $verifyOn = true }}
          {{- end }}
          {{- if $verifyOn }}
          - --verify-levels-json={{ .Values.subagent.verify.levels | toJson }}
          {{- end }}
          # phase53-verify-args-injected
"""
if ARGS53_MARKER not in content:
    content = re.sub(
        r'(          # phase2-args-injected\n)',
        r'\1' + ARGS53_BLOCK,
        content,
        count=1,
    )

# ── 8h-bis: replicas>1 with leader election OFF is a fail-open ──────────────
# Scaling the manager past one replica with leaderElection.enabled=false
# yields concurrent reconcilers, and the dispatch pools and the budget
# reservation store are PER-PROCESS: the same Task dispatches a billable Job
# from each replica, and every cap is enforced N times independently rather
# than once. Nothing caught this combination, and neither half looks wrong
# alone — the replica count reads as ordinary HA and disabling leader
# election reads as a single-pod simplification.
# Render-fail loudly, the same discipline as the verify-posture guard above:
# a spend-bearing misconfiguration must never resolve silently. replicas>1
# WITH leader election on is untouched and correct (standby replicas).
REPLICA_MARKER = "# replica-safety-guard-injected"
REPLICA_BLOCK = """{{- /* Fail-closed replica/leader-election guard. The dispatch pools and the
     budget reservation store are per-process, so concurrent reconcilers
     double-dispatch billable Jobs and enforce every cap once per replica.
     Standby replicas WITH leader election are fine and unaffected. */}}
{{- if and (gt (int .Values.controllerManager.replicas) 1) (not .Values.leaderElection.enabled) }}
{{- fail (printf "controllerManager.replicas=%d requires leaderElection.enabled=true: the dispatch pools and budget reservation store are per-process, so concurrent reconcilers double-dispatch billable Jobs and enforce each budget cap once per replica" (int .Values.controllerManager.replicas)) }}
{{- end }}
# replica-safety-guard-injected
"""
if REPLICA_MARKER not in content:
    content = REPLICA_BLOCK + content

# ── 8i: Phase 59 (D-02/D-14/D-15) — generate-filter-levels-json arg ─────────
# Adds the --generate-filter-levels-json manager arg carrying the chart's
# subagent.generateFilter.levels map (mirrors --verify-levels-json's
# structured-JSON transport shape). Deliberately UNCONDITIONAL — D-15
# mandates no verify-style sticky install-ON tri-state (no posture key, no
# marker ConfigMap): the arg renders whenever the chart carries the block,
# always OFF by default at every level. The `if` guards only against a
# hand-stripped values file that omits the block entirely. Anchored after
# the phase53-verify-args-injected marker so ordering matches the committed
# chart.
ARGS59_MARKER = "# phase59-generate-filter-args-injected"
ARGS59_BLOCK = """          {{- if .Values.subagent.generateFilter }}
          {{- if .Values.subagent.generateFilter.levels }}
          - --generate-filter-levels-json={{ .Values.subagent.generateFilter.levels | toJson }}
          {{- end }}
          {{- end }}
          # phase59-generate-filter-args-injected
"""
if ARGS59_MARKER not in content:
    content = re.sub(
        r'(          # phase53-verify-args-injected\n)',
        r'\1' + ARGS59_BLOCK,
        content,
        count=1,
    )

# ── 8j: Phase 61 (D-03/D-11) — tournament-levels-json arg ───────────────────
# Adds the --tournament-levels-json manager arg carrying the chart's
# subagent.tournament.levels map (mirrors --generate-filter-levels-json's
# structured-JSON transport shape, incl. the reused K-panel sub-block).
# Deliberately UNCONDITIONAL, same D-15-style posture as generate-filter
# above (no verify-style sticky install-ON tri-state, no posture key, no
# marker ConfigMap): the arg renders whenever the chart carries the block,
# always OFF by default at every level. The `if` guards only against a
# hand-stripped values file that omits the block entirely. Anchored after
# the phase59-generate-filter-args-injected marker so ordering matches the
# committed chart.
ARGS61_MARKER = "# phase61-tournament-args-injected"
ARGS61_BLOCK = """          {{- if .Values.subagent.tournament }}
          {{- if .Values.subagent.tournament.levels }}
          - --tournament-levels-json={{ .Values.subagent.tournament.levels | toJson }}
          {{- end }}
          {{- end }}
          # phase61-tournament-args-injected
"""
if ARGS61_MARKER not in content:
    content = re.sub(
        r'(          # phase59-generate-filter-args-injected\n)',
        r'\1' + ARGS61_BLOCK,
        content,
        count=1,
    )

# ── 8c: tide-projects volumeMount on manager container ───────────────────────
# Insert inside the existing volumeMounts block, after the last listed mount.
VMOUNT_MARKER = "# phase2-vmount-injected"
VMOUNT_BLOCK = """        - mountPath: /workspaces
          name: tide-projects
          # phase2-vmount-injected
"""
if VMOUNT_MARKER not in content:
    # Insert after the last volumeMounts entry (after the webhook-certs mount line).
    content = re.sub(
        r'(        - mountPath: /tmp/k8s-webhook-server/serving-certs\n          name: webhook-certs\n          readOnly: true\n)',
        r'\1' + VMOUNT_BLOCK,
        content,
        count=1,
    )

# ── 8d: tide-projects volume sourced from PVC ────────────────────────────────
VOLUME_MARKER = "# phase2-volume-injected"
VOLUME_BLOCK = """      - name: tide-projects
        persistentVolumeClaim:
          claimName: {{ .Values.workspaces.pvc.name | default "tide-projects" }}
      # phase2-volume-injected
"""
if VOLUME_MARKER not in content:
    # Append after the last existing volume entry (after webhook-certs secret volume).
    content = re.sub(
        r'(\n      - name: webhook-certs\n        secret:\n          secretName: webhook-server-cert\n)',
        r'\1' + VOLUME_BLOCK,
        content,
        count=1,
    )

# ── 8e: Phase 3 plan 03-09 env-var injection ────────────────────────────────
# Adds TIDE_PUSH_IMAGE, CLAUDE_SUBAGENT_IMAGE, TIDE_DEFAULT_MODEL_*, and
# TIDE_LEADER_*_SECONDS env vars on the manager container. Read by
# cmd/manager/main.go via env.go helpers (D-C4 per-level models, D-D1
# leader-election tuning, D-B1 push image wiring).
ENV3_MARKER = "# phase3-env-injected"
ENV3_BLOCK = """        - name: TIDE_PUSH_IMAGE
          value: "{{ .Values.images.tidePush.repository }}:{{ .Values.images.tidePush.tag | default .Chart.AppVersion }}"
        # Phase 13 D-01: subagent image default channel.
        # Resolution chain (highest priority wins):
        #   Levels.<level>.Image (Project CRD per-level override)
        #   → Spec.Subagent.Image (Project CRD per-project default)
        #   → CLAUDE_SUBAGENT_IMAGE (this env — Helm chart default)
        #
        # The startup flag injecting the stub image has been removed (Phase 13
        # D-01 deliberate fixed-contract exception). This env is now the sole
        # default tier.
        #
        # Stub opt-in for tests/CI:
        #   --set subagent.defaults.image=ghcr.io/jsquirrelz/tide-stub-subagent:<tag>
        # Tag- or digest-qualified values (containing \":\" after last \"/\" or \"@sha256:\")
        # pass through verbatim. Bare refs get \":<appVersion>\" appended automatically.
        # Digest pinning passes through unchanged — recommended for production.
        #
        # NAME IS HISTORICAL (Phase 63 plan 11, MIG-06): this env var name
        # predates the LangGraph image becoming the default and is NOT
        # CLI-specific — it carries subagent.defaults.image's value regardless
        # of which runtime that image selects (CLI or LangGraph, via the
        # envelope's Role). Renaming it would break every operator's existing
        # override for no functional gain (values.yaml is a FIXED contract).
        - name: CLAUDE_SUBAGENT_IMAGE
          {{- $img := required \"subagent.defaults.image must be a non-empty image ref (e.g. ghcr.io/jsquirrelz/tide-stub-subagent:latest)\" .Values.subagent.defaults.image }}
          {{- if or (regexMatch \":[^/]+$\" $img) (contains \"@\" $img) }}
          value: {{ $img | quote }}
          {{- else }}
          value: {{ printf \"%s:%s\" $img .Chart.AppVersion | quote }}
          {{- end }}
        - name: TIDE_DEFAULT_MODEL_MILESTONE
          value: "{{ .Values.subagent.levels.milestone.model | default \"claude-opus-4-8\" }}"
        - name: TIDE_DEFAULT_MODEL_PHASE
          value: "{{ .Values.subagent.levels.phase.model | default \"claude-sonnet-4-6\" }}"
        - name: TIDE_DEFAULT_MODEL_PLAN
          value: "{{ .Values.subagent.levels.plan.model | default \"claude-sonnet-4-6\" }}"
        - name: TIDE_DEFAULT_MODEL_TASK
          value: "{{ .Values.subagent.levels.task.model | default \"claude-haiku-4-5\" }}"
        - name: TIDE_LEADER_LEASE_SECONDS
          value: "{{ .Values.leaderElection.leaseDurationSeconds | default 15 }}"
        - name: TIDE_LEADER_RENEW_SECONDS
          value: "{{ .Values.leaderElection.renewDeadlineSeconds | default 10 }}"
        - name: TIDE_LEADER_RETRY_SECONDS
          value: "{{ .Values.leaderElection.retryPeriodSeconds | default 2 }}"
        # phase3-env-injected
"""
if ENV3_MARKER not in content:
    # Insert just before `envFrom:` on the manager container (the same anchor
    # used by the Phase 2 envFrom block). Pattern: lines containing exactly
    # 8-space-indented `envFrom:`.
    content = re.sub(
        r'(\n        envFrom:\n)',
        '\n' + ENV3_BLOCK + r'\1',
        content,
        count=1,
    )

# ── 8e2: Phase 09 plan 09-06 — TIDE_REPORTER_IMAGE env injection ─────────────
# Adds TIDE_REPORTER_IMAGE env var on the manager container. Read by
# cmd/manager/main.go via envOrDefault (TIDE_REPORTER_IMAGE) and threaded into
# all four planner reconcilers' ReporterImage field (REQ-09-01 — Option C
# in-namespace reporter Job architecture).
ENV9_MARKER = "# phase9-reporter-env-injected"
ENV9_BLOCK = """        - name: TIDE_REPORTER_IMAGE
          value: "{{ .Values.images.tideReporter.repository }}:{{ .Values.images.tideReporter.tag | default .Chart.AppVersion }}"
        # phase9-reporter-env-injected
"""
if ENV9_MARKER not in content:
    # Insert immediately after the Phase 4 OTel block (after phase4-env-injected marker).
    # If phase4 marker is not present (chart has not yet been augmented), insert after
    # the phase3 marker instead.
    if "# phase4-env-injected" in content:
        content = re.sub(
            r'(        # phase4-env-injected\n)',
            r'\1' + ENV9_BLOCK,
            content,
            count=1,
        )
    else:
        content = re.sub(
            r'(        # phase3-env-injected\n)',
            r'\1' + ENV9_BLOCK,
            content,
            count=1,
        )

# ── 8e3: Phase 28 (IMPORT-01) — TIDE_IMPORT_IMAGE env injection ──────────────
# Adds TIDE_IMPORT_IMAGE env var on the manager container, mirroring the Phase-9
# reporter env. Read by cmd/manager/main.go via envOrDefault (TIDE_IMPORT_IMAGE)
# and threaded into ImportController; empty → ImportController skips Job creation
# (mirrors tideReporter empty-skip). Inserted after the phase9 reporter block so
# the env ordering matches the committed chart.
ENV28_MARKER = "# phase28-import-env-injected"
ENV28_BLOCK = """        - name: TIDE_IMPORT_IMAGE
          value: "{{ .Values.images.tideImport.repository }}:{{ .Values.images.tideImport.tag | default .Chart.AppVersion }}"
        # phase28-import-env-injected
"""
if ENV28_MARKER not in content:
    content = re.sub(
        r'(        # phase9-reporter-env-injected\n)',
        r'\1' + ENV28_BLOCK,
        content,
        count=1,
    )

# ── 8e4: Phase 36 (SIGN-01 / D-03, D-04) — agent identity env injection ──────
# Adds TIDE_AGENT_NAME / TIDE_AGENT_EMAIL env vars on the manager container.
# Read by cmd/manager/env.go via envOrDefault and threaded into
# ProviderDefaults.AgentName/AgentEmail (chart tier of the identity precedence
# chain: Project.spec.git.agentName/agentEmail → these values → compiled default
# `TIDE Agent <tide-agent@tideproject.k8s>`). Empty values fall through to the
# compiled default (envOrDefault treats empty as unset). Anchored after the
# phase28 import block so the env ordering matches the committed chart.
ENV36_MARKER = "# phase36-agent-env-injected"
ENV36_BLOCK = """        - name: TIDE_AGENT_NAME
          value: "{{ .Values.agent.name }}"
        - name: TIDE_AGENT_EMAIL
          value: "{{ .Values.agent.email }}"
        # phase36-agent-env-injected
"""
if ENV36_MARKER not in content:
    content = re.sub(
        r'(        # phase28-import-env-injected\n)',
        r'\1' + ENV36_BLOCK,
        content,
        count=1,
    )

# ── 8f: Phase 4 plan 04-14 — OTel env-var injection ─────────────────────────
# Adds OTEL_EXPORTER_OTLP_ENDPOINT, OTEL_TRACES_SAMPLER, OTEL_TRACES_SAMPLER_ARG,
# OTEL_SERVICE_NAME on the manager container. Read by internal/otelinit at boot
# (plan 04-03). Empty endpoint → no-op TracerProvider (zero overhead, default
# posture). Sampler is env-driven (Pitfall 24 mitigation; no WithSampler in code).
ENV4_MARKER = "# phase4-env-injected"
ENV4_BLOCK = """        # Phase 4 plan 04-14 (D-O3): OTel env vars read by internal/otelinit.
        # Empty OTEL_EXPORTER_OTLP_ENDPOINT → no-op TracerProvider (zero
        # overhead, default posture for plain clusters). Sampler is env-driven
        # to honor Pitfall 24 mitigation (no WithSampler in code).
        - name: OTEL_EXPORTER_OTLP_ENDPOINT
          value: {{ quote .Values.otel.exporter.endpoint }}
        - name: OTEL_TRACES_SAMPLER
          value: {{ quote .Values.otel.tracesSampler }}
        - name: OTEL_TRACES_SAMPLER_ARG
          value: {{ quote .Values.otel.tracesSamplerArg }}
        - name: OTEL_SERVICE_NAME
          value: {{ quote .Values.otel.serviceName }}
        # phase4-env-injected
"""
if ENV4_MARKER not in content:
    # Insert immediately after the Phase 3 marker line so OTel vars sit
    # alongside the existing TIDE_* env block. Anchor: the literal phase3
    # marker line (8-space indent + `# phase3-env-injected`).
    content = re.sub(
        r'(        # phase3-env-injected\n)',
        r'\1' + ENV4_BLOCK,
        content,
        count=1,
    )

# ── 8f2: Phase 47 (PHX-02/D-08) — OTLP auth header env injection ────────────
# Adds a guarded OTEL_EXPORTER_OTLP_HEADERS env var on the manager container,
# Secret-sourced via valueFrom.secretKeyRef, never a literal value — emitted
# IFF otel.exporter.headersSecretRef.name is non-empty (self-hosted Phoenix
# with auth enabled). Mirrors the dashboard container's hand-edited twin in
# templates/dashboard-deployment.yaml. Anchored immediately after the Phase 4
# OTel block (same anchor idiom as the phase9 reporter-env section).
ENV47_MARKER = "# phase47-otlp-headers-env-injected"
ENV47_BLOCK = """        {{- if .Values.otel.exporter.headersSecretRef.name }}
        # Phase 47 PHX-02/D-08: OTLP auth header for auth-enabled collectors
        # (self-hosted Phoenix). Secret-sourced only — never a literal value.
        - name: OTEL_EXPORTER_OTLP_HEADERS
          valueFrom:
            secretKeyRef:
              name: {{ .Values.otel.exporter.headersSecretRef.name }}
              key: {{ .Values.otel.exporter.headersSecretRef.key | default "OTEL_EXPORTER_OTLP_HEADERS" }}
        {{- end }}
        # phase47-otlp-headers-env-injected
"""
if ENV47_MARKER not in content:
    content = re.sub(
        r'(        # phase4-env-injected\n)',
        r'\1' + ENV47_BLOCK,
        content,
        count=1,
    )

# ── 8f3: Phase 53 (CFG-01) — TIDE_VERIFIER_IMAGE env injection ──────────────
# Adds TIDE_VERIFIER_IMAGE env var on the manager container, mirroring the
# Phase-9 reporter/Phase-28 import envs. Read by cmd/manager/main.go via
# envOrDefault (TIDE_VERIFIER_IMAGE) and threaded into TaskReconciler's
# VerifierImage field (Phase 51 the Task loop). Empty → dispatchVerifier
# benign-skips (task_controller.go's VerifierImage == "" guard). Anchored
# immediately after the Phase 47 OTLP-headers block (the most recent marker).
ENV53_MARKER = "# phase53-verifier-image-env-injected"
ENV53_BLOCK = """        - name: TIDE_VERIFIER_IMAGE
          value: "{{ .Values.images.tideLanggraphVerifier.repository }}:{{ .Values.images.tideLanggraphVerifier.tag | default .Chart.AppVersion }}"
        # phase53-verifier-image-env-injected
"""
if ENV53_MARKER not in content:
    content = re.sub(
        r'(        # phase47-otlp-headers-env-injected\n)',
        r'\1' + ENV53_BLOCK,
        content,
        count=1,
    )

# ── 8f4: Phase 53 (CFG-01/D-02) — TIDE_VERIFIER_MODEL env injection ─────────
# Adds a guarded TIDE_VERIFIER_MODEL env var on the manager container,
# conditionally emitted IFF subagent.verify.model is non-empty — matches the
# pricing-overrides guard idiom rather than always-emitting an empty env,
# which would shadow cmd/manager/main.go's compiled-in "borrow the task
# executor model" fallback (D-02) with an explicit empty string instead of
# leaving TIDE_VERIFIER_MODEL genuinely unset. Anchored immediately after the
# Phase 53 verifier-image block (the most recent marker).
ENVMODEL53_MARKER = "# phase53-verify-model-env-injected"
ENVMODEL53_BLOCK = """        {{- if .Values.subagent.verify.model }}
        - name: TIDE_VERIFIER_MODEL
          value: {{ .Values.subagent.verify.model | quote }}
        {{- end }}
        # phase53-verify-model-env-injected
"""
if ENVMODEL53_MARKER not in content:
    content = re.sub(
        r'(        # phase53-verifier-image-env-injected\n)',
        r'\1' + ENVMODEL53_BLOCK,
        content,
        count=1,
    )

# ── 8i: Phase 54 (MIG-03/D-02) — TIDE_DEFAULT_VENDOR_* per-level env ────────
# Adds the four TIDE_DEFAULT_VENDOR_{MILESTONE,PHASE,PLAN,TASK} env vars on
# the manager container — the chart tier of the vendor three-tier mirror of
# Model (D-02). Unconditional, exactly mirroring the TIDE_DEFAULT_MODEL_*
# block's own always-emit shape (not the guarded TIDE_VERIFIER_MODEL idiom):
# per-level chart vendor first, falling back to subagent.defaults.vendor,
# falling back to the compiled "anthropic" literal — the same fallback
# cmd/manager/env.go's resolvePerLevelVendors applies when the env var is
# absent entirely, so a default render and an absent-env-var manager startup
# resolve identically (byte-identical-to-today requirement). Anchored
# immediately after the Phase 3 per-level MODEL block (before the Phase 4
# OTel block) so the vendor env sits alongside its model sibling.
ENV54VENDOR_MARKER = "# phase54-vendor-env-injected"
ENV54VENDOR_BLOCK = """        - name: TIDE_DEFAULT_VENDOR_MILESTONE
          value: "{{ .Values.subagent.levels.milestone.vendor | default .Values.subagent.defaults.vendor | default \"anthropic\" }}"
        - name: TIDE_DEFAULT_VENDOR_PHASE
          value: "{{ .Values.subagent.levels.phase.vendor | default .Values.subagent.defaults.vendor | default \"anthropic\" }}"
        - name: TIDE_DEFAULT_VENDOR_PLAN
          value: "{{ .Values.subagent.levels.plan.vendor | default .Values.subagent.defaults.vendor | default \"anthropic\" }}"
        - name: TIDE_DEFAULT_VENDOR_TASK
          value: "{{ .Values.subagent.levels.task.vendor | default .Values.subagent.defaults.vendor | default \"anthropic\" }}"
        # phase54-vendor-env-injected
"""
if ENV54VENDOR_MARKER not in content:
    content = re.sub(
        r'(        # phase3-env-injected\n)',
        r'\1' + ENV54VENDOR_BLOCK,
        content,
        count=1,
    )

# ── 8j: Phase 54 (D-08) — TIDE_VERIFIER_VENDOR env injection ────────────────
# Adds a guarded TIDE_VERIFIER_VENDOR env var on the manager container,
# conditionally emitted IFF subagent.verify.vendor is non-empty — exactly
# mirrors the ENVMODEL53_BLOCK guard idiom above (empty = genuinely unset,
# not an explicit empty string that would shadow resolveVerifierVendor's
# authoring-tier fallback). Anchored immediately after the Phase 53
# TIDE_VERIFIER_MODEL block (the most recent marker) so the verify tier's
# vendor/model knobs sit together.
ENVVENDOR54_MARKER = "# phase54-verify-vendor-env-injected"
ENVVENDOR54_BLOCK = """        {{- if .Values.subagent.verify.vendor }}
        - name: TIDE_VERIFIER_VENDOR
          value: {{ .Values.subagent.verify.vendor | quote }}
        {{- end }}
        # phase54-verify-vendor-env-injected
"""
if ENVVENDOR54_MARKER not in content:
    content = re.sub(
        r'(        # phase53-verify-model-env-injected\n)',
        r'\1' + ENVVENDOR54_BLOCK,
        content,
        count=1,
    )

# ── 8k: Phase 56 (FAN-02) — TIDE_FANOUT_* rails env injection ───────────────
# Adds TIDE_FANOUT_MAXSHAPE_TASK and TIDE_FANOUT_AGGREGATE_CAP env vars on the
# manager container. Read by cmd/manager/env.go's resolveFanoutDefaults
# (atoiOrDefault, compiled fallbacks 5/10) and threaded into
# controller.FanoutDefaults, the last-fallback tier of ResolveTidepoolRails.
# Unconditional, mirroring the TIDE_DEFAULT_MODEL_* block's always-emit shape:
# per-level chart maxShape falls back to fanout.defaults.maxShape, matching
# the same template-fallback idiom the subagent model env uses. Anchored
# immediately after the Phase 54 verify-vendor block (the most recent marker).
ENV56FANOUT_MARKER = "# phase56-fanout-env-injected"
ENV56FANOUT_BLOCK = """        - name: TIDE_FANOUT_MAXSHAPE_TASK
          value: "{{ .Values.fanout.levels.task.maxShape | default .Values.fanout.defaults.maxShape | default 5 }}"
        - name: TIDE_FANOUT_AGGREGATE_CAP
          value: "{{ .Values.fanout.defaults.aggregateCap | default 10 }}"
        # phase56-fanout-env-injected
"""
if ENV56FANOUT_MARKER not in content:
    content = re.sub(
        r'(        # phase54-verify-vendor-env-injected\n)',
        r'\1' + ENV56FANOUT_BLOCK,
        content,
        count=1,
    )

# ── 8l: Phase 57 (MIG-01) — TIDE_EGRESS_PROXY_ENDPOINT env injection ────────
# Adds a guarded TIDE_EGRESS_PROXY_ENDPOINT env var on the manager container,
# read by cmd/manager/main.go via envOrDefault and threaded into
# PlannerReconcilerDeps/TaskReconcilerDeps/systemloop.ExperimentDeps'
# EgressProxyEndpoint field (plan 57-10), consumed by BuildJobSpec to stamp
# HTTPS_PROXY/HTTP_PROXY/NO_PROXY on dispatch pods. Conditionally emitted IFF
# subagent.egress.enabled — matches the guarded TIDE_VERIFIER_MODEL/
# TIDE_VERIFIER_VENDOR idiom above (empty = genuinely unset, not an explicit
# empty string). Value is built from plan 57-09's egress-proxy Service name
# (`{{ include "tide.fullname" . }}-egress-proxy`, resolvable cluster-wide via
# .Release.Namespace) and subagent.egress.proxy.port. Anchored immediately
# after the Phase 53 verifier-image block (the nearest prior marker) so the
# verify-tier and egress knobs are easy to find together.
ENV57EGRESS_MARKER = "# phase57-egress-proxy-endpoint-injected"
ENV57EGRESS_BLOCK = """        {{- if .Values.subagent.egress.enabled }}
        - name: TIDE_EGRESS_PROXY_ENDPOINT
          value: "http://{{ include \"tide.fullname\" . }}-egress-proxy.{{ .Release.Namespace }}.svc.cluster.local:{{ .Values.subagent.egress.proxy.port | default 3128 }}"
        {{- end }}
        # phase57-egress-proxy-endpoint-injected
"""
if ENV57EGRESS_MARKER not in content:
    content = re.sub(
        r'(        # phase53-verifier-image-env-injected\n)',
        r'\1' + ENV57EGRESS_BLOCK,
        content,
        count=1,
    )

# ── 8g: podAnnotations passthrough on the manager pod template ───────────────
# helmify emits only the static `kubectl.kubernetes.io/default-container: manager`
# annotation on the pod template and drops any operator-supplied podAnnotations.
# Inject a `{{- with .Values.controllerManager.manager.podAnnotations }}` block
# immediately after that line so Helm renders controllerManager.manager.podAnnotations
# (e.g. the controller-args hash used to force a manager rollout on chart changes).
# Idempotent: keyed on the podAnnotations Values path already being present.
PODANN_MARKER = "with .Values.controllerManager.manager.podAnnotations"
PODANN_BLOCK = """        {{- with .Values.controllerManager.manager.podAnnotations }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
"""
if PODANN_MARKER not in content:
    # Anchor: the static default-container annotation line (8-space indent).
    content = re.sub(
        r'(        kubectl\.kubernetes\.io/default-container: manager\n)',
        r'\1' + PODANN_BLOCK,
        content,
        count=1,
    )

with open(path, 'w') as f:
    f.write(content)

print("OK: deployment.yaml Phase 2 + Phase 3 + Phase 4 fields injected (idempotent)")
PYEOF
fi

echo "OK: charts/tide/ augmented with project-specific values + ConfigMap template"
