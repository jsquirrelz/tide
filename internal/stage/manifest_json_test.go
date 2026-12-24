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
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jsquirrelz/tide/pkg/dispatch"
)

type ManifestJSONEmbedded struct {
	Exact string `json:"exact"`
}

type manifestJSONObjectScalar map[string]any

func (s *manifestJSONObjectScalar) UnmarshalJSON(raw []byte) error {
	return json.Unmarshal(raw, (*map[string]any)(s))
}

type manifestJSONTextStruct struct {
	Value string `json:"value"`
}

func (s *manifestJSONTextStruct) UnmarshalText(raw []byte) error { s.Value = string(raw); return nil }

type manifestJSONTextArray [1]string

func (s *manifestJSONTextArray) UnmarshalText(raw []byte) error { s[0] = string(raw); return nil }

type manifestJSONTextBytes []byte

func (s *manifestJSONTextBytes) UnmarshalText(raw []byte) error {
	*s = append((*s)[:0], raw...)
	return nil
}

type manifestJSONTextMap map[string]string

func (s *manifestJSONTextMap) UnmarshalText(raw []byte) error {
	*s = map[string]string{"value": string(raw)}
	return nil
}

type manifestJSONTextSlice []string

func (s *manifestJSONTextSlice) UnmarshalText(raw []byte) error {
	*s = []string{string(raw)}
	return nil
}

func TestManifestJSONCompositionPreservesTextScalarStructuralRejection(t *testing.T) {
	t.Parallel()
	for _, typ := range []reflect.Type{reflect.TypeFor[manifestJSONTextStruct](), reflect.TypeFor[manifestJSONTextArray](), reflect.TypeFor[manifestJSONTextMap](), reflect.TypeFor[manifestJSONTextSlice](), reflect.TypeFor[manifestJSONTextBytes]()} {
		old, oldErr := manifestJSONReference([]byte(`"text"`), typ, false)
		got, gotErr := manifestJSONReference([]byte(`"text"`), typ, true)
		if fmt.Sprint(oldErr) != fmt.Sprint(gotErr) || !reflect.DeepEqual(old, got) {
			t.Fatalf("text scalar structural contract changed for %v: old=%v %v new=%v %v", typ, old, oldErr, got, gotErr)
		}
	}
	raw := []byte(`{"manifestVersion":1,"childMode":"tasks","children":[{"childKey":"child","spec":"text"}]}`)
	if got, err := DecodeChildManifest(raw, "tasks", func(*manifestJSONTextStruct) error { return nil }); err == nil || got != nil {
		t.Fatal("typed text scalar bypassed original manifest structural rejection")
	}
}

type manifestJSONPayload struct {
	*ManifestJSONEmbedded
	Values  map[string]*ManifestJSONEmbedded `json:"values"`
	At      time.Time                        `json:"at"`
	Items   []ManifestJSONEmbedded           `json:"items"`
	Data    []byte                           `json:"data"`
	Quoted  int                              `json:"quoted,string"`
	Scalar  manifestJSONObjectScalar         `json:"scalar"`
	Ignored string                           `json:"-"`
}

// The reference uses the former independent scans, including the intervening
// typed decode. Comparing errors protects precedence as well as acceptance.
func manifestJSONReference(raw []byte, typ reflect.Type, combined bool) (any, error) {
	var fields, fatal error
	if combined {
		fields, fatal = inspectManifestJSON(raw, typ)
	} else {
		fatal = dispatch.RejectDuplicateJSONKeys(raw)
	}
	if fatal != nil {
		return nil, fatal
	}
	value := reflect.New(typ).Interface()
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		return nil, err
	}
	if !combined {
		fields = exactManifestFields(raw, typ)
	}
	if fields != nil {
		return nil, fields
	}
	return value, nil
}

