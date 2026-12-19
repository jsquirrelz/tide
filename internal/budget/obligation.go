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

package budget

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

const reduceLane = "reduce"

const projectUIDLabel = "tideproject.k8s/project-uid"

// ReduceDispatchAnnotation pins a candidate verifier to its original reduce attempt.
const ReduceDispatchAnnotation = "tideproject.k8s/reduce-dispatch"

// FilterReservationKey identifies one candidate's independent filter charge.
func FilterReservationKey(uid string) string { return uid + "-filter" }

// TournamentReservationKey identifies one candidate's individually reserved seat.
func TournamentReservationKey(uid string, seat int) string {
	return fmt.Sprintf("%s-seat%d", FilterReservationKey(uid), seat)
}

const usageAcknowledgementAnnotation = "tideproject.k8s/usage-acknowledgement"

func jobAcknowledgement(job *batchv1.Job, dispatchID string) string {
	ref := metav1.GetControllerOf(job)
	if ref == nil || job.UID == "" {
		return ""
	}
	return string(job.UID) + "/" + job.Labels[projectUIDLabel] + "/" + string(ref.UID) + "/" + dispatchID
}

func terminalObligationJob(job *batchv1.Job) bool {
	for _, condition := range job.Status.Conditions {
		if (condition.Type == batchv1.JobComplete || condition.Type == batchv1.JobFailed) && condition.Status == "True" {
			return true
		}
	}
	return false
}

// Obligation is a recoverable reservation, derived from original dispatch
// identity and durable source acknowledgement rather than Job scheduling state.
type Obligation struct {
	LeafExecutor                                      bool
	Namespace, ProjectUID, SourceUID, Key, DispatchID string
	Cents                                             int64
}

// OutstandingObligations validates production Jobs and collapses shared panel
// estimates. The caller must supply an authoritative reader. Any ambiguous
// identity, absent estimate or failed read invalidates the entire snapshot.
func OutstandingObligations(ctx context.Context, reader client.Reader, jobs []batchv1.Job) ([]Obligation, error) {
	return projectObligations(ctx, reader, jobs, nil)
}

// ProjectedObligations includes a proposed Job before Kubernetes assigns its UID.
// Shared panel reservations are charged only for their incremental estimate.
func ProjectedObligations(ctx context.Context, reader client.Reader, jobs []batchv1.Job, proposed *batchv1.Job) ([]Obligation, error) {
	return projectObligations(ctx, reader, jobs, proposed)
}

func projectObligations(ctx context.Context, reader client.Reader, jobs []batchv1.Job, proposed *batchv1.Job) ([]Obligation, error) {
	if reader == nil {
		return nil, fmt.Errorf("budget: obligation projection requires an authoritative reader")
	}
	projectByUID, err := obligationProjects(ctx, reader, jobs, proposed)
	if err != nil {
		return nil, err
	}
	grouped := make(map[string]Obligation)
	keyScopes := make(map[string]string)
	for i := 0; i < len(jobs)+1; i++ {
		job := proposed
		if i < len(jobs) {
			job = &jobs[i]
		}
		if job == nil {
			continue
		}
		role := job.Labels["tideproject.k8s/role"]
		if job.Labels[levelLabel] == systemLevel {
			continue
		}
		if role != "planner" && role != "executor" && role != "verifier" && job.Labels[reservedCostLabel] == "" && job.Labels[taskUIDLabel] == "" {
			continue
		}
		p := projectByUID[job.Namespace+"/"+job.Labels[projectUIDLabel]]
		if p == nil || p.UID == "" {
			return nil, fmt.Errorf("budget: job %s original Project unavailable", job.Name)
		}
		if i < len(jobs) && job.UID == "" {
			return nil, fmt.Errorf("budget: job %s missing UID", job.Name)
		}
		o, settled, err := classifyObligation(ctx, reader, job, p, i == len(jobs))
		if err != nil {
			return nil, fmt.Errorf("budget: job %s: %w", job.Name, err)
		}
		if settled {
			continue
		}
		scope := o.Namespace + "/" + o.ProjectUID
		if priorScope, found := keyScopes[o.Key]; found && priorScope != scope {
			return nil, fmt.Errorf("budget: reservation key spans multiple Projects")
		}
		keyScopes[o.Key] = scope
		key := scope + "/" + o.Key
		if prior, found := grouped[key]; found {
			if prior.DispatchID != o.DispatchID {
				return nil, fmt.Errorf("budget: overlapping dispatches for reservation %s", o.Key)
			}
			o.Cents = max(o.Cents, prior.Cents)
		}
		grouped[key] = o
	}
	result := make([]Obligation, 0, len(grouped))
	var total int64
	for _, o := range grouped {
		if o.Cents > math.MaxInt64-total {
			return nil, fmt.Errorf("budget: reservation overflow")
		}
		total += o.Cents
		result = append(result, o)
	}
	return result, nil
}

