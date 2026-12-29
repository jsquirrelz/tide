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
	"encoding/json"
	"strings"
	"testing"
)

func assertTaskInputDecoding(t *testing.T, input *TaskInput) {
	t.Helper()
	if input.Version != taskInputVersion {
		t.Fatalf("new Task input lacks versioned historical ancestry: version %d", input.Version)
	}
	raw, err := encodeTaskInput(input)
	if err != nil {
		t.Fatal(err)
	}

	// Old formats must round-trip without adding fields or changing digests.
	for _, version := range []string{"1", "2"} {
		var legacy map[string]json.RawMessage
		if err := json.Unmarshal(raw, &legacy); err != nil {
			t.Fatal(err)
		}
		if version == "1" {
			delete(legacy, "ancestry")
		}
		delete(legacy, "prerequisites")
		legacy["version"] = json.RawMessage(version)
		old, err := canonicalJSON(legacy)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := DecodeTaskInput(old)
		if err != nil {
			t.Fatal(err)
		}
		roundtrip, err := encodeTaskInput(decoded)
		if err != nil || !bytes.Equal(old, roundtrip) {
			t.Fatal("legacy input digest changed", version, err)
		}
		assertTaskEnvelope(t, decoded)
	}
	if len(input.Ancestry) != 2 || input.Ancestry[0].Parent != *input.Spec.ProjectRef || input.Ancestry[1].Parent != input.Ancestry[0].Stage {
		t.Fatal("nested fixture ancestry was not retained")
	}
	for _, mutation := range []string{"valid", "ancestry missing", "ancestry depth", "ancestry parent", "ancestry cycle", "ancestry leaf", "legacy ancestry", "prompt bytes", "oversized prompt", "prompt commit", "admission", "revision", "policy", "image", "caps", "credentials", "duplicate", "trailing"} {
		t.Run(mutation, func(t *testing.T) {
			copy, err := DecodeTaskInput(raw)
			if err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "ancestry missing":
				copy.Ancestry = nil
			case "ancestry depth":
				copy.Ancestry = append(copy.Ancestry, copy.Ancestry...)
				copy.Ancestry = append(copy.Ancestry, copy.Ancestry...)
			case "ancestry parent":
				copy.Ancestry[0].Parent.UID = "replacement-project"
			case "ancestry cycle":
				copy.Ancestry[0].Stage.UID = copy.Task.UID
			case "ancestry leaf":
				copy.Ancestry[len(copy.Ancestry)-1].Stage.UID = "replacement-parent"
			case "legacy ancestry":
				copy.Version = 1
			case "prompt bytes":
				copy.Prompt += "changed"
			case "oversized prompt":
				copy.Prompt = strings.Repeat("é", plannerTextMaxBytes/2+1)
				copy.PromptRef.SHA256 = plannerInputDigest([]byte(copy.Prompt))
			case "prompt commit":
				copy.PromptRef.Commit = strings.Repeat("f", 40)
			case "admission":
				copy.Admission.Key.Revision++
			case "revision":
				copy.Spec.StageRef.Revision++
			case "policy":
				copy.Policy.Policy.Integration.Enabled = new(false)
			case "image":
				copy.Image = "example.invalid/executor:latest"
			case "caps":
				copy.Caps.Iterations = 0
			}
			encoded, err := json.Marshal(copy)
			if err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "credentials":
				encoded = append([]byte(`{"signedToken":"secret",`), encoded[1:]...)
			case "duplicate":
				encoded = append([]byte(`{"version":1,`), encoded[1:]...)
			case "trailing":
				encoded = append(encoded, []byte(` {}`)...)
			}
			_, err = DecodeTaskInput(encoded)
			if (mutation == "valid") != (err == nil) {
				t.Fatalf("Task snapshot %s: %v", mutation, err)
			}
		})
	}
}
