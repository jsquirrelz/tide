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

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jsquirrelz/tide/test/qualification/stagecpu/nativeaudit"
)

func TestMissingAuditInputRefuses(t *testing.T) {
	var b bytes.Buffer
	if run(nil, &b, &b) != 2 {
		t.Fatal("missing audit input passed")
	}
}

func TestSnapshotRefusalNamesTheUndeclaredField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	if err := os.WriteFile(path, []byte(`{"project":{"spec":{"gates":{}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, err bytes.Buffer
	if run([]string{"--repo", t.TempDir(), "--snapshot", path}, &out, &err) != 2 || out.Len() != 0 ||
		!strings.Contains(err.String(), `unknown field "gates"`) {
		t.Fatalf("stale snapshot refusal: %q", err.String())
	}
}

func TestPrintCompiledBindingIsInertAndExclusive(t *testing.T) {
	var out, err bytes.Buffer
	if run([]string{"--expected-source-binding"}, &out, &err) != 0 {
		t.Fatal("compiled binding unavailable", err.String())
	}
	var binding nativeaudit.SourceBinding
	if json.Unmarshal(out.Bytes(), &binding) != nil || binding.ApplicationSource != nativeaudit.ExpectedSourceBinding().ApplicationSource || len(binding.Files) != 7 {
		t.Fatal("invalid compiled binding")
	}
	for _, args := range [][]string{{"--capture"}, {"--repo=missing"}, {"--snapshot=missing"}, {"--kubeconfig=missing"}, {"positional"}} {
		out.Reset()
		if run(append([]string{"--expected-source-binding"}, args...), &out, &err) != 2 || out.Len() != 0 {
			t.Fatal("mixed mode passed", args)
		}
	}
}