func obligationProjects(ctx context.Context, reader client.Reader, jobs []batchv1.Job, proposed *batchv1.Job) (map[string]*tidev1.Project, error) {
	namespaces := make(map[string]struct{})
	for i := range jobs {
		namespaces[jobs[i].Namespace] = struct{}{}
	}
	if proposed != nil {
		namespaces[proposed.Namespace] = struct{}{}
	}
	projectsByUID := make(map[string]*tidev1.Project)
	for ns := range namespaces {
		if ns == "" {
			return nil, fmt.Errorf("budget: Job namespace missing")
		}
		var projects tidev1.ProjectList
		if err := reader.List(ctx, &projects, client.InNamespace(ns)); err != nil {
			return nil, err
		}
		for i := range projects.Items {
			p := &projects.Items[i]
			projectsByUID[p.Namespace+"/"+string(p.UID)] = p
		}
	}
	return projectsByUID, nil
}

// obligationIdentity reads only original Job metadata. It can validate retained
// acknowledgements even after the source has been deleted or recreated.
func obligationIdentity(job *batchv1.Job) (Obligation, string, error) {
	fail := func(message string) (Obligation, string, error) { return Obligation{}, "", fmt.Errorf("%s", message) }
	ref := metav1.GetControllerOf(job)
	if ref == nil || ref.UID == "" || ref.Name == "" || ref.APIVersion != tidev1.GroupVersion.String() {
		return fail("missing controlling dispatch identity")
	}
	switch ref.Kind {
	case "Project", "Milestone", "Phase", "Plan", "Task", stageSourceKind:
	default:
		return fail("unknown dispatch source kind")
	}
	uid := job.Labels[taskUIDLabel]
	if uid == "" {
		return fail("missing reservation source UID")
	}
	attempt, err := strconv.Atoi(job.Labels["tideproject.k8s/attempt"])
	if err != nil || attempt < 1 || strconv.Itoa(attempt) != job.Labels["tideproject.k8s/attempt"] {
		return fail("invalid dispatch attempt")
	}
	lane := job.Labels["tideproject.k8s/role"]
	switch lane {
	case "planner":
		lane = ""
		if ref.Kind == "Task" {
			return fail("invalid Task planner source")
		}
	case "executor":
		if ref.Kind != "Task" {
			return fail("invalid executor source")
		}
	case "verifier":
	default:
		return fail("unknown dispatch role")
	}
	o := Obligation{Namespace: job.Namespace, ProjectUID: job.Labels[projectUIDLabel], SourceUID: uid, Key: uid}
	seat := job.Labels["tideproject.k8s/verify-seat"]
	if seat != "" {
		n, e := strconv.Atoi(seat)
		if e != nil || n < 0 || strconv.Itoa(n) != seat || lane != "verifier" {
			return fail("invalid verifier seat")
		}
	}
	if job.Labels["tideproject.k8s/filter-verifier"] == "true" {
		if lane != "verifier" || ref.Kind != "Task" || attempt != 1 {
			return fail("invalid reduce verifier source")
		}
		return reduceObligationIdentity(job, o)
	}
	if uid != string(ref.UID) {
		return fail("dispatch source UID mismatch")
	}
	return sourceObligationIdentity(job, o, lane)
}

// The caller has validated owner, role, attempt and reservation source identity.
func sourceObligationIdentity(job *batchv1.Job, o Obligation, lane string) (Obligation, string, error) {
	ref := metav1.GetControllerOf(job)
	uid := o.SourceUID
	attempt := job.Labels["tideproject.k8s/attempt"]
	seat := job.Labels["tideproject.k8s/verify-seat"]
	if ref.Kind == "Task" && (strings.HasPrefix(job.Name, stageTaskJobPrefix) || strings.HasPrefix(job.Name, stageTaskCheckJobPrefix)) {
		return stageTaskJobIdentity(job, o, lane)
	}
	if ref.Kind == stageSourceKind {
		return stageJobIdentity(job, o, lane)
	}
	level := strings.ToLower(ref.Kind)
	o.DispatchID = fmt.Sprintf("tide-%s-%s-%s", level, uid, attempt)
	if lane == "verifier" {
		o.DispatchID = fmt.Sprintf("tide-verifier-%s-%s-%s", level, uid, attempt)
	}
	expected := o.DispatchID
	if seat != "" {
		expected += "-seat" + seat
	}
	if job.Name != expected {
		return Obligation{}, "", fmt.Errorf("dispatch name and attempt disagree")
	}
	return o, lane, nil
}

