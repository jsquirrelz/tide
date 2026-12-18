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
	"errors"
	"time"

	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	ctrl "sigs.k8s.io/controller-runtime"
)

// leaseContentionExit keeps a reconcile that only lost the Project admission
// Lease out of controller-runtime's exponential error backoff. Contention
// joined with any other failure stays an error.
func leaseContentionExit(result ctrl.Result, err error) (ctrl.Result, error) {
	if onlyLeaseContention(err) {
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}
	return result, err
}

func onlyLeaseContention(err error) bool {
	for err != nil {
		if err == stageadmission.ErrAdmissionLeaseBusy { //nolint:errorlint // the sentinel itself, reached through single-cause chains
			return true
		}
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			causes := joined.Unwrap()
			if len(causes) != 1 {
				return false
			}
			err = causes[0]
			continue
		}
		err = errors.Unwrap(err)
	}
	return false
}
