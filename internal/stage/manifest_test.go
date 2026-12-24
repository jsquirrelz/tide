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
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jsquirrelz/tide/pkg/dispatch"
)

type manifestTestSpec struct {
	Goal string `json:"goal"`
}

func validateManifestTestSpec(spec *manifestTestSpec) error {
	if spec.Goal == "" {
		return errors.New("goal is required")
	}
	return nil
}

func TestDecodeChildManifestValidatesWholeBatch(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"manifestVersion":1,"childMode":"tasks","children":[{"childKey":"first","spec":{"goal":"ship"}},{"childKey":"second","spec":{"goal":"check"}}]}`)
	got, err := DecodeChildManifest(raw, "tasks", validateManifestTestSpec)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Children) != 2 || got.Children[1].Spec.Goal != "check" {
		t.Fatalf("unexpected batch: %+v", got)
	}
	failed := bytesReplace(raw, `"goal":"check"`, `"goal":""`)
	got, err = DecodeChildManifest(failed, "tasks", validateManifestTestSpec)
	if got != nil || err == nil || !strings.Contains(err.Error(), "second") {
		t.Fatalf("invalid last child returned partial batch: %+v %v", got, err)
	}
}

func bytesReplace(raw []byte, old, newValue string) []byte {
	return []byte(strings.Replace(string(raw), old, newValue, 1))
}

func TestDecodeChildManifestRejectsInvalidTransport(t *testing.T) {
	t.Parallel()
	valid := `{"manifestVersion":1,"childMode":"tasks","children":[{"childKey":"first","spec":{"goal":"ship"}}]}`
	cases := map[string][]byte{
		"case alias":             []byte(strings.Replace(valid, `"goal":"ship"`, `"goal":"ignored","Goal":"ship"`, 1)),
		"unknown envelope field": []byte(strings.Replace(valid, `"manifestVersion":1`, `"manifestVersion":1,"wave":0`, 1)),
		"unknown child field":    []byte(strings.Replace(valid, `"childKey":"first"`, `"childKey":"first","uid":"injected"`, 1)),
		"unknown spec field":     []byte(strings.Replace(valid, `"goal":"ship"`, `"goal":"ship","runtimeStatus":"complete"`, 1)),
		"duplicate field":        []byte(strings.Replace(valid, `"goal":"ship"`, `"goal":"ignored","goal":"ship"`, 1)),
		"trailing data":          []byte(valid + ` {}`),
		"malformed":              []byte(`{`),
		"wrong version":          []byte(strings.Replace(valid, `"manifestVersion":1`, `"manifestVersion":2`, 1)),
		"wrong mode":             []byte(strings.Replace(valid, `"tasks"`, `"stages"`, 1)),
		"missing children":       []byte(`{"manifestVersion":1,"childMode":"tasks"}`),
		"null children":          []byte(`{"manifestVersion":1,"childMode":"tasks","children":null}`),
		"null spec":              []byte(strings.Replace(valid, `{"goal":"ship"}`, `null`, 1)),
		"empty child key":        []byte(strings.Replace(valid, `"first"`, `""`, 1)),
		"long child key":         []byte(strings.Replace(valid, `"first"`, `"`+strings.Repeat("x", 65)+`"`, 1)),
		"invalid UTF8":           append([]byte(valid), 0xff),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := DecodeChildManifest(raw, "tasks", validateManifestTestSpec)
			if got != nil || err == nil {
				t.Fatalf("accepted invalid transport: %+v", got)
			}
		})
	}
}

func TestDecodeChildManifestBoundaries(t *testing.T) {
	t.Parallel()
	for _, count := range []int{0, 16, 17} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			t.Parallel()
			manifest := ChildManifest[manifestTestSpec]{ManifestVersion: 1, ChildMode: "stages", Children: make([]ManifestChild[manifestTestSpec], count)}
			for i := range manifest.Children {
				manifest.Children[i] = ManifestChild[manifestTestSpec]{ChildKey: fmt.Sprint(i), Spec: &manifestTestSpec{Goal: "ship"}}
			}
			raw, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			got, err := DecodeChildManifest(raw, "stages", validateManifestTestSpec)
			if count <= 16 {
				if err != nil || got == nil {
					t.Fatalf("valid boundary: %v", err)
				}
			} else if got != nil || err == nil {
				t.Fatal("accepted excess children")
			}
		})
	}
	raw := []byte(`{"manifestVersion":1,"childMode":"tasks","children":[]}`)
	exact := append(raw, []byte(strings.Repeat(" ", 262144-len(raw)))...)
	if _, err := DecodeChildManifest(exact, "tasks", validateManifestTestSpec); err != nil {
		t.Fatal(err)
	}
	calls := 0
	validator := func(spec *manifestTestSpec) error { calls++; return validateManifestTestSpec(spec) }
	if got, err := DecodeChildManifest(append(exact, ' '), "tasks", validator); got != nil || err == nil || calls != 0 {
		t.Fatal("oversize payload was parsed or returned")
	}
	if got, err := DecodeChildManifest[manifestTestSpec](raw, "tasks", nil); got != nil || err == nil {
		t.Fatal("accepted missing validator")
	}
	duplicate := []byte(`{"manifestVersion":1,"childMode":"tasks","children":[{"childKey":"same","spec":{"goal":"ship"}},{"childKey":"same","spec":{"goal":"check"}}]}`)
	if got, err := DecodeChildManifest(duplicate, "tasks", validator); got != nil || err == nil {
		t.Fatal("accepted duplicate membership")
	}
}

func TestDecodeChildManifestPreservesMapKeysAndCustomScalars(t *testing.T) {
	t.Parallel()
	type proposal struct {
		Variables map[string]string `json:"variables"`
		At        time.Time         `json:"at"`
	}
	raw := []byte(`{"manifestVersion":1,"childMode":"tasks","children":[{"childKey":"child","spec":{"variables":{"PATH":"one","path":"two"},"at":"2026-09-14T00:00:00Z"}}]}`)
	got, err := DecodeChildManifest(raw, "tasks", func(*proposal) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	spec := got.Children[0].Spec
	if spec.Variables["PATH"] != "one" || spec.Variables["path"] != "two" || spec.At.Year() != 2026 {
		t.Fatalf("authored map or custom scalar changed: %+v", spec)
	}
}

// A complete typed transport decode must cost less than the former pair of
// wire-only scans; semantic validation and typed decoding still run as well.
// Serial: AllocsPerRun counts process-wide allocations.
func TestDecodeChildManifestAvoidsSecondWireTraversal(t *testing.T) {
	type detail struct {
		Goal   string            `json:"goal"`
		Values map[string]string `json:"values"`
	}
	type proposal struct {
		Details []detail `json:"details"`
	}
	manifest := ChildManifest[proposal]{ManifestVersion: 1, ChildMode: "tasks"}
	for child := range 16 {
		spec := &proposal{}
		for range 16 {
			spec.Details = append(spec.Details, detail{Goal: "ship", Values: map[string]string{"PATH": "one", "path": "two"}})
		}
		manifest.Children = append(manifest.Children, ManifestChild[proposal]{ChildKey: fmt.Sprint(child), Spec: spec})
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	validate := func(spec *proposal) error {
		if len(spec.Details) != 16 {
			return errors.New("detail count changed")
		}
		return nil
	}
	got, err := DecodeChildManifest(raw, "tasks", validate)
	if err != nil || len(got.Children) != 16 {
		t.Fatal("typed complete batch failed", err)
	}
	former := testing.AllocsPerRun(10, func() {
		if err := dispatch.RejectDuplicateJSONKeys(raw); err != nil {
			panic(err)
		}
		if err := exactManifestFields(raw, reflect.TypeFor[ChildManifest[proposal]]()); err != nil {
			panic(err)
		}
	})
	current := testing.AllocsPerRun(10, func() {
		if _, err := DecodeChildManifest(raw, "tasks", validate); err != nil {
			panic(err)
		}
	})
	t.Logf("typed complete decode %.0f allocations; former two wire scans %.0f", current, former)
	if current >= former*0.9 {
		t.Fatalf("complete decoder still repeats wire work: %.0f >= 90%% of %.0f", current, former)
	}
}
