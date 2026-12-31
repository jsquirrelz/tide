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
	"crypto/sha256"
	"fmt"
	"regexp"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

const (
	admissionTimingPlannerRole  = "planner"
	admissionTimingExecutorRole = "executor"
	admissionTimingCheckRole    = "check"
	admissionTimingOutcomeRole  = "outcome"
)

var admissionTimingUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Debug verbosity opts in for this dispatch only. Correlation contains UUIDs and
// a digest of attempt identity, never names, free-form log context or payloads.
func admissionTimingContext(ctx context.Context, role string, object client.Object) context.Context {
	logger := log.FromContext(ctx).V(1)
	if !logger.Enabled() && role != admissionTimingExecutorRole && role != admissionTimingCheckRole {
		return ctx
	}
	switch role {
	case admissionTimingPlannerRole, admissionTimingExecutorRole, admissionTimingCheckRole, admissionTimingOutcomeRole:
	default:
		return ctx
	}
	uid, attempt := "", ""
	switch o := object.(type) {
	case *tidev1.Stage:
		if o != nil {
			uid = string(o.UID)
			if role == admissionTimingPlannerRole && o.Status.PlannerExecution != nil {
				attempt = o.Status.PlannerExecution.ID
			}
			if role == admissionTimingOutcomeRole && o.Status.VerificationExecution != nil {
				attempt = o.Status.VerificationExecution.ID
			}
		}
	case *tidev1.Task:
		if o != nil {
			uid = string(o.UID)
			if role == admissionTimingExecutorRole && o.Status.StageExecution != nil {
				attempt = o.Status.StageExecution.ID
			}
			if role == admissionTimingCheckRole && o.Status.StageCheckExecution != nil {
				attempt = o.Status.StageCheckExecution.ID
			}
		}
	}
	if !admissionTimingUID.MatchString(uid) {
		uid = ""
	}
	digest := ""
	if attempt != "" {
		digest = fmt.Sprintf("%x", sha256.Sum256([]byte(attempt)))
	}
	return stageadmission.WithAdmissionTiming(ctx, func(event stageadmission.AdmissionTiming) {
		target := logger
		if !logger.Enabled() && event.Seconds >= 5 {
			target = log.FromContext(ctx)
		}
		target.Info("admission operation completed", "role", role, "objectUID", uid, "attemptDigest", digest, "operation", event.Operation, "status", event.Status, "elapsedSeconds", event.Seconds, "inclusiveNonAdditive", true)
	})
}

func timedAdmissionPair[A, B any](ctx context.Context, operation string, work func() (A, B, error)) (a A, b B, err error) {
	defer stageadmission.BeginAdmission(ctx, operation)(&err)
	return work()
}
