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

package controller

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/go-logr/logr/funcr"
	"sigs.k8s.io/controller-runtime/pkg/log"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// This optional envtest probe counts authoritative witness reads without
// retaining request keys, arguments, object content or credential values.
// It preserves every read and measures only the two explicit reader surfaces;
// writes, Client.Get calls and background manager work are outside its scope.
type stageTaskReadProbe struct {
	client.Reader
	measurement *stageTaskReadMeasurement
}

type stageTaskReadMeasurement struct {
	mu    sync.Mutex
	stats map[string]stageTaskReadStat
}

type stageTaskReadStat struct {
	Count          int     `json:"count"`
	Failures       int     `json:"failures"`
	Seconds        float64 `json:"seconds"`
	MaximumSeconds float64 `json:"maximumSeconds"`
}

func (r *stageTaskReadProbe) observe(operation string, object any, started time.Time, err error) {
	r.measurement.mu.Lock()
	defer r.measurement.mu.Unlock()
	key := operation + " " + reflect.TypeOf(object).String()
	s := r.measurement.stats[key]
	s.Count++
	if err != nil {
		s.Failures++
	}
	elapsed := time.Since(started).Seconds()
	s.Seconds += elapsed
	s.MaximumSeconds = max(s.MaximumSeconds, elapsed)
	r.measurement.stats[key] = s
}

func (r *stageTaskReadProbe) Get(ctx context.Context, key client.ObjectKey, object client.Object, opts ...client.GetOption) error {
	started := time.Now()
	err := r.Reader.Get(ctx, key, object, opts...)
	r.observe("Get", object, started, err)
	return err
}

func (r *stageTaskReadProbe) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	started := time.Now()
	err := r.Reader.List(ctx, list, opts...)
	r.observe("List", list, started, err)
	return err
}

// admissionVerifications counts, from the opt-in admission timing records of
// one lane, the guards that asked for input verification and those answered by
// a verification already made in the same read session.
type admissionVerifications struct {
	mu     sync.Mutex
	guards int
	reused int
}

func (v *admissionVerifications) full() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.guards - v.reused
}

func countAdmissionVerifications(ctx context.Context, role string) (context.Context, *admissionVerifications) {
	counts := &admissionVerifications{}
	logger := funcr.New(func(prefix, args string) {
		GinkgoWriter.Println(prefix, args)
		if !strings.Contains(args, `"role"="`+role+`"`) || !strings.Contains(args, `"status"="success"`) {
			return
		}
		counts.mu.Lock()
		defer counts.mu.Unlock()
		switch {
		case strings.Contains(args, `"operation"="verify-input"`):
			counts.guards++
		case strings.Contains(args, `"operation"="verify-reuse"`):
			counts.reused++
		}
	}, funcr.Options{Verbosity: 1})
	return log.IntoContext(ctx, logger), counts
}

func stageTaskAdmissionReadProbe(r *TaskReconciler) func(*tidev1.Task) func(error) {
	if os.Getenv("TIDE_EXECUTOR_ADMISSION_MEASUREMENT") != "" {
		return executorAdmissionMeasurement(r)
	}
	path := os.Getenv("TIDE_STAGE_TASK_ADMISSION_READ_EVIDENCE")
	if path == "" {
		return func(*tidev1.Task) func(error) { return func(error) {} }
	}
	return func(task *tidev1.Task) func(error) {
		original := r.Deps.CompletionReader
		endpoint := r.Deps.EndpointAdmission.Reader
		measurement := &stageTaskReadMeasurement{stats: make(map[string]stageTaskReadStat)}
		probe := &stageTaskReadProbe{Reader: original, measurement: measurement}
		r.Deps.CompletionReader = probe
		r.Deps.EndpointAdmission.Reader = &stageTaskReadProbe{Reader: endpoint, measurement: measurement}
		// Separate wrappers preserve each reader's transport and configuration.
		started := time.Now()
		return func(err error) {
			r.Deps.CompletionReader = original
			r.Deps.EndpointAdmission.Reader = endpoint
			measurement.mu.Lock()
			raw, encodeErr := json.Marshal(map[string]any{"qualification": "envtest synchronous Task reconciliation; two explicit authoritative readers only; no Kind worker or inference", "taskUID": task.UID, "failed": err != nil, "elapsedSeconds": time.Since(started).Seconds(), "reads": measurement.stats})
			measurement.mu.Unlock()
			Expect(encodeErr).NotTo(HaveOccurred())
			file, openErr := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			Expect(openErr).NotTo(HaveOccurred())
			_, writeErr := file.Write(append(raw, '\n'))
			Expect(writeErr).NotTo(HaveOccurred())
			Expect(file.Close()).To(Succeed())
		}
	}
}
