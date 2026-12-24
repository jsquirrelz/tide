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
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/url"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

const Audience = "tide-mcp"

// Issuer owns a dedicated MCP key. The key never reaches a Job, catalog or log.
// Configure the corresponding public JWKS and exact issuer/audience in the gateway.
type Issuer struct {
	key    *rsa.PrivateKey
	issuer string
	keyID  string
}

type Claims struct {
	jwt.RegisteredClaims
	Namespace string   `json:"namespace"`
	Project   string   `json:"project"`
	Role      string   `json:"role"`
	Dispatch  string   `json:"dispatch"`
	Grant     string   `json:"grant"`
	Revision  string   `json:"revision"`
	Gateway   string   `json:"gateway"`
	Tools     []string `json:"tools"`
}

func NewIssuer(pem []byte, issuer, keyID string) (*Issuer, error) {
	key, err := jwt.ParseRSAPrivateKeyFromPEM(pem)
	if err != nil || key == nil || key.N.BitLen() < 2048 || key.N.BitLen() > 4096 || key.Validate() != nil {
		return nil, errors.New("MCP issuer requires a valid dedicated RSA private key (2048-4096 bits)")
	}
	if !validIssuer(issuer) || !identityPattern.MatchString(keyID) {
		return nil, errors.New("invalid MCP issuer identity")
	}
	return &Issuer{key: key, issuer: issuer, keyID: keyID}, nil
}

// Issue accepts only a grant produced by trusted resolution. It does not offer
// a network endpoint or accept workload-supplied claims. Expiry is fixed from
// admission time, not extended on Job retry, scheduling delay or manager restart.
func (i *Issuer) Issue(g *dispatch.MCPGrant, now time.Time, lifetime time.Duration) (string, error) {
	if i == nil || g == nil || lifetime < time.Second || lifetime > MaxTokenSeconds*time.Second ||
		g.Digest == "" || g.WithDigest().Digest != g.Digest || !namePattern.MatchString(g.Namespace) ||
		!identityPattern.MatchString(g.ProjectUID) || !identityPattern.MatchString(g.DispatchID) || !validRole(g.Role) {
		return "", errors.New("invalid MCP credential grant or lifetime")
	}
	if _, err := validateTools(g.Tools); err != nil {
		return "", err
	}
	names := make([]string, 0, len(g.Tools))
	for _, t := range g.Tools {
		names = append(names, t.Server+"_"+t.Name)
	}
	claims := Claims{RegisteredClaims: jwt.RegisteredClaims{Issuer: i.issuer, Subject: g.Namespace + "/" + g.ProjectUID + "/" + g.DispatchID,
		Audience: jwt.ClaimStrings{Audience}, IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(lifetime)), ID: g.DispatchID}, Namespace: g.Namespace, Project: g.ProjectUID, Role: g.Role,
		Dispatch: g.DispatchID, Grant: g.Digest, Revision: g.Revision, Gateway: g.Gateway, Tools: names}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = i.keyID
	signed, err := token.SignedString(i.key)
	if err != nil {
		return "", errors.New("MCP credential signing failed")
	}
	return signed, nil
}

// JWKS exposes public material only. Publishing/rotating gateway trust remains
// an operator action; TIDE does not own a second gateway configuration plane.
func (i *Issuer) JWKS() ([]byte, error) {
	if i == nil {
		return nil, errors.New("MCP issuer unavailable")
	}
	enc := base64.RawURLEncoding.EncodeToString
	return json.Marshal(map[string]any{"keys": []any{map[string]string{"kty": "RSA", "alg": "RS256", "use": "sig", "kid": i.keyID,
		"n": enc(i.key.N.Bytes()), "e": enc(big.NewInt(int64(i.key.E)).Bytes())}}})
}

// RegisterAndIssue is the trusted manager admission path. The Kubernetes API
// authenticates registration, and RBAC separates it from status debits.
func (i *Issuer) RegisterAndIssue(ctx context.Context, ledger *Ledger, g *dispatch.MCPGrant, issued time.Time, lifetime time.Duration) (string, error) {
	if i == nil || ledger == nil || lifetime < time.Second || lifetime > MaxTokenSeconds*time.Second {
		return "", ErrDenied
	}
	issued = issued.UTC().Truncate(time.Second)
	if err := ledger.Register(ctx, g, i.issuer, issued, issued.Add(lifetime)); err != nil {
		return "", err
	}
	return i.Issue(g, issued, lifetime)
}

func validIssuer(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) > 0 && len(raw) <= 2048 && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
}
