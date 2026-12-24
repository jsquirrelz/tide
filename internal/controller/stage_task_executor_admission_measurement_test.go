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
	"errors"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/go-logr/logr/funcr"
	"sigs.k8s.io/controller-runtime/pkg/log"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// Optional diagnostics enclose the actual top-level reconcile/dispatch. Calls
// retain order and every synchronous client surface, including status writes.
// Stack witnesses attribute independent callbacks/fences without replacing them.
// Native attribution requires separately authenticated complete-path witnesses;
// API timings include transport plus this instrumentation and are not additive.
// Background manager and Lease renewals are not separated from concurrent work.
type executorAdmissionEvent struct {
	Surface   string   `json:"surface"`
	Operation string   `json:"operation"`
	Object    string   `json:"object"`
	Stack     []string `json:"stack"`
	Seconds   float64  `json:"seconds"`
	Failed    bool     `json:"failed"`
}
type executorAdmissionEvents struct {
	mu     sync.Mutex
	events []executorAdmissionEvent
}

func (m *executorAdmissionEvents) record(surface, op string, obj any, start time.Time, err error) {
	pcs := make([]uintptr, 48)
	n := runtime.Callers(3, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	var stack []string
	for {
		f, more := frames.Next()
		if strings.HasPrefix(f.Function, "github.com/jsquirrelz/tide/") {
			stack = append(stack, f.Function)
		}
		if !more {
			break
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, executorAdmissionEvent{surface, op, reflect.TypeOf(obj).String(), stack, time.Since(start).Seconds(), err != nil})
}

type executorAdmissionReader struct {
	client.Reader
	events  *executorAdmissionEvents
	surface string
}

func (p *executorAdmissionReader) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	s := time.Now()
	err := p.Reader.Get(ctx, key, obj, opts...)
	p.events.record(p.surface, "Get", obj, s, err)
	return err
}
func (p *executorAdmissionReader) List(ctx context.Context, obj client.ObjectList, opts ...client.ListOption) error {
	s := time.Now()
	err := p.Reader.List(ctx, obj, opts...)
	p.events.record(p.surface, "List", obj, s, err)
	return err
}

type executorAdmissionClient struct {
	client.Client
	events *executorAdmissionEvents
}

func (p *executorAdmissionClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	s := time.Now()
	err := p.Client.Get(ctx, key, obj, opts...)
	p.events.record("Client", "Get", obj, s, err)
	return err
}
func (p *executorAdmissionClient) List(ctx context.Context, obj client.ObjectList, opts ...client.ListOption) error {
	s := time.Now()
	err := p.Client.List(ctx, obj, opts...)
	p.events.record("Client", "List", obj, s, err)
	return err
}
func (p *executorAdmissionClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	s := time.Now()
	err := p.Client.Create(ctx, obj, opts...)
	p.events.record("Client", "Create", obj, s, err)
	return err
}
func (p *executorAdmissionClient) Update(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
	s := time.Now()
	err := p.Client.Update(ctx, obj, opts...)
	p.events.record("Client", "Update", obj, s, err)
	return err
}
func (p *executorAdmissionClient) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	s := time.Now()
	err := p.Client.Patch(ctx, obj, patch, opts...)
	p.events.record("Client", "Patch", obj, s, err)
	return err
}
func (p *executorAdmissionClient) Delete(ctx context.Context, obj client.Object, opts ...client.DeleteOption) error {
	s := time.Now()
	err := p.Client.Delete(ctx, obj, opts...)
	p.events.record("Client", "Delete", obj, s, err)
	return err
}
func (p *executorAdmissionClient) Status() client.SubResourceWriter {
	return executorAdmissionStatus{SubResourceWriter: p.Client.Status(), events: p.events}
}

type executorAdmissionStatus struct {
	client.SubResourceWriter
	events *executorAdmissionEvents
}

func (p executorAdmissionStatus) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	s := time.Now()
	err := p.SubResourceWriter.Update(ctx, obj, opts...)
	p.events.record("Status", "Update", obj, s, err)
	return err
}
func (p executorAdmissionStatus) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	s := time.Now()
	err := p.SubResourceWriter.Patch(ctx, obj, patch, opts...)
	p.events.record("Status", "Patch", obj, s, err)
	return err
}

