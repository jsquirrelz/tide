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
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// Each request gets a read-only, descriptor-rooted repository. Neither Git
// alternates nor changing symlinks can turn an artifact read into a filesystem
// read outside the original Project's repository.
func openStageArtifactRepository(workspaceRoot, uid string) (*gogit.Repository, func(), error) {
	if !filepath.IsAbs(workspaceRoot) || uid == "" || uid == "." || uid == ".." || strings.ContainsAny(uid, "/\\") {
		return nil, nil, fmt.Errorf("stage artifact workspace requires an absolute root and Project UID")
	}
	root, err := os.OpenRoot(workspaceRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("stage artifact workspace is unavailable")
	}
	roots := &stageArtifactRoots{roots: []*os.Root{root}}
	closeRoots := roots.close
	for _, name := range []string{uid, "workspace", "repo.git"} {
		expected, statErr := root.Lstat(name)
		if statErr != nil || !expected.IsDir() {
			closeRoots()
			return nil, nil, fmt.Errorf("stage artifact repository requires original directories")
		}
		child, openErr := root.OpenRoot(name)
		if openErr != nil {
			closeRoots()
			return nil, nil, fmt.Errorf("stage artifact repository is unavailable")
		}
		roots.add(child)
		actual, statErr := child.Stat(".")
		if statErr != nil || !os.SameFile(expected, actual) {
			closeRoots()
			return nil, nil, fmt.Errorf("stage artifact repository identity changed")
		}
		root = child
	}
	view := &stageArtifactFS{root: root, roots: roots}
	storage := filesystem.NewStorage(view, cache.NewObjectLRUDefault())
	repo, err := gogit.Open(storage, nil)
	if err != nil {
		closeRoots()
		return nil, nil, fmt.Errorf("stage artifact repository could not be opened")
	}
	return repo, closeRoots, nil
}

type stageArtifactRoots struct {
	mu    sync.Mutex
	roots []*os.Root
}

func (r *stageArtifactRoots) add(root *os.Root) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.roots = append(r.roots, root)
}

func (r *stageArtifactRoots) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for n := len(r.roots) - 1; n >= 0; n-- {
		_ = r.roots[n].Close()
	}
	r.roots = nil
}

type stageArtifactFS struct {
	root  *os.Root
	roots *stageArtifactRoots
}

func (f *stageArtifactFS) Root() string                { return f.root.Name() }
func (f *stageArtifactFS) Join(parts ...string) string { return filepath.Join(parts...) }
func (f *stageArtifactFS) Capabilities() billy.Capability {
	return billy.ReadCapability | billy.SeekCapability
}
func (f *stageArtifactFS) Stat(name string) (fs.FileInfo, error)  { return f.root.Stat(name) }
func (f *stageArtifactFS) Lstat(name string) (fs.FileInfo, error) { return f.root.Lstat(name) }
func (f *stageArtifactFS) Readlink(name string) (string, error)   { return f.root.Readlink(name) }
func (f *stageArtifactFS) Open(name string) (billy.File, error) {
	return f.OpenFile(name, os.O_RDONLY, 0)
}
func (f *stageArtifactFS) OpenFile(name string, flags int, _ fs.FileMode) (billy.File, error) {
	if flags != os.O_RDONLY {
		return nil, billy.ErrReadOnly
	}
	file, err := f.root.Open(name)
	if err != nil {
		return nil, err
	}
	return &stageArtifactFile{File: file, name: name}, nil
}
func (f *stageArtifactFS) ReadDir(name string) ([]fs.FileInfo, error) {
	dir, err := f.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.Readdir(-1)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	return entries, err
}
func (f *stageArtifactFS) Chroot(name string) (billy.Filesystem, error) {
	root, err := f.root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	f.roots.add(root)
	return &stageArtifactFS{root: root, roots: f.roots}, nil
}
func (*stageArtifactFS) Create(string) (billy.File, error)           { return nil, billy.ErrReadOnly }
func (*stageArtifactFS) TempFile(string, string) (billy.File, error) { return nil, billy.ErrReadOnly }
func (*stageArtifactFS) Rename(string, string) error                 { return billy.ErrReadOnly }
func (*stageArtifactFS) Remove(string) error                         { return billy.ErrReadOnly }
func (*stageArtifactFS) MkdirAll(string, fs.FileMode) error          { return billy.ErrReadOnly }
func (*stageArtifactFS) Symlink(string, string) error                { return billy.ErrReadOnly }

type stageArtifactFile struct {
	*os.File
	name string
}

// Name is the name the file was opened with, as billy.File requires. go-git opens
// a pack again by this name to read an object above 16 KiB. The host path that
// os.File reports lies outside the rooted view.
func (f *stageArtifactFile) Name() string { return f.name }

func (*stageArtifactFile) Write([]byte) (int, error) { return 0, billy.ErrReadOnly }
func (*stageArtifactFile) Truncate(int64) error      { return billy.ErrReadOnly }
func (*stageArtifactFile) Lock() error               { return billy.ErrReadOnly }
func (*stageArtifactFile) Unlock() error             { return billy.ErrReadOnly }
