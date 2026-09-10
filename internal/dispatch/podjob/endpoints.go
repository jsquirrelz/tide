package podjob

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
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
		return BuildJobSpec(opts), nil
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
	mu     sync.Mutex
}

func (a *EndpointAdmission) Create(ctx context.Context, c client.Client, job *batchv1.Job) error {
	prepared, err := a.prepareMCP(ctx, job)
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
	var reserved int64
	projectUID := job.Labels["tideproject.k8s/project-uid"]
	for i := range jobs.Items {
		j := &jobs.Items[i]
		if isJobTerminal(j) {
			continue
		}
		if j.Labels[EndpointLabel] == e.Name {
			active++
		}
		if j.Namespace == job.Namespace && j.Labels["tideproject.k8s/project-uid"] == projectUID {
			amount, _ := strconv.ParseInt(j.Labels["tideproject.k8s/estimated-cost"], 10, 64)
			if amount > 0 {
				reserved += amount
			}
		}
	}
	if active >= e.MaxConcurrent {
		return errors.New("inference endpoint capacity exhausted; dispatch held")
	}
	// Named endpoints retain a positive conservative debit when settlement is
	// unknown; they cannot gain unlimited budget by claiming zero token price.
	var projects tidev1.ProjectList
	if err := a.Reader.List(ctx, &projects, client.InNamespace(job.Namespace)); err != nil {
		return err
	}
	for i := range projects.Items {
		p := &projects.Items[i]
		if string(p.UID) != projectUID {
			continue
		}
		amount, _ := strconv.ParseInt(job.Labels["tideproject.k8s/estimated-cost"], 10, 64)
		committed := p.Status.Budget.CostSpentCents + reserved + amount
		if (p.Spec.Budget.AbsoluteCapCents > 0 && committed > p.Spec.Budget.AbsoluteCapCents) || (p.Spec.Budget.RollingWindowCapCents > 0 && committed > p.Spec.Budget.RollingWindowCapCents) {
			return errors.New("inference endpoint reservation exceeds Project budget")
		}
		return c.Create(ctx, job)
	}
	return errors.New("inference endpoint Project unavailable")
}

// A killed runtime may have spent tokens without writing its receipt. Preserve
// that uncertainty instead of settling a named endpoint as a zero-cost Job.
func namedTerminationMessage(pod *corev1.Pod, term *corev1.ContainerStateTerminated) string {
	message := strings.TrimSpace(term.Message)
	raw := pod.Annotations[EndpointAnnotation]
	if raw == "" {
		return message
	}
	var e dispatch.InferenceEndpoint
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		return message
	}
	if err := e.ValidateResolved(pod.Namespace); err != nil {
		return message
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal([]byte(message), &out); err != nil || out == nil {
		out = map[string]json.RawMessage{"exitCode": json.RawMessage(`1`), "reason": json.RawMessage(`"named endpoint runtime ended without a readable receipt"`)}
	}
	var usage dispatch.Usage
	if err := json.Unmarshal(out["usage"], &usage); err == nil && usage.EndpointName == e.Name &&
		usage.EndpointDigest == e.Digest && usage.EstimatedCostCents >= 0 && usage.CostSource != "" {
		return message
	}
	usage.EndpointName = e.Name
	usage.EndpointDigest = e.Digest
	usage.CostUnknown = true
	usage.CostSource = "reservation-unsettled"
	usage.EstimatedCostCents = e.ReserveCents
	out["usage"], _ = json.Marshal(usage)
	encoded, _ := json.Marshal(out)
	return string(encoded)
}
