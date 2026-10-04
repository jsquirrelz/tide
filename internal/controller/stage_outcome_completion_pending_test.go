package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageOutcomeCompletionPendingWaitsForRetainedInput(t *testing.T) {
	r, p, s, _ := terminalSyntheticOutcome(t)
	ctx := context.Background()
	base := r.Client
	fault := &outcomeCompletionFault{Client: base, boundary: "pending", after: true, failure: errors.New("synthetic pending response lost")}
	r.Client, r.APIReader = fault, fault
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
	if _, err := r.Reconcile(ctx, request); !errors.Is(err, fault.failure) {
		t.Fatal(err)
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	if p.Status.Budget.PendingUsage == nil || s.Status.VerificationExecution.Settled {
		t.Fatal("pending cut did not retain interrupted accounting")
	}
	hash := s.Status.VerificationExecution.Input.Commit
	object := filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "repo.git", "objects", hash[:2], hash[2:])
	if err := os.Rename(object, filepath.Join(t.TempDir(), "unavailable-input-object")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reconcile(ctx, request); err == nil {
		t.Fatal("missing retained input did not hold recovery")
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	if p.Status.Budget.PendingUsage == nil || s.Status.VerificationExecution.Settled {
		t.Fatal("missing retained input advanced pending accounting")
	}
}
