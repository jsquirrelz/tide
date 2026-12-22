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
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

const taskSettlementReferencePrefix = "refs/tide/task-settlements/"
const taskSettlementPackedBytes = 4 * 1024 * 1024
const taskSettlementPackedLineBytes = 4096

func scanTaskSettlementReferences(ctx context.Context, repo *gogit.Repository, limit int) (map[plumbing.ReferenceName]plumbing.Hash, error) {
	return scanSettlementReferences(ctx, repo, limit, taskSettlementReferencePrefix)
}

func scanSettlementReferences(ctx context.Context, repo *gogit.Repository, limit int, prefix string) (map[plumbing.ReferenceName]plumbing.Hash, error) {
	return scanSettlementOwnerReferences(ctx, repo, limit, prefix, "")
}

// Owner scans visit only the selected loose-reference directory. Packed refs
// retain the same byte/line bounds, but other owners do not consume receipt slots.
func scanSettlementOwnerReferences(ctx context.Context, repo *gogit.Repository, limit int, prefix, owner string) (map[plumbing.ReferenceName]plumbing.Hash, error) {
	return scanSettlementOwnerReferencesWithin(ctx, repo, limit, prefix, owner, taskSettlementReferenceScanMax)
}

// entryMax bounds the loose directory entries one scan visits.
func scanSettlementOwnerReferencesWithin(ctx context.Context, repo *gogit.Repository, limit int, prefix, owner string, entryMax int) (map[plumbing.ReferenceName]plumbing.Hash, error) {
	if limit < 1 || limit > taskSettlementInventoryMax || !supportedSettlementScanPrefix(prefix) || owner != "" && !validDigest(owner) {
		return nil, fmt.Errorf("invalid settlement scan namespace or bound")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := taskSettlementReferenceRoot(repo)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	scan := settlementReferenceScan{ctx: ctx, root: root, limit: limit, entryMax: entryMax, prefix: prefix, owner: owner, refs: make(map[plumbing.ReferenceName]plumbing.Hash)}
	if err := scan.packed(); err != nil {
		return nil, err
	}
	// Validate every namespace component; missing loose refs may still be packed.
	directory := strings.TrimSuffix(prefix, "/")
	directories := []string{"refs", "refs/tide", directory}
	depth := 0
	if owner != "" {
		directory = path.Join(directory, owner)
		directories = append(directories, directory)
		depth = 1
	}
	for _, directory := range directories {
		info, err := root.Lstat(directory)
		if errors.Is(err, os.ErrNotExist) {
			return scan.refs, nil
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("task settlement reference namespace is not a real directory")
		}
	}
	if err := scan.loose(directory, depth); err != nil {
		return nil, err
	}
	return scan.refs, nil
}

func supportedSettlementScanPrefix(prefix string) bool {
	return prefix == taskSettlementReferencePrefix || prefix == taskCheckSettlementReferencePrefix ||
		prefix == outcomeSettlementReferencePrefix || prefix == verificationLoopReferencePrefix ||
		prefix == plannerSettlementReferencePrefix || prefix == plannerProposalReferencePrefix || prefix == verificationLoopTaskInputPrefix
}

func taskSettlementReferenceRoot(repo *gogit.Repository) (*os.Root, error) {
	if repo == nil {
		return nil, fmt.Errorf("task settlement scan requires repository")
	}
	store, ok := repo.Storer.(interface{ Filesystem() billy.Filesystem })
	if !ok {
		return nil, fmt.Errorf("task settlement scan requires native filesystem storage")
	}
	fs := store.Filesystem()
	if !filepath.IsAbs(fs.Root()) {
		return nil, fmt.Errorf("task settlement reference root must be absolute")
	}
	expected, err := fs.Lstat(".")
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(fs.Root())
	if err != nil {
		return nil, err
	}
	actual, err := root.Stat(".")
	if err != nil || !expected.IsDir() || !os.SameFile(expected, actual) {
		_ = root.Close()
		return nil, fmt.Errorf("task settlement storage is not the native reference root")
	}
	for _, unsupported := range []string{"commondir", "reftable"} {
		if _, err := root.Lstat(unsupported); !errors.Is(err, os.ErrNotExist) {
			_ = root.Close()
			return nil, fmt.Errorf("unsupported Task settlement reference layout: %s", unsupported)
		}
	}
	return root, nil
}

type settlementReferenceScan struct {
	ctx      context.Context
	root     *os.Root
	limit    int
	entryMax int
	entries  int
	prefix   string
	owner    string
	refs     map[plumbing.ReferenceName]plumbing.Hash
}

func (s *settlementReferenceScan) loose(directory string, depth int) error {
	before, err := s.root.Lstat(directory)
	if err != nil {
		return err
	}
	if !before.IsDir() {
		return fmt.Errorf("task settlement reference directory changed")
	}
	file, err := s.root.Open(directory)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(before, opened) {
		return fmt.Errorf("task settlement reference directory replaced")
	}
	for {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		entries, err := file.ReadDir(32)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		for _, entry := range entries {
			s.entries++
			if s.entries > s.entryMax {
				return fmt.Errorf("task settlement directory scan exceeds bound")
			}
			if depth == 0 && !validDigest(entry.Name()) || depth == 1 && !s.validSlot(entry.Name()) {
				return fmt.Errorf("invalid Task settlement reference component")
			}
			name := path.Join(directory, entry.Name())
			if depth == 0 {
				if !entry.IsDir() {
					return fmt.Errorf("task settlement owner reference must be a directory")
				}
				if err := s.loose(name, 1); err != nil {
					return err
				}
			} else {
				if entry.IsDir() {
					return fmt.Errorf("task settlement reference exceeds directory depth")
				}
				raw, err := s.readLoose(name)
				if err != nil {
					return err
				}
				if _, exists := s.refs[plumbing.ReferenceName(name)]; !exists && len(s.refs) >= s.limit {
					return fmt.Errorf("task settlement inventory exceeds receipt bound")
				}
				s.refs[plumbing.ReferenceName(name)] = plumbing.NewHash(raw)
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
	}
	after, err := s.root.Lstat(directory)
	if err != nil {
		return err
	}
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		return fmt.Errorf("task settlement directory changed during scan")
	}
	return nil
}

func (s *settlementReferenceScan) openRegular(name string, maxBytes int64) (*os.File, os.FileInfo, error) {
	before, err := s.root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() || before.Size() < 0 || before.Size() > maxBytes {
		return nil, nil, fmt.Errorf("task settlement reference file is not bounded and regular")
	}
	file, err := s.root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		_ = file.Close()
		return nil, nil, fmt.Errorf("task settlement reference file replaced before read")
	}
	return file, before, nil
}

func (s *settlementReferenceScan) fenceFile(name string, file *os.File, before os.FileInfo) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	after, err := s.root.Lstat(name)
	if err != nil {
		return err
	}
	if !os.SameFile(before, opened) || !os.SameFile(before, after) || before.Size() != opened.Size() || before.Size() != after.Size() || !before.ModTime().Equal(opened.ModTime()) || !before.ModTime().Equal(after.ModTime()) {
		return fmt.Errorf("task settlement reference file changed during read")
	}
	return nil
}

