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
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/operator"
	stage "github.com/jsquirrelz/tide/internal/stage"
	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

func newStageImportCmd() *cobra.Command {
	var file, repository, create string
	cmd := &cobra.Command{
		Use:   "stage-import -f PROJECT --repository CHECKOUT [--create REVIEW_SHA256]",
		Short: "Review a committed Stage import or create the exact reviewed Project",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if file == "" || repository == "" || cmd.Flags().Changed("create") && !operator.ApprovalDigest(create) {
				return fmt.Errorf("stage-import requires -f and --repository, and --create requires a reviewed SHA-256")
			}
			project, err := readImportProject(file)
			if err != nil {
				return err
			}
			ns, err := resolveNamespace()
			if err != nil {
				return err
			}
			if ns != project.Namespace {
				return fmt.Errorf("select the target Project namespace explicitly")
			}
			repo, err := gogit.PlainOpen(repository)
			if err != nil {
				return fmt.Errorf("open import repository: %w", err)
			}
			c, err := K8sClient()
			if err != nil {
				return err
			}
			return runStageImport(cmd.Context(), c, repo, project, create, cmd.OutOrStdout())
		}}
	cmd.Flags().StringVarP(&file, "file", "f", "", "New Project with the review pinned in spec.stageRootManifest")
	cmd.Flags().StringVar(&repository, "repository", "", "Local Git repository containing the pinned commits")
	cmd.Flags().StringVar(&create, "create", "", "Create only if the full reviewed proposal still has this SHA-256")
	return cmd
}

func readImportProject(path string) (*tidev1.Project, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	const maxSize = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		return nil, err
	}
	var target tidev1.Project
	if len(raw) > maxSize || yaml.UnmarshalStrict(raw, &target) != nil {
		return nil, fmt.Errorf("expected a valid Project manifest up to 1 MiB")
	}
	return &target, nil
}

type stageImportProposal struct {
	Project      *tidev1.Project                           `json:"project"`
	Provenance   *stage.ImportReview                       `json:"provenance"`
	Roots        *stage.ChildManifest[stage.StageProposal] `json:"roots"`
	ReviewSHA256 string                                    `json:"reviewSHA256,omitempty"`
}

func importDestination(input *tidev1.Project) (*tidev1.Project, error) {
	if input.Kind != "Project" ||
		input.APIVersion != tidev1.GroupVersion.String() ||
		input.Spec.SchemaRevision != "v1alpha3" ||
		len(validation.IsDNS1123Subdomain(input.Name)) != 0 ||
		len(validation.IsDNS1123Label(input.Namespace)) != 0 {
		return nil, fmt.Errorf("expected a named v1alpha3 destination Project")
	}
	metadata := metav1.ObjectMeta{Name: input.Name, Namespace: input.Namespace}
	if !reflect.DeepEqual(input.ObjectMeta, metadata) || !reflect.DeepEqual(input.Status, tidev1.ProjectStatus{}) {
		return nil, fmt.Errorf("supply only name and namespace in destination metadata and omit status")
	}
	target := input.DeepCopy()
	if target.Spec.TopologyMode != "" && target.Spec.TopologyMode != tidev1.TopologyModeStages {
		return nil, fmt.Errorf("cannot import into a legacy Project")
	}
	target.Spec.TopologyMode = tidev1.TopologyModeStages
	git, ref := target.Spec.Git, target.Spec.StageRootManifest
	if git == nil ||
		ref == nil ||
		git.RepoURL == "" ||
		git.RepoURL != target.Spec.TargetRepo ||
		len(validation.IsDNS1123Subdomain(git.CredsSecretRef)) != 0 ||
		git.BaseRef != "" && git.BaseRef != ref.Commit ||
		strings.ContainsAny(strings.TrimPrefix(git.RepoURL, "git@"), "@?#") {
		return nil, fmt.Errorf("destination requires a matching repository, credential reference and committed import review")
	}
	git.BaseRef = ref.Commit
	return target, nil
}

func runStageImport(
	ctx context.Context, c client.Client, repo *gogit.Repository,
	input *tidev1.Project, create string, out io.Writer,
) error {
	target, err := importDestination(input)
	if err != nil {
		return err
	}
	doc, roots, err := stage.ReadImportReview(ctx, repo, target)
	if err != nil {
		return err
	}
	proposal := stageImportProposal{Project: target, Provenance: doc, Roots: roots}
	canonical, err := json.Marshal(proposal)
	if err != nil {
		return err
	}
	proposal.ReviewSHA256 = fmt.Sprintf("%x", sha256.Sum256(canonical))
	if create != "" && create != proposal.ReviewSHA256 {
		return fmt.Errorf("stage import proposal changed, review it again")
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(target), &tidev1.Project{}); !apierrors.IsNotFound(err) {
		if err != nil {
			return err
		}
		return fmt.Errorf("destination Project already exists")
	}
	var source tidev1.Project
	sourceKey := client.ObjectKey{Name: doc.SourceProject.Name, Namespace: doc.SourceProject.Namespace}
	if err := c.Get(ctx, sourceKey, &source); err != nil {
		return err
	}
	git := source.Status.Git
	if string(source.UID) != doc.SourceProject.UID ||
		!source.DeletionTimestamp.IsZero() ||
		!git.CloneComplete ||
		doc.SourceCommit != git.BaseSHA && doc.SourceCommit != git.LastPushedSHA {
		return fmt.Errorf("source Project identity or recorded commit differs from review")
	}
	if create == "" {
		return json.NewEncoder(out).Encode(proposal)
	}
	// Create cannot merge with an existing run even if another operator won a race.
	if err := c.Create(ctx, target); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Created Project %s/%s (UID %s) from review %s\n",
		target.Namespace, target.Name, target.UID, create)
	return err
}
