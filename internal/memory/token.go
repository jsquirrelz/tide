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

package memory

import (
	"crypto/rsa"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Audience is deliberately distinct from every other TIDE credential: the
// LLM-proxy token and the MCP gateway token can never authorize memory.
const Audience = "tide-memory"

// MaxTokenSeconds bounds every memory credential lifetime.
const MaxTokenSeconds = 900

const (
	RoleRecall   = "recall"
	RoleIngest   = "ingest"
	RoleOperator = "operator"
)

var validRoles = map[string]bool{RoleRecall: true, RoleIngest: true, RoleOperator: true}

// Claims carry the trusted scope; the service never accepts scope fields
// from request bodies.
type Claims struct {
	jwt.RegisteredClaims
	Namespace string `json:"namespace"`
	Project   string `json:"project"`
	Repo      string `json:"repo"`
	Dispatch  string `json:"dispatch"`
	Role      string `json:"role"`
}

func (c *Claims) Scope() Scope {
	return Scope{Namespace: c.Namespace, ProjectUID: c.Project, RepoID: c.Repo}
}

// Issuer signs memory credentials with a dedicated key that never reaches a
// Job, catalog or log.
type Issuer struct {
	key    *rsa.PrivateKey
	issuer string
	keyID  string
}

func NewIssuer(pem []byte, issuer, keyID string) (*Issuer, error) {
	key, err := jwt.ParseRSAPrivateKeyFromPEM(pem)
	if err != nil || key == nil || key.N.BitLen() < 2048 || key.N.BitLen() > 4096 || key.Validate() != nil {
		return nil, errors.New("memory issuer requires a valid dedicated RSA private key (2048-4096 bits)")
	}
	if issuer == "" || keyID == "" {
		return nil, errors.New("invalid memory issuer identity")
	}
	return &Issuer{key: key, issuer: issuer, keyID: keyID}, nil
}

func (i *Issuer) Issue(scope Scope, dispatch, role string, now time.Time, lifetime time.Duration) (string, error) {
	if i == nil || lifetime < time.Second || lifetime > MaxTokenSeconds*time.Second ||
		!validRoles[role] || !identityPattern.MatchString(dispatch) {
		return "", errors.New("invalid memory credential request")
	}
	if err := scope.Validate(); err != nil {
		return "", err
	}
	claims := Claims{RegisteredClaims: jwt.RegisteredClaims{Issuer: i.issuer,
		Subject:  scope.Namespace + "/" + scope.ProjectUID + "/" + dispatch,
		Audience: jwt.ClaimStrings{Audience}, IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(lifetime)), ID: dispatch},
		Namespace: scope.Namespace, Project: scope.ProjectUID, Repo: scope.RepoID, Dispatch: dispatch, Role: role}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = i.keyID
	signed, err := token.SignedString(i.key)
	if err != nil {
		return "", errors.New("memory credential signing failed")
	}
	return signed, nil
}

// Verifier independently authenticates every request with public material.
type Verifier struct {
	key    *rsa.PublicKey
	issuer string
}

func NewVerifier(pem []byte, issuer string) (*Verifier, error) {
	key, err := jwt.ParseRSAPublicKeyFromPEM(pem)
	if err != nil || key == nil || issuer == "" {
		return nil, errors.New("memory verifier requires the issuer public key")
	}
	return &Verifier{key: key, issuer: issuer}, nil
}

func (v *Verifier) Verify(raw string, now time.Time) (*Claims, error) {
	if v == nil || raw == "" || len(raw) > 8192 {
		return nil, ErrDenied
	}
	claims := &Claims{}
	parser := jwt.NewParser(jwt.WithValidMethods([]string{"RS256"}), jwt.WithAudience(Audience),
		jwt.WithIssuer(v.issuer), jwt.WithExpirationRequired(), jwt.WithIssuedAt(),
		jwt.WithTimeFunc(func() time.Time { return now }))
	token, err := parser.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) { return v.key, nil })
	if err != nil || !token.Valid {
		return nil, ErrDenied
	}
	if claims.ExpiresAt == nil || claims.IssuedAt == nil ||
		claims.ExpiresAt.Sub(claims.IssuedAt.Time) > MaxTokenSeconds*time.Second ||
		!claims.ExpiresAt.After(claims.IssuedAt.Time) {
		return nil, ErrDenied
	}
	if !validRoles[claims.Role] || !identityPattern.MatchString(claims.Dispatch) {
		return nil, ErrDenied
	}
	if err := claims.Scope().Validate(); err != nil {
		return nil, ErrDenied
	}
	return claims, nil
}
