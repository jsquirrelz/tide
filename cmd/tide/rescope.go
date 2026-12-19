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

// rescope.go — `tide rescope <kind>/<name>` cobra command + testable seam
// (Phase 62 OVR-02). One invocation lands an edited goal artifact (or, for a
// Project, edits OutcomePrompt directly) AND sets the declarative rescope
// marker — in that order, so a rescope can never fire against text that
// failed to land (T-62-09-04).
//
// D-62-09a: for every level below Project, the goal text lives in the
// artifact (MILESTONE.md / PHASE-BRIEF.md / PLAN.md) on the project PVC, not
// in the spec. The CLI has apiserver access only, so it lands the edit via a
// short-lived writer Pod mounting the project PVC — the exact inverse of
// artifact_get_run.go's inspector Pod. D-62-09b: Project rescope is
// different — OutcomePrompt already IS the goal text on the spec, so no Pod
// is spawned; both branches patch the same RescopeMarker shape.
package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// rescopableKinds is the D-05 allow-list: every planner-parent level. Tasks
// are excluded — a Task has no planner beneath it.
var rescopableKinds = []string{"project", "milestone", "phase", "plan"}

// maxGoalFileBytes is the T-62-09-03 DoS cap. A level goal artifact is prose,
// so a low six-figure byte cap is generous while bounding PVC/etcd growth
// (the content also travels base64-encoded inside the writer Pod's env, which
// inflates it by ~33% — still comfortably under a Pod object's etcd size).
const maxGoalFileBytes = 250_000

// artifactFilenameForKind names the *.md file each level's re-run planner
// reads, matching the exact filename its own planner template writes
// (phase_planner.tmpl -> MILESTONE.md is read, not written, by that level —
// see internal/subagent/common/templates/{milestone,phase,plan}_planner.tmpl).
var artifactFilenameForKind = map[string]string{
	"milestone": "MILESTONE.md",
	"phase":     "PHASE-BRIEF.md",
	"plan":      "PLAN.md",
}

// rescopeWriterPodRunner is the testable seam for the writer Pod. Function
// var so tests can inject a fake without a live apiserver (mirrors
// artifact_get_run.go's inspectorPodRunner).
var rescopeWriterPodRunner = defaultRescopeWriterPodRunner

// parseRescopeTarget rejects a task/<name> target with a message naming the
// recovery path (rescope the owning Plan) BEFORE falling through to
// ParseKindName's generic allow-list rejection, per D-05's behavior spec.
func parseRescopeTarget(target string) (KindName, error) {
	if strings.HasPrefix(target, "task/") {
		return KindName{}, fmt.Errorf(
			"tide: %q is not rescopable — Tasks have no planner beneath them; rescope the owning Plan instead",
			target,
		)
	}
	return ParseKindName(target, rescopableKinds...)
}

// rescopeRun is the testable seam for `tide rescope`. Reads and validates
// --goal-file locally first (before any cluster call), resolves the target,
// then either edits OutcomePrompt directly (Project) or lands the edit via a
// writer Pod and patches the RescopeMarker only after that Pod succeeds.
func rescopeRun(
	ctx context.Context, c client.Client, cs kubernetes.Interface,
	ns, target, goalFilePath, note, pvcName string,
	out, errOut io.Writer,
) error {
	kn, err := parseRescopeTarget(target)
	if err != nil {
		return err
	}

	content, err := readGoalFile(goalFilePath)
	if err != nil {
		return err
	}

	obj, err := GetNode(ctx, c, ns, kn)
	if err != nil {
		return err
	}

	if kn.Kind == "project" {
		proj, ok := obj.(*tidev1alpha3.Project)
		if !ok {
			return fmt.Errorf("tide: rescope: unexpected object type %T for project", obj)
		}
		return rescopeProject(ctx, c, proj, content, note, out)
	}

	filename, ok := artifactFilenameForKind[kn.Kind]
	if !ok {
		return fmt.Errorf("tide: rescope: no artifact filename known for kind %q", kn.Kind)
	}
	artifactRelPath := fmt.Sprintf(".tide/planning/%s/%s/%s", kn.Kind, kn.Name, filename)
	if err := validateArtifactPath(artifactRelPath); err != nil {
		return err
	}

	projectUID, err := resolveProjectUIDFor(ctx, c, ns, obj)
	if err != nil {
		return err
	}

	// The marker patch below must never fire unless this succeeds — a
	// rescope must never trigger against text that failed to land (T-62-09-04).
	if err := rescopeWriterPodRunner(ctx, cs, ns, projectUID, artifactRelPath, content, pvcName, errOut); err != nil {
		return fmt.Errorf("tide: rescope %s/%s: writer pod: %w", kn.Kind, kn.Name, err)
	}

	return patchRescopeMarker(ctx, c, obj, kn, note, len(content), out)
}