func (s *settlementReferenceScan) readLoose(name string) (string, error) {
	file, before, err := s.openRegular(name, 41)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	raw, err := io.ReadAll(io.LimitReader(file, 42))
	if err != nil {
		return "", err
	}
	value := strings.TrimSuffix(string(raw), "\n")
	if len(raw) > 41 || !validRootCommit(value) {
		return "", fmt.Errorf("task settlement requires a direct SHA-1 reference")
	}
	if err := s.fenceFile(name, file, before); err != nil {
		return "", err
	}
	return value, nil
}

func (s *settlementReferenceScan) packed() error {
	file, before, err := s.openRegular("packed-refs", taskSettlementPackedBytes)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	bounded := &io.LimitedReader{R: file, N: taskSettlementPackedBytes + 1}
	scanner := bufio.NewScanner(bounded)
	scanner.Buffer(make([]byte, 256), taskSettlementPackedLineBytes)
	lines := 0
	canPeel := false
	for scanner.Scan() {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		lines++
		if lines > taskSettlementReferenceScanMax {
			return fmt.Errorf("task settlement packed reference scan exceeds bound")
		}
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			canPeel = false
			continue
		}
		if strings.HasPrefix(line, "^") {
			if !canPeel || !validRootCommit(line[1:]) {
				return fmt.Errorf("invalid peeled Git reference")
			}
			canPeel = false
			continue
		}
		if len(line) < 42 || line[40] != ' ' || !validRootCommit(line[:40]) {
			return fmt.Errorf("invalid packed Git reference")
		}
		name := plumbing.ReferenceName(line[41:])
		if err := name.Validate(); err != nil {
			return err
		}
		canPeel = true
		prefix := s.prefix
		if prefix == "" {
			prefix = taskSettlementReferencePrefix
		}
		if !strings.HasPrefix(name.String(), prefix) {
			continue
		}
		if s.owner != "" && !strings.HasPrefix(name.String(), prefix+s.owner+"/") {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(name.String(), prefix), "/")
		if len(parts) != 2 || !validDigest(parts[0]) || !s.validSlot(parts[1]) {
			return fmt.Errorf("invalid packed Task settlement reference name")
		}
		if _, exists := s.refs[name]; exists {
			return fmt.Errorf("duplicate packed Task settlement reference")
		}
		if len(s.refs) >= s.limit {
			return fmt.Errorf("task settlement inventory exceeds receipt bound")
		}
		s.refs[name] = plumbing.NewHash(line[:40])
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if bounded.N == 0 {
		return fmt.Errorf("packed Task settlement references grew beyond byte bound")
	}
	return s.fenceFile("packed-refs", file, before)
}

func (s *settlementReferenceScan) validSlot(name string) bool {
	if s.prefix == verificationLoopTaskInputPrefix {
		return validRootCommit(name)
	}
	return validDigest(name)
}
