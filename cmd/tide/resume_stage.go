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
	"context"
	"fmt"
	"io"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func resumeStage(ctx context.Context, c client.Client, ns, address string,
	target stageadmission.VerificationTarget, out io.Writer,
) error {
	kind, name, ok := strings.Cut(address, "/")
	if !ok || len(validation.IsDNS1123Subdomain(name)) != 0 || target.Revision < 1 ||
		target.UID == "" || target.StageUID == "" || target.Digest == "" ||
		target.ProjectUID == "" || target.ExecutionID == "" {
		return fmt.Errorf("use the complete Stage verification resume command shown by tide watch")
	}
	var owner client.Object
	switch kind {
	case "stage":
		owner = &tidev1.Stage{}
	case "task":
		owner = &tidev1.Task{}
	default:
		return fmt.Errorf("verification resume requires stage/<name> or task/<name>")
	}
	owner.SetNamespace(ns)
	owner.SetName(name)
	if err := stageadmission.ResumeVerification(ctx, c, owner, target); err != nil {
		return err
	}
	fmt.Fprintf(out, "tide: released %s verification hold for %s at revision %d. "+
		"Independent acceptance remains required.\n",
		address, target.ExecutionID, target.Revision)
	return nil
}
