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
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

const EndpointLabel = "tideproject.k8s/inference-endpoint"
const EndpointAnnotation = "tideproject.k8s/inference-profile"

// BuildJobSpecChecked is the production entry point. Legacy BuildJobSpec is
// retained for existing fixture builders; all controller dispatches use this
// checked boundary before credentials or Jobs are created.
func buildInferenceJobSpecChecked(opts BuildOptions) (*batchv1.Job, error) {
	var in dispatch.EnvelopeIn
	if len(opts.EnvelopeInJSON) > 0 {
		if err := json.Unmarshal(opts.EnvelopeInJSON, &in); err != nil {
			return nil, errors.New("invalid dispatch envelope")
		}
	}
	ns := ""
	if opts.Project != nil {
		ns = opts.Project.Namespace
	}
	if err := in.Provider.ValidateEndpoint(ns); err != nil {
		return nil, err
	}
	e := in.Provider.Endpoint
	if e == nil {
		job := BuildJobSpec(opts)
		if opts.Level != "system" {
			job.Labels["tideproject.k8s/estimated-cost"] = strconv.FormatInt(opts.EstimatedCostCents, 10)
			job.Spec.Template.Labels["tideproject.k8s/estimated-cost"] = job.Labels["tideproject.k8s/estimated-cost"]
		}
		return job, nil
	}
	if opts.Project == nil || in.SignedToken == "" || in.SignedToken != opts.SignedToken {
		return nil, errors.New("inference endpoint requires a bound dispatch token and Project")
	}
	// Only selected credentials reach this sidecar. Do not mutate the cache object.
	opts.Project = opts.Project.DeepCopy()
	opts.Project.Spec.ProviderSecretRef = e.SecretName
	opts.Project.Spec.Providers = nil
	if e.ReserveCents > opts.EstimatedCostCents {
		opts.EstimatedCostCents = e.ReserveCents
	}
	job := BuildJobSpec(opts)
	raw, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	if job.Annotations == nil {
		job.Annotations = map[string]string{}
	}
	job.Annotations[EndpointAnnotation] = string(raw)
	if job.Spec.Template.Annotations == nil {
		job.Spec.Template.Annotations = map[string]string{}
	}
	job.Spec.Template.Annotations[EndpointAnnotation] = string(raw)
	job.Labels[EndpointLabel] = e.Name
	job.Spec.Template.Labels[EndpointLabel] = e.Name
	for i := range job.Spec.Template.Spec.InitContainers {
		c := &job.Spec.Template.Spec.InitContainers[i]
		if c.Name != ContainerNameCredproxy {
			continue
		}
		c.EnvFrom = nil
		c.Env = append(c.Env,
			corev1.EnvVar{Name: "TIDE_INFERENCE_ENDPOINT", Value: string(raw)},
			corev1.EnvVar{Name: "TIDE_ENDPOINT_API_KEY", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: e.SecretName}, Key: e.SecretKey}}},
			corev1.EnvVar{Name: "TIDE_SIGNING_KEY", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "tide-signing-key"}, Key: "TIDE_SIGNING_KEY"}}},
		)
		if e.CASecretName != "" {
			c.Env = append(c.Env, corev1.EnvVar{Name: "SSL_CERT_FILE", Value: "/etc/tide/upstream/ca.crt"})
			c.VolumeMounts = append(c.VolumeMounts, corev1.VolumeMount{Name: "endpoint-ca", MountPath: "/etc/tide/upstream", ReadOnly: true})
			job.Spec.Template.Spec.Volumes = append(job.Spec.Template.Spec.Volumes, corev1.Volume{Name: "endpoint-ca", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: e.CASecretName, Items: []corev1.KeyToPath{{Key: "ca.crt", Path: "ca.crt"}}}}})
		}
	}
	return job, nil
}

// EndpointAdmission serializes list+create across every dispatch role in the
// active manager. Reader MUST be uncached. Leader election provides one active
// manager; independently installed managers need disjoint endpoint capacity.
// Kubernetes Jobs are the durable reservations, so restart needs no lease repair.
type EndpointAdmission struct {
	Reader client.Reader
	// Profiles is the immutable manager registry. Never resolve a new route
	// from a retained Job. Its old stamp is evidence of occupancy only.
	Profiles map[string]dispatch.InferenceEndpoint
	// ExecutorCapacity is the shared cluster-wide executor Job ceiling. Zero
	// preserves callers that have not configured this admission boundary.
	ExecutorCapacity int
	// WatchNamespace limits worker and endpoint inventory for a namespaced installation.
	// Empty selects the cluster-wide installation scope.
	WatchNamespace string
	MCP            *MCPAdmission
	// MemoryService mints scoped recall credentials for executor Jobs of
	// memory-enabled Projects; nil disables the optional capability.
	MemoryService *MemoryAdmission
	// ReadyForDispatch gates creation before any credential/grant preparation.
	ReadyForDispatch func() bool
	mu               sync.Mutex
	// Under mu, for [EndpointAdmission.checkFinishedFirst]: since when a free
	// capacity has idled for finished work, and the Tasks it no longer idles for.
	idleSince  map[string]time.Time
	passedOver map[types.UID]bool
	now        func() time.Time
}

