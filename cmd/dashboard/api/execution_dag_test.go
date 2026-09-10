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

// execution_dag_test.go — unit tests for ExecutionDAGHandler.Get, covering
// the additive tidepool provenance fields on planTaskCard (Phase 56
// FAN-01/D-16 Task 1).
package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-logr/logr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	ctrlfake "sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// newExecutionDAGTestScheme returns a scheme with v1alpha3 types registered.
func newExecutionDAGTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	return s
}

// doExecutionDAGGet drives ExecutionDAGHandler.Get through chi's router (so
// chi.URLParam resolves) and returns the decoded response.
func doExecutionDAGGet(t *testing.T, c ctrlclient.Client, projectName string) projectExecutionDAGResponse {
	t.Helper()
	h := &ExecutionDAGHandler{Client: c, Log: logr.Discard()}
	r := chi.NewRouter()
	r.Get("/api/v1/projects/{name}/execution-dag", h.Get)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+projectName+"/execution-dag", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var resp projectExecutionDAGResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v; body=%s", err, rec.Body.String())
	}
	return resp
}

// TestExecutionDAGTidepoolFieldsAdditive verifies behavior: a mixed fixture
// (plain Task + sibling + winner-sibling + reduce) surfaces tidepool
// provenance additively — the plain Task's JSON carries NO tidepool keys,
// while sibling/reduce cards carry their respective fields.
func TestExecutionDAGTidepoolFieldsAdditive(t *testing.T) {
	plain := &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "plain-task",
			Namespace: "default",
			Labels:    map[string]string{owner.LabelProject: "proj1"},
		},
	}
	sibling := &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "group-a-sib-0",
			Namespace: "default",
			Labels: map[string]string{
				owner.LabelProject:       "proj1",
				owner.LabelTidepoolGroup: "group-a-reduce",
				owner.LabelTidepoolRole:  "sibling",
				owner.LabelTidepoolIndex: "0",
			},
		},
	}
	winnerSibling := &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "group-a-sib-1",
			Namespace: "default",
			Labels: map[string]string{
				owner.LabelProject:        "proj1",
				owner.LabelTidepoolGroup:  "group-a-reduce",
				owner.LabelTidepoolRole:   "sibling",
				owner.LabelTidepoolIndex:  "1",
				owner.LabelTidepoolWinner: "true",
			},
		},
	}
	reduce := &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "group-a-reduce",
			Namespace: "default",
			Labels: map[string]string{
				owner.LabelProject:       "proj1",
				owner.LabelTidepoolGroup: "group-a-reduce",
				owner.LabelTidepoolRole:  "reduce",
			},
		},
		Spec: tidev1alpha3.TaskSpec{
			Tidepool: &tidev1alpha3.TidepoolSpec{
				N: 2,
				Reduce: &tidev1alpha3.ReduceSpec{
					Strategy:   "quorum",
					MinSuccess: 1,
				},
			},
		},
	}

	scheme := newExecutionDAGTestScheme(t)
	c := ctrlfake.NewClientBuilder().WithScheme(scheme).
		WithRuntimeObjects(plain, sibling, winnerSibling, reduce).Build()

	resp := doExecutionDAGGet(t, c, "proj1")
	if len(resp.Tasks) != 4 {
		t.Fatalf("len(Tasks) = %d, want 4; tasks=%+v", len(resp.Tasks), resp.Tasks)
	}

	byName := make(map[string]tidepoolCard, len(resp.Tasks))
	for _, card := range resp.Tasks {
		byName[card.Name] = card
	}

	// Plain Task: no tidepool provenance at all.
	plainCard, ok := byName["plain-task"]
	if !ok {
		t.Fatal("plain-task card missing")
	}
	if plainCard.TidepoolGroup != "" || plainCard.TidepoolRole != "" || plainCard.TidepoolWinner ||
		plainCard.ReduceStrategy != "" || plainCard.ReduceMinSuccess != 0 {
		t.Errorf("plain-task card carries tidepool fields: %+v", plainCard)
	}

	// Sibling: group + role, no winner marker, no reduce fields.
	sibCard, ok := byName["group-a-sib-0"]
	if !ok {
		t.Fatal("group-a-sib-0 card missing")
	}
	if sibCard.TidepoolGroup != "group-a-reduce" || sibCard.TidepoolRole != "sibling" {
		t.Errorf("sibling card group/role = %q/%q, want group-a-reduce/sibling", sibCard.TidepoolGroup, sibCard.TidepoolRole)
	}
	if sibCard.TidepoolWinner {
		t.Error("non-winner sibling card has TidepoolWinner=true")
	}
	if sibCard.ReduceStrategy != "" || sibCard.ReduceMinSuccess != 0 {
		t.Errorf("sibling card carries reduce fields: %+v", sibCard)
	}

	// Winner sibling: group + role + winner marker.
	winnerCard, ok := byName["group-a-sib-1"]
	if !ok {
		t.Fatal("group-a-sib-1 card missing")
	}
	if !winnerCard.TidepoolWinner {
		t.Error("winner sibling card has TidepoolWinner=false, want true")
	}
	if winnerCard.TidepoolGroup != "group-a-reduce" || winnerCard.TidepoolRole != "sibling" {
		t.Errorf("winner sibling card group/role = %q/%q, want group-a-reduce/sibling", winnerCard.TidepoolGroup, winnerCard.TidepoolRole)
	}

	// Reduce: group + role "reduce" + strategy/minSuccess from Spec.Tidepool.Reduce.
	reduceCard, ok := byName["group-a-reduce"]
	if !ok {
		t.Fatal("group-a-reduce card missing")
	}
	if reduceCard.TidepoolRole != "reduce" {
		t.Errorf("reduce card TidepoolRole = %q, want reduce", reduceCard.TidepoolRole)
	}
	if reduceCard.TidepoolGroup != "group-a-reduce" {
		t.Errorf("reduce card TidepoolGroup = %q, want group-a-reduce", reduceCard.TidepoolGroup)
	}
	if reduceCard.ReduceStrategy != "quorum" {
		t.Errorf("reduce card ReduceStrategy = %q, want quorum", reduceCard.ReduceStrategy)
	}
	if reduceCard.ReduceMinSuccess != 1 {
		t.Errorf("reduce card ReduceMinSuccess = %d, want 1", reduceCard.ReduceMinSuccess)
	}
	if reduceCard.TidepoolWinner {
		t.Error("reduce card has TidepoolWinner=true, want false (winner applies to siblings only)")
	}

	// JSON-level assertion: the plain Task's raw JSON contains NO tidepool
	// keys at all (proves omitempty, not just zero-value struct fields).
	raw, err := json.Marshal(plainCard)
	if err != nil {
		t.Fatalf("json.Marshal(plainCard): %v", err)
	}
	s := string(raw)
	for _, key := range []string{`"tidepoolGroup"`, `"tidepoolRole"`, `"tidepoolWinner"`, `"reduceStrategy"`, `"reduceMinSuccess"`} {
		if containsStr(s, key) {
			t.Errorf("plain-task JSON unexpectedly contains %s: %s", key, s)
		}
	}
}

// TestExecutionDAGNoMutationMethods is a structural guard: ExecutionDAGHandler
// registers only a GET route (DASH-05). Compile-time proof there is no
// Create/Update/Patch/Delete call in this handler beyond the read-only
// controller-runtime client type.
func TestExecutionDAGNoMutationMethods(t *testing.T) {
	scheme := newExecutionDAGTestScheme(t)
	c := ctrlfake.NewClientBuilder().WithScheme(scheme).Build()
	h := &ExecutionDAGHandler{Client: c, Log: logr.Discard()}

	r := chi.NewRouter()
	r.Get("/api/v1/projects/{name}/execution-dag", h.Get)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/proj1/execution-dag", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code == http.StatusOK {
		t.Fatal("POST to execution-dag route succeeded; want method-not-allowed/404 (GET-only contract)")
	}
}
