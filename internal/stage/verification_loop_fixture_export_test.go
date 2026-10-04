package stage

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Explicit fixture export for native loop financial component tests. Charges,
// the Project tally, API ownership and accounting finalizers are synthetic.
// No actual Project debit, original Lease or Job authority is asserted.
func exportVerificationLoopCohortFixture(t *testing.T, f *loopFixture) {
	t.Helper()
	directory := os.Getenv("TIDE_EXPORT_VERIFICATION_COHORT")
	if directory == "" {
		return
	}
	if !filepath.IsAbs(directory) {
		t.Fatal("fixture export requires an absolute destination")
	}
	cohortCheck(t, os.MkdirAll(directory, 0700))
	root, err := taskSettlementReferenceRoot(f.repo)
	cohortCheck(t, err)
	repoPath := root.Name()
	cohortCheck(t, root.Close())
	file, err := os.Create(filepath.Join(directory, "repo.tar.gz"))
	cohortCheck(t, err)
	gz := gzip.NewWriter(file)
	writer := tar.NewWriter(gz)
	err = filepath.WalkDir(repoPath, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !entry.IsDir() && !info.Mode().IsRegular() {
			t.Fatal("fixture export contains a nonregular object")
		}
		relative, err := filepath.Rel(repoPath, path)
		if err != nil {
			return err
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(filepath.Join("repo.git", relative))
		if err := writer.WriteHeader(header); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		source, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(writer, source)
		closeErr := source.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	cohortCheck(t, err)
	cohortCheck(t, writer.Close())
	cohortCheck(t, gz.Close())
	cohortCheck(t, file.Close())
	var project tidev1.Project
	cohortCheck(t, f.api.Get(context.Background(), client.ObjectKey{Namespace: f.event.Namespace, Name: f.event.Project.Name}, &project))
	project.Finalizers = []string{"tideproject.k8s/project-cleanup"}
	project.Status.Budget.CostSpentCents = 53
	var tasks tidev1.TaskList
	cohortCheck(t, f.api.List(context.Background(), &tasks, client.InNamespace(f.event.Namespace)))
	objects := []json.RawMessage{}
	appendObject := func(v any) {
		t.Helper()
		raw, err := json.Marshal(v)
		cohortCheck(t, err)
		objects = append(objects, raw)
	}
	project.APIVersion, project.Kind = tidev1.GroupVersion.String(), kindProject
	appendObject(project)
	scope := f.scope.DeepCopy()
	scope.APIVersion, scope.Kind = tidev1.GroupVersion.String(), kindStage
	appendObject(scope)
	for _, task := range tasks.Items {
		task.APIVersion, task.Kind = tidev1.GroupVersion.String(), kindTask
		task.Finalizers = []string{"tideproject.k8s/stage-task-accounting"}
		appendObject(task)
	}
	raw, err := json.MarshalIndent(objects, "", "  ")
	cohortCheck(t, err)
	cohortCheck(t, os.WriteFile(filepath.Join(directory, "objects.json"), append(raw, '\n'), 0600))
	raw, err = json.MarshalIndent(map[string]any{"loopID": f.event.LoopID, "qualification": "Native five-role storage with synthetic API acknowledgements, aggregate Project tally, Job identities and authority callbacks", "chargesCents": []int64{5, 7, 11, 13, 17}}, "", "  ")
	cohortCheck(t, err)
	cohortCheck(t, os.WriteFile(filepath.Join(directory, "info.json"), append(raw, '\n'), 0600))
}
