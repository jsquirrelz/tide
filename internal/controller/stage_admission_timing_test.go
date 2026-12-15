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

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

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
					scope, job, dispatchErr := (&StageReconciler{}).dispatchStagePlanner(ctx, nil, "")
					if scope != nil || job != nil {
						t.Fatal("invalid dispatch returned work")
					}
					err = dispatchErr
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

func TestAdmissionTimingLogRejectsPayloads(t *testing.T) {
	sentinel := "TOKEN_SECRET_ARGS_ENV_SENTINEL"
	var records []string
	logger := funcr.New(func(prefix, args string) { records = append(records, prefix+args) }, funcr.Options{Verbosity: 1})
	object := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{UID: "11111111-1111-4111-8111-111111111111", Name: sentinel, Annotations: map[string]string{"secret": sentinel}}, Status: tidev1.StageStatus{PlannerExecution: &tidev1.StagePlannerExecution{ID: sentinel}}}
	ctx := admissionTimingContext(log.IntoContext(context.Background(), logger), "planner", object)
	failure := errors.New(sentinel)
	if err := stageadmission.MeasureAdmissionError(ctx, "job-check", func() error { return failure }); err != failure {
		t.Fatal("error identity changed")
	}
	if len(records) != 1 || strings.Contains(records[0], sentinel) || !strings.Contains(records[0], string(object.UID)) {
		t.Fatalf("unsafe or uncorrelated timing: %v", records)
	}
	object.UID = "TOKEN_SECRET_ARGS_ENV_SENTINEL"
	ctx = admissionTimingContext(log.IntoContext(context.Background(), logger), "planner", object)
	stageadmission.MeasureAdmissionError(ctx, "job-check", func() error { return nil })
	raw, _ := json.Marshal(records)
	if strings.Contains(string(raw), sentinel) {
		t.Fatal("unsafe identifier leaked")
	}
}
