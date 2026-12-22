/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// DispatchLogsHandler binds logs to the requested immutable run, Job and Pod.
type DispatchLogsHandler struct {
	Inventory *DispatchesHandler
	Logs      *LogsHandler
}

func (h *DispatchLogsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	flusher.Flush()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	validationCtx, validationCancel := context.WithTimeout(ctx, 10*time.Second)
	pod, err := h.resolve(validationCtx, r)
	validationCancel()
	if err != nil {
		writeDispatchLogError(w, flusher, err)
		return
	}
	stream, err := h.Logs.openStream(ctx, h.Logs.Clientset, pod.Namespace, pod.Name, &corev1.PodLogOptions{Container: r.URL.Query().Get("container"), Follow: true, Timestamps: true, TailLines: new(int64(200))})
	if err != nil {
		writeDispatchLogError(w, flusher, fmt.Errorf("log source unavailable"))
		return
	}
	defer func() { _ = stream.Close() }()
	// pods/log has no UID precondition. Re-read after opening, before releasing
	// any bytes, so a name replacement during resolution cannot cross sources.
	reader := h.Inventory.JobsReader
	if reader == nil {
		reader = h.Inventory.Client
	}
	var current corev1.Pod
	checkCtx, checkCancel := context.WithTimeout(ctx, 10*time.Second)
	err = reader.Get(checkCtx, client.ObjectKeyFromObject(pod), &current)
	checkCancel()
	if err != nil || current.UID != pod.UID {
		writeDispatchLogError(w, flusher, fmt.Errorf("pod identity changed while opening logs"))
		return
	}
	streamDispatchLogs(ctx, w, flusher, stream, h.Logs.idleTimeout)
}

func (h *DispatchLogsHandler) resolve(ctx context.Context, r *http.Request) (*corev1.Pod, error) {
	q := r.URL.Query()
	for _, key := range []string{"namespace", "projectUid", "job", "jobUid", "pod", "podUid", "container"} {
		if q.Get(key) == "" {
			return nil, fmt.Errorf("exact source requires %s", key)
		}
	}
	ns := q.Get("namespace")
	reader := h.Inventory.JobsReader
	if reader == nil {
		reader = h.Inventory.Client
	}
	var project tidev1alpha3.Project
	if err := reader.Get(ctx, client.ObjectKey{Namespace: ns, Name: chi.URLParam(r, "name")}, &project); err != nil || string(project.UID) != q.Get("projectUid") {
		return nil, fmt.Errorf("project identity unavailable or changed")
	}
	members, err := h.Inventory.members(ctx, &project)
	if errors.Is(err, errLegacyTopologyUnsupported) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("source ownership unavailable")
	}
	var job batchv1.Job
	if err := reader.Get(ctx, client.ObjectKey{Namespace: ns, Name: q.Get("job")}, &job); err != nil || string(job.UID) != q.Get("jobUid") {
		return nil, fmt.Errorf("job identity unavailable or changed")
	}
	ref := metav1.GetControllerOf(&job)
	if ref == nil {
		return nil, fmt.Errorf("job has no dispatch owner")
	}
	member, ok := members[string(ref.UID)]
	if !ok || member.Name != ref.Name || member.Kind != ref.Kind || !matchesReadLineage(&job, string(project.UID), member.Kind, member.Name, member.UID) {
		return nil, fmt.Errorf("job does not belong to this Project run")
	}
	var pod corev1.Pod
	if err := reader.Get(ctx, client.ObjectKey{Namespace: ns, Name: q.Get("pod")}, &pod); err != nil || string(pod.UID) != q.Get("podUid") {
		return nil, fmt.Errorf("pod identity unavailable or changed")
	}
	podOwner := metav1.GetControllerOf(&pod)
	if podOwner == nil || podOwner.Kind != "Job" || podOwner.Name != job.Name || podOwner.UID != job.UID {
		return nil, fmt.Errorf("pod does not belong to the selected Job")
	}
	for _, containers := range [][]corev1.Container{pod.Spec.InitContainers, pod.Spec.Containers} {
		for _, c := range containers {
			if c.Name == q.Get("container") {
				return &pod, nil
			}
		}
	}
	return nil, fmt.Errorf("container is absent from selected Pod")
}

func writeDispatchLogError(w http.ResponseWriter, f http.Flusher, err error) {
	body, _ := json.Marshal(map[string]string{"error": err.Error()})
	writeSSEEvent(w, f, "source-error", string(body))
}

func streamDispatchLogs(ctx context.Context, w http.ResponseWriter, f http.Flusher, stream io.Reader, idle time.Duration) {
	type frame struct {
		line string
		err  error
		end  bool
	}
	frames := make(chan frame, 16)
	go func() {
		defer close(frames)
		scanner := bufio.NewScanner(stream)
		scanner.Buffer(make([]byte, 64*1024), 1<<20)
		for scanner.Scan() {
			select {
			case frames <- frame{line: scanner.Text()}:
			case <-ctx.Done():
				return
			}
		}
		select {
		case frames <- frame{end: true, err: scanner.Err()}:
		case <-ctx.Done():
		}
	}()
	timer := time.NewTimer(idle)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			writeSSEEvent(w, f, "idle-timeout", "{}")
			return
		case item, ok := <-frames:
			if !ok {
				return
			}
			if item.end {
				if item.err != nil {
					writeDispatchLogError(w, f, fmt.Errorf("log read failed"))
				} else {
					writeSSEEvent(w, f, "ended", "{}")
				}
				return
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", item.line); err != nil {
				return
			}
			f.Flush()
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(idle)
		}
	}
}
