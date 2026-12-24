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

package controller

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang-jwt/jwt/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	mcpauth "github.com/jsquirrelz/tide/internal/mcp"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("MCP finite ledger API", Label("envtest", "mcp-ledger"), func() {
	It("rejects registration changes, refill, status removal and reverse revocation", func() {
		now := time.Now().UTC().Truncate(time.Second)
		entry := &tidev1.MCPGrant{ObjectMeta: metav1.ObjectMeta{GenerateName: "ledger-cel-", Namespace: "default"}, Spec: tidev1.MCPGrantSpec{
			Issuer: "https://issuer.invalid", Snapshot: "{}", Digest: strings.Repeat("a", 64), IssuedAt: metav1.NewTime(now), ExpiresAt: metav1.NewTime(now.Add(time.Minute)), Limit: 2}}
		Expect(k8sClient.Create(context.Background(), entry)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(context.Background(), entry)).To(Succeed()) })
		read := func() *tidev1.MCPGrant {
			var current tidev1.MCPGrant
			Expect(k8sClient.Get(context.Background(), client.ObjectKeyFromObject(entry), &current)).To(Succeed())
			return &current
		}
		changed := read()
		changed.Spec.Snapshot = "{\"changed\":true}"
		Expect(apierrors.IsInvalid(k8sClient.Update(context.Background(), changed))).To(BeTrue())
		changed = read()
		changed.Status = &tidev1.MCPGrantStatus{Spent: 1}
		Expect(k8sClient.Status().Update(context.Background(), changed)).To(Succeed())
		for _, status := range []*tidev1.MCPGrantStatus{nil, {Spent: 0}, {Spent: 3}} {
			changed = read()
			changed.Status = status
			Expect(apierrors.IsInvalid(k8sClient.Status().Update(context.Background(), changed))).To(BeTrue())
		}
		changed = read()
		changed.Status.Revoked = true
		Expect(k8sClient.Status().Update(context.Background(), changed)).To(Succeed())
		changed = read()
		changed.Status.Revoked = false
		Expect(apierrors.IsInvalid(k8sClient.Status().Update(context.Background(), changed))).To(BeTrue())
	})
	It("commits only two competing admissions against the real API", func() {
		now := time.Now().UTC().Truncate(time.Second)
		schema := []byte(`{"type":"object","properties":{"key":{"type":"string"}},"required":["key"],"additionalProperties":false}`)
		digest, err := mcpauth.SchemaDigest(schema)
		Expect(err).NotTo(HaveOccurred())
		g := dispatch.MCPGrant{Gateway: "tools", URL: "https://gateway.tools.svc.cluster.local/mcp", Revision: "v1", Protocol: "2025-11-25", CASecretName: "ca", Namespace: "default", ProjectUID: "fixture", Role: "executor", DispatchID: "envtest-ledger",
			Tools: []dispatch.MCPTool{{ReadOnly: true, Server: "docs", Name: "read", InputSchema: schema, SchemaDigest: digest}}, Limits: dispatch.MCPLimits{MaxCalls: 2, MaxResultBytes: 4096, TimeoutSeconds: 5}}
		g = g.WithDigest()
		l := &mcpauth.Ledger{Client: k8sClient, Namespace: "default"}
		issued, expires := now.Add(-2*time.Second), now.Add(298*time.Second)
		Expect(l.Register(context.Background(), &g, "https://issuer.invalid", issued, expires)).To(Succeed())
		key := client.ObjectKey{Namespace: "default", Name: mcpauth.GrantName("https://issuer.invalid", g.DispatchID)}
		DeferCleanup(func() {
			var e tidev1.MCPGrant
			Expect(k8sClient.Get(context.Background(), key, &e)).To(Succeed())
			Expect(k8sClient.Delete(context.Background(), &e)).To(Succeed())
		})
		c := &mcpauth.Claims{RegisteredClaims: jwt.RegisteredClaims{Issuer: "https://issuer.invalid", Subject: "default/fixture/" + g.DispatchID, ID: g.DispatchID, IssuedAt: jwt.NewNumericDate(issued), NotBefore: jwt.NewNumericDate(issued), ExpiresAt: jwt.NewNumericDate(expires)}, Namespace: g.Namespace, Project: g.ProjectUID, Role: g.Role, Dispatch: g.DispatchID, Grant: g.Digest, Revision: g.Revision, Gateway: g.Gateway, Tools: []string{"docs_read"}}
		var wg sync.WaitGroup
		var admitted atomic.Int32
		for range 32 {
			wg.Go(func() {
				if l.Debit(context.Background(), c, "docs", []byte(`{"name":"read","arguments":{"key":"fact"}}`)) == nil {
					admitted.Add(1)
				}
			})
		}
		wg.Wait()
		Expect(admitted.Load()).To(Equal(int32(2)))
		var entry tidev1.MCPGrant
		Expect(k8sClient.Get(context.Background(), key, &entry)).To(Succeed())
		Expect(entry.Status.Spent).To(Equal(int32(2)))
	})
})