// readGoalFile reads path locally, rejecting a missing/unreadable file or one
// over maxGoalFileBytes before any cluster call.
func readGoalFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("tide: rescope: cannot read --goal-file %q: %w", path, err)
	}
	if info.Size() > maxGoalFileBytes {
		return nil, fmt.Errorf(
			"tide: rescope: --goal-file %q is %d bytes, exceeding the %d-byte cap",
			path, info.Size(), maxGoalFileBytes,
		)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("tide: rescope: read --goal-file %q: %w", path, err)
	}
	if len(content) > maxGoalFileBytes {
		return nil, fmt.Errorf(
			"tide: rescope: --goal-file %q is %d bytes, exceeding the %d-byte cap",
			path, len(content), maxGoalFileBytes,
		)
	}
	return content, nil
}

// resolveProjectUIDFor resolves the Project owning obj (via its
// owner.LabelProject label) and returns its UID — the PVC subPath, exactly as
// artifactGetRun resolves it.
func resolveProjectUIDFor(ctx context.Context, c client.Client, ns string, obj client.Object) (string, error) {
	projectName := obj.GetLabels()[owner.LabelProject]
	if projectName == "" {
		return "", fmt.Errorf(
			"tide: rescope: %s has no %s label — cannot resolve its Project", obj.GetName(), owner.LabelProject,
		)
	}
	var proj tidev1alpha3.Project
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		return "", fmt.Errorf("tide: rescope: get project %s/%s: %w", ns, projectName, err)
	}
	if proj.UID == "" {
		return "", fmt.Errorf("tide: rescope: project %s/%s has no UID — cannot resolve PVC subPath", ns, projectName)
	}
	return string(proj.UID), nil
}

// rescopeProject implements D-62-09b: no writer Pod — OutcomePrompt and the
// RescopeMarker are patched together in one client.MergeFrom patch.
func rescopeProject(
	ctx context.Context, c client.Client, proj *tidev1alpha3.Project, content []byte, note string, out io.Writer,
) error {
	original := proj.DeepCopy()
	rev := nextRescopeRevision(proj.Spec.Rescope)
	proj.Spec.OutcomePrompt = string(content)
	proj.Spec.Rescope = &tidev1alpha3.RescopeMarker{
		Revision:    rev,
		Note:        note,
		RequestedAt: metav1.Now(),
	}
	patch := client.MergeFrom(original)
	if err := c.Patch(ctx, proj, patch); err != nil {
		// Surfaced verbatim — CEL admission messages are operator-readable.
		return fmt.Errorf("tide: rescope project/%s: %w", proj.Name, err)
	}
	printRescopeSuccess(out, "project", proj.Name, len(content), rev)
	return nil
}

// nextRescopeRevision computes revision = max(existing, 0) + 1 (D-62-09d) —
// read-then-write, never operator-supplied. CEL enforces monotonicity so a
// lost race surfaces as an admission rejection, never a silent overwrite.
func nextRescopeRevision(existing *tidev1alpha3.RescopeMarker) int64 {
	if existing == nil {
		return 1
	}
	return existing.Revision + 1
}

// rescopeMarkerOf extracts the level-specific Spec.Rescope field.
func rescopeMarkerOf(obj client.Object) *tidev1alpha3.RescopeMarker {
	switch v := obj.(type) {
	case *tidev1alpha3.Milestone:
		return v.Spec.Rescope
	case *tidev1alpha3.Phase:
		return v.Spec.Rescope
	case *tidev1alpha3.Plan:
		return v.Spec.Rescope
	}
	return nil
}

// setRescopeMarker assigns marker to the level-specific Spec.Rescope field.
func setRescopeMarker(obj client.Object, marker *tidev1alpha3.RescopeMarker) error {
	switch v := obj.(type) {
	case *tidev1alpha3.Milestone:
		v.Spec.Rescope = marker
	case *tidev1alpha3.Phase:
		v.Spec.Rescope = marker
	case *tidev1alpha3.Plan:
		v.Spec.Rescope = marker
	default:
		return fmt.Errorf("tide: cannot rescope object of type %T", obj)
	}
	return nil
}

