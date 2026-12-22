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
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestStageImportCommittedReview(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"candidateOutput", "context", "missing target", "unmapped", "wrong content", "duplicate", "stale commit", "unknown field", "source reuse", "foreign prerequisite"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			repo, dir, artifact, _ := gitManifestFixture(t)
			target := rootArtifactProject(artifact.Commit)
			proposal := `{"manifestVersion":1,"childMode":"stages","children":[{"childKey":"review","spec":{"title":"New outcome","goal":"Check the candidate"}}]}`
			if scenario == "foreign prerequisite" {
				proposal = strings.Replace(proposal, `"title"`, `"executionDependencies":[{"target":{"kind":"Task","name":"old","uid":"prior"},"revision":1,"evidence":"accepted"}],"title"`, 1)
			}
			root := commitManifestFixture(t, repo, dir, []byte(proposal))
			source := map[string]string{"namespace": target.Namespace, "name": "legacy", "uid": artifact.SourceUID}
			mapping := map[string]any{"source": artifact, "targetChildKey": "review", "use": "candidateOutput"}
			review := map[string]any{"apiVersion": "tide.stage-import/v1", "sourceProject": source, "sourceCommit": artifact.Commit, "artifacts": []tidev1.StageArtifactRef{artifact}, "rootProposals": []tidev1.StageArtifactRef{root}, "target": map[string]string{"namespace": target.Namespace, "name": target.Name, "goal": target.Spec.OutcomePrompt}, "mapping": []any{mapping}}
			switch scenario {
			case "context":
				mapping["use"] = "context"
			case "missing target":
				mapping["targetChildKey"] = "missing"
			case "unmapped":
				review["mapping"] = []any{}
			case "wrong content":
				bad := artifact
				bad.SHA256 = strings.Repeat("0", 64)
				mapping["source"] = bad
				review["artifacts"] = []any{bad}
			case "duplicate":
				review["mapping"] = []any{mapping, mapping}
			case "stale commit":
				review["sourceCommit"] = strings.Repeat("0", 40)
			case "unknown field":
				review["approvals"] = []any{}
			case "source reuse":
				source["name"] = target.Name
			}
			raw, err := json.Marshal(review)
			if err != nil {
				t.Fatal(err)
			}
			ref := commitManifestFixture(t, repo, dir, raw)
			target.Status.Git.BaseSHA = ref.Commit
			target.Spec.StageRootManifest = &ref
			roots, err := readRootManifest(context.Background(), repo, target)
			if scenario != "candidateOutput" && scenario != "context" {
				if err == nil {
					t.Fatal("unverified import accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(roots.Children) != 1 || roots.Children[0].ChildKey != "review" || len(roots.Children[0].Spec.ContextRefs) != 1 || roots.Children[0].Spec.ContextRefs[0] != artifact || roots.Children[0].Spec.Plan != nil {
				t.Fatalf("historical source not isolated: %+v", roots)
			}
		})
	}
}
