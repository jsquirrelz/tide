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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// Shared bounded file access; each role supplies its own path and decoder.
func readRuntimeExecutionOutput(ctx context.Context, workspace string, parts []string, invalid error, decode func([]byte) (dispatch.EnvelopeOut, error)) (out dispatch.EnvelopeOut, err error) {
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if decode == nil {
		return out, fmt.Errorf("runtime output requires workspace and execution identity")
	}
	if err := checkRuntimeOutputPath(workspace, parts); err != nil {
		return out, err
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for i := 0; i < len(parts)-1; i++ {
		info, err := root.Lstat(filepath.Join(parts[:i+1]...))
		if err != nil {
			return out, err
		}
		if !info.IsDir() {
			return out, fmt.Errorf("runtime output directory is not a real directory")
		}
	}
	name := filepath.Join(parts...)
	before, err := root.Lstat(name)
	if err != nil {
		return out, err
	}
	if !before.Mode().IsRegular() || before.Size() < 0 {
		return out, fmt.Errorf("runtime output must be a bounded regular file")
	}
	if before.Size() > plannerOutputMaxBytes {
		return out, fmt.Errorf("%w: byte limit exceeded", invalid)
	}
	file, err := root.Open(name)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	opened, err := file.Stat()
	if err != nil {
		return out, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return out, fmt.Errorf("runtime output file changed before read")
	}
	raw, err := io.ReadAll(io.LimitReader(file, plannerOutputMaxBytes+1))
	if err != nil {
		return out, err
	}
	after, err := root.Lstat(name)
	if err != nil {
		return out, err
	}
	if len(raw) > plannerOutputMaxBytes || int64(len(raw)) != before.Size() || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return out, fmt.Errorf("runtime output changed during read")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if err := runtimeOutputRequiredFields(raw); err != nil {
		return out, fmt.Errorf("%w: %v", invalid, err)
	}
	out, err = decode(raw)
	if err != nil {
		return out, fmt.Errorf("%w: %v", invalid, err)
	}
	return out, nil
}

func checkRuntimeOutputPath(workspace string, parts []string) error {
	if !filepath.IsAbs(workspace) || len(parts) == 0 {
		return fmt.Errorf("runtime output requires workspace and execution identity")
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "/\\") {
			return fmt.Errorf("invalid runtime output path identity")
		}
	}
	return nil
}

func runtimeOutputRequiredFields(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, key := range []string{"apiVersion", "kind", "taskUID", "attemptID", "exitCode", "terminalReason", "completedAt", "usage"} {
		if len(fields[key]) == 0 || string(fields[key]) == "null" {
			return fmt.Errorf("runtime output omitted required field %s", key)
		}
	}
	var usage map[string]json.RawMessage
	if err := json.Unmarshal(fields["usage"], &usage); err != nil {
		return err
	}
	for _, key := range []string{"inputTokens", "outputTokens", "estimatedCostCents"} {
		if len(usage[key]) == 0 || string(usage[key]) == "null" {
			return fmt.Errorf("runtime output omitted usage field %s", key)
		}
	}
	return nil
}