// patchRescopeMarker patches the level's RescopeMarker via client.MergeFrom
// on a DeepCopy — called ONLY after the writer Pod (for non-Project levels)
// has already succeeded (T-62-09-04).
func patchRescopeMarker(
	ctx context.Context, c client.Client, obj client.Object, kn KindName, note string, bytesWritten int, out io.Writer,
) error {
	//nolint:forcetypeassert // every rescopable kind implements client.Object
	original := obj.DeepCopyObject().(client.Object)
	rev := nextRescopeRevision(rescopeMarkerOf(obj))
	marker := &tidev1alpha3.RescopeMarker{Revision: rev, Note: note, RequestedAt: metav1.Now()}
	if err := setRescopeMarker(obj, marker); err != nil {
		return err
	}
	patch := client.MergeFrom(original)
	if err := c.Patch(ctx, obj, patch); err != nil {
		// Surfaced verbatim — CEL admission messages are operator-readable.
		return fmt.Errorf("tide: rescope %s/%s: %w", kn.Kind, kn.Name, err)
	}
	printRescopeSuccess(out, kn.Kind, kn.Name, bytesWritten, rev)
	return nil
}

// printRescopeSuccess renders the node addressed, bytes written, new
// revision, and the next-step line the plan's action text specifies.
func printRescopeSuccess(out io.Writer, kind, name string, bytesWritten int, revision int64) {
	fmt.Fprintf(out, "tide: rescoped %s/%s — %d bytes landed, revision %d\n", kind, name, bytesWritten, revision)
	fmt.Fprintln(out, "  next: the re-plan will park for approval; approving supersedes the old subtree")
}

// rescopeWriterPollInterval bounds how long defaultRescopeWriterPodRunner's
// completion poll spins between Get calls; tests may shrink it.
var rescopeWriterPollInterval = 500 * time.Millisecond

// rescopeWriterTimeout is the ABSOLUTE deadline on the writer Pod's
// completion poll (IN-04b). Without one, a Pod stuck Pending — an
// unschedulable PVC being the realistic case — hung `tide rescope` forever
// with no output explaining why, until the operator hit Ctrl-C. Tunable via
// --writer-timeout; 0 restores the unbounded wait for an operator who
// genuinely wants to ride out a slow cluster.
var rescopeWriterTimeout = 10 * time.Minute

// defaultRescopeWriterPodRunner is the production implementation: creates a
// short-lived busybox writer Pod mounting the per-project PVC subPath, waits
// for it to report success, and deletes it on every exit path.
//
// T-62-09-02: content travels base64-encoded through an env var and is
// decoded INSIDE the pod's shell — never fmt-interpolated into the sh -c
// command string (mirrors artifact_get_run.go's ARTIFACT_PATH pattern).
func defaultRescopeWriterPodRunner(
	ctx context.Context, cs kubernetes.Interface, ns, projectUID, artifactRelPath string, content []byte, pvcName string,
	errOut io.Writer,
) error {
	podName := fmt.Sprintf("tide-rescope-%s", randSuffix())
	encoded := base64.StdEncoding.EncodeToString(content)

	podSpec := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      podName,
			Namespace: ns,
			Labels: map[string]string{
				"app.kubernetes.io/component":  "tide-rescope-writer",
				"app.kubernetes.io/managed-by": "tide-cli",
			},
		},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			Containers: []corev1.Container{
				{
					Name:  "writer",
					Image: "busybox:1.36",
					Command: []string{"sh", "-c",
						`dir=$(dirname "/workspace/$ARTIFACT_PATH"); ` +
							`mkdir -p "$dir" && ` +
							`echo "$CONTENT_B64" | base64 -d > "/workspace/$ARTIFACT_PATH"`,
					},
					Env: []corev1.EnvVar{
						{Name: "ARTIFACT_PATH", Value: artifactRelPath},
						{Name: "CONTENT_B64", Value: encoded},
					},
					VolumeMounts: []corev1.VolumeMount{
						{
							Name:      "workspace",
							MountPath: "/workspace",
							// subPath = project UID, matching artifact_get_run.go's
							// per-project PVC layout.
							SubPath:  projectUID,
							ReadOnly: false,
						},
					},
				},
			},
			Volumes: []corev1.Volume{
				{
					Name: "workspace",
					VolumeSource: corev1.VolumeSource{
						PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
							ClaimName: pvcName,
							ReadOnly:  false,
						},
					},
				},
			},
		},
	}

	fmt.Fprintf(errOut, "creating rescope writer pod %s/%s...\n", ns, podName)
	if _, err := cs.CoreV1().Pods(ns).Create(ctx, podSpec, metav1.CreateOptions{}); err != nil {
		return fmt.Errorf("create writer pod: %w", err)
	}
	defer func() {
		_ = cs.CoreV1().Pods(ns).Delete(context.Background(), podName, metav1.DeleteOptions{})
	}()

	// IN-04b: bound the wait. A Pod stuck Pending otherwise hangs the CLI
	// indefinitely with no explanation.
	waitCtx := ctx
	if rescopeWriterTimeout > 0 {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, rescopeWriterTimeout)
		defer cancel()
	}
	fmt.Fprintf(errOut, "waiting for rescope writer pod to complete (timeout %s)...\n", rescopeWriterTimeout)
	if err := waitForPodCompletion(waitCtx, cs, ns, podName); err != nil {
		return err
	}
	fmt.Fprintf(errOut, "goal artifact landed.\n")
	return nil
}

