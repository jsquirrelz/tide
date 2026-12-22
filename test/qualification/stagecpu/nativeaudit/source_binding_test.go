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

package nativeaudit

import (
	"context"
	"reflect"
	"testing"
)

func TestCompiledSourceBindingIsExactAndIndependent(t *testing.T) {
	original := ExpectedSourceBinding()
	if len(original.Files) != 7 || original.ApplicationSource != applicationSource || original.ManagerImage != managerImage {
		t.Fatal("compiled binding is incomplete")
	}
	bound := sourceBinding("instrumented-source", "instrumented-image")
	if bound.ApplicationSource != "instrumented-source" || bound.ManagerImage != "instrumented-image" || !reflect.DeepEqual(bound.Files, original.Files) {
		t.Fatal("build binding changed canonical file authority")
	}
	bound.Files["internal/stage/task_input.go"] = "tampered"
	if !reflect.DeepEqual(original, ExpectedSourceBinding()) {
		t.Fatal("caller mutated compiled binding")
	}
}

func TestSourceBindingMismatchCannotPassTemporal(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"source", "image", "file"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			repo, snapshot := fixture(t)
			snapshot.CausalSource = ExpectedSourceBinding()
			switch fault {
			case "source":
				snapshot.CausalSource.ApplicationSource = "wrong-source"
			case "image":
				snapshot.CausalSource.ManagerImage = "wrong-image"
			case "file":
				snapshot.CausalSource.Files["internal/stage/task_input.go"] = "wrong-file"
			}
			result := Audit(context.Background(), repo, snapshot)
			if result.Pass || result.Temporal {
				t.Fatal("mismatched binding passed", result)
			}
		})
	}
}
