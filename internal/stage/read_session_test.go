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

package stage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	utilnet "k8s.io/apimachinery/pkg/util/net"
)

// readSessionAPI answers every request with a body naming its path and a
// per-path version, so a test sees whether a response came from the API.
type readSessionAPI struct {
	calls    map[string]int
	versions map[string]int
	status   int
	err      error
}

func (a *readSessionAPI) RoundTrip(req *http.Request) (*http.Response, error) {
	a.calls[req.Method+" "+req.URL.RequestURI()]++
	if a.err != nil {
		return nil, a.err
	}
	status := http.StatusOK
	if req.Method == http.MethodGet && a.status != 0 {
		status = a.status
	}
	body := fmt.Sprintf("%s v%d", req.URL.Path, a.versions[req.URL.Path])
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func newReadSessionAPI() (*readSessionAPI, http.RoundTripper) {
	api := &readSessionAPI{calls: map[string]int{}, versions: map[string]int{}}
	return api, ReadSessionTransport(api)
}

const (
	sessionStageA  = "/apis/tideproject.k8s/v1alpha3/namespaces/ns/stages/a"
	sessionStages  = "/apis/tideproject.k8s/v1alpha3/namespaces/ns/stages"
	sessionTasks   = "/apis/tideproject.k8s/v1alpha3/namespaces/ns/tasks"
	sessionProject = "/apis/tideproject.k8s/v1alpha3/namespaces/ns/projects/p"
	sessionSecret  = "/api/v1/namespaces/ns/secrets/provider"
)

func sessionRequest(t *testing.T, ctx context.Context, rt http.RoundTripper, method, path string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, "https://api.test"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// Reads repeat against the API until a session is opened. Within one, each
// Project-scoped object and list is read once, and every caller gets its own
// copy of the response.
func TestReadSessionReadsEachObjectOnce(t *testing.T) {
	t.Parallel()
	api, rt := newReadSessionAPI()
	ctx := context.Background()
	sessionRequest(t, ctx, rt, http.MethodGet, sessionStageA)
	sessionRequest(t, ctx, rt, http.MethodGet, sessionStageA)
	if api.calls["GET "+sessionStageA] != 2 {
		t.Fatalf("reads outside a session = %d, want every read to reach the API", api.calls["GET "+sessionStageA])
	}
	delete(api.calls, "GET "+sessionStageA)
	session := WithReadSession(ctx)
	paths := []string{sessionStageA, sessionStages, sessionStages + "?labelSelector=tideproject.k8s%2Fproject%3Dp", sessionProject, sessionSecret}
	for range 3 {
		for _, path := range paths {
			if got, want := sessionRequest(t, session, rt, http.MethodGet, path), strings.SplitN(path, "?", 2)[0]+" v0"; got != want {
				t.Fatalf("session response for %s = %q, want %q", path, got, want)
			}
		}
	}
	for _, path := range paths {
		if api.calls["GET "+path] != 1 {
			t.Fatalf("API reads of %s inside one session = %d, want one", path, api.calls["GET "+path])
		}
	}
	sessionRequest(t, WithReadSession(ctx), rt, http.MethodGet, sessionStageA)
	if api.calls["GET "+sessionStageA] != 2 {
		t.Fatal("a new session must read again")
	}
}

// Leases, Jobs and Pods change outside the Project Lease, and watches stream.
// Those requests always reach the API.
func TestReadSessionNeverCachesExternallyChangedKinds(t *testing.T) {
	t.Parallel()
	api, rt := newReadSessionAPI()
	session := WithReadSession(context.Background())
	paths := []string{
		"/apis/coordination.k8s.io/v1/namespaces/ns/leases/stage-admission-x",
		"/apis/batch/v1/namespaces/ns/jobs/j",
		"/apis/batch/v1/namespaces/ns/jobs",
		"/api/v1/namespaces/ns/pods/p",
		sessionStages + "?watch=true",
	}
	for range 2 {
		for _, path := range paths {
			sessionRequest(t, session, rt, http.MethodGet, path)
		}
	}
	for _, path := range paths {
		if api.calls["GET "+path] != 2 {
			t.Fatalf("API reads of %s = %d, want both", path, api.calls["GET "+path])
		}
	}
}

// A write in the session drops what it may have changed: every cached object
// and list of that resource. Other resources stay cached. A write that fails
// may still have been applied, so it drops them too.
func TestReadSessionDropsWhatItsWritesTouch(t *testing.T) {
	t.Parallel()
	for name, write := range map[string]struct {
		method, path string
		err          error
	}{
		"status update": {http.MethodPut, sessionStageA + "/status", nil},
		"patch":         {http.MethodPatch, sessionStageA, nil},
		"create":        {http.MethodPost, sessionStages, nil},
		"delete":        {http.MethodDelete, sessionStageA, nil},
		"lost response": {http.MethodPut, sessionStageA + "/status", errors.New("connection reset")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			api, rt := newReadSessionAPI()
			session := WithReadSession(context.Background())
			for _, path := range []string{sessionStageA, sessionStages, sessionTasks} {
				sessionRequest(t, session, rt, http.MethodGet, path)
			}
			api.versions[sessionStageA], api.err = 1, write.err
			req, err := http.NewRequestWithContext(session, write.method, "https://api.test"+write.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			if resp, err := rt.RoundTrip(req); err == nil {
				_ = resp.Body.Close()
			} else if !errors.Is(err, write.err) {
				t.Fatal(err)
			}
			api.err = nil
			if got := sessionRequest(t, session, rt, http.MethodGet, sessionStageA); got != sessionStageA+" v1" {
				t.Fatalf("read after the session's own write = %q, want the new version", got)
			}
			sessionRequest(t, session, rt, http.MethodGet, sessionStages)
			sessionRequest(t, session, rt, http.MethodGet, sessionTasks)
			if api.calls["GET "+sessionStages] != 2 || api.calls["GET "+sessionTasks] != 1 {
				t.Fatalf("Stage list reads = %d (want 2), Task list reads = %d (want 1)", api.calls["GET "+sessionStages], api.calls["GET "+sessionTasks])
			}
		})
	}
}

// Only successful reads are remembered.
func TestReadSessionDoesNotCacheFailedReads(t *testing.T) {
	t.Parallel()
	api, rt := newReadSessionAPI()
	session := WithReadSession(context.Background())
	api.status = http.StatusNotFound
	sessionRequest(t, session, rt, http.MethodGet, sessionStageA)
	api.status = 0
	if got := sessionRequest(t, session, rt, http.MethodGet, sessionStageA); got != sessionStageA+" v0" || api.calls["GET "+sessionStageA] != 2 {
		t.Fatalf("a missed read was remembered: %q after %d reads", got, api.calls["GET "+sessionStageA])
	}
}

// writeDuringRead sends a session write while the first read of a path is
// still waiting for its response.
type writeDuringRead struct {
	*readSessionAPI
	write func()
}

func (w *writeDuringRead) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := w.readSessionAPI.RoundTrip(req)
	if req.Method == http.MethodGet && w.write != nil {
		write := w.write
		w.write = nil
		write()
	}
	return resp, err
}

// A read answered before a concurrent write in the same session is not kept:
// it may predate the write.
func TestReadSessionDoesNotKeepReadsOverlappingAWrite(t *testing.T) {
	t.Parallel()
	api, _ := newReadSessionAPI()
	racing := &writeDuringRead{readSessionAPI: api}
	rt := ReadSessionTransport(racing)
	session := WithReadSession(context.Background())
	racing.write = func() {
		api.versions[sessionStageA] = 1
		sessionRequest(t, session, rt, http.MethodPut, sessionStageA+"/status")
	}
	if got := sessionRequest(t, session, rt, http.MethodGet, sessionStageA); got != sessionStageA+" v0" {
		t.Fatalf("overlapping read = %q", got)
	}
	if got := sessionRequest(t, session, rt, http.MethodGet, sessionStageA); got != sessionStageA+" v1" {
		t.Fatalf("read after the overlapping write = %q, want the written version", got)
	}
}

// client-go cancels a request and reports transport details through the
// transports a wrapper names; an opaque wrapper hides them.
func TestReadSessionTransportNamesTheTransportItWraps(t *testing.T) {
	t.Parallel()
	api, transport := newReadSessionAPI()
	wrapper, ok := transport.(utilnet.RoundTripperWrapper)
	if !ok {
		t.Fatal("the read session transport does not expose the transport it wraps")
	}
	if wrapper.WrappedRoundTripper() != http.RoundTripper(api) {
		t.Fatal("the read session transport names another transport")
	}
}
