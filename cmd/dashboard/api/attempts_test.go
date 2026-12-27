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

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jsquirrelz/tide/internal/taskattempts"
)

// The receipts themselves are covered where the controller writes them
// (internal/controller, "Task repair from a checkpoint").
func TestAttemptsAnswersForOneProject(t *testing.T) {
	h, project, _ := planFixture(t)
	router := chi.NewRouter()
	router.Get("/projects/{name}/attempts", h.GetAttempts)
	get := func(target string) (int, string) {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		return w.Code, w.Body.String()
	}
	base := "/projects/" + project.Name + "/attempts"
	code, body := get(base + "?namespace=" + project.Namespace)
	var history taskattempts.History
	if err := json.Unmarshal([]byte(body), &history); code != http.StatusOK || err != nil || history.Project != project.Name || len(history.Tasks) != 1 || history.Tasks[0].Key != "result" || len(history.Tasks[0].Attempts) != 1 || history.Tasks[0].Attempts[0].Unreadable != "" {
		t.Fatal(code, body, err)
	}
	if code, body := get(base + "?task=other&namespace=" + project.Namespace); code != http.StatusOK || !strings.Contains(body, `"tasks":[]`) {
		t.Error("unknown Task", code, body)
	}
	if code, body := get(base); code != http.StatusBadRequest || !strings.Contains(body, "namespace") {
		t.Error("no namespace", code, body)
	}
	if code, body := get("/projects/none/attempts?namespace=ns"); code != http.StatusNotFound || !strings.Contains(body, "not found") {
		t.Error("unknown Project", code, body)
	}
	h.StageWorkspaceRoot = t.TempDir()
	if code, body := get(base + "?namespace=" + project.Namespace); code != http.StatusServiceUnavailable || !strings.Contains(body, "retained work could not be opened") {
		t.Error("pruned workspace", code, body)
	}
}