func (a *EndpointAdmission) Create(ctx context.Context, c client.Client, job *batchv1.Job) error {
	return a.CreateWithIntent(ctx, c, job, nil)
}

// Admission holds clear without operator action: recovery completes and
// running Jobs release their slots. Callers poll them; they are not failures.
var (
	ErrReservationRecoveryPending = stageadmission.Wait("ReservationRecoveryPending", 2*time.Second, errors.New("reservation recovery incomplete; dispatch held"))
	ErrExecutorCapacityFull       = stageadmission.Wait("ExecutorCapacityFull", 10*time.Second, errors.New("executor worker capacity is full"))
	ErrEndpointCapacityExhausted  = stageadmission.Wait("EndpointCapacityExhausted", 10*time.Second, errors.New("inference endpoint capacity exhausted; dispatch held"))
)

// CreateWithIntent checks shared capacity before persisting native creation
// intent. The synchronous callback runs under the list/create lock, immediately
// before the API create; it must not call admission methods or spawn work.
// Once the callback succeeds, the create ignores ctx's cancellation for a
// bounded grace (createCommitted). Callback/API failures remain uncertain and
// must retain conservative recovery.
func (a *EndpointAdmission) CreateWithIntent(ctx context.Context, c client.Client, job *batchv1.Job, intent func(context.Context) error) error {
	if intent == nil {
		return a.CreateWithPreparedIntent(ctx, c, job, nil)
	}
	return a.CreateWithPreparedIntent(ctx, c, job, func(ctx context.Context, _ *batchv1.Job) error { return intent(ctx) })
}

// CreateWithPreparedIntent allows a Task to finalize only its ephemeral
// credential on the actual prepared Job while the admission lock is held.
func (a *EndpointAdmission) CreateWithPreparedIntent(ctx context.Context, c client.Client, job *batchv1.Job, finalize func(context.Context, *batchv1.Job) error) error {
	if a != nil && a.ReadyForDispatch != nil && !a.ReadyForDispatch() {
		return ErrReservationRecoveryPending
	}
	prepared, err := a.prepareMCP(ctx, job)
	if err != nil {
		return err
	}
	prepared, err = a.prepareMemory(ctx, prepared)
	if err != nil {
		return err
	}
	var intent func(context.Context) error
	if finalize != nil {
		intent = func(ctx context.Context) error { return finalize(ctx, prepared) }
	}
	if err := a.createEndpointJob(ctx, c, prepared, intent); err != nil {
		return err
	}
	*job = *prepared
	return nil
}

