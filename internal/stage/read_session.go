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
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// A read session lets the guards of one piece of admission work share their
// API reads. Every guard re-reads the Project inventory, ancestry and
// credentials it depends on; without a session each re-read reaches the API, so
// one dispatch costs guards × objects requests and slows as the Project's
// history grows.
//
// Within a session a successful read of a Project, Stage, Task or Secret is
// answered once from the API and then from memory. Any write the session sends
// drops every cached object and list of the resource it names, before and
// after the request, whatever its outcome. Leases, Jobs, Pods and watches are
// never cached: their state moves outside the Project Lease. Writers that do
// not hold the Lease are not seen until the session ends; a guard re-read
// never closed that race either, because no write is conditional on a second
// object, and the next reconcile observes the change.
type readSession struct {
	mu        sync.Mutex
	responses map[string]map[string]sessionResponse
	// writes counts the writes sent per resource, so a read that was in
	// flight while one was sent is not stored.
	writes map[string]int
	// verified holds successful guard verifications (ReuseVerifiedInput).
	// Every write the session sends, to any resource, drops them all;
	// allWrites counts those writes for verifications in flight.
	verified  map[string]verifiedAnswer
	allWrites int
}

type sessionResponse struct {
	status int
	header http.Header
	body   []byte
}

type readSessionKey struct{}

// WithReadSession returns a context whose API reads share one read session.
func WithReadSession(ctx context.Context) context.Context {
	return context.WithValue(ctx, readSessionKey{}, &readSession{responses: map[string]map[string]sessionResponse{}, writes: map[string]int{}, verified: map[string]verifiedAnswer{}})
}

func readSessionFrom(ctx context.Context) *readSession {
	session, _ := ctx.Value(readSessionKey{}).(*readSession)
	return session
}

// ReadSessionTransport serves requests made under WithReadSession from their
// session. It is a rest.Config wrapper: every client built from the wrapped
// configuration takes part, so writes through any of them reach the session.
func ReadSessionTransport(next http.RoundTripper) http.RoundTripper {
	return readSessionTransport{next: next}
}

type readSessionTransport struct{ next http.RoundTripper }

// WrappedRoundTripper names the transport underneath, so client-go can cancel
// requests and report transport details through it.
func (t readSessionTransport) WrappedRoundTripper() http.RoundTripper { return t.next }

func (t readSessionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	session := readSessionFrom(req.Context())
	if session == nil {
		return t.next.RoundTrip(req)
	}
	resource, cacheable := sessionResource(req.URL.Path)
	if req.Method != http.MethodGet {
		if err := fenceNativePass(req.Context()); err != nil {
			return nil, err
		}
		session.drop(resource)
		defer session.drop(resource)
		return t.next.RoundTrip(req)
	}
	if !cacheable || req.URL.Query().Get("watch") != "" {
		return t.next.RoundTrip(req)
	}
	key := req.URL.RequestURI() + "\x00" + req.Header.Get("Accept")
	cached, writes, ok := session.load(resource, key)
	if ok {
		return cached.response(req), nil
	}
	resp, err := t.next.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		return resp, err
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	cached = sessionResponse{status: resp.StatusCode, header: resp.Header.Clone(), body: body}
	session.store(resource, key, writes, cached)
	return cached.response(req), nil
}

func (r sessionResponse) response(req *http.Request) *http.Response {
	return &http.Response{
		Status: fmt.Sprintf("%d %s", r.status, http.StatusText(r.status)), StatusCode: r.status, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: r.header.Clone(), Body: io.NopCloser(bytes.NewReader(r.body)), ContentLength: int64(len(r.body)), Request: req,
	}
}

func (s *readSession) load(resource, key string) (sessionResponse, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cached, ok := s.responses[resource][key]
	return cached, s.writes[resource], ok
}

func (s *readSession) store(resource, key string, writes int, response sessionResponse) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writes[resource] != writes {
		return
	}
	if s.responses[resource] == nil {
		s.responses[resource] = map[string]sessionResponse{}
	}
	s.responses[resource][key] = response
}

func (s *readSession) drop(resource string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes[resource]++
	delete(s.responses, resource)
	s.allWrites++
	clear(s.verified)
}

// sessionCachedResources are the resources whose reads a session may share.
var sessionCachedResources = map[string]bool{
	"tideproject.k8s/projects": true,
	"tideproject.k8s/stages":   true,
	"tideproject.k8s/tasks":    true,
	"/secrets":                 true,
}

// sessionResource names the group and resource of an API path
// (/api/v1/[namespaces/{ns}/]{resource}/... or
// /apis/{group}/{version}/[namespaces/{ns}/]{resource}/...) and reports
// whether a session may cache its reads.
func sessionResource(path string) (string, bool) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	var group string
	switch {
	case len(parts) >= 3 && parts[0] == "api":
		parts = parts[2:]
	case len(parts) >= 4 && parts[0] == "apis":
		group, parts = parts[1], parts[3:]
	default:
		return path, false
	}
	if len(parts) >= 3 && parts[0] == "namespaces" {
		parts = parts[2:]
	}
	if len(parts) == 0 {
		return path, false
	}
	resource := group + "/" + parts[0]
	return resource, sessionCachedResources[resource]
}
