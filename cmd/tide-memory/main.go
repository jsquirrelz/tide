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
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jsquirrelz/tide/internal/memory"
)

// ingest delivers one handoff receipt from the bounded post-completion Job.
// The service deduplicates by dispatch and artifact digest, so retries and
// Job backoff are safe; a conflict is a hard failure, never a retry.
func ingest() error {
	receipt := os.Getenv("TIDE_MEMORY_RECEIPT")
	token := os.Getenv("TIDE_MEMORY_TOKEN")
	url := os.Getenv("TIDE_MEMORY_URL")
	if receipt == "" || token == "" || url == "" {
		return errors.New("TIDE_MEMORY_RECEIPT, TIDE_MEMORY_TOKEN and TIDE_MEMORY_URL are required")
	}
	ca, err := os.ReadFile(os.Getenv("TIDE_MEMORY_CA_FILE"))
	if err != nil {
		return fmt.Errorf("memory trust bundle: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return errors.New("invalid memory trust bundle")
	}
	client := &http.Client{Timeout: 15 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	var last error
	for attempt := range 3 {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 2 * time.Second)
		}
		request, err := http.NewRequest(http.MethodPost, url+"/v1/ingest", bytes.NewReader([]byte(receipt)))
		if err != nil {
			return err
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := client.Do(request)
		if err != nil {
			last = err
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		_ = response.Body.Close()
		switch {
		case response.StatusCode == http.StatusOK:
			fmt.Println(string(body))
			return nil
		case response.StatusCode == http.StatusConflict:
			return fmt.Errorf("memory ingest conflict: %s", body)
		case response.StatusCode >= 500:
			last = fmt.Errorf("memory service unavailable: %d", response.StatusCode)
		default:
			return fmt.Errorf("memory ingest rejected: %d %s", response.StatusCode, body)
		}
	}
	return last
}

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
	store := &memory.Store{Base: base}
	// Retention may be narrowed for qualification fixtures, never widened
	// past the package ceiling.
	if raw := os.Getenv("TIDE_MEMORY_RETENTION_SECONDS"); raw != "" {
		seconds, err := strconv.Atoi(raw)
		if err != nil || seconds < 1 {
			return errors.New("invalid TIDE_MEMORY_RETENTION_SECONDS")
		}
		store.Retention = time.Duration(seconds) * time.Second
	}
	service := &memory.Service{Store: store, Verifier: verifier}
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
	ingestMode := flag.Bool("ingest", false, "deliver one receipt from TIDE_MEMORY_RECEIPT and exit")
	flag.Parse()
	if *ingestMode {
		if err := ingest(); err != nil {
			fmt.Fprintln(os.Stderr, "memory ingest failed:", err)
			os.Exit(1)
		}
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "memory service failed:", err)
		os.Exit(1)
	}
}
