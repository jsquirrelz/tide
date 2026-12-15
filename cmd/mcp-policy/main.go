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

// MCP policy is a separate fail-closed ExtMCP service, not an MCP server.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/mcp"
	extmcp "github.com/jsquirrelz/tide/internal/mcp/extmcp"
	"golang.org/x/net/netutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func file(name string) ([]byte, error) {
	f, err := os.Open(os.Getenv(name))
	if err != nil {
		return nil, errors.New("MCP policy configuration unavailable")
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(raw) > 65536 {
		return nil, errors.New("MCP policy configuration invalid")
	}
	return raw, nil
}

func run(ctx context.Context) error {
	var cfg *rest.Config
	var err error
	if path := os.Getenv("TIDE_MCP_KUBECONFIG"); path != "" {
		// Explicit local test configuration only; never discover a default context.
		cfg, err = clientcmd.BuildConfigFromFlags("", path)
	} else {
		cfg, err = rest.InClusterConfig()
	}
	if err != nil {
		return errors.New("MCP policy Kubernetes configuration unavailable")
	}
	cfg.QPS, cfg.Burst, cfg.Timeout = 20, 32, 5*time.Second
	scheme := runtime.NewScheme()
	if err = tidev1.AddToScheme(scheme); err != nil {
		return err
	}
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return errors.New("MCP policy Kubernetes client unavailable")
	}
	ledger := &mcp.Ledger{Client: c, Namespace: os.Getenv("TIDE_MCP_LEDGER_NAMESPACE")}
	if len(os.Args) == 2 && os.Args[1] == "collect" {
		count, err := ledger.CollectExpired(ctx)
		if err == nil {
			fmt.Printf("collected expired MCP grants count=%d\n", count)
		}
		return err
	}
	if len(os.Args) != 1 {
		return errors.New("MCP policy accepts only the collect subcommand")
	}
	public, err := file("TIDE_MCP_VERIFY_KEY_FILE")
	if err != nil {
		return err
	}
	adapter, err := mcp.NewAdapter(ledger, public, os.Getenv("TIDE_MCP_ISSUER"),
		os.Getenv("TIDE_MCP_KEY_ID"), os.Getenv("TIDE_MCP_GATEWAY_URI"))
	if err != nil {
		return errors.New("MCP policy identity configuration invalid")
	}
	cert, err := file("TIDE_MCP_TLS_CERT_FILE")
	if err != nil {
		return err
	}
	key, err := file("TIDE_MCP_TLS_KEY_FILE")
	if err != nil {
		return err
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return errors.New("MCP policy TLS identity invalid")
	}
	roots, err := file("TIDE_MCP_CLIENT_CA_FILE")
	if err != nil {
		return err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(roots) {
		return errors.New("MCP policy client trust invalid")
	}
	server := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair},
		ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool})),
		grpc.MaxRecvMsgSize(65536), grpc.MaxSendMsgSize(1024), grpc.MaxHeaderListSize(16384),
		grpc.MaxConcurrentStreams(8), grpc.ConnectionTimeout(5*time.Second), grpc.KeepaliveParams(keepalive.ServerParameters{
			MaxConnectionIdle: 30 * time.Second, MaxConnectionAge: 2 * time.Minute, MaxConnectionAgeGrace: 5 * time.Second}))
	extmcp.RegisterExtMcpServer(server, adapter)
	address := os.Getenv("TIDE_MCP_LISTEN_ADDR")
	if address == "" {
		address = ":9443"
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return errors.New("MCP policy listener unavailable")
	}
	defer func() { _ = listener.Close() }()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		done := make(chan struct{})
		go func() { server.GracefulStop(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			server.Stop()
			<-done
		}
	}()
	err = server.Serve(netutil.LimitListener(listener, 16))
	if ctx.Err() != nil {
		<-stopped
		return nil
	}
	return err
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "MCP policy failed:", err)
		os.Exit(1)
	}
}
