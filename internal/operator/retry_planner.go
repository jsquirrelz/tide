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

package operator

import (
	"context"
	"fmt"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type PlannerRetryOptions struct {
	UID, ProjectUID, ExecutionID string
	DryRun                       bool
}

func (o PlannerRetryOptions) Target(target string) (string, error) {
	name, ok := strings.CutPrefix(target, "stage/")
	if !ok || len(validation.IsDNS1123Subdomain(name)) != 0 || o.UID == "" || o.ProjectUID == "" || o.ExecutionID == "" {
		return "", fmt.Errorf("tide: retry-planner requires stage/name, --expected-uid, --project-uid and --execution-id")
	}
	return name, nil
}

// RequestPlannerRetry records intent only. The controller authenticates the
// failed receipt and rechecks admission under the Project lease.
func RequestPlannerRetry(ctx context.Context, c client.Client, ns, target string, o PlannerRetryOptions) error {
	name, err := o.Target(target)
	if err != nil {
		return err
	}
	if ns == "" {
		return fmt.Errorf("tide: planner retry requires a namespace")
	}
	fence := func(s *tidev1.Stage) error {
		if string(s.UID) != o.UID || s.Spec.ProjectRef.UID != o.ProjectUID || !s.DeletionTimestamp.IsZero() {
			return fmt.Errorf("tide: Stage or Project identity changed")
		}
		return nil
	}
	return WriteFenced(ctx, c, client.ObjectKey{Namespace: ns, Name: name}, fence, func(s *tidev1.Stage) error {
		if s.Annotations[stage.RetryPlannerAnnotation] == o.ExecutionID {
			return nil
		}
		if !stage.PlannerRetryEligible(s, o.ExecutionID) {
			return fmt.Errorf("tide: expected the settled failed first root planner, with no proposed or admitted plan")
		}
		if o.DryRun {
			return nil
		}
		before := s.DeepCopy()
		if s.Annotations == nil {
			s.Annotations = map[string]string{}
		}
		s.Annotations[stage.RetryPlannerAnnotation] = o.ExecutionID
		return c.Patch(ctx, s, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
	})
}
