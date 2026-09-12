package podjob

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"sync"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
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
	MCP    *MCPAdmission
	// MemoryService mints scoped recall credentials for executor Jobs of
	// memory-enabled Projects; nil disables the optional capability.
	MemoryService *MemoryAdmission
	// ReadyForDispatch gates creation before any credential/grant preparation.
	ReadyForDispatch func() bool
	mu               sync.Mutex
}

func (a *EndpointAdmission) Create(ctx context.Context, c client.Client, job *batchv1.Job) error {
	if a != nil && a.ReadyForDispatch != nil && !a.ReadyForDispatch() {
		return errors.New("reservation recovery incomplete; dispatch held")
	}
	prepared, err := a.prepareMCP(ctx, job)
	if err != nil {
		return err
	}
	prepared, err = a.prepareMemory(ctx, prepared)
	if err != nil {
		return err
	}
	if err := a.createEndpointJob(ctx, c, prepared); err != nil {
		return err
	}
	*job = *prepared
	return nil
}

func (a *EndpointAdmission) createEndpointJob(ctx context.Context, c client.Client, job *batchv1.Job) error {
	if job.Labels[EndpointLabel] == "" {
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
	var e dispatch.InferenceEndpoint
	if err := json.Unmarshal([]byte(job.Annotations[EndpointAnnotation]), &e); err != nil {
		return errors.New("invalid endpoint admission profile")
	}
	if err := e.ValidateResolved(job.Namespace); err != nil {
		return err
	}
	var secret corev1.Secret
	if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: job.Namespace, Name: e.SecretName}, &secret); err != nil {
		return errors.New("inference endpoint credential unavailable")
	}
	if len(secret.Data[e.SecretKey]) == 0 {
		return errors.New("inference endpoint credential key missing")
	}
	if e.CASecretName != "" {
		if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: job.Namespace, Name: e.CASecretName}, &secret); err != nil || len(secret.Data["ca.crt"]) == 0 {
			return errors.New("inference endpoint trust bundle unavailable")
		}
	}
	var jobs batchv1.JobList
	if err := a.Reader.List(ctx, &jobs); err != nil {
		return err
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
		return err
	}
	var reserved int64
	for _, o := range obligations {
		reserved += o.Cents
	}
	if active >= e.MaxConcurrent {
		return errors.New("inference endpoint capacity exhausted; dispatch held")
	}
	if err := checkEndpointProjectBudget(ctx, a.Reader, job.Namespace, projectUID, reserved); err != nil {
		return err
	}
	return c.Create(ctx, job)
}

func checkEndpointProjectBudget(ctx context.Context, reader client.Reader, namespace, projectUID string, reserved int64) error {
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
			return errors.New("inference endpoint reservation exceeds Project budget")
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
		if usage.CostUnknown && usage.EstimatedCostCents < fallback.EstimatedCostCents {
			// An explicitly unreconciled runtime report must retain the
			// dispatch estimate even when the endpoint's own floor was lower.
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
