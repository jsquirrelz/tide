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

package credproxy

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A fresh process matters: net/http caches ProxyFromEnvironment once.
// This exercises the actual default outbound transport, with no injected
// RoundTripper that could conceal missing production proxy support.
func TestProxyUpstreamHonorsForwardProxy(t *testing.T) {
	if os.Getenv("TIDE_TEST_EGRESS_HELPER") == "1" {
		key := []byte("12345678901234567890123456789012")
		upstream := "http://inference.invalid/api"
		if os.Getenv("TIDE_TEST_EGRESS_TLS") == "1" {
			upstream = "https://inference.invalid/api"
			// macOS uses its native trust store rather than SSL_CERT_FILE.
			// Supply a test root without replacing the default transport or
			// disabling hostname/certificate verification on either platform.
			certificate, readErr := os.ReadFile(os.Getenv("SSL_CERT_FILE"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			roots := x509.NewCertPool()
			if !roots.AppendCertsFromPEM(certificate) {
				t.Fatal("invalid test root")
			}
			x509.SetFallbackRoots(roots)
		}
		p := &Proxy{SigningKey: key, ExpectedTaskUID: "egress-test", ProviderKeys: map[string]string{"/openai": "test-only-key"}, UpstreamOverrides: map[string]string{"/openai": upstream}}
		handler, err := p.Handler()
		if err != nil {
			t.Fatal(err)
		}
		sidecar := httptest.NewServer(handler)
		defer sidecar.Close()
		token, err := Sign(key, "egress-test", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, sidecar.URL+"/openai/v1/chat/completions", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		client := &http.Client{Timeout: 5 * time.Second}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if os.Getenv("TIDE_TEST_EGRESS_DENIED") == "1" {
			if response.StatusCode != http.StatusBadGateway {
				t.Fatalf("denied CONNECT returned status %d, want 502", response.StatusCode)
			}
			return
		}
		if err != nil || response.StatusCode != http.StatusOK || string(body) != "forwarded" {
			t.Fatal("upstream did not round trip through the forward proxy")
		}
		return
	}
	observed := make(chan bool, 1)
	forwarder := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		valid := r.Host == "inference.invalid" && r.URL.Path == "/api/v1/chat/completions" && r.Header.Get("Authorization") == "Bearer test-only-key"
		observed <- valid
		if !valid {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, "forwarded")
	}))
	defer forwarder.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProxyUpstreamHonorsForwardProxy$")
	cmd.Env = append(os.Environ(), "TIDE_TEST_EGRESS_HELPER=1", "HTTP_PROXY="+forwarder.URL, "http_proxy="+forwarder.URL, "HTTPS_PROXY="+forwarder.URL, "https_proxy="+forwarder.URL, "NO_PROXY=127.0.0.1,localhost,::1", "no_proxy=127.0.0.1,localhost,::1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sidecar subprocess: %v\n%s", err, output)
	}
	select {
	case valid := <-observed:
		if !valid {
			t.Fatal("upstream path or credential binding changed")
		}
	default:
		t.Fatal("forward proxy received no upstream request")
	}
}

func TestProxyTLSUpstreamThroughCONNECT(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{"inference.invalid"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificatePath := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(certificatePath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, denied := range []bool{false, true} {
		t.Run(map[bool]string{false: "allowed", true: "denied"}[denied], func(t *testing.T) {
			requests := make(chan bool, 1)
			upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests <- r.URL.Path == "/api/v1/chat/completions" && r.Header.Get("Authorization") == "Bearer test-only-key"
				_, _ = io.WriteString(w, "forwarded")
			}))
			upstream.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
			upstream.StartTLS()
			defer upstream.Close()
			connects := make(chan bool, 1)
			forwarder := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				valid := r.Method == http.MethodConnect && r.Host == "inference.invalid:443" && r.Header.Get("Authorization") == ""
				connects <- valid
				if !valid || denied {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				remote, dialErr := net.DialTimeout("tcp", upstream.Listener.Addr().String(), 5*time.Second)
				if dialErr != nil {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				defer remote.Close()
				local, buffer, hijackErr := w.(http.Hijacker).Hijack()
				if hijackErr != nil {
					return
				}
				defer local.Close()
				_, _ = buffer.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
				_ = buffer.Flush()
				go func() { _, _ = io.Copy(remote, buffer) }()
				_, _ = io.Copy(local, remote)
			}))
			defer forwarder.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProxyUpstreamHonorsForwardProxy$")
			cmd.Env = append(os.Environ(), "TIDE_TEST_EGRESS_HELPER=1", "TIDE_TEST_EGRESS_TLS=1", "SSL_CERT_FILE="+certificatePath, "GODEBUG=x509usefallbackroots=1",
				"HTTPS_PROXY="+forwarder.URL, "https_proxy="+forwarder.URL, "NO_PROXY=127.0.0.1,localhost,::1", "no_proxy=127.0.0.1,localhost,::1")
			if denied {
				cmd.Env = append(cmd.Env, "TIDE_TEST_EGRESS_DENIED=1")
			}
			if output, runErr := cmd.CombinedOutput(); runErr != nil {
				t.Fatalf("TLS sidecar subprocess: %v\n%s", runErr, output)
			}
			select {
			case valid := <-connects:
				if !valid {
					t.Fatal("CONNECT destination or credential isolation changed")
				}
			default:
				t.Fatal("no CONNECT observed")
			}
			select {
			case valid := <-requests:
				if denied || !valid {
					t.Fatal("unexpected upstream request or credential/path mismatch")
				}
			default:
				if !denied {
					t.Fatal("TLS upstream received no request")
				}
			}
		})
	}
}
