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

// promotion.go — the SC2 tested one-step ApplyPromotion/ApplyRollback pair
// (55-06 Task 1). "Evidence is necessary, human approval is sufficient" —
// this file is where an approved SystemExperiment's candidate becomes an
// applied change, and where reverting it is a recorded lookup, never a
// re-derivation (Pattern 4, RESEARCH.md).
package systemloop

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// promotionMechanismLevelsPatch / promotionMechanismGit mirror
// PromotionRecord.Mechanism's CEL enum (levelsPatch;git) exactly.
const (
	promotionMechanismLevelsPatch = "levelsPatch"
	promotionMechanismGit         = "git"
)

// ApplyPromotion applies exp's approved candidate. For a config/runtime-kind
// candidate this is a live Spec.Subagent.Levels.<level>.<field> patch on
// project; for a template/prompt-kind candidate it is a RECORDED decision
// only (RESEARCH.md Pitfall 3: neither has a live toggle — the compiled-in
// embed.FS ships exactly one active template/prompt version — apply is
// merging the candidate's commit, never a cluster write).
//
// Record-before-apply ordering (T-55-20): for the levelsPatch path, the
// PromotionRecord is written to exp.Status.Promotion FIRST, and the Project
// spec is patched SECOND. A crash between the two leaves a RECORDED intent
// on the experiment — never an unrecorded spec mutation with no paper
// trail. The reconciler's own idempotency guard (skip re-calling
// ApplyPromotion once exp.Status.Promotion is already set) is what keeps a
// later retry from re-deriving PreviousValue off an already-mutated Project
// spec — see experiment_controller.go's AwaitingApproval arm.
func ApplyPromotion(
	ctx context.Context,
	c client.Client,
	exp *tideprojectv1alpha3.SystemExperiment,
	candidate *tideprojectv1alpha3.SystemCandidate,
	project *tideprojectv1alpha3.Project,
) error {
	return applyPromotion(ctx, c, exp, candidate.Spec.Kind, candidate.Spec.Target,
		fmt.Sprintf("candidate %q", candidate.Name), project)
}

// ApplyPromotionFromSnapshot applies the dispatch-time snapshot recorded on
// exp.Status (CandidateKind/CandidateTarget) — the anti-bait-and-switch
// promotion path: the live SystemCandidate is never re-read at approval
// time, so a candidate mutated between the AwaitingApproval park and the
// human approve cannot ride through the gate on evidence that never covered
// it. "Evidence is necessary" holds for what actually lands.
func ApplyPromotionFromSnapshot(
	ctx context.Context,
	c client.Client,
	exp *tideprojectv1alpha3.SystemExperiment,
	project *tideprojectv1alpha3.Project,
) error {
	return applyPromotion(ctx, c, exp, exp.Status.CandidateKind, exp.Status.CandidateTarget,
		fmt.Sprintf("experiment %q dispatch-time snapshot", exp.Name), project)
}

// applyPromotion is the shared kind-switched core of ApplyPromotion /
// ApplyPromotionFromSnapshot; subject names the promotion source in errors.
func applyPromotion(
	ctx context.Context,
	c client.Client,
	exp *tideprojectv1alpha3.SystemExperiment,
	kind string,
	target *tideprojectv1alpha3.PromotionTarget,
	subject string,
	project *tideprojectv1alpha3.Project,
) error {
	now := metav1.Now()

	switch kind {
	case "template", "prompt":
		return recordPromotion(ctx, c, exp, &tideprojectv1alpha3.PromotionRecord{
			Mechanism: promotionMechanismGit,
			AppliedAt: &now,
		})

	case "config", "runtime":
		if target == nil {
			return fmt.Errorf("promotion: %s of kind %q has no promotion target", subject, kind)
		}

		levelPtr, lErr := levelConfigPointer(&project.Spec.Subagent.Levels, target.Level)
		if lErr != nil {
			return lErr
		}
		if *levelPtr == nil {
			*levelPtr = &tideprojectv1alpha3.LevelConfig{}
		}
		oldValue, gErr := getLevelField(*levelPtr, target.Field)
		if gErr != nil {
			return gErr
		}
		var previous *string
		if oldValue != "" {
			v := oldValue
			previous = &v
		}

		record := &tideprojectv1alpha3.PromotionRecord{
			AppliedAt:     &now,
			Mechanism:     promotionMechanismLevelsPatch,
			Level:         target.Level,
			Field:         target.Field,
			Value:         target.Value,
			PreviousValue: previous,
		}

		// Step 1: record the intent (status patch) BEFORE touching the spec.
		if rErr := recordPromotion(ctx, c, exp, record); rErr != nil {
			return rErr
		}

		// Step 2: apply — patch the SAME tier the record above just named.
		projPatch := client.MergeFrom(project.DeepCopy())
		if sErr := setLevelField(*levelPtr, target.Field, target.Value); sErr != nil {
			return sErr
		}
		return c.Patch(ctx, project, projPatch)

	default:
		return fmt.Errorf("promotion: unknown SystemCandidate kind %q (%s)", kind, subject)
	}
}

