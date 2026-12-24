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

package mcp

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	extmcp "github.com/jsquirrelz/tide/internal/mcp/extmcp"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func ledgerFixture(t *testing.T) (*Ledger, *Issuer, *dispatch.MCPGrant, *Claims) {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = tidev1.AddToScheme(scheme)
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.MCPGrant{}).Build()
	now := time.Unix(1800000000, 0).UTC()
	ledger := &Ledger{Client: c, Namespace: "ledger", Now: func() time.Time { return now }}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := NewIssuer(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), "https://issuer.invalid", "mcp-key")
	if err != nil {
		t.Fatal(err)
	}
	b := testBinding(t)
	b.Limits.MaxCalls = 2
	g, err := parseBinding(t, b).Resolve(testRequest(), "test", "project-uid", "executor", "dispatch-1", b.RuntimeImages[0])
	if err != nil {
		t.Fatal(err)
	}
	token, err := issuer.RegisterAndIssue(context.Background(), ledger, g, now.Add(-2*time.Second), 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := jwt.ParseWithClaims(token, &Claims{}, func(*jwt.Token) (any, error) { return &key.PublicKey, nil }, jwt.WithTimeFunc(ledger.Now))
	if err != nil {
		t.Fatal(err)
	}
	return ledger, issuer, g, parsed.Claims.(*Claims)
}

func spent(t *testing.T, l *Ledger, c *Claims) int32 {
	t.Helper()
	var entry tidev1.MCPGrant
	if err := l.Client.Get(context.Background(), client.ObjectKey{Namespace: l.Namespace, Name: GrantName(c.Issuer, c.Dispatch)}, &entry); err != nil {
		t.Fatal(err)
	}
	if entry.Status == nil {
		return 0
	}
	return entry.Status.Spent
}

const callParams = `{"name":"read","arguments":{"key":"fact"}}`