func (a *EndpointAdmission) createEndpointJob(ctx context.Context, c client.Client, job *batchv1.Job, intent func(context.Context) error) error {
	named := hasEndpointStamp(job)
	if !named && (a == nil || a.ExecutorCapacity == 0) {
		if intent != nil {
			if err := intent(ctx); err != nil {
				return err
			}
			return createCommitted(ctx, c, job)
		}
		return c.Create(ctx, job)
	}
	if a == nil || a.Reader == nil {
		return errors.New("named endpoint admission requires an uncached reader")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var existing batchv1.Job
	if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(job), &existing); err == nil {
		return apierrors.NewAlreadyExists(batchv1.Resource("jobs"), job.Name)
	} else if !apierrors.IsNotFound(err) {
		return err
	}
	if err := a.checkExecutorCapacity(ctx, job, false); err != nil {
		return err
	}
	if named {
		if err := a.checkEndpointTurn(ctx, job); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if intent != nil {
		if err := intent(context.WithValue(ctx, admissionHeldKey{}, a)); err != nil {
			return err
		}
		return createCommitted(ctx, c, job)
	}
	return c.Create(ctx, job)
}

// checkEndpointTurn admits a new Job when its endpoint has a slot that no
// finished work ahead of it needs. While every slot is taken nothing idles.
func (a *EndpointAdmission) checkEndpointTurn(ctx context.Context, job *batchv1.Job) error {
	target, err := a.jobProfile(job)
	if err != nil {
		return err
	}
	free, err := a.checkEndpointJob(ctx, job, false)
	if err != nil {
		if errors.Is(err, ErrEndpointCapacityExhausted) {
			delete(a.idleSince, capacityKey(target))
		}
		return err
	}
	return a.checkFinishedFirst(ctx, job, target, free)
}

// createCommitted completes a recorded creation intent. The intent is the
// dispatch commit point and recovery never recreates its Job, so a caller's
// cancellation (a manager shutdown) must not cut off this Create; see
// stage.DispatchCommitContext. A Create that still fails stays uncertain.
func createCommitted(ctx context.Context, c client.Client, job *batchv1.Job) error {
	commitCtx, cancel := stageadmission.DispatchCommitContext(ctx)
	defer cancel()
	return c.Create(commitCtx, job)
}

// admissionHeldKey marks a creation-intent context running under this
// admission's lock, so a preflight called from it checks without relocking.
type admissionHeldKey struct{}

func (a *EndpointAdmission) lockUnlessHeld(ctx context.Context) func() {
	if held, _ := ctx.Value(admissionHeldKey{}).(*EndpointAdmission); held == a {
		return func() {}
	}
	a.mu.Lock()
	return a.mu.Unlock
}

// CheckExisting revalidates a retained Job without allocating another endpoint
// slot or preparing credentials. The caller must fence its owner and validate
// the retained Job specification before activation.
func (a *EndpointAdmission) CheckExisting(ctx context.Context, job *batchv1.Job) error {
	if a != nil && a.ReadyForDispatch != nil && !a.ReadyForDispatch() {
		return ErrReservationRecoveryPending
	}
	if job == nil || job.UID == "" || job.ResourceVersion == "" {
		return errors.New("endpoint recovery requires a retained Job identity")
	}
	if a == nil || a.Reader == nil {
		return errors.New("endpoint recovery requires an uncached reader")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.fenceEndpointJob(ctx, job); err != nil {
		return err
	}
	if err := a.checkExecutorCapacity(ctx, job, true); err != nil {
		return err
	}
	if hasEndpointStamp(job) {
		if _, err := a.checkEndpointJob(ctx, job, true); err != nil {
			return err
		}
	}
	return a.fenceEndpointJob(ctx, job)
}

// All executor sources share list+create serialization, including legacy Jobs
// and Jobs without named inference endpoints. Suspended and deleting Jobs own
// slots; a terminal Job with active Pods still occupies its worker.
func (a *EndpointAdmission) checkExecutorCapacity(ctx context.Context, job *batchv1.Job, existing bool) error {
	if a.ExecutorCapacity < 0 {
		return errors.New("invalid executor capacity")
	}
	if a.ExecutorCapacity == 0 || job.Labels["tideproject.k8s/role"] != "executor" {
		return nil
	}
	var jobs batchv1.JobList
	opts := []client.ListOption{client.MatchingLabels{"tideproject.k8s/role": "executor"}, client.Limit(4097)}
	if a.WatchNamespace != "" {
		if job.Namespace != a.WatchNamespace {
			return errors.New("executor Job is outside the installation namespace")
		}
		opts = append(opts, client.InNamespace(a.WatchNamespace))
	}
	if err := a.Reader.List(ctx, &jobs, opts...); err != nil {
		return err
	}
	if len(jobs.Items) > 4096 || jobs.Continue != "" {
		return errors.New("executor capacity Job scan exceeded bound")
	}
	found := false
	for i := range jobs.Items {
		current := &jobs.Items[i]
		if current.UID == job.UID && current.Name == job.Name && current.Namespace == job.Namespace {
			found = true
		}
	}
	if existing && !found {
		return errors.New("executor capacity lost retained Job")
	}
	occupied, err := a.executorOccupiedSlots(ctx, jobs.Items)
	if err != nil {
		return err
	}
	if !existing {
		occupied++
	}
	if occupied > a.ExecutorCapacity {
		return ErrExecutorCapacityFull
	}
	return nil
}

func (a *EndpointAdmission) fenceEndpointJob(ctx context.Context, expected *batchv1.Job) error {
	var current batchv1.Job
	if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.UID != expected.UID || current.ResourceVersion != expected.ResourceVersion ||
		!current.DeletionTimestamp.IsZero() || isJobTerminal(&current) {
		return errors.New("endpoint Job changed or is no longer active")
	}
	return nil
}

func hasEndpointStamp(job *batchv1.Job) bool {
	return job.Labels[EndpointLabel] != "" || job.Annotations[EndpointAnnotation] != "" ||
		job.Spec.Template.Labels[EndpointLabel] != "" || job.Spec.Template.Annotations[EndpointAnnotation] != ""
}

func (a *EndpointAdmission) checkProfile(e dispatch.InferenceEndpoint) error {
	if a.Profiles != nil && a.Profiles[e.Name].Digest != e.Digest {
		return errors.New("inference endpoint no longer matches the manager registry")
	}
	return nil
}

func (a *EndpointAdmission) jobProfile(job *batchv1.Job) (dispatch.InferenceEndpoint, error) {
	var e dispatch.InferenceEndpoint
	if err := json.Unmarshal([]byte(job.Annotations[EndpointAnnotation]), &e); err != nil {
		return e, errors.New("invalid endpoint admission profile")
	}
	if err := e.ValidateResolved(job.Namespace); err != nil {
		return e, err
	}
	if job.Labels[EndpointLabel] != e.Name || job.Spec.Template.Labels[EndpointLabel] != e.Name ||
		job.Spec.Template.Annotations[EndpointAnnotation] != job.Annotations[EndpointAnnotation] {
		return e, errors.New("endpoint Job and Pod stamps do not match admission profile")
	}
	return e, a.checkProfile(e)
}

// checkEndpointJob checks that job may use its endpoint, and returns how many of
// the endpoint's slots are free. A capacity group has one.
func (a *EndpointAdmission) checkEndpointJob(ctx context.Context, job *batchv1.Job, existingSlot bool) (free int, err error) {
	if a.WatchNamespace != "" && job.Namespace != a.WatchNamespace {
		return 0, errors.New("endpoint Job is outside the installation namespace")
	}
	e, err := a.jobProfile(job)
	if err != nil {
		return 0, err
	}
	var secret corev1.Secret
	if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: job.Namespace, Name: e.SecretName}, &secret); err != nil {
		return 0, errors.New("inference endpoint credential unavailable")
	}
	if len(secret.Data[e.SecretKey]) == 0 {
		return 0, errors.New("inference endpoint credential key missing")
	}
	if e.CASecretName != "" {
		if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: job.Namespace, Name: e.CASecretName}, &secret); err != nil || len(secret.Data["ca.crt"]) == 0 {
			return 0, errors.New("inference endpoint trust bundle unavailable")
		}
	}
	var jobs batchv1.JobList
	if err := a.Reader.List(ctx, &jobs, a.providerInventoryOptions()...); err != nil {
		return 0, err
	}
	if len(jobs.Items) > 4096 || jobs.Continue != "" {
		return 0, errors.New("endpoint admission Job scan exceeded bound")
	}
	if e.CapacityGroup != "" {
		var retained *batchv1.Job
		if existingSlot {
			retained = job
		}
		if _, err := a.checkProviderSlots(ctx, e, &jobs, retained); err != nil {
			return 0, err
		}
	}
	active := 0
	projectUID := job.Labels["tideproject.k8s/project-uid"]
	var scopedJobs []batchv1.Job
	for i := range jobs.Items {
		j := &jobs.Items[i]
		if !isJobTerminal(j) && j.Labels[EndpointLabel] == e.Name {
			active++
		}
		if j.Namespace == job.Namespace && j.Labels["tideproject.k8s/project-uid"] == projectUID {
			scopedJobs = append(scopedJobs, *j)
		}
	}
	obligations, err := budget.ProjectedObligations(ctx, a.Reader, scopedJobs, job)
	if err != nil {
		return 0, err
	}
	var reserved int64
	for _, o := range obligations {
		if o.Cents < 0 || o.Cents > math.MaxInt64-reserved {
			return 0, errors.New("inference endpoint reservation budget overflow")
		}
		reserved += o.Cents
	}
	if active > e.MaxConcurrent || !existingSlot && active == e.MaxConcurrent {
		return 0, ErrEndpointCapacityExhausted
	}
	if err := checkEndpointProjectBudget(ctx, a.Reader, job, projectUID, reserved); err != nil {
		return 0, err
	}
	free = e.MaxConcurrent - active
	if e.CapacityGroup != "" {
		free = min(free, 1)
	}
	return free, nil
}