// waitForPodCompletion polls the pod phase until it reaches Succeeded or
// Failed. Returns an error if ctx is cancelled or its deadline expires first
// (IN-04b — the caller now always supplies one unless --writer-timeout 0), or
// the pod fails.
func waitForPodCompletion(ctx context.Context, cs kubernetes.Interface, ns, podName string) error {
	timedOut := func() error {
		return fmt.Errorf(
			"timed out waiting for writer pod %s to complete (last seen not yet Succeeded) — "+
				"check `kubectl describe pod -n %s %s`; a Pending pod usually means the artifacts PVC is unschedulable. "+
				"Raise the bound with --writer-timeout", podName, ns, podName)
	}
	for {
		select {
		case <-ctx.Done():
			return timedOut()
		default:
		}
		pod, err := cs.CoreV1().Pods(ns).Get(ctx, podName, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("get writer pod %s: %w", podName, err)
		}
		switch pod.Status.Phase {
		case corev1.PodSucceeded:
			return nil
		case corev1.PodFailed:
			return fmt.Errorf("writer pod %s failed before landing the goal artifact", podName)
		}
		select {
		case <-ctx.Done():
			return timedOut()
		case <-time.After(rescopeWriterPollInterval):
		}
	}
}

// newRescopeCmd constructs the cobra command for `tide rescope`.
func newRescopeCmd() *cobra.Command {
	var options stageRescopeOptions
	var goalFile string
	var note string
	var pvcName string
	writerTimeout := rescopeWriterTimeout
	c := &cobra.Command{
		Use:   "rescope <kind>/<name>",
		Short: "Replace a Stage revision or revise a legacy subtree",
		Long: fmt.Sprintf(
			"For stage/name, review the affected branch with --dry-run and supply a pinned replacement proposal.\n"+
				"Use --mode drain to wait for running Jobs or --mode cull to cancel them.\n\n"+
				"For legacy work, tide rescope lands an edited goal artifact (or, for a Project, edits\n"+
				"OutcomePrompt directly) and sets the blast-radius marker in ONE\n"+
				"invocation. The re-plan parks for approval unconditionally; approving\n"+
				"atomically supersedes the old subtree. Tasks are not rescopable — rescope\n"+
				"the owning Plan instead. --goal-file must be %d bytes or smaller.",
			maxGoalFileBytes,
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.HasPrefix(args[0], "stage/") {
				if cmd.Flags().Changed("goal-file") || cmd.Flags().Changed("pvc") ||
					cmd.Flags().Changed("writer-timeout") || cmd.Flags().Changed("note") {
					return fmt.Errorf("legacy writer flags are incompatible with Stage rescope")
				}
				return options.run(cmd, args[0])
			}
			if options != (stageRescopeOptions{}) || cmd.Flags().Changed("resource-version") {
				return fmt.Errorf("tide: Stage revision options require stage/name")
			}
			if goalFile == "" {
				return fmt.Errorf("tide: rescope: --goal-file is required")
			}
			k, err := K8sClient()
			if err != nil {
				return err
			}
			cfg, err := RESTConfig()
			if err != nil {
				return err
			}
			cs, err := kubernetes.NewForConfig(cfg)
			if err != nil {
				return fmt.Errorf("build kubernetes clientset: %w", err)
			}
			ns, err := resolveNamespace()
			if err != nil {
				return err
			}
			if ns == "" {
				ns = "default"
			}
			rescopeWriterTimeout = writerTimeout
			return rescopeRun(cmd.Context(), k, cs, ns, args[0], goalFile, note, pvcName, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	options.flags(c)
	c.Flags().StringVar(&goalFile, "goal-file", "", "Path to the edited goal artifact (legacy targets)")
	c.Flags().StringVar(&note, "note", "", "Optional operator note stored on the rescope marker")
	c.Flags().StringVar(&pvcName, "pvc", "tide-projects", "PersistentVolumeClaim name holding project artifacts")
	c.Flags().DurationVar(&writerTimeout, "writer-timeout", rescopeWriterTimeout,
		"Absolute deadline for the goal-artifact writer Pod to complete (0 = wait indefinitely)")
	return c
}