// ReapplyPromotion re-applies exp's recorded PromotionRecord to project —
// the retry half of ApplyPromotion's record-before-apply ordering. A crash
// (or failed Project patch) between the record write and the spec patch
// leaves a recorded intent whose apply never landed; the reconciler's
// idempotency guard must skip only the RECORD step on retry, never the
// APPLY step. This function patches Project.Spec strictly FROM THE RECORD
// (Level/Field/Value — PreviousValue is never re-derived off the live
// spec), so it is idempotent whether or not the first attempt's patch
// landed. A git-mechanism record is a no-op — that mechanism never writes
// the cluster (RESEARCH.md Pitfall 3).
func ReapplyPromotion(
	ctx context.Context,
	c client.Client,
	exp *tideprojectv1alpha3.SystemExperiment,
	project *tideprojectv1alpha3.Project,
) error {
	record := exp.Status.Promotion
	if record == nil {
		return fmt.Errorf("promotion: re-apply requested but SystemExperiment %q has no recorded Promotion", exp.Name)
	}
	if record.Mechanism != promotionMechanismLevelsPatch {
		return nil
	}
	levelPtr, lErr := levelConfigPointer(&project.Spec.Subagent.Levels, record.Level)
	if lErr != nil {
		return lErr
	}
	projPatch := client.MergeFrom(project.DeepCopy())
	if *levelPtr == nil {
		*levelPtr = &tideprojectv1alpha3.LevelConfig{}
	}
	if sErr := setLevelField(*levelPtr, record.Field, record.Value); sErr != nil {
		return sErr
	}
	return c.Patch(ctx, project, projPatch)
}

// ApplyRollback reverts exp's applied promotion using ONLY the
// PromotionRecord recorded at promotion time — never a re-derivation
// (T-55-19: the partial-rollback threat is mitigated by construction, since
// rollback reads back the exact Level/Field/PreviousValue promotion wrote).
// Persists exp.Status.RolledBackAt via its OWN status patch — mirroring
// ApplyPromotion's self-contained recordPromotion — rather than leaving it
// as an in-memory-only mutation for the caller to fold into a later patch:
// an intervening non-status Patch call on exp (e.g. the caller's own
// annotation-consume write) has its API response overwrite the in-memory
// object with the last-known SERVER state, which would silently clobber an
// unpersisted field back to its pre-mutation value. Returns a
// human-readable message the caller surfaces on the RolledBack condition.
func ApplyRollback(
	ctx context.Context,
	c client.Client,
	exp *tideprojectv1alpha3.SystemExperiment,
	project *tideprojectv1alpha3.Project,
) (string, error) {
	record := exp.Status.Promotion
	if record == nil {
		return "", fmt.Errorf("promotion: rollback requested but SystemExperiment %q has no recorded Promotion", exp.Name)
	}

	var message string
	switch record.Mechanism {
	case promotionMechanismGit:
		// RESEARCH.md Pitfall 3: no cluster write — rollback of a
		// template/prompt promotion is a git revert of the merged commit
		// plus a redeploy, regression-proven by the existing
		// internal/eval golden/ratchet suite, never a live toggle here.
		message = fmt.Sprintf(
			"template/prompt promotion (candidate version %s) recorded via git — revert the merged commit and redeploy to complete rollback; the internal/eval golden/ratchet suite proves the regression",
			exp.Status.CandidateVersion,
		)

	case promotionMechanismLevelsPatch:
		levelPtr, lErr := levelConfigPointer(&project.Spec.Subagent.Levels, record.Level)
		if lErr != nil {
			return "", lErr
		}
		if *levelPtr == nil {
			*levelPtr = &tideprojectv1alpha3.LevelConfig{}
		}
		restored := ""
		if record.PreviousValue != nil {
			restored = *record.PreviousValue
		}

		projPatch := client.MergeFrom(project.DeepCopy())
		if sErr := setLevelField(*levelPtr, record.Field, restored); sErr != nil {
			return "", sErr
		}
		// Collapse back to a nil tier when every field is zero-value — the
		// byte-identical round-trip requirement (a nil-tier promotion must
		// restore to a nil tier, not an allocated-but-empty LevelConfig{}).
		if isZeroLevelConfig(*levelPtr) {
			*levelPtr = nil
		}
		if pErr := c.Patch(ctx, project, projPatch); pErr != nil {
			return "", pErr
		}
		message = fmt.Sprintf("rolled back Levels.%s.%s to its pre-promotion value", record.Level, record.Field)

	default:
		return "", fmt.Errorf("promotion: unknown PromotionRecord.Mechanism %q", record.Mechanism)
	}

	statusPatch := client.MergeFrom(exp.DeepCopy())
	now := metav1.Now()
	exp.Status.RolledBackAt = &now
	if pErr := c.Status().Patch(ctx, exp, statusPatch); pErr != nil {
		return "", pErr
	}
	// OBS-06 D-15/D-62-05b: emitted immediately after the durable
	// RolledBackAt patch lands — mirrors recordPromotion's own
	// patch-then-emit ordering for the "promote" verb.
	synthesizePromotionSpan(ctx, c, exp, "rollback", record)
	return message, nil
}

