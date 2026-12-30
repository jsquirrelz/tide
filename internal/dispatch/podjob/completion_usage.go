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

package podjob

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"

	batchv1 "k8s.io/api/batch/v1"

	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// UnknownCompletionUsage retains the dispatch-time reservation when a completed
// Job has no receipt, unless every validated pin guarantees a zero cost.
// Jobs must belong to one dispatch reservation. Panel seats repeat the whole
// shared estimate, but each pinned endpoint contributes its own minimum reserve.
// The caller must verify the source, attempt and terminal state of that cohort.
func UnknownCompletionUsage(jobs []*batchv1.Job) (dispatch.Usage, error) {
	u := dispatch.Usage{CostUnknown: true, CostSource: "reservation-unsettled"}
	allFree := len(jobs) > 0
	var endpointFloor int64
	for i, job := range jobs {
		if job == nil {
			return dispatch.Usage{}, errors.New("missing Job for unknown completion usage")
		}
		if raw := job.Labels["tideproject.k8s/estimated-cost"]; raw != "" {
			cents, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || cents < 0 {
				return dispatch.Usage{}, errors.New("invalid Job reservation estimate")
			}
			u.EstimatedCostCents = max(u.EstimatedCostCents, cents)
		}
		var e dispatch.InferenceEndpoint
		if raw := job.Annotations[EndpointAnnotation]; raw != "" {
			if err := json.Unmarshal([]byte(raw), &e); err != nil {
				return dispatch.Usage{}, errors.New("invalid pinned completion endpoint")
			}
			if err := e.ValidateResolved(job.Namespace); err != nil || job.Labels[EndpointLabel] != e.Name {
				return dispatch.Usage{}, errors.New("invalid pinned completion endpoint identity")
			}
			if e.ReserveCents > math.MaxInt64-endpointFloor {
				return dispatch.Usage{}, errors.New("completion endpoint reservation overflow")
			}
			endpointFloor += e.ReserveCents
		} else if job.Labels[EndpointLabel] != "" {
			return dispatch.Usage{}, errors.New("missing pinned completion endpoint")
		}
		allFree = allFree && e.FixedZeroRate()
		if i == 0 {
			u.EndpointName, u.EndpointDigest = e.Name, e.Digest
		} else if u.EndpointName != e.Name || u.EndpointDigest != e.Digest {
			u.EndpointName, u.EndpointDigest = "", ""
			u.CostSource = "mixed-endpoints"
		}
	}
	if allFree {
		u.CostUnknown, u.EstimatedCostCents, u.CostSource = false, 0, "endpoint-fixed-rate"
		return u, nil
	}
	u.EstimatedCostCents = max(u.EstimatedCostCents, endpointFloor)
	if u.EstimatedCostCents == 0 {
		// Historical legacy Jobs may have no estimate. Preserve uncertainty;
		// zero here is unquantified usage, not a known free provider response.
		u.CostSource = "reservation-unavailable"
	}
	return u, nil
}
