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
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	extmcp "github.com/jsquirrelz/tide/internal/mcp/extmcp"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
)

// Adapter implements only the adopted request-policy RPC. It is not an MCP
// server or proxy. Gateway mTLS and independently verified dispatch JWTs are
// both required; headers/metadata never establish the gateway's service identity.
type Adapter struct {
	extmcp.UnimplementedExtMcpServer
	ledger                    *Ledger
	key                       *rsa.PublicKey
	issuer, keyID, gatewayURI string
	slots                     chan struct{}
}

func NewAdapter(ledger *Ledger, publicPEM []byte, issuer, keyID, gatewayURI string) (*Adapter, error) {
	key, err := jwt.ParseRSAPublicKeyFromPEM(publicPEM)
	uri, uriErr := url.Parse(gatewayURI)
	if ledger == nil || ledger.Client == nil || !namePattern.MatchString(ledger.Namespace) || err != nil || key.N.BitLen() < 2048 || key.N.BitLen() > 4096 ||
		!identityPattern.MatchString(keyID) || !validIssuer(issuer) ||
		uriErr != nil || uri.Scheme != "spiffe" || uri.Hostname() == "" || uri.User != nil || uri.RawQuery != "" || uri.Fragment != "" {
		return nil, ErrDenied
	}
	return &Adapter{ledger: ledger, key: key, issuer: issuer, keyID: keyID, gatewayURI: gatewayURI, slots: make(chan struct{}, 32)}, nil
}

func (a *Adapter) gatewayPeer(ctx context.Context) bool {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return false
	}
	info, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(info.State.VerifiedChains) == 0 || len(info.State.PeerCertificates) == 0 {
		return false
	}
	for _, uri := range info.State.PeerCertificates[0].URIs {
		if uri.String() == a.gatewayURI {
			return true
		}
	}
	return false
}

func (a *Adapter) verify(raw string) (*Claims, error) {
	if len(raw) == 0 || len(raw) > 16384 {
		return nil, ErrDenied
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil, ErrDenied
	}
	for i := range 2 {
		decoded, err := base64.RawURLEncoding.DecodeString(parts[i])
		if err != nil || dispatch.RejectDuplicateJSONKeys(decoded) != nil {
			return nil, ErrDenied
		}
		if i == 1 {
			d := json.NewDecoder(bytes.NewReader(decoded))
			d.DisallowUnknownFields()
			if d.Decode(new(Claims)) != nil || d.Decode(new(any)) != io.EOF {
				return nil, ErrDenied
			}
		}
	}
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		if t.Header["kid"] != a.keyID {
			return nil, ErrDenied
		}
		return a.key, nil
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(a.issuer), jwt.WithAudience(Audience),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithTimeFunc(a.ledger.now))
	if err != nil || !token.Valid || len(claims.Audience) != 1 || claims.IssuedAt == nil || claims.NotBefore == nil || claims.ExpiresAt == nil ||
		claims.ExpiresAt.Sub(claims.IssuedAt.Time) > MaxTokenSeconds*time.Second || !claims.ExpiresAt.After(claims.IssuedAt.Time) {
		return nil, ErrDenied
	}
	return claims, nil
}

func deny() *extmcp.McpRequestResult {
	return &extmcp.McpRequestResult{Result: &extmcp.McpRequestResult_Error{Error: &extmcp.AuthorizationError{Code: extmcp.AuthorizationError_PERMISSION_DENIED, Reason: "MCP admission denied"}}}
}

func (a *Adapter) CheckRequest(ctx context.Context, request *extmcp.McpRequest) (*extmcp.McpRequestResult, error) {
	if a == nil || !a.gatewayPeer(ctx) || request == nil || request.Method != "tools/call" || len(request.ServiceNames) != 1 ||
		!namePattern.MatchString(request.ServiceNames[0]) || len(request.ProtoReflect().GetUnknown()) != 0 ||
		request.MetadataContext != nil || len(request.McpRequest) > 24576 || len(request.Headers) != 1 {
		return deny(), nil
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		return deny(), nil
	}
	header := request.Headers[0]
	if header == nil || len(header.ProtoReflect().GetUnknown()) != 0 || !strings.EqualFold(header.Key, "authorization") ||
		!bytes.HasPrefix(header.Value, []byte("Bearer ")) {
		return deny(), nil
	}
	claims, err := a.verify(string(header.Value[7:]))
	if err != nil || a.ledger.Debit(ctx, claims, request.ServiceNames[0], request.McpRequest) != nil {
		return deny(), nil
	}
	// No header_mutation, metadata, mutated params or reusable allowance.
	return &extmcp.McpRequestResult{Result: &extmcp.McpRequestResult_Pass{Pass: &extmcp.Pass{}}}, nil
}
