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
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestProjectActivityImmutableScopeAndOccurrenceTime(t *testing.T) {
	members := map[string]dispatchOwner{"task-new": {Kind: "Task", Name: "task", UID: "task-new"}}
	first := metav1.NewTime(time.Unix(10, 0))
	last := metav1.NewTime(time.Unix(20, 0))
	event := corev1.Event{ObjectMeta: metav1.ObjectMeta{UID: "event-1"}, InvolvedObject: corev1.ObjectReference{Kind: "Task", Name: "task", UID: "task-new"}, Reason: "DispatchHeld", Message: "awaiting approval", Count: 3, EventTime: metav1.NewMicroTime(first.Time), LastTimestamp: last}
	old := event.DeepCopy()
	old.UID = "event-old"
	old.InvolvedObject.UID = "task-old"
	mismatch := event.DeepCopy()
	mismatch.UID = "event-wrong-kind"
	mismatch.InvolvedObject.Kind = "Plan"
	rows := projectActivity(members, []corev1.Event{event, *old, *mismatch})
	if len(rows) != 1 || rows[0].UID != "event-1" || rows[0].Count != 3 || !rows[0].Time.Equal(&last) {
		t.Fatalf("incorrect retained activity: %+v", rows)
	}
	event.Series = &corev1.EventSeries{Count: 5, LastObservedTime: metav1.NewMicroTime(time.Unix(30, 0))}
	rows = projectActivity(members, []corev1.Event{event})
	if rows[0].Count != 5 || rows[0].Time.Unix() != 30 {
		t.Fatalf("series occurrence lost: %+v", rows)
	}
}
