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

// Command credproxy is the TIDE credential proxy sidecar (HARN-03 / D-C1).
//
// It runs as a Kubernetes native sidecar (initContainer with restartPolicy:
// Always) inside every Task Job Pod. At startup it:
//
//  1. Parses flags and required environment variables (fail-fast if missing).
//  2. Mints a self-signed TLS cert + key via MintSelfSignedCert (D-C2).
//  3. Starts an HTTPS reverse-proxy on 127.0.0.1:8443 (or --listen-addr).
//  4. Blocks on SIGTERM / SIGINT for graceful shutdown.
//
// Required environment variables:
//
//	TIDE_TASK_UID      — the UID of the Task CRD this Pod runs for.
//	TIDE_SIGNING_KEY   — HMAC signing secret from tide-signing-key Secret (the
//	                     env var is already plaintext at this point: K8s
//	                     base64-decodes `data:` values on its way to envFrom,
//	                     and the Helm template renders the data key as
//	                     `randAlphaNum 64 | b64enc`).
//
// At least ONE provider route's real API key env var must ALSO be set — the
// exact set is derived from the compiled provider route table
// (internal/credproxy/providers.go), currently:
//
//	ANTHROPIC_API_KEY  — the real Anthropic API key from the Project's
//	                     providerSecretRef. Env-var NAME preserved verbatim
//	                     (Phase 63 D-10) — existing Projects' Secrets store
//	                     the key under this literal name; do not rename.
//	OPENAI_API_KEY     — the real OpenAI API key, when the OpenAI provider
//	                     route is in use.
//
// A pod configured for Anthropic only (the overwhelmingly common existing
// case) starts successfully with ONLY ANTHROPIC_API_KEY set. A provider
// route whose key env var is absent is simply unavailable — Handler refuses
// requests to it rather than forwarding them keyless — and startup fails
// closed only if NO provider key is present at all.
//
// The subagent container receives only a short-lived signed token as its
// provider API key; this binary holds the real per-provider keys and injects
// the correct one on every approved request (Pitfall 18 prevention).
//
// Run with -check-ready to instead dial --listen-addr and exit 0/1 without
// starting the server or reading any required env vars — the sidecar's
// StartupProbe/ReadinessProbe ExecAction invokes the binary this way, inside
// the container's own network namespace, to reach the loopback-only bind.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"syscall"
	"time"

	"github.com/go-logr/logr"
	"github.com/go-logr/zapr"
	"go.uber.org/zap"

	"github.com/jsquirrelz/tide/internal/credproxy"
)

