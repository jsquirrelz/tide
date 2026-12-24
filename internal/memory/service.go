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

package memory

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

const maxBodyBytes = 64 << 10

// Service exposes the five scoped operations over authenticated HTTP. Scope
// always comes from verified claims; request bodies cannot name a scope.
type Service struct {
	Store    *Store
	Verifier *Verifier
	Now      func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

type searchRequest struct {
	Query string `json:"query"`
	Keys  Keys   `json:"keys"`
	Limit int    `json:"limit"`
}

type getRequest struct {
	IDs []string `json:"ids"`
}

type proposeRequest struct {
	Records []Record `json:"records"`
}

type forgetRequest struct {
	IDs                []string `json:"ids"`
	ExpectedGeneration uint64   `json:"expectedGeneration"`
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		http.Error(w, "encoding failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrConflict):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "conflicting receipt"})
	case errors.Is(err, ErrResurrected):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "deleted content"})
	case errors.Is(err, ErrStale):
		writeJSON(w, http.StatusPreconditionFailed, map[string]string{"error": "stale generation"})
	case errors.Is(err, ErrQuota):
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "scope quota exhausted"})
	case errors.Is(err, ErrDenied):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "denied"})
	default:
		// Validation detail stays server-side; responses reveal no content.
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
	}
}

func (s *Service) authenticate(w http.ResponseWriter, r *http.Request, roles ...string) (*Claims, bool) {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "credential required"})
		return nil, false
	}
	claims, err := s.Verifier.Verify(strings.TrimPrefix(header, "Bearer "), s.now())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "credential rejected"})
		return nil, false
	}
	if slices.Contains(roles, claims.Role) {
		return claims, true
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "role denied"})
	return nil, false
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if decoder.Decode(into) != nil || decoder.More() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return false
	}
	return true
}

// Handler routes the five operations plus an unauthenticated health probe.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /v1/search", func(w http.ResponseWriter, r *http.Request) {
		claims, ok := s.authenticate(w, r, RoleRecall, RoleOperator)
		if !ok {
			return
		}
		var request searchRequest
		if !decode(w, r, &request) {
			return
		}
		records, err := s.Store.Search(claims.Scope(), request.Query, request.Keys, request.Limit)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"records": records})
	})
	mux.HandleFunc("POST /v1/get", func(w http.ResponseWriter, r *http.Request) {
		claims, ok := s.authenticate(w, r, RoleRecall, RoleOperator)
		if !ok {
			return
		}
		var request getRequest
		if !decode(w, r, &request) {
			return
		}
		records, err := s.Store.Get(claims.Scope(), request.IDs)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"records": records})
	})
	mux.HandleFunc("POST /v1/propose", func(w http.ResponseWriter, r *http.Request) {
		claims, ok := s.authenticate(w, r, RoleRecall)
		if !ok {
			return
		}
		var request proposeRequest
		if !decode(w, r, &request) {
			return
		}
		ids, err := s.Store.Propose(claims.Scope(), request.Records)
		if err != nil {
			fail(w, err)
			return
		}
		generation, _ := s.Store.Generation(claims.Scope())
		writeJSON(w, http.StatusOK, map[string]any{"ids": ids, "generation": generation})
	})
	mux.HandleFunc("POST /v1/ingest", func(w http.ResponseWriter, r *http.Request) {
		claims, ok := s.authenticate(w, r, RoleIngest)
		if !ok {
			return
		}
		var request Receipt
		if !decode(w, r, &request) {
			return
		}
		ids, err := s.Store.Ingest(claims.Scope(), request)
		if err != nil {
			fail(w, err)
			return
		}
		generation, _ := s.Store.Generation(claims.Scope())
		writeJSON(w, http.StatusOK, map[string]any{"ids": ids, "generation": generation})
	})
	mux.HandleFunc("POST /v1/forget", func(w http.ResponseWriter, r *http.Request) {
		claims, ok := s.authenticate(w, r, RoleOperator)
		if !ok {
			return
		}
		var request forgetRequest
		if !decode(w, r, &request) {
			return
		}
		if err := s.Store.Forget(claims.Scope(), request.IDs, request.ExpectedGeneration); err != nil {
			fail(w, err)
			return
		}
		generation, _ := s.Store.Generation(claims.Scope())
		writeJSON(w, http.StatusOK, map[string]any{"generation": generation})
	})
	return http.TimeoutHandler(mux, 10*time.Second, "memory operation timed out")
}
