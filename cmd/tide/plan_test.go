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
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/jsquirrelz/tide/internal/planreview"
)

// planCluster is an API server with one Project whose Stage retains three plan
// revisions. It fails the test on any request that is not a read.
type planCluster struct {
	dashboards []string
	answer     func(w http.ResponseWriter, revision string) bool
	asked      []string
}

func (p *planCluster) client(t *testing.T) kubernetes.Interface {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("a plan command sent %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		services := "/api/v1/namespaces/tide-system/services"
		query := r.URL.Query()
		switch r.URL.Path {
		case services:
			if query.Get("labelSelector") != "control-plane=dashboard" {
				t.Errorf("selector %q", query.Get("labelSelector"))
			}
			items := make([]string, len(p.dashboards))
			for n, name := range p.dashboards {
				items[n] = fmt.Sprintf(`{"metadata":{"name":%q,"namespace":"tide-system"}}`, name)
			}
			_, _ = fmt.Fprintf(w, `{"kind":"ServiceList","apiVersion":"v1","items":[%s]}`, strings.Join(items, ","))
		case services + "/http:tide-dashboard:http/proxy/api/v1/projects/queue/plan":
			p.asked = append(p.asked, query.Get("stage")+"@"+query.Get("revision"))
			if query.Get("namespace") != "team" {
				t.Errorf("namespace %q", query.Get("namespace"))
			}
			if p.answer != nil && p.answer(w, query.Get("revision")) {
				return
			}
			revision := int64(3)
			if raw := query.Get("revision"); raw != "" {
				_, _ = fmt.Sscan(raw, &revision)
			}
			_ = json.NewEncoder(w).Encode(planOfRevision(revision))
		case services + "/http:tide-dashboard:http/proxy/api/v1/projects/queue/attempts":
			p.asked = append(p.asked, query.Get("namespace")+"/"+query.Get("task"))
			if p.answer == nil || !p.answer(w, "") {
				_, _ = w.Write([]byte(`{"project":"queue","namespace":"team","tasks":[{"name":"task-1","key":"write-docs","stage":"stage-a","revision":1,"attempts":[{"number":1,"state":"Failed","reason":"wall-clock-exhausted: x"}]}]}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func planOfRevision(revision int64) *planreview.Plan {
	consumer := planreview.Child{Key: "consumer", WaitsFor: []string{"producer"}, Outputs: []string{"consumer.go"}, ChecksInherited: true, Prompt: "Use queue.Item."}
	if revision == 3 {
		consumer.WaitsFor = []string{}
	}
	return &planreview.Plan{Namespace: "team", Project: planreview.Reference{Name: "queue", UID: "p"}, Stage: planreview.Reference{Name: "stage-a", UID: "s"}, Revision: revision, Revisions: []int64{1, 2, 3},
		State: planreview.StateWaiting, Digest: strings.Repeat(fmt.Sprint(revision), 64), ChildMode: "tasks", Children: []planreview.Child{{Key: "producer", WaitsFor: []string{}}, consumer},
		Criteria: []planreview.Criterion{{ID: "works", Description: fmt.Sprintf("wording %d", revision)}}, Document: "# Queue <a>"}
}

func options(from, to int64) planOptions {
	return planOptions{project: "queue", namespace: "team", dashboardNamespace: "tide-system", format: "human", from: from, to: to}
}

func TestPlanShowPrintsOneRevision(t *testing.T) {
	for _, test := range []struct {
		format, want string
		revision     int64
	}{
		{"human", "Revision  3, waiting for approval", 0},
		{"human", "Revision  2, waiting for approval", 2},
		{"json", `"document": "# Queue <a>"`, 0},
	} {
		cluster := &planCluster{dashboards: []string{"tide-dashboard"}}
		var out bytes.Buffer
		show := options(0, 0)
		show.revision, show.format = test.revision, test.format
		if err := planShowRun(t.Context(), cluster.client(t), show, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), test.want) {
			t.Errorf("%s: %q is not in\n%s", test.format, test.want, out.String())
		}
		var view planreview.Plan
		if err := json.Unmarshal(out.Bytes(), &view); test.format == "json" && (err != nil || view.Revision != 3) {
			t.Errorf("JSON output is not the plan: %v", err)
		}
	}
}

func TestPlanShowTakesAStageAsApproveNamesIt(t *testing.T) {
	cluster := &planCluster{dashboards: []string{"tide-dashboard"}}
	show := options(0, 0)
	show.stage = "stage/stage-a"
	if err := planShowRun(t.Context(), cluster.client(t), show, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cluster.asked, []string{"stage-a@"}) {
		t.Errorf("asked %v", cluster.asked)
	}
}

func TestPlanDiffChoosesTheRevisionsToCompare(t *testing.T) {
	for name, test := range map[string]struct {
		from, to int64
		asked    []string
	}{
		"the last change":     {0, 0, []string{"@", "stage-a@2"}},
		"named":               {1, 3, []string{"@3", "stage-a@1"}},
		"from an older one":   {1, 0, []string{"@", "stage-a@1"}},
		"the change before 2": {0, 2, []string{"@2", "stage-a@1"}},
	} {
		cluster := &planCluster{dashboards: []string{"tide-dashboard"}}
		var out bytes.Buffer
		if err := planDiffRun(t.Context(), cluster.client(t), options(test.from, test.to), &out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.Equal(cluster.asked, test.asked) {
			t.Errorf("%s: asked %v, want %v", name, cluster.asked, test.asked)
		}
		if test.to != 2 && !strings.Contains(out.String(), "consumer: it waited for producer") {
			t.Errorf("%s: the lost dependency is missing\n%s", name, out.String())
		}
	}
}

func TestPlanCommandsExplainFailures(t *testing.T) {
	refuse := func(code int, body string) func(http.ResponseWriter, string) bool {
		return func(w http.ResponseWriter, _ string) bool {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(body))
			return true
		}
	}
	one := []string{"tide-dashboard"}
	for name, test := range map[string]struct {
		cluster planCluster
		options planOptions
		want    string
	}{
		"no dashboard":        {planCluster{}, options(0, 0), "no TIDE dashboard in namespace tide-system"},
		"two dashboards":      {planCluster{dashboards: []string{"a", "b"}}, options(0, 0), "a, b"},
		"dashboard refuses":   {planCluster{dashboards: one, answer: refuse(409, `{"error":"project queue has 2 planned Stages; name one: x, y"}`)}, options(0, 0), "name one: x, y"},
		"dashboard is older":  {planCluster{dashboards: one, answer: refuse(404, "404 page not found\n")}, options(0, 0), "Upgrade TIDE"},
		"page instead of API": {planCluster{dashboards: one, answer: refuse(200, "<!doctype html>")}, options(0, 0), "Upgrade TIDE"},
		"another API":         {planCluster{dashboards: one, answer: refuse(200, "{}")}, options(0, 0), "Upgrade TIDE"},
		"no access":           {planCluster{dashboards: one, answer: refuse(403, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","message":"services is forbidden","code":403}`)}, options(0, 0), "services/proxy"},
		"backwards":           {planCluster{dashboards: one}, options(3, 1), "not later"},
		"nothing before":      {planCluster{dashboards: one}, options(0, 1), "no revision before 1"},
		"format":              {planCluster{dashboards: one}, planOptions{format: "yaml"}, "human or json"},
	} {
		var out bytes.Buffer
		err := planDiffRun(t.Context(), test.cluster.client(t), test.options, &out)
		if err == nil || !strings.Contains(err.Error(), test.want) || out.Len() != 0 {
			t.Errorf("%s: %v, want %q (output %q)", name, err, test.want, out.String())
		}
	}
}

func TestAttemptsPrintsWhatTheDashboardKnows(t *testing.T) {
	for format, want := range map[string]string{"human": "Task write-docs (task-1), Stage stage-a revision 1\n  Attempt 1: Failed\n", "json": `"reason": "wall-clock-exhausted: x"`} {
		cluster := &planCluster{dashboards: []string{"tide-dashboard"}}
		var out bytes.Buffer
		request := options(0, 0)
		request.format = format
		if err := attemptsRun(t.Context(), cluster.client(t), request, "write-docs", &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), want) || !slices.Equal(cluster.asked, []string{"team/write-docs"}) {
			t.Errorf("%s: asked %v, printed %q", format, cluster.asked, out.String())
		}
	}
	for want, answer := range map[string]string{"Upgrade TIDE": "404 page not found\n", "retained work": `{"error":"the Project's retained work could not be opened"}`} {
		cluster := &planCluster{dashboards: []string{"tide-dashboard"}, answer: func(w http.ResponseWriter, _ string) bool {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(answer))
			return true
		}}
		var out bytes.Buffer
		if err := attemptsRun(t.Context(), cluster.client(t), options(0, 0), "", &out); err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
			t.Errorf("%v, want %q", err, want)
		}
	}
}

func TestPlanCommandIsRegistered(t *testing.T) {
	root := buildRootForTest()
	for _, verb := range []string{"show", "diff"} {
		command, _, err := root.Find([]string{"plan", verb})
		if err != nil || command.Name() != verb {
			t.Errorf("tide plan %s: %v", verb, err)
		}
	}
	if command, _, err := root.Find([]string{"attempts"}); err != nil || command.Name() != "attempts" {
		t.Errorf("tide attempts: %v", err)
	}
}
