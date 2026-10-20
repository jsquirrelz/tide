package controller

import (
	"context"
	"strings"
	"testing"

	"github.com/go-logr/logr/funcr"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

func TestAdmissionTimingDispatchOptIn(t *testing.T) {
	for _, role := range []string{"planner", "executor", "check", "outcome"} {
		t.Run(role, func(t *testing.T) {
			for _, enabled := range []bool{false, true} {
				var records []string
				verbosity := 0
				if enabled {
					verbosity = 1
				}
				logger := funcr.New(func(prefix, args string) { records = append(records, prefix+args) }, funcr.Options{Verbosity: verbosity})
				ctx := log.IntoContext(context.Background(), logger)
				var err error
				switch role {
				case "planner":
					_, _, err = (&StageReconciler{}).dispatchStagePlanner(ctx, nil, "")
				case "executor":
					_, _, err = (&TaskReconciler{}).dispatchStageTask(ctx, nil)
				case "check":
					_, _, err = (&TaskReconciler{}).dispatchStageTaskCheck(ctx, nil)
				case "outcome":
					_, _, _, err = (&StageReconciler{}).prepareAndDispatchStageOutcome(ctx, nil)
				}
				if err == nil {
					t.Fatal("invalid dispatch accepted")
				}
				if enabled && (len(records) != 1 || !strings.Contains(records[0], "admission operation completed") || !strings.Contains(records[0], `"status"="error"`)) {
					t.Fatalf("missing safe dispatch timing: %v", records)
				}
				if !enabled && len(records) != 0 {
					t.Fatalf("default emitted timing: %v", records)
				}
			}
		})
	}
}
