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

// Command tide-memory is the independent single-writer project-memory
// service (docs/mcp-memory-design.md, M2). It serves the five scoped
// operations over TLS from a private PVC. One replica owns the store;
// deploy with Recreate. Memory availability must never gate the MCP
// gateway, and this process holds no MCP or inference credentials.
//
// Required environment:
//
//	TIDE_MEMORY_BASE         — private store directory (the PVC mount).
//	TIDE_MEMORY_PUBLIC_KEY   — path to the issuer's RSA public key (PEM).
//	TIDE_MEMORY_ISSUER       — expected credential issuer URL.
//	TIDE_MEMORY_TLS_CERT/KEY — paths to the serving certificate pair.
//
// Optional:
//
//	TIDE_MEMORY_LISTEN_ADDR  — listen address (default ":9443").
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jsquirrelz/tide/internal/memory"
)

func run(ctx context.Context) error {
	base := os.Getenv("TIDE_MEMORY_BASE")
	if base == "" {
		return errors.New("TIDE_MEMORY_BASE is required")
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return err
	}
	public, err := os.ReadFile(os.Getenv("TIDE_MEMORY_PUBLIC_KEY"))
	if err != nil {
		return fmt.Errorf("issuer public key: %w", err)
	}
	verifier, err := memory.NewVerifier(public, os.Getenv("TIDE_MEMORY_ISSUER"))
	if err != nil {
		return err
	}
	service := &memory.Service{Store: &memory.Store{Base: base}, Verifier: verifier}
	address := os.Getenv("TIDE_MEMORY_LISTEN_ADDR")
	if address == "" {
		address = ":9443"
	}
	server := &http.Server{Addr: address, Handler: service.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	errs := make(chan error, 1)
	go func() {
		errs <- server.ListenAndServeTLS(os.Getenv("TIDE_MEMORY_TLS_CERT"), os.Getenv("TIDE_MEMORY_TLS_KEY"))
	}()
	select {
	case err = <-errs:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdown)
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "memory service failed:", err)
		os.Exit(1)
	}
}
