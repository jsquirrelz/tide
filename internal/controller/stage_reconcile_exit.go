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
	"time"

	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	ctrl "sigs.k8s.io/controller-runtime"
)

// A parked outcome waits for an operator or watched change. The backstop only
// covers a remedy that lands on an object this reconciler does not watch.
const parkedBackstop = 5 * time.Minute

// reconcileExit keeps a reconcile that ended in a declared outcome (a wait or
// a parked hold, alone) out of controller-runtime's exponential error backoff.
// An outcome joined with any other failure stays an error, and an error
// returns no result: controller-runtime would ignore it and warn.
func reconcileExit(result ctrl.Result, err error) (ctrl.Result, error) {
	o, ok := stageadmission.OutcomeOf(err)
	if !ok {
		if err != nil {
			return ctrl.Result{}, err
		}
		return result, nil
	}
	if o.After == 0 {
		return ctrl.Result{RequeueAfter: parkedBackstop}, nil
	}
	return ctrl.Result{RequeueAfter: o.After}, nil
}