func TestLedgerContentionRestartAndIdempotentRegistration(t *testing.T) {
	l, i, g, c := ledgerFixture(t)
	var wg sync.WaitGroup
	var allowed atomic.Int32
	for range 32 {
		wg.Go(func() {
			if l.Debit(context.Background(), c, "docs", []byte(callParams)) == nil {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	if allowed.Load() != 2 || spent(t, l, c) != 2 {
		t.Fatalf("finite budget failed: allowed=%d", allowed.Load())
	}
	if err := l.Register(context.Background(), g, i.issuer, c.IssuedAt.Time, c.ExpiresAt.Time); err != nil {
		t.Fatal(err)
	}
	restarted := &Ledger{Client: l.Client, Namespace: l.Namespace, Now: l.Now}
	if restarted.Debit(context.Background(), c, "docs", []byte(callParams)) == nil || spent(t, l, c) != 2 {
		t.Fatal("restart or registration refilled capacity")
	}
	if l.Register(context.Background(), g, i.issuer, c.IssuedAt.Add(time.Second), c.ExpiresAt.Add(time.Second)) == nil {
		t.Fatal("registration extended validity")
	}
}

func TestLedgerDeniesInvalidArgumentsScopeAndMetadata(t *testing.T) {
	l, _, _, c := ledgerFixture(t)
	for _, params := range []string{
		`{"name":"read","arguments":{"key":42}}`, `{"name":"read","arguments":{"key":"ok","extra":true}}`,
		`{"name":"read","name":"write","arguments":{"key":"ok"}}`, `{"name":"write","arguments":{"key":"ok"}}`,
		`{"name":"read","arguments":null}`, `{"name":"read","arguments":{"key":"ok"},"extra":true}`,
		`{"name":"read","arguments":{"key":"ok"},"_meta":{"sampling":{}}}`,
		`{"name":"read","arguments":{"key":"ok"},"_meta":{"io.modelcontextprotocol/clientCapabilities":{"sampling":{}}}}`,
		`{"name":"read","arguments":{"key":"ok"},"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}`,
		`{"name":"read","arguments":{"key":"` + strings.Repeat("x", 16384) + `"}}`,
	} {
		if l.Debit(context.Background(), c, "docs", []byte(params)) == nil {
			t.Fatal("invalid invocation passed")
		}
	}
	for _, mutate := range []func(*Claims){func(c *Claims) { c.Grant = strings.Repeat("c", 64) }, func(c *Claims) { c.Project = "other" }, func(c *Claims) { c.Role = "planner" }, func(c *Claims) { c.Dispatch = "missing" }, func(c *Claims) { c.Tools = []string{"docs_write"} }, func(c *Claims) { c.Revision = "other" }} {
		changed := *c
		mutate(&changed)
		if l.Debit(context.Background(), &changed, "docs", []byte(callParams)) == nil {
			t.Fatal("wrong scope passed")
		}
	}
	if l.Debit(context.Background(), c, "other", []byte(callParams)) == nil || spent(t, l, c) != 0 {
		t.Fatal("denied invocation consumed or passed")
	}
	if l.Debit(context.Background(), c, "docs", []byte(callParams)) != nil {
		t.Fatal("positive control failed")
	}
}

func TestLedgerUncertainWriteAndPostCommitExpiryConsumeWithoutPass(t *testing.T) {
	for _, mode := range []string{"uncertain", "expired", "conflicts"} {
		t.Run(mode, func(t *testing.T) {
			l, _, _, c := ledgerFixture(t)
			base := l.Client
			attempts := 0
			l.Client = interceptor.NewClient(base.(client.WithWatch), interceptor.Funcs{SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, obj client.Object, opts ...client.SubResourceUpdateOption) error {
				attempts++
				if mode == "conflicts" {
					return apierrors.NewConflict(tidev1.GroupVersion.WithResource("mcpgrants").GroupResource(), obj.GetName(), errors.New("fixture conflict"))
				}
				if err := cl.SubResource(sub).Update(ctx, obj, opts...); err != nil {
					return err
				}
				if mode == "expired" {
					l.Now = func() time.Time { return c.ExpiresAt.Time }
					return nil
				}
				return errors.New("fixture lost acknowledgement")
			}})
			if l.Debit(context.Background(), c, "docs", []byte(callParams)) == nil {
				t.Fatal("uncertainty returned pass")
			}
			if mode == "conflicts" {
				if attempts != maxDebitAttempts || spent(t, l, c) != 0 {
					t.Fatal("conflict retries were not bounded")
				}
			} else if attempts != 1 || spent(t, l, c) != 1 {
				t.Fatal("uncertain write retried or refunded")
			}
		})
	}
}

func TestLedgerRevocationExpiryRetentionAndReplay(t *testing.T) {
	l, i, g, c := ledgerFixture(t)
	var entry tidev1.MCPGrant
	key := client.ObjectKey{Namespace: l.Namespace, Name: GrantName(c.Issuer, c.Dispatch)}
	if err := l.Client.Get(context.Background(), key, &entry); err != nil {
		t.Fatal(err)
	}
	entry.Status = &tidev1.MCPGrantStatus{Revoked: true}
	if err := l.Client.Status().Update(context.Background(), &entry); err != nil {
		t.Fatal(err)
	}
	if l.Debit(context.Background(), c, "docs", []byte(callParams)) == nil || l.Register(context.Background(), g, i.issuer, c.IssuedAt.Time, c.ExpiresAt.Time) == nil {
		t.Fatal("revoked grant revived")
	}
	if count, err := l.CollectExpired(context.Background()); err != nil || count != 0 {
		t.Fatal("collected usable grant")
	}
	l.Now = func() time.Time { return c.ExpiresAt.Add(GrantRetention + time.Second) }
	if count, err := l.CollectExpired(context.Background()); err != nil || count != 1 {
		t.Fatal("expired retention failed")
	}
	if l.Debit(context.Background(), c, "docs", []byte(callParams)) == nil || l.Register(context.Background(), g, i.issuer, c.IssuedAt.Time, c.ExpiresAt.Time) == nil {
		t.Fatal("collected authority replayed")
	}
}

func TestAdapterRequiresBothIdentitiesAndReturnsOnlyPass(t *testing.T) {
	l, i, g, c := ledgerFixture(t)
	public := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&i.key.PublicKey)})
	const identity = "spiffe://tide.invalid/gateway"
	a, err := NewAdapter(l, public, i.issuer, i.keyID, identity)
	if err != nil {
		t.Fatal(err)
	}
	uri, _ := url.Parse(identity)
	cert := &x509.Certificate{URIs: []*url.URL{uri}}
	ctx := peer.NewContext(context.Background(), &peer.Peer{AuthInfo: credentials.TLSInfo{State: tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}, VerifiedChains: [][]*x509.Certificate{{cert}}}}})
	token, err := i.Issue(g, c.IssuedAt.Time, c.ExpiresAt.Sub(c.IssuedAt.Time))
	if err != nil {
		t.Fatal(err)
	}
	request := &extmcp.McpRequest{Method: "tools/call", ServiceNames: []string{"docs"}, McpRequest: []byte(callParams), Headers: []*extmcp.McpHeader{{Key: "authorization", Value: []byte("Bearer " + token)}}}
	for _, mutate := range []func(*extmcp.McpRequest){
		func(r *extmcp.McpRequest) { r.Method = "tools/list" }, func(r *extmcp.McpRequest) { r.ServiceNames = append(r.ServiceNames, "other") },
		func(r *extmcp.McpRequest) { r.Headers = append(r.Headers, r.Headers[0]) }, func(r *extmcp.McpRequest) { r.Headers[0].Value = []byte("Bearer invalid") },
		func(r *extmcp.McpRequest) {
			r.MetadataContext, _ = structpb.NewStruct(map[string]any{"grant": "untrusted"})
		},
		func(r *extmcp.McpRequest) { r.ProtoReflect().SetUnknown([]byte{0x38, 0x01}) },
	} {
		r := proto.Clone(request).(*extmcp.McpRequest)
		mutate(r)
		out, err := a.CheckRequest(ctx, r)
		if err != nil || out.GetError() == nil {
			t.Fatal("adapter accepted invalid check")
		}
	}
	out, _ := a.CheckRequest(context.Background(), request)
	if out.GetError() == nil {
		t.Fatal("worker called policy directly")
	}
	if spent(t, l, c) != 0 {
		t.Fatal("invalid check debited")
	}
	out, err = a.CheckRequest(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	wire, _ := proto.Marshal(out)
	if !strings.EqualFold(string(wire), "\x0a\x00") || out.GetPass() == nil || out.HeaderMutation != nil || out.Metadata != nil {
		t.Fatal("pass carried mutation or metadata")
	}
	changed := *c
	changed.Grant = strings.Repeat("b", 64)
	signed, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, changed).SignedString([]byte("fixture"))
	if _, err := a.verify(signed); err == nil {
		t.Fatal("wrong signature algorithm accepted")
	}
	if response, err := a.CheckResponse(ctx, &extmcp.McpResponse{}); err == nil || response != nil {
		t.Fatal("response hook silently passed")
	}
}

func TestArgumentsUse202012CompositionAndExactNumbers(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","allOf":[{"properties":{"value":{"type":"integer","const":9007199254740993}}}],"required":["value"],"unevaluatedProperties":false}`)
	for _, tc := range []struct {
		raw   string
		valid bool
	}{{`{"value":9007199254740993}`, true}, {`{"value":9007199254740992}`, false}, {`{"value":9007199254740993,"extra":true}`, false}} {
		if (validateArguments(schema, []byte(tc.raw)) == nil) != tc.valid {
			t.Fatal("schema composition or numeric precision was lost")
		}
	}
}
