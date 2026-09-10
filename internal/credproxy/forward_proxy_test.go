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
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
)

// A fresh process matters: net/http caches ProxyFromEnvironment once.
// This exercises the actual default outbound transport, with no injected
// RoundTripper that could conceal missing production proxy support.
func TestProxyUpstreamHonorsForwardProxy(t *testing.T) {
	if os.Getenv("TIDE_TEST_EGRESS_HELPER") == "1" {
		key := []byte("12345678901234567890123456789012")
		p := &Proxy{SigningKey: key, ExpectedTaskUID: "egress-test", ProviderKeys: map[string]string{"/openai": "test-only-key"}, UpstreamOverrides: map[string]string{"/openai": "http://inference.invalid/api"}}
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