func TestManifestJSONCompositionPreservesStrictContracts(t *testing.T) {
	t.Parallel()
	valid := `{"exact":"x","values":{"PATH":{"exact":"a"},"path":{"exact":"b"}},"at":"2026-10-08T00:00:00Z","items":[{"exact":"v"}],"data":"YQ==","quoted":"3","scalar":{"authored":{"AnyCase":1}}}`
	cases := map[string]string{
		"valid embedded maps bytes quoted and custom scalar": valid,
		"null":                          `null`,
		"null nested":                   strings.Replace(valid, `{"exact":"a"}`, `null`, 1),
		"alias":                         strings.Replace(valid, `"exact":"x"`, `"Exact":"x"`, 1),
		"nested alias":                  strings.Replace(valid, `"exact":"v"`, `"Exact":"v"`, 1),
		"escaped exact name":            strings.Replace(valid, `"exact":"x"`, `"\u0065xact":"x"`, 1),
		"escaped duplicate":             strings.Replace(valid, `"exact":"x"`, `"exact":"x","\u0065xact":"y"`, 1),
		"map duplicate":                 strings.Replace(valid, `"PATH":{"exact":"a"}`, `"PATH":{"exact":"a"},"PATH":{"exact":"b"}`, 1),
		"custom object duplicate":       strings.Replace(valid, `"AnyCase":1`, `"AnyCase":1,"AnyCase":2`, 1),
		"custom object invalid date":    strings.Replace(valid, `"2026-10-08T00:00:00Z"`, `{"unknown":true}`, 1),
		"ignored field":                 strings.Replace(valid, `"exact":"x"`, `"Ignored":"x"`, 1),
		"unknown":                       strings.Replace(valid, `"exact":"x"`, `"unknown":"x"`, 1),
		"field error after typed error": strings.Replace(strings.Replace(valid, `"exact":"x"`, `"Exact":"x"`, 1), `"quoted":"3"`, `"quoted":"invalid"`, 1),
		"duplicate before typed error":  strings.Replace(valid, `"exact":"x"`, `"unknown":false,"unknown":true,"quoted":4`, 1),
		"trailing":                      valid + ` {}`,
		"trailing malformed":            valid + ` {`,
		"malformed":                     `{`,
		"wrong root type":               `[]`,
		"wrong nested type":             strings.Replace(valid, `[{"exact":"v"}]`, `{"exact":"v"}`, 1),
		"wrong byte type":               strings.Replace(valid, `"YQ=="`, `{"unknown":true}`, 1),
		"invalid byte encoding":         strings.Replace(valid, `"YQ=="`, `"!"`, 1),
		"depth 64":                      strings.Repeat(`[`, 64) + `0` + strings.Repeat(`]`, 64),
		"depth 65":                      strings.Repeat(`[`, 65) + `0` + strings.Repeat(`]`, 65),
	}
	typ := reflect.TypeFor[manifestJSONPayload]()
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			old, oldErr := manifestJSONReference([]byte(raw), typ, false)
			got, gotErr := manifestJSONReference([]byte(raw), typ, true)
			if fmt.Sprint(oldErr) != fmt.Sprint(gotErr) || !reflect.DeepEqual(old, got) {
				t.Fatalf("contract changed: old=%v %v new=%v %v", old, oldErr, got, gotErr)
			}
			if name == "valid embedded maps bytes quoted and custom scalar" && gotErr != nil {
				t.Fatal(gotErr)
			}
		})
	}
}