func main() {
	var listenAddr string
	var certDir string
	var upstreamOverridesRaw string
	var certValidity time.Duration
	var teeBodyDir string
	var checkReady bool
	var requireStageCredentials bool

	flag.StringVar(&listenAddr, "listen-addr", "127.0.0.1:8443", "Address for the HTTPS proxy listener")
	flag.StringVar(&certDir, "cert-dir", "/etc/tide/proxy", "Directory for minted TLS cert and key")
	flag.StringVar(&upstreamOverridesRaw, "upstream-overrides", "",
		"Optional JSON object of provider-route-prefix to upstream URL overrides "+
			`(e.g. '{"/anthropic":"http://localhost:9000"}'), for pointing a route at a `+
			"stub endpoint in tests/fixtures. A route with no override here uses the "+
			"compiled route table's default upstream (internal/credproxy/providers.go). "+
			"Replaces the old single -upstream-url flag now that upstreams are per-provider.")
	flag.DurationVar(&certValidity, "cert-validity", 24*time.Hour, "Validity duration for the self-signed cert")
	flag.StringVar(&teeBodyDir, "tee-body-dir", "",
		"Optional: directory to write teed /v1/messages request bodies "+
			"(CACHE-01 FAIL-path diff; disabled when empty). "+
			"Caller must create the dir with 0700 perms.")
	flag.BoolVar(&checkReady, "check-ready", false,
		"Dial --listen-addr and exit 0/1 without starting the server "+
			"(the sidecar's StartupProbe/ReadinessProbe ExecAction invokes this)")
	flag.BoolVar(&requireStageCredentials, "require-stage-credentials", false,
		"Require attempt-bound provider credentials before startup")
	flag.Parse()

	// -check-ready is a standalone readiness-probe mode: dial the listener this
	// same binary (running as the long-lived credproxy process) already bound,
	// then exit — BEFORE reading any required env vars, minting a cert, or
	// starting a server. A readiness probe must not require a provider API
	// key (ANTHROPIC_API_KEY/OPENAI_API_KEY) or TIDE_SIGNING_KEY to be
	// present in its own exec context.
	if checkReady {
		if err := credproxy.CheckReady(listenAddr, 2*time.Second); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}

	// Set up zap-behind-logr (same backend as cmd/manager/main.go; leaner setup
	// since credproxy does not need controller-runtime's flag bindings).
	zapCore, err := zap.NewProduction()
	if err != nil {
		fmt.Fprintf(os.Stderr, "credproxy: failed to build zap logger: %v\n", err)
		os.Exit(1)
	}
	defer zapCore.Sync() //nolint:errcheck
	//nolint:logcheck // logr idiom; klogr LoggerWithName helper not adopted in this codebase
	log := zapr.NewLogger(zapCore).WithName("credproxy")

	// 1. Read required environment variables; fail-fast on missing.
	taskUID := requireEnv(log, "TIDE_TASK_UID")
	signingKeyRaw := requireEnv(log, "TIDE_SIGNING_KEY")

	// 2. TIDE_SIGNING_KEY is the plaintext 64-char alphanum produced by the
	// Helm `randAlphaNum 64 | b64enc` template — K8s base64-decodes Secret
	// `data:` once on its way to envFrom, so by the time we see it the value
	// is already the signing key bytes (WR-04). A second DecodeString here
	// would silently truncate the key on the first non-base64 character.
	signingKey := []byte(signingKeyRaw)
	if len(signingKey) < 32 {
		log.Error(nil, "TIDE_SIGNING_KEY too short", "len", len(signingKey), "min", 32)
		os.Exit(1)
	}

	// 2a. Resolve per-provider-route keys (Phase 63 D-09/D-10). Each
	// compiled route (internal/credproxy/providers.go) declares the env var
	// its real key comes from; a route whose env var is unset is simply
	// left out of providerKeys — Handler refuses requests to that route
	// rather than forwarding them keyless (T-63-04-06). Startup fails
	// closed only when NO provider key is present at all: a pod configured
	// for Anthropic only (D-10's "existing Projects keep working
	// unchanged") must start successfully with ONLY ANTHROPIC_API_KEY set.
	providerKeys := make(map[string]string)
	var unresolvedKeyEnvVars []string
	for _, route := range credproxy.ProviderRoutesInfo() {
		if v := os.Getenv(route.KeyEnvVar); v != "" {
			providerKeys[route.Prefix] = v
		} else {
			unresolvedKeyEnvVars = append(unresolvedKeyEnvVars, route.KeyEnvVar)
		}
	}
	endpoint, endpointErr := credproxy.ParseEndpoint(os.Getenv("TIDE_INFERENCE_ENDPOINT"))
	if endpointErr != nil {
		log.Error(endpointErr, "invalid inference endpoint")
		os.Exit(1)
	}
	if endpoint != nil {
		key := requireEnv(log, "TIDE_ENDPOINT_API_KEY")
		providerKeys = map[string]string{"/" + endpoint.Vendor(): key}
	}
	if len(providerKeys) == 0 {
		log.Error(nil, "no provider API key configured; at least one provider route's key env var must be set",
			"triedEnvVars", unresolvedKeyEnvVars)
		os.Exit(1)
	}

	attemptID := os.Getenv("TIDE_STAGE_EXECUTION_ID")
	credentialBinding := os.Getenv("TIDE_STAGE_CREDENTIAL_BINDING")
	if requireStageCredentials && (attemptID == "" || credentialBinding == "") {
		log.Error(nil, "stage credential binding failed")
		os.Exit(1)
	}
	bindingErr := credproxy.VerifyCredentialBinding(
		signingKey, taskUID, attemptID, credentialBinding, providerKeys, os.Getenv("TIDE_INFERENCE_ENDPOINT"),
	)
	if bindingErr != nil {
		log.Error(bindingErr, "stage credential binding failed")
		os.Exit(1)
	}

	// 2b. TIDE_ALLOWED_ROUTES (optional) carries a JSON-encoded []RouteSpec that
	// extends the credproxy upstream allowlist for this Project (Phase 04.1 P4.2).
	// Empty/unset → empty slice → only the hardcoded per-provider baseline applies.
	var extraRoutes []credproxy.RouteSpec
	if rawRoutes := os.Getenv("TIDE_ALLOWED_ROUTES"); rawRoutes != "" {
		if err := json.Unmarshal([]byte(rawRoutes), &extraRoutes); err != nil {
			log.Error(err, "failed to parse TIDE_ALLOWED_ROUTES; falling back to baseline-only allowlist")
			extraRoutes = nil
		}
	}
	log.Info("loaded ExtraAllowedRoutes", "count", len(extraRoutes), "routes", extraRoutes)

	// 2c. -upstream-overrides (optional) carries a JSON object of provider-route
	// prefix -> upstream URL, for pointing a route at a stub endpoint in
	// tests/fixtures. A route with no entry here uses the compiled route
	// table's default upstream.
	upstreamOverrides, err := credproxy.ParseUpstreamOverrides(upstreamOverridesRaw)
	if err != nil {
		log.Error(err, "failed to parse -upstream-overrides; refusing to start")
		os.Exit(1)
	}

	// 3. Mint self-signed TLS cert + key into certDir.
	log.Info("minting self-signed cert", "certDir", certDir, "validity", certValidity.String())
	if err := credproxy.MintSelfSignedCert(certDir, certValidity); err != nil {
		log.Error(err, "failed to mint self-signed cert", "certDir", certDir)
		os.Exit(1)
	}

	window, limitErr := credproxy.NewChatWindow(
		os.Getenv(credproxy.PlannerRequestBytesEnv), os.Getenv(credproxy.ExecutorRequestBytesEnv), endpoint)
	if limitErr != nil {
		log.Error(limitErr, "invalid chat request budget")
		os.Exit(1)
	}

	// 4. Construct the proxy.
	p := &credproxy.Proxy{
		SigningKey:         signingKey,
		ExpectedTaskUID:    taskUID,
		ProviderKeys:       providerKeys,
		Endpoint:           endpoint,
		ChatWindow:         window,
		UpstreamOverrides:  upstreamOverrides,
		ListenAddr:         listenAddr,
		CertFile:           certDir + "/cert.pem",
		KeyFile:            certDir + "/key.pem",
		ExtraAllowedRoutes: extraRoutes,
		TeeBodyDir:         teeBodyDir,
	}
	if teeBodyDir != "" {
		log.Info("tee-body-dir enabled — writing /v1/messages request bodies for FAIL-path diff",
			"teeBodyDir", teeBodyDir)
	}

	// 5. Install signal handler for graceful shutdown on SIGTERM/SIGINT.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// Report which provider routes resolved a key and which did not, by
	// env-var NAME and route prefix only — never a key value (T-63-04-03).
	resolvedRoutePrefixes := make([]string, 0, len(providerKeys))
	for prefix := range providerKeys {
		resolvedRoutePrefixes = append(resolvedRoutePrefixes, prefix)
	}
	sort.Strings(resolvedRoutePrefixes)

	log.Info("starting credential proxy",
		"listenAddr", listenAddr,
		"certDir", certDir,
		"resolvedProviderRoutes", resolvedRoutePrefixes,
		"unresolvedProviderKeyEnvVars", unresolvedKeyEnvVars,
		"taskUID", taskUID,
	)

	// Plaintext boot banner (intentional divergence from cmd/manager/main.go's
	// structured-log-only convention). Operator-readable signal that the listener
	// bound; the literal asserted by test/integration/kind/credproxy_test.go.
	fmt.Fprintf(os.Stdout, "credproxy listening on %s\n", listenAddr)

	// 6. Block on ListenAndServe; graceful shutdown when ctx is cancelled.
	if err := p.ListenAndServe(ctx); err != nil {
		log.Error(err, "credential proxy exited with error")
		os.Exit(1)
	}
	log.Info("credential proxy shut down cleanly")
}

// requireEnv reads an environment variable and calls os.Exit(1) if it is empty.
func requireEnv(log logr.Logger, name string) string {
	v := os.Getenv(name)
	if v == "" {
		log.Error(nil, "required environment variable not set", "var", name)
		os.Exit(1)
	}
	return v
}
