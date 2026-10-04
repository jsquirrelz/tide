package stage

import (
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func assertTaskEnvelope(t *testing.T, input *TaskInput) {
	t.Helper()
	raw, err := encodeTaskInput(input)
	if err != nil {
		t.Fatal(err)
	}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: input.Task.Name, Namespace: input.Namespace, UID: types.UID(input.Task.UID)}, Spec: *input.Spec.DeepCopy()}
	ref := tidev1.StageArtifactRef{Path: taskInputPath, Commit: strings.Repeat("a", 40), SHA256: plannerInputDigest(raw), SourceUID: input.Task.UID}
	execution, err := NewTaskExecution(task, ref, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []string{"valid", "digest", "owner", "parent", "attempt", "Job", "nil"} {
		t.Run("envelope/"+mutation, func(t *testing.T) {
			e := execution.DeepCopy()
			switch mutation {
			case "digest":
				e.Input.SHA256 = strings.Repeat("f", 64)
			case "owner":
				e.OwnerUID = "replaced"
			case "parent":
				e.Parent.Revision++
			case "attempt":
				e.Attempt++
			case "Job":
				e.JobName = "other"
			case "nil":
				e = nil
			}
			envelope, err := input.Envelope(e)
			if mutation != "valid" {
				if err == nil {
					t.Fatal("accepted changed execution")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if envelope.TaskUID != input.Task.UID || envelope.AttemptID != e.ID || envelope.LoopRunID != input.Task.UID || envelope.Prompt != input.Prompt || envelope.PromptPath != "" || envelope.Role != "executor" || envelope.Level != "task" || envelope.Branch != input.Branch || envelope.SignedToken != "" {
				t.Fatal("transport lost immutable input or acquired credentials")
			}
			envelope.Provider.Params["temperature"] = "changed"
			envelope.FilesTouched[0] = "changed"
			if input.Provider.Params["temperature"] == "changed" || input.Spec.FilesTouched[0] == "changed" {
				t.Fatal("transport aliases retained input")
			}
		})
	}
	for _, kind := range []string{"rung", "tidepool", "override"} {
		t.Run("unsupported/"+kind, func(t *testing.T) {
			copied, err := DecodeTaskInput(raw)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "rung":
				copied.Spec.Rung = "plan"
			case "tidepool":
				copied.Spec.Tidepool = &tidev1.TidepoolSpec{}
			case "override":
				copied.Spec.DispatchOverride = &tidev1.DispatchOverride{}
			}
			updated, err := encodeTaskInput(copied)
			if err != nil {
				t.Fatal(err)
			}
			owner := task.DeepCopy()
			owner.Spec = copied.Spec
			reference := ref
			reference.SHA256 = plannerInputDigest(updated)
			e, err := NewTaskExecution(owner, reference, 1, execution.RequestedAt)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := copied.Envelope(e); err == nil || !strings.Contains(err.Error(), "auxiliary") {
				t.Fatalf("unsupported Task shape was flattened: %v", err)
			}
		})
	}

}