func checkEndpointProjectBudget(ctx context.Context, reader client.Reader, job *batchv1.Job, projectUID string, reserved int64) error {
	namespace := job.Namespace
	// Named endpoints retain a positive conservative debit when settlement is
	// unknown; they cannot gain unlimited budget by claiming zero token price.
	var projects tidev1.ProjectList
	if err := reader.List(ctx, &projects, client.InNamespace(namespace)); err != nil {
		return err
	}
	for i := range projects.Items {
		p := &projects.Items[i]
		if string(p.UID) != projectUID {
			continue
		}
		if p.Status.Budget.CostSpentCents < 0 || reserved > math.MaxInt64-p.Status.Budget.CostSpentCents {
			return errors.New("inference endpoint reservation budget overflow")
		}
		committed := p.Status.Budget.CostSpentCents + reserved
		if (p.Spec.Budget.AbsoluteCapCents > 0 && committed > p.Spec.Budget.AbsoluteCapCents) || (p.Spec.Budget.RollingWindowCapCents > 0 && committed > p.Spec.Budget.RollingWindowCapCents) {
			bypassed, err := stageOutcomeEndpointBypass(ctx, reader, p, job)
			if err != nil {
				return err
			}
			if !bypassed {
				return errors.New("inference endpoint reservation exceeds Project budget")
			}
		}
		return nil
	}
	return errors.New("inference endpoint Project unavailable")
}

