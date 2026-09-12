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