func TestManifestJSONCompositionKeepsConcurrentPayloadsIndependent(t *testing.T) {
	t.Parallel()
	valid := []byte(`{"exact":"valid","values":{"PATH":{"exact":"one"},"path":{"exact":"two"}}}`)
	alias := []byte(`{"Exact":"changed"}`)
	duplicate := []byte(`{"exact":"first","\u0065xact":"second"}`)
	var wg sync.WaitGroup
	failures := make(chan error, 32)
	for range 32 {
		wg.Go(func() {
			for range 8 {
				for _, raw := range [][]byte{valid, alias, duplicate, valid} {
					old, oldErr := manifestJSONReference(raw, reflect.TypeFor[manifestJSONPayload](), false)
					got, gotErr := manifestJSONReference(raw, reflect.TypeFor[manifestJSONPayload](), true)
					if fmt.Sprint(oldErr) != fmt.Sprint(gotErr) || !reflect.DeepEqual(old, got) {
						failures <- fmt.Errorf("concurrent fresh payload changed: %v versus %v", oldErr, gotErr)
						return
					}
				}
			}
		})
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
}

func TestManifestJSONCompositionPreservesNumericAndUnicodeTokens(t *testing.T) {
	t.Parallel()
	type payload struct {
		Number json.Number                `json:"number"`
		Any    any                        `json:"any"`
		Text   string                     `json:"text"`
		Values map[string]json.RawMessage `json:"values"`
	}
	cases := map[string][]byte{
		"large exact integer":                         []byte(`{"number":9007199254740993,"any":9007199254740993}`),
		"huge exponent number":                        []byte(`{"number":1e10000}`),
		"huge exponent interface range error":         []byte(`{"number":1,"any":1e10000}`),
		"range error before alias":                    []byte(`{"Number":1,"any":1e10000}`),
		"negative zero":                               []byte(`{"number":-0,"any":-0}`),
		"negative exponent zero":                      []byte(`{"number":-0e10}`),
		"malformed number":                            []byte(`{"number":01}`),
		"escaped equivalent field duplicate":          []byte(`{"number":1,"\u006eumber":2}`),
		"escaped supplementary key duplicate":         []byte(`{"values":{"😀":1,"\ud83d\ude00":2}}`),
		"unpaired surrogate replacement":              []byte(`{"text":"\ud800"}`),
		"replacement equivalent duplicate":            []byte(`{"values":{"\ud800":1,"\ufffd":2}}`),
		"invalid unicode escape":                      []byte(`{"text":"\uZZZZ"}`),
		"invalid UTF8 replaced by unfiltered decoder": append(append([]byte(`{"text":"`), 0xff), []byte(`"}`)...),
		"invalid UTF8 equivalent duplicate":           append(append([]byte(`{"values":{"`), 0xff), []byte(`":1,"\ufffd":2}}`)...),
	}
	typ := reflect.TypeFor[payload]()
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			oldFatal := dispatch.RejectDuplicateJSONKeys(raw)
			_, gotFatal := inspectManifestJSON(raw, typ)
			if fmt.Sprint(oldFatal) != fmt.Sprint(gotFatal) {
				t.Fatalf("lexical scan changed: old=%v new=%v", oldFatal, gotFatal)
			}
			old, oldErr := manifestJSONReference(raw, typ, false)
			got, gotErr := manifestJSONReference(raw, typ, true)
			if fmt.Sprint(oldErr) != fmt.Sprint(gotErr) || !reflect.DeepEqual(old, got) {
				t.Fatalf("typed token contract changed: old=%v %v new=%v %v", old, oldErr, got, gotErr)
			}
			if name == "large exact integer" && (gotErr != nil || got.(*payload).Number.String() != "9007199254740993") {
				t.Fatal("exact typed integer changed", gotErr)
			}
			if name == "huge exponent number" && (gotErr != nil || got.(*payload).Number.String() != "1e10000") {
				t.Fatal("scanner imposed a numeric range policy", gotErr)
			}
			if name == "negative zero" && (gotErr != nil || got.(*payload).Number.String() != "-0" || !math.Signbit(got.(*payload).Any.(float64))) {
				t.Fatal("original negative zero changed", gotErr)
			}
		})
	}
	// Unfiltered encoding/json replacement remains the old scanner contract;
	// public manifest decoding must still enforce its original UTF-8 preflight.
	raw := append(append([]byte(`{"manifestVersion":1,"childMode":"tasks","children":[{"childKey":"child","spec":{"goal":"`), 0xff), []byte(`"}}]}`)...)
	if got, err := DecodeChildManifest(raw, "tasks", validateManifestTestSpec); got != nil || err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatal("original UTF-8 admission preflight changed", err)
	}
}
