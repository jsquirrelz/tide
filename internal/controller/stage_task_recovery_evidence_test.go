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
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

// Explicit qualification capture includes immutable identities and observed
// API status, never container environment/arguments or signing credentials.
func retainStageTaskRecoveryEvidence(scenario string, task *tidev1.Task, project *tidev1.Project, job *batchv1.Job, pod *corev1.Pod, archive *tidev1.StageArtifactRef) {
	dir := os.Getenv("TIDE_STAGE_TASK_RECOVERY_EVIDENCE_DIR")
	if dir == "" {
		return
	}
	record := map[string]any{
		"qualification": "envtest API and real Git; synthetic Job status/output; no running executor or inference",
		"scenario":      scenario,
		"project":       map[string]any{"name": project.Name, "namespace": project.Namespace, "uid": project.UID, "resourceVersion": project.ResourceVersion, "budget": project.Status.Budget, "conditions": project.Status.Conditions},
		"task":          map[string]any{"name": task.Name, "uid": task.UID, "resourceVersion": task.ResourceVersion, "project": task.Spec.ProjectRef, "parent": task.Spec.StageRef, "execution": task.Status.StageExecution},
		"job":           map[string]any{"name": job.Name, "uid": job.UID, "resourceVersion": job.ResourceVersion, "suspended": job.Spec.Suspend, "deleting": job.DeletionTimestamp, "status": job.Status},
		"archive":       archive,
	}
	if pod != nil {
		record["pod"] = map[string]any{"name": pod.Name, "uid": pod.UID, "resourceVersion": pod.ResourceVersion, "owners": pod.OwnerReferences, "status": pod.Status}
	}
	raw, err := json.MarshalIndent(record, "", "  ")
	Expect(err).NotTo(HaveOccurred())
	Expect(os.MkdirAll(dir, 0755)).To(Succeed())
	name := "stage-task-" + strings.ReplaceAll(scenario, " ", "-") + "-" + string(task.UID) + ".json"
	file, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	Expect(err).NotTo(HaveOccurred(), "qualification snapshots must never overwrite an earlier capture")
	_, err = file.Write(append(raw, '\n'))
	Expect(err).NotTo(HaveOccurred())
	Expect(file.Close()).To(Succeed())
}
