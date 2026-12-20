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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"strings"
	"unicode/utf8"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ErrManifestInvalid marks a fault in pinned manifest content: its size, file
// type, digest, structure or symbolic child graph. Rereading the same pinned
// bytes cannot clear it, so a root that carries one is refused, not retried.
// Cancellation, I/O and declared outcomes are never marked.
var ErrManifestInvalid = errors.New("manifest content is invalid")

type invalidManifest struct{ err error }

func (e invalidManifest) Error() string      { return e.err.Error() }
func (e invalidManifest) Unwrap() error      { return e.err }
func (invalidManifest) Is(target error) bool { return target == ErrManifestInvalid }

func manifestInvalid(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrManifestInvalid) {
		return err
	}
	if _, ok := OutcomeOf(err); ok {
		return err
	}
	return invalidManifest{err}
}

// RefuseManifest parks err under reason when its sole cause is a manifest
// content fault. A fault joined with any other failure stays that failure.
func RefuseManifest(reason string, err error) error {
	for cause := err; cause != nil; {
		if _, ok := cause.(invalidManifest); ok { //nolint:errorlint // the walk below enforces single-cause chains
			return Park(reason, err)
		}
		if joined, ok := cause.(interface{ Unwrap() []error }); ok {
			causes := joined.Unwrap()
			if len(causes) != 1 {
				return err
			}
			cause = causes[0]
			continue
		}
		cause = errors.Unwrap(cause)
	}
	return err
}

// ChildManifest is a typed transport batch, not an admitted revision. Empty
// children still require a separately validated, evidence-backed no-work plan.
type ChildManifest[T any] struct {
	ManifestVersion int                `json:"manifestVersion"`
	ChildMode       string             `json:"childMode"`
	Children        []ManifestChild[T] `json:"children"`
}

// ManifestChild deliberately has no server name, UID or runtime observation.
// T is the caller's authored proposal schema, not a whole Kubernetes resource.
type ManifestChild[T any] struct {
	ChildKey string `json:"childKey"`
	Spec     *T     `json:"spec"`
}

// DecodeChildManifest rejects invalid transport before returning any children.
// validate must be a read-only typed proposal validator; it must check fields,
// capabilities and references appropriate to T. It is mandatory, including for
// empty batches. Callers still own Project serialization, no-work validation,
// canonical normalization, immutable manifest binding and revision sealing.
func DecodeChildManifest[T any](raw []byte, expectedMode string, validate func(*T) error) (*ChildManifest[T], error) {
	return DecodeChildManifestWithLimits(raw, expectedMode, nil, validate)
}

// DecodeChildManifestWithLimits applies Project byte and child-count limits
// before invoking any semantic callback. Raw whitespace and multibyte UTF-8
// count toward the transport bound. Overrides cannot raise product ceilings.
func DecodeChildManifestWithLimits[T any](raw []byte, expectedMode string, overrides *tidev1alpha3.StageLimits, validate func(*T) error) (*ChildManifest[T], error) {
	limits, err := ResolveLimits(overrides)
	if err != nil {
		return nil, err
	}

	if len(raw) > limits.MaxManifestBytes {
		return nil, fmt.Errorf("child manifest exceeds %d bytes", limits.MaxManifestBytes)
	}
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("child manifest is not valid UTF-8")
	}
	if expectedMode != childModeStages && expectedMode != childModeTasks {
		return nil, fmt.Errorf("invalid expected child mode")
	}
	if validate == nil {
		return nil, fmt.Errorf("typed child validator is required")
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[ChildManifest[T]]())
	if err := manifestJSONErr; err != nil {
		return nil, fmt.Errorf("invalid child manifest: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var manifest ChildManifest[T]
	if err := decoder.Decode(&manifest); err != nil {
		return nil, fmt.Errorf("decode child manifest: %w", err)
	}
	if err := manifestFieldsErr; err != nil {
		return nil, err
	}
	if manifest.ManifestVersion != 1 || manifest.ChildMode != expectedMode {
		return nil, fmt.Errorf("child manifest version or mode mismatch")
	}
	if manifest.Children == nil || len(manifest.Children) > limits.MaxChildren {
		return nil, fmt.Errorf("child manifest requires an array of at most %d children", limits.MaxChildren)
	}
	seen := make(map[string]bool, len(manifest.Children))
	for _, child := range manifest.Children {
		if child.ChildKey == "" || utf8.RuneCountInString(child.ChildKey) > 64 || seen[child.ChildKey] {
			return nil, fmt.Errorf("invalid or duplicate manifest child key")
		}
		seen[child.ChildKey] = true
		if child.Spec == nil {
			return nil, fmt.Errorf("manifest child %q requires a spec", child.ChildKey)
		}
		if err := validate(child.Spec); err != nil {
			return nil, fmt.Errorf("validate manifest child %q: %w", child.ChildKey, err)
		}
	}
	return &manifest, nil
}

// encoding/json accepts case-insensitive struct field aliases. Check the wire
// names against the typed schema so two spellings cannot overwrite each other.
// Map keys retain their authored case; custom JSON scalars validate themselves.
func exactManifestFields(raw json.RawMessage, typ reflect.Type) error {
	unmarshaler := reflect.TypeFor[json.Unmarshaler]()
	if typ.Implements(unmarshaler) || reflect.PointerTo(typ).Implements(unmarshaler) {
		return nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	switch typ.Kind() {
	case reflect.Pointer:
		return exactManifestFields(raw, typ.Elem())
	case reflect.Struct:
		var values map[string]json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return err
		}
		fields := manifestFieldTypes(typ)
		for key, value := range values {
			field, ok := fields[key]
			if !ok {
				return fmt.Errorf("unknown or noncanonical manifest field %q", key)
			}
			if err := exactManifestFields(value, field); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		// encoding/json represents byte slices as base64 strings. The typed
		// decoder already validates their encoding; they have no object fields.
		if typ.Kind() == reflect.Slice && typ.Elem().Kind() == reflect.Uint8 {
			return nil
		}
		var values []json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return err
		}
		for _, value := range values {
			if err := exactManifestFields(value, typ.Elem()); err != nil {
				return err
			}
		}
	case reflect.Map:
		var values map[string]json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return err
		}
		for _, value := range values {
			if err := exactManifestFields(value, typ.Elem()); err != nil {
				return err
			}
		}
	}
	return nil
}