func executorAdmissionMeasurement(r *TaskReconciler) func(*tidev1.Task) func(error) {
	path := os.Getenv("TIDE_EXECUTOR_ADMISSION_MEASUREMENT")
	return func(_ *tidev1.Task) func(error) {
		original, reader, endpoint := r.Client, r.Deps.CompletionReader, r.Deps.EndpointAdmission.Reader
		events := &executorAdmissionEvents{}
		if os.Getenv("TIDE_EXECUTOR_ADMISSION_UNWRAPPED") != "true" {
			r.Client = &executorAdmissionClient{Client: original, events: events}
			r.Deps.CompletionReader = &executorAdmissionReader{Reader: reader, events: events, surface: "CompletionReader"}
			r.Deps.EndpointAdmission.Reader = &executorAdmissionReader{Reader: endpoint, events: events, surface: "EndpointReader"}
		}
		start := time.Now()
		var before syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &before); err != nil {
			panic(err)
		}
		return func(err error) {
			elapsed := time.Since(start).Seconds()
			var after syscall.Rusage
			if err := syscall.Getrusage(syscall.RUSAGE_SELF, &after); err != nil {
				panic(err)
			}
			seconds := func(value syscall.Timeval) float64 {
				return float64(value.Sec) + float64(value.Usec)/1e6
			}
			r.Client, r.Deps.CompletionReader, r.Deps.EndpointAdmission.Reader = original, reader, endpoint
			events.mu.Lock()
			defer events.mu.Unlock()
			raw, encodeErr := json.Marshal(map[string]any{"qualification": "synthetic envtest full synchronous Task reconciliation; no executor or inference", "elapsedSeconds": elapsed, "processUserSeconds": seconds(after.Utime) - seconds(before.Utime), "processSystemSeconds": seconds(after.Stime) - seconds(before.Stime), "processCPUIncludesConcurrentWork": true, "failed": err != nil, "unwrapped": os.Getenv("TIDE_EXECUTOR_ADMISSION_UNWRAPPED") == "true", "events": events.events, "nativeExactPerCallbackTimingAvailable": false})
			if encodeErr != nil {
				panic(encodeErr)
			}
			file, openErr := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if openErr != nil {
				panic(openErr)
			}
			if _, err := file.Write(append(raw, '\n')); err != nil {
				panic(err)
			}
			if err := file.Close(); err != nil {
				panic(err)
			}
		}
	}
}

