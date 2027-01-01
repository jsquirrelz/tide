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
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// InspectTask is an exec-only operator command. Never register an HTTP handler
// for this operation. The API server authorizes and can audit pods/exec, with
// the check hash and Task UID in its request URI and no source bytes in argv.
func InspectTask(ctx context.Context, r client.Reader, root string,
	args []string, stdin io.Reader, stdout, log io.Writer) error {
	const limit = 16 << 10
	data, err := io.ReadAll(io.LimitReader(stdin, limit+1))
	if err != nil || len(data) > limit {
		return fmt.Errorf("invalid inspection payload")
	}
	var q stage.TaskInspection
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&q) != nil || decoder.Decode(new(any)) != io.EOF || len(args) != 2 ||
		args[0] != q.Target.UID || args[1] != q.OutputSHA256 ||
		len(validation.IsDNS1123Label(q.Namespace)) != 0 || len(validation.IsDNS1123Subdomain(q.Task)) != 0 {
		return fmt.Errorf("invalid inspection selector")
	}
	repo, closeRepo, err := openStageArtifactRepository(root, q.Target.ProjectUID)
	if err != nil {
		return err
	}
	defer closeRepo()
	result, err := stage.InspectTask(ctx, r, repo, q)
	if err != nil {
		return err
	}
	blob := ""
	if result.Source != nil {
		blob = result.Source.Blob
	}
	if _, err := fmt.Fprintf(log, "inspected Task %s/%s uid=%q check=%q output=%q tree=%q blob=%q\n",
		q.Namespace, q.Task, q.Target.UID, q.Target.ExecutionID, q.OutputSHA256, q.Tree, blob); err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(result)
}