func manifestFieldTypes(typ reflect.Type) map[string]reflect.Type {
	fields := make(map[string]reflect.Type, typ.NumField())
	for field := range typ.Fields() {
		if !field.IsExported() {
			continue
		}
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		if name == "-" {
			continue
		}
		nested := field.Type
		if nested.Kind() == reflect.Pointer {
			nested = nested.Elem()
		}
		if name == "" && field.Anonymous && nested.Kind() == reflect.Struct {
			maps.Copy(fields, manifestFieldTypes(nested))
			continue
		}
		if name == "" {
			name = field.Name
		}
		fields[name] = field.Type
	}
	return fields
}

// inspectManifestJSON scans one fresh payload for ambiguous JSON and exact wire
// fields. JSON errors take precedence; callers defer field errors until their
// independent typed decoder succeeds. Schema metadata belongs only to this call.
func inspectManifestJSON(raw []byte, typ reflect.Type) (error, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	schemas := map[reflect.Type]map[string]reflect.Type{}
	var fieldError error
	var read func(reflect.Type, int) error
	read = func(typ reflect.Type, depth int) error {
		if depth > 64 {
			return errors.New("JSON nesting limit")
		}
		custom := reflect.TypeFor[json.Unmarshaler]()
		for typ != nil {
			if typ.Implements(custom) || reflect.PointerTo(typ).Implements(custom) {
				typ = nil
				break
			}
			if typ.Kind() != reflect.Pointer {
				break
			}
			typ = typ.Elem()
		}
		valueStart := d.InputOffset()
		tok, err := d.Token()
		if err != nil {
			return err
		}
		delimiter, compound := tok.(json.Delim)
		if !compound {
			if fieldError == nil {
				fieldError = manifestScalarFields(raw[valueStart:d.InputOffset()], typ, tok)
			}
			return nil
		}
		switch delimiter {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				name, err := d.Token()
				if err != nil {
					return err
				}
				key, ok := name.(string)
				if !ok || seen[key] {
					return errors.New("duplicate JSON key")
				}
				seen[key] = true
				var child reflect.Type
				if typ != nil {
					switch typ.Kind() {
					case reflect.Struct:
						fields, found := schemas[typ]
						if !found {
							fields = manifestFieldTypes(typ)
							schemas[typ] = fields
						}
						var exists bool
						child, exists = fields[key]
						if !exists && fieldError == nil {
							fieldError = fmt.Errorf("unknown or noncanonical manifest field %q", key)
						}
					case reflect.Map:
						child = typ.Elem()
					}
				}
				if err := read(child, depth+1); err != nil {
					return err
				}
			}
		case '[':
			var child reflect.Type
			if typ != nil && (typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array) {
				child = typ.Elem()
			}
			for d.More() {
				if err := read(child, depth+1); err != nil {
					return err
				}
			}
		default:
			return errors.New("unexpected JSON delimiter")
		}
		_, err = d.Token()
		return err
	}
	if err := read(typ, 0); err != nil {
		return nil, errors.New("ambiguous or invalid JSON")
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("trailing JSON data")
	}
	return fieldError, nil
}

// TextUnmarshaler may accept a scalar for an object/array schema, but the
// original exact-field scan still rejected that shape. Preserve its deferred
// error without rescanning ordinary object payloads or changing byte slices.
func manifestScalarFields(raw []byte, typ reflect.Type, token json.Token) error {
	if typ == nil || token == nil {
		return nil
	}
	switch typ.Kind() {
	case reflect.Struct, reflect.Map, reflect.Array:
	case reflect.Slice:
		if typ.Elem().Kind() == reflect.Uint8 {
			return nil
		}
	default:
		return nil
	}
	return exactManifestFields(bytes.TrimLeft(raw, " \t\r\n,:"), typ)
}