func reduceObligationIdentity(job *batchv1.Job, o Obligation) (Obligation, string, error) {
	fail := func(message string) (Obligation, string, error) { return Obligation{}, "", fmt.Errorf("%s", message) }
	uid, seat := o.SourceUID, job.Labels["tideproject.k8s/verify-seat"]
	ref := metav1.GetControllerOf(job)
	o.Key = FilterReservationKey(uid)
	expected := fmt.Sprintf("tide-verifier-filter-%s-1", uid)
	if seat != "" {
		expected = fmt.Sprintf("tide-tourn-panel-%s-s%s", uid, seat)
		seatIndex, _ := strconv.Atoi(seat)
		o.Key = TournamentReservationKey(uid, seatIndex)
	}
	if job.Name != expected {
		return fail("invalid candidate verifier identity")
	}
	o.DispatchID = job.Annotations[ReduceDispatchAnnotation]
	if o.DispatchID != "" {
		prefix := fmt.Sprintf("tide-reduce-%s-", ref.UID)
		suffix := strings.TrimPrefix(o.DispatchID, prefix)
		n, e := strconv.Atoi(suffix)
		if !strings.HasPrefix(o.DispatchID, prefix) || e != nil || n < 0 || strconv.Itoa(n) != suffix {
			return fail("invalid pinned reduce dispatch")
		}
	}
	return o, reduceLane, nil
}

func classifyObligation(ctx context.Context, reader client.Reader, job *batchv1.Job, project *tidev1.Project, proposed bool) (Obligation, bool, error) {
	invalid := func(message string) (Obligation, bool, error) { return Obligation{}, false, fmt.Errorf("%s", message) }
	o, lane, err := obligationIdentity(job)
	if err != nil {
		return Obligation{}, false, err
	}
	if retained := job.Annotations[usageAcknowledgementAnnotation]; retained != "" {
		if o.DispatchID == "" || retained != jobAcknowledgement(job, o.DispatchID) || !terminalObligationJob(job) {
			return invalid("invalid retained Job acknowledgement")
		}
		return Obligation{}, true, nil
	}
	ref := metav1.GetControllerOf(job)
	var source client.Object
	if ref.Kind == "Project" {
		source = &tidev1.Project{}
	} else {
		source, err = newSettlementSource(ref.Kind)
	}
	if err != nil {
		return Obligation{}, false, err
	}
	if err := reader.Get(ctx, client.ObjectKey{Namespace: job.Namespace, Name: ref.Name}, source); err != nil {
		return Obligation{}, false, err
	}
	if task, ok := source.(*tidev1.Task); ok {
		o.LeafExecutor = lane == "executor" && IsLeafExecutorTask(task)
	}
	if source.GetUID() != ref.UID {
		return invalid("dispatch source was replaced")
	}
	if task, ok := source.(*tidev1.Task); ok && (isStageTaskSettlement(task) || strings.HasPrefix(job.Name, stageTaskJobPrefix) || strings.HasPrefix(job.Name, stageTaskCheckJobPrefix)) {
		return classifyStageTaskJob(ctx, reader, job, task, project, o, proposed)
	}
	if scope, ok := source.(*tidev1.Stage); ok {
		return classifyStageJob(job, scope, project, o, proposed)
	}
	var marker, expected string
	if root, ok := source.(*tidev1.Project); ok {
		if root.UID != project.UID {
			return invalid("root Project mismatch")
		}
		if lane == "" {
			marker, expected = root.Status.Budget.PlannerRolledUpUID, fmt.Sprintf("tide-project-%s-1", root.UID)
		} else {
			marker, expected = root.Status.VerifierRolledUpUID, fmt.Sprintf("tide-verifier-project-%s-1", root.UID)
		}
	} else {
		_, m, id, e := settlementSource(source, lane)
		if e != nil {
			return Obligation{}, false, e
		}
		marker, expected = *m, id
	}
	if lane == reduceLane && o.DispatchID == "" {
		if source.(*tidev1.Task).Status.Attempt != 0 {
			return invalid("historical reduce dispatch is not pinned")
		}
		o.DispatchID = expected
	}
	if o.DispatchID == marker {
		if !terminalObligationJob(job) {
			return invalid("nonterminal Job has a settlement acknowledgement")
		}
		return Obligation{}, true, nil
	}
	if o.DispatchID != expected && !laterObligationDispatch(o.DispatchID, expected) {
		return invalid("historical dispatch lacks retained acknowledgement")
	}
	cents, err := strconv.ParseInt(job.Labels[reservedCostLabel], 10, 64)
	if err != nil || cents < 0 {
		return invalid("missing or invalid reservation estimate")
	}
	o.Cents = cents
	return o, false, nil
}

// Repair dispatch creates the Job before publishing the source's new attempt.
// Its original identity is already validated; a later attempt is an obligation,
// never evidence that an older charge has been acknowledged.
func laterObligationDispatch(actual, expected string) bool {
	i := strings.LastIndexByte(expected, '-')
	if i < 0 || !strings.HasPrefix(actual, expected[:i+1]) {
		return false
	}
	current, err := strconv.Atoi(expected[i+1:])
	if err != nil {
		return false
	}
	next, err := strconv.Atoi(actual[i+1:])
	return err == nil && next > current
}
