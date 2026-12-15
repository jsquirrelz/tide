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

// Mint one disposable memory credential for qualification checks, signed
// with the owned run's memory key. Output goes to a private evidence
// directory only; this never mints production authority.
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/jsquirrelz/tide/internal/memory"
)

func run() error {
	if len(os.Args) != 8 {
		return fmt.Errorf("requires signing key file, namespace, project UID, repo ID, dispatch, role and lifetime seconds")
	}
	pem, err := os.ReadFile(os.Args[1])
	if err != nil {
		return err
	}
	signer, err := memory.NewIssuer(pem, "https://memory.invalid", "memory-fixture")
	if err != nil {
		return err
	}
	lifetime, err := strconv.Atoi(os.Args[7])
	if err != nil || lifetime < 1 {
		return fmt.Errorf("invalid lifetime")
	}
	scope := memory.Scope{Namespace: os.Args[2], ProjectUID: os.Args[3], RepoID: os.Args[4]}
	token, err := signer.Issue(scope, os.Args[5], os.Args[6], time.Now().UTC(), time.Duration(lifetime)*time.Second)
	if err != nil {
		return err
	}
	fmt.Println(token)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "memory token mint failed:", err)
		os.Exit(1)
	}
}