// Replay genuine retained input/transport at real now. The API is the captured
// snapshot in a fake client, not a live API observation. No capture identity,
// clocks, credentials, native objects or refs are changed. An expiry error is
// not HMAC authentication: VerifyFor checks expiry before the MAC.
func TestStageTaskExecutorAdmissionCapturedDiagnostic(t *testing.T) {
	t.Parallel()
	path := os.Getenv("TIDE_EXECUTOR_CAPTURE_SNAPSHOT")
	native := os.Getenv("TIDE_EXECUTOR_CAPTURE_NATIVE")
	if path == "" || native == "" {
		t.Skip("private capture diagnostics are opt-in")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot struct{ Items []json.RawMessage }
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	scheme := k8sruntime.NewScheme()
	for _, add := range []func(*k8sruntime.Scheme) error{tidev1.AddToScheme, batchv1.AddToScheme, corev1.AddToScheme, coordinationv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	decoder := serializer.NewCodecFactory(scheme).UniversalDeserializer()
	objects := make([]client.Object, 0, len(snapshot.Items))
	var task *tidev1.Task
	var job *batchv1.Job
	for _, entry := range snapshot.Items {
		obj, _, err := decoder.Decode(entry, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		o := obj.(client.Object)
		objects = append(objects, o)
		if o.GetUID() == "6564f308-b24a-4bf0-a052-dee4b41d7f06" {
			task = o.(*tidev1.Task)
		}
		if o.GetUID() == "43e938b1-4683-4b3f-8a5b-fc6200ef5ea0" {
			job = o.(*batchv1.Job)
		}
	}
	if task == nil || job == nil {
		t.Fatal("original capture identity missing")
	}
	api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
	repo, err := gogit.PlainOpen(native)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadTaskExecutionInput(context.Background(), repo, task)
	if err != nil {
		t.Fatal(err)
	}
	r := &TaskReconciler{Client: api, Scheme: scheme, Deps: TaskReconcilerDeps{CompletionReader: api, Reservations: budget.NewReservationStore(), SigningKey: []byte(strings.Repeat("test-only-no-original-key", 2)), ReserveEstimateCents: 10, EndpointAdmission: &podjob.EndpointAdmission{Reader: api, ExecutorCapacity: 4096, ReadyForDispatch: func() bool { return true }}}}
	for range 3 {
		start := time.Now()
		err := r.checkStageTaskJobToken(task, input, job)
		if err == nil || !strings.Contains(err.Error(), "expired") {
			t.Fatal("genuine expired transport path not reached")
		}
		t.Logf("genuine captured original token rejection: elapsedSeconds=%.6f expiry-before-MAC, not signature authentication", time.Since(start).Seconds())
	}

	for range 3 {
		checks := 0
		starter := stageTaskJobStarter{Reader: api, Writer: api, Check: func(context.Context, *tidev1.Task, *tidev1.Project, *batchv1.Job) error {
			checks++
			return r.checkStageTaskJobToken(task, input, job)
		}}
		start := time.Now()
		_, err := starter.Start(context.Background(), task, job)
		if err == nil {
			t.Fatal("genuine expired original starter gained activation authority")
		}
		t.Logf("genuine original complete starter rejecting diagnostic elapsedSeconds=%.6f callbackChecks=%d", time.Since(start).Seconds(), checks)
	}
	// Native counter is a separate read-only subset diagnostic. Wrapping changes
	// concrete storer type and adds catalog validation; timing is not production.
	disk := repo.Storer.(interface{ Filesystem() billy.Filesystem })
	final := &outcomeFinalReadFilesystem{Filesystem: disk.Filesystem(), objects: make(map[plumbing.Hash]int)}
	counter := &outcomeDispatchObservationCounter{Storer: repo.Storer, fs: final, reads: make(map[plumbing.Hash]int)}
	counted := *repo
	counted.Storer = counter
	for range 3 {
		start := time.Now()
		if _, err := stageadmission.ReadTaskExecutionInput(context.Background(), &counted, task); err != nil {
			t.Fatal(err)
		}
		t.Logf("captured retained-input subset wrapped diagnostic elapsedSeconds=%.6f", time.Since(start).Seconds())
	}
	total := 0
	for _, n := range counter.reads {
		total += n
	}
	t.Logf("subset native initial uniqueObjects=%d reads=%d finalLooseObjects=%d finalCatalogTraversals=%d", len(counter.reads), total, len(final.objects), final.catalogs.Load())
}

// Extend the existing measurement controls with the real executor entry point:
// debug observation must not change its current-read count or error identity.
type executorAdmissionFailureReader struct {
	client.Reader
	calls   int
	failure error
}

func (r *executorAdmissionFailureReader) Get(context.Context, client.ObjectKey, client.Object, ...client.GetOption) error {
	r.calls++
	return r.failure
}
func TestAdmissionTimingExecutorCurrentReadParity(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		scheme := k8sruntime.NewScheme()
		if err := tidev1.AddToScheme(scheme); err != nil {
			t.Fatal(err)
		}
		api := fake.NewClientBuilder().WithScheme(scheme).Build()
		sentinel := errors.New("TOKEN_SECRET_ARGS_ENV_SENTINEL")
		reader := &executorAdmissionFailureReader{Reader: api, failure: sentinel}
		r := &TaskReconciler{Client: api, Deps: TaskReconcilerDeps{CompletionReader: reader, Reservations: budget.NewReservationStore(), ReserveEstimateCents: 10, EndpointAdmission: &podjob.EndpointAdmission{ExecutorCapacity: 1, ReadyForDispatch: func() bool { return true }}}}
		task := &tidev1.Task{}
		task.UID = "11111111-1111-4111-8111-111111111111"
		verbosity := 0
		if enabled {
			verbosity = 1
		}
		var records []string
		ctx := log.IntoContext(context.Background(), funcr.New(func(prefix, args string) { records = append(records, prefix+args) }, funcr.Options{Verbosity: verbosity}))
		_, _, err := r.dispatchStageTask(ctx, task)
		if err != sentinel || reader.calls != 1 {
			t.Fatal("current-read callback or error identity changed", err, reader.calls)
		}
		if !enabled && len(records) != 0 {
			t.Fatal("default observation emitted")
		}
		if enabled && (len(records) != 2 || strings.Contains(strings.Join(records, ""), sentinel.Error())) {
			t.Fatal("unsafe or duplicate timing", records)
		}
	}
}
