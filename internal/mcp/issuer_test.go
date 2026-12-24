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
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestIssuerScopeExpiryAudienceAndSignature(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	issuer, err := NewIssuer(pemKey, "https://issuer.invalid", "mcp-key-1")
	if err != nil {
		t.Fatal(err)
	}
	b := testBinding(t)
	g, err := parseBinding(t, b).Resolve(testRequest(), "test", "project-uid", "executor", "dispatch-1", b.RuntimeImages[0])
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	signed, err := issuer.Issue(g, now, 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	parse := func(at time.Time, audience string, keyfunc jwt.Keyfunc) (*jwt.Token, error) {
		return jwt.ParseWithClaims(signed, &Claims{}, keyfunc, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer("https://issuer.invalid"), jwt.WithAudience(audience), jwt.WithExpirationRequired(), jwt.WithTimeFunc(func() time.Time { return at }))
	}
	public := func(*jwt.Token) (any, error) { return &key.PublicKey, nil }
	token, err := parse(now, Audience, public)
	if err != nil {
		t.Fatal(err)
	}
	claims := token.Claims.(*Claims)
	if claims.Grant != g.Digest || claims.Project != "project-uid" || claims.Namespace != "test" || claims.Role != "executor" || claims.Dispatch != g.DispatchID || len(claims.Tools) != 1 || claims.Tools[0] != "docs_read" || claims.ExpiresAt.Sub(claims.IssuedAt.Time) != 300*time.Second {
		t.Fatal("incorrect credential scope")
	}
	for _, at := range []time.Time{now.Add(-time.Second), now.Add(300 * time.Second), now.Add(time.Hour)} {
		if _, err := parse(at, Audience, public); err == nil {
			t.Fatal("credential accepted outside lifetime")
		}
	}
	if _, err := parse(now, "inference", public); err == nil {
		t.Fatal("inference audience accepted")
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, err := parse(now, Audience, func(*jwt.Token) (any, error) { return &other.PublicKey, nil }); err == nil {
		t.Fatal("wrong signer accepted")
	}
	if _, err := issuer.Issue(g, now, 301*time.Second); err == nil {
		t.Fatal("unbounded lifetime")
	}
	g.Tools[0].Name = "write"
	if _, err := issuer.Issue(g, now, time.Minute); err == nil {
		t.Fatal("mutated grant accepted")
	}
	jwks, err := issuer.JWKS()
	if err != nil {
		t.Fatal(err)
	}
	var publicSet map[string]any
	if json.Unmarshal(jwks, &publicSet) != nil || strings.Contains(string(jwks), `"d"`) || strings.Contains(string(jwks), "PRIVATE") {
		t.Fatal("invalid public JWKS")
	}
	if _, err := NewIssuer([]byte("not-a-key"), "https://issuer.invalid", "key"); err == nil {
		t.Fatal("invalid signing key accepted")
	}
}