// A killed runtime may have spent tokens without writing its receipt. Recover
// usage uncertainty and endpoint provenance from pinned Pod metadata. Panel reservation
// labels hold the whole group's estimate, so apportion that estimate per seat.
func terminationMessageWithUsage(pod *corev1.Pod, term *corev1.ContainerStateTerminated, seats int) (string, error) {
	message := strings.TrimSpace(term.Message)
	legacy := pod.Annotations[EndpointAnnotation] == "" && pod.Labels[EndpointLabel] == ""
	if legacy && message == "" {
		return message, nil
	}
	fallback, err := completionUsageForSeat(&batchv1.Job{ObjectMeta: pod.ObjectMeta}, seats)
	if err != nil {
		return "", err
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal([]byte(message), &out); err != nil || out == nil {
		if legacy {
			return "", errors.New("runtime ended without a readable receipt")
		}
		out = map[string]json.RawMessage{"exitCode": json.RawMessage(`1`), "reason": json.RawMessage(`"runtime ended without a readable receipt"`)}
	}
	var usage dispatch.Usage
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(out["usage"], &fields)
	if err := json.Unmarshal(out["usage"], &usage); err == nil && string(fields["estimatedCostCents"]) != "null" && len(fields["estimatedCostCents"]) > 0 &&
		usage.EstimatedCostCents >= 0 && usage.InputTokens >= 0 && usage.OutputTokens >= 0 &&
		(legacy || (usage.EndpointName == fallback.EndpointName && usage.EndpointDigest == fallback.EndpointDigest && usage.CostSource != "")) {
		if usage.CostUnknown && (!fallback.CostUnknown || usage.EstimatedCostCents < fallback.EstimatedCostCents) {
			if !fallback.CostUnknown {
				usage.CostUnknown, usage.CostSource = false, fallback.CostSource
			}
			// Retain the estimate unless the pin proves zero cost.
			usage.EstimatedCostCents = fallback.EstimatedCostCents
			out["usage"], _ = json.Marshal(usage)
			encoded, _ := json.Marshal(out)
			return string(encoded), nil
		}
		return message, nil
	}
	if len(out["exitCode"]) == 0 && len(out["gateDecision"]) == 0 && len(out["verdict"]) == 0 {
		out["exitCode"] = json.RawMessage(`1`)
		out["reason"] = json.RawMessage(`"runtime receipt omitted usage and outcome"`)
	}
	if len(out["completedAt"]) == 0 && !term.FinishedAt.IsZero() {
		out["completedAt"], _ = json.Marshal(term.FinishedAt.Time)
	}
	out["usage"], _ = json.Marshal(fallback)
	encoded, _ := json.Marshal(out)
	return string(encoded), nil
}

func completionUsageForSeat(job *batchv1.Job, seats int) (dispatch.Usage, error) {
	job = job.DeepCopy()
	if seats > 1 && job.Labels["tideproject.k8s/estimated-cost"] != "" {
		cents, err := strconv.ParseInt(job.Labels["tideproject.k8s/estimated-cost"], 10, 64)
		if err != nil || cents < 0 {
			return dispatch.Usage{}, errors.New("invalid Job reservation estimate")
		}
		perSeat := cents / int64(seats)
		if cents%int64(seats) != 0 {
			perSeat++
		}
		job.Labels["tideproject.k8s/estimated-cost"] = strconv.FormatInt(perSeat, 10)
	}
	return UnknownCompletionUsage([]*batchv1.Job{job})
}
