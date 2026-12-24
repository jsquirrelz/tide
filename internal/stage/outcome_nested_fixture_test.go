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
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/storage/filesystem"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// This archive contains only the wholly synthetic nestedOutcomeFixture. It
// carries no Kind objects, provider credentials or prior private runtime packet.
func TestNestedOutcomeWireFixture(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, _, stages := nestedOutcomeFixture(t, true)
	scope, runtime := stages[0], syntheticNestedRuntime()
	input, err := NewOutcomeCheckInput(ctx, api, repo, scope, runtime.Provider, runtime.Image, runtime.Caps)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := (OutcomeCheckInputWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput) error { return nil }}).Persist(ctx, scope, input)
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewOutcomeExecution(scope, ref, input.Subject.Admission.Key, 1, metav1.NewTime(time.Unix(2000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := input.Envelope(e)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	path := "../../pkg/dispatch/testdata/stage_nested_outcome_check_wire.json"
	archivePath := "testdata/nested-outcome/repo.tar.gz"
	if os.Getenv("TIDE_UPDATE_NESTED_OUTCOME_WIRE_GOLDEN") == "1" {
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		writeSyntheticNestedArchive(t, repo.Storer.(*filesystem.Storage).Filesystem().Root(), archivePath)
	}
	golden, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, golden) {
		t.Fatal("Go-emitted synthetic nested Stage outcome wire differs", err)
	}
	// Qualify the committed archive through the same independent receipt readers.
	retained := readSyntheticNestedArchive(t, archivePath)
	for _, child := range input.Subject.Children {
		if err := validateRetainedOutcomeChild(ctx, retained, input.Subject, child); err != nil {
			t.Fatal("synthetic nested archive lost native receipt authority", err)
		}
	}
}

func readSyntheticNestedArchive(t *testing.T, source string) *gogit.Repository {
	t.Helper()
	file, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	reader := tar.NewReader(gz)
	dir, total := t.TempDir(), int64(0)
	seen := make(map[string]bool)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if !filepath.IsLocal(header.Name) || filepath.ToSlash(filepath.Clean(header.Name)) != header.Name || !strings.HasPrefix(header.Name, "repo.git/") || seen[header.Name] || len(seen) >= 4096 {
			t.Fatal("invalid synthetic nested fixture archive path", header.Name)
		}
		seen[header.Name] = true
		total += header.Size
		if header.Size < 0 || header.Size > plannerInputMaxBytes || total > 16*1024*1024 {
			t.Fatal("synthetic nested fixture archive exceeds byte bound")
		}
		path := filepath.Join(dir, header.Name)
		if header.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if header.Typeflag != tar.TypeReg {
			t.Fatal("nonregular synthetic nested fixture archive entry")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(io.LimitReader(reader, header.Size+1))
		if err != nil || int64(len(data)) != header.Size {
			t.Fatal("synthetic nested fixture archive size changed", err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := gogit.PlainOpen(filepath.Join(dir, "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func writeSyntheticNestedArchive(t *testing.T, root, destination string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		t.Fatal(err)
	}
	var packed bytes.Buffer
	gz := gzip.NewWriter(&packed)
	archive := tar.NewWriter(gz)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel != "HEAD" && rel != "config" && rel != "objects" && rel != "refs" && !strings.HasPrefix(rel, "objects/") && !strings.HasPrefix(rel, "refs/") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header := &tar.Header{Name: "repo.git/" + rel, Mode: 0o600, ModTime: time.Unix(0, 0)}
		if entry.IsDir() {
			header.Typeflag, header.Mode = tar.TypeDir, 0o700
		} else if info.Mode().IsRegular() {
			header.Typeflag, header.Size = tar.TypeReg, info.Size()
		} else {
			t.Fatal("synthetic fixture contains a nonregular Git artifact", rel)
		}
		if err := archive.WriteHeader(header); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(archive, file)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, packed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