// recordPromotion writes record to exp.Status.Promotion via a status patch —
// the "record" half of ApplyPromotion's record-before-apply ordering. This
// is the SHARED durable write point for BOTH the config/runtime
// (levelsPatch) and template/prompt (git) promotion kinds — applyPromotion
// calls it from both branches — so it is the single OBS-06 D-15/D-62-05b
// emission site for every "promote" span: emitted immediately after a
// successful patch, never before (an unpersisted promotion is not yet a
// durable decision).
func recordPromotion(ctx context.Context, c client.Client, exp *tideprojectv1alpha3.SystemExperiment, record *tideprojectv1alpha3.PromotionRecord) error {
	patch := client.MergeFrom(exp.DeepCopy())
	exp.Status.Promotion = record
	if pErr := c.Status().Patch(ctx, exp, patch); pErr != nil {
		return pErr
	}
	synthesizePromotionSpan(ctx, c, exp, "promote", record)
	return nil
}

// levelConfigPointer resolves the address of the Levels.<level> pointer
// field so callers can both read and reassign it (including collapsing it
// back to nil on rollback). Field/Level enums are restricted at the CRD
// layer (PromotionTarget's kubebuilder Enum markers); the default branch
// here is a defensive fail-closed guard for callers that bypass CRD
// admission (e.g. fake-client unit tests) — never a silent no-op.
func levelConfigPointer(levels *tideprojectv1alpha3.LevelOverrides, level string) (**tideprojectv1alpha3.LevelConfig, error) {
	switch level {
	case "milestone":
		return &levels.Milestone, nil
	case "phase":
		return &levels.Phase, nil
	case "plan":
		return &levels.Plan, nil
	case "task":
		return &levels.Task, nil
	default:
		return nil, fmt.Errorf("promotion: unknown PromotionTarget.Level %q", level)
	}
}

// getLevelField / setLevelField route the three patchable LevelConfig
// fields (PromotionTarget.Field's CEL enum: model;vendor;image). An unknown
// field is always an error — never a silent no-op (same defensive rationale
// as levelConfigPointer above).
func getLevelField(cfg *tideprojectv1alpha3.LevelConfig, field string) (string, error) {
	switch field {
	case "model":
		return cfg.Model, nil
	case "vendor":
		return cfg.Vendor, nil
	case "image":
		return cfg.Image, nil
	default:
		return "", fmt.Errorf("promotion: unknown PromotionTarget.Field %q", field)
	}
}

func setLevelField(cfg *tideprojectv1alpha3.LevelConfig, field, value string) error {
	switch field {
	case "model":
		cfg.Model = value
	case "vendor":
		cfg.Vendor = value
	case "image":
		cfg.Image = value
	default:
		return fmt.Errorf("promotion: unknown PromotionTarget.Field %q", field)
	}
	return nil
}

// isZeroLevelConfig reports whether cfg carries no override at all — the
// rollback collapse-to-nil check (a nil-tier promotion must round-trip back
// to a nil tier, not an allocated-but-empty *LevelConfig).
func isZeroLevelConfig(cfg *tideprojectv1alpha3.LevelConfig) bool {
	return cfg.Model == "" && cfg.Vendor == "" && cfg.Image == "" && len(cfg.Params) == 0
}
