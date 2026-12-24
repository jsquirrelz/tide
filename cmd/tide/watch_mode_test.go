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

package main

import (
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestWatchStageProjectConditions(t *testing.T) {
	project := makeProject("example")
	project.UID = "one"
	project.Generation = 2
	project.Spec.TopologyMode = tidev1.TopologyModeStages
	project.Status.Conditions = []metav1.Condition{
		{Type: "StageReady", Status: metav1.ConditionTrue, Reason: "StageProjectAccepted", ObservedGeneration: 2},
		{Type: "StageAdmissionEnabled", Status: metav1.ConditionFalse, Reason: "DisabledByManager", ObservedGeneration: 2},
		{Type: "StageDispatchEnabled", Status: metav1.ConditionTrue, Reason: "EnabledByManager", ObservedGeneration: 2},
	}
	check := func(want string) {
		t.Helper()
		c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(project.DeepCopy()).Build()
		if got := readAndRender(t.Context(), c, project.Namespace, project.Name); got != want {
			t.Errorf("watch output %q, want %q", got, want)
		}
	}
	check("default/example uid=one topology=stages ready=True(StageProjectAccepted) admission=False(DisabledByManager) dispatch=True(EnabledByManager)")
	project.UID = "two"
	project.Generation++
	project.Status.Conditions = project.Status.Conditions[:2]
	project.Status.Conditions[0] = metav1.Condition{Type: "StageReady", Status: metav1.ConditionFalse, Reason: "StageRuntimeUnavailable", ObservedGeneration: 3}
	check("default/example uid=two topology=stages ready=False(StageRuntimeUnavailable) admission=Unknown dispatch=Unknown")
	project.Status.Conditions = append(project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: "StageVerificationBlocked", Message: "Review\ntide resume task/check --revision 2", ObservedGeneration: 3})
	check("default/example uid=two topology=stages ready=False(StageRuntimeUnavailable) admission=Unknown dispatch=Unknown Review tide resume task/check --revision 2")
	project.Status.Conditions[2].Status = metav1.ConditionFalse
	check("default/example uid=two topology=stages ready=False(StageRuntimeUnavailable) admission=Unknown dispatch=Unknown")
	project.Spec.TopologyMode = ""
	check("default/example uid=two topology=legacy unsupported(LegacyTopologyUnsupported) — recreate with spec.topologyMode: stages")
}
