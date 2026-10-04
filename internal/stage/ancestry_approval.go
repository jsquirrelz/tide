package stage

import (
	"context"
	"fmt"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VerifyTaskRequiredApprovals observes current approval for every containing
// Stage, including the immediate parent. Seals and execution gates are separate.
func VerifyTaskRequiredApprovals(ctx context.Context, reader client.Reader, task *tidev1.Task) error {
	if task == nil || task.UID == "" || task.ResourceVersion == "" {
		return fmt.Errorf("task approval requires observed identity and resource version")
	}
	ancestry, err := ReadTaskAncestry(ctx, reader, task)
	if err != nil {
		return err
	}
	if err := CheckRequiredApprovals(ancestry); err != nil {
		return err
	}
	return fenceTaskApprovalAncestry(ctx, reader, task, ancestry)
}

func fenceTaskApprovalAncestry(ctx context.Context, reader client.Reader, task *tidev1.Task, ancestry *Ancestry) error {
	objects := make([]client.Object, 0, len(ancestry.Stages)+2)
	objects = append(objects, task, ancestry.Project)
	for _, scope := range ancestry.Stages {
		objects = append(objects, scope)
	}
	for _, expected := range objects {
		current := expected.DeepCopyObject().(client.Object)
		if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), current); err != nil {
			return err
		}
		if current.GetUID() != expected.GetUID() || current.GetResourceVersion() != expected.GetResourceVersion() || !current.GetDeletionTimestamp().IsZero() {
			return fmt.Errorf("task approval ancestry changed during verification")
		}
	}
	return nil
}

// CheckRequiredApprovals checks each Stage against policy resolved at that
// Stage, so a descendant override cannot waive its ancestor's approval. This
// checks snapshots only; callers must fence the ancestry before acting.
func CheckRequiredApprovals(ancestry *Ancestry) error {
	if ancestry == nil || ancestry.Project == nil {
		return fmt.Errorf("approval verification requires Project ancestry")
	}
	for _, scope := range ancestry.Stages {
		if scope == nil {
			return fmt.Errorf("approval verification requires Stage ancestry")
		}
	}
	layers := ancestry.PolicyLayers()
	for n, scope := range ancestry.Stages {
		policy := ResolvePolicy(layers[:n+2]...)
		if err := ValidatePolicy(policy.Policy); err != nil {
			return err
		}
		digest, err := PolicyDigest(policy)
		if err != nil {
			return err
		}
		if *policy.Policy.Approval.Mode == approvalModeRequired && !ApprovalMatches(scope, digest) {
			return fmt.Errorf("stage %s: %w", scope.Name, ErrApprovalRequired)
		}
	}
	return nil
}
