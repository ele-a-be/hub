package main

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

type oidcClaims struct {
	Issuer       string `json:"iss"`
	Audience     any    `json:"aud"`
	ExpiresAt    int64  `json:"exp"`
	NotBefore    int64  `json:"nbf"`
	IssuedAt     int64  `json:"iat"`
	Repository   string `json:"repository"`
	RepositoryID any    `json:"repository_id"`
	Ref          string `json:"ref"`
	EventName    string `json:"event_name"`
	Actor        string `json:"actor"`
	WorkflowRef  string `json:"workflow_ref"`
}

type oidcVerifier struct {
	issuer   string
	audience string
	jwksURL  string
	client   *http.Client

	mu         sync.Mutex
	keys       map[string]*rsa.PublicKey
	fetched    time.Time
	minRefresh time.Duration
}

func newOIDCVerifier(issuer, audience, jwksURL string) *oidcVerifier {
	return &oidcVerifier{
		issuer:     strings.TrimRight(issuer, "/"),
		audience:   audience,
		jwksURL:    jwksURL,
		client:     &http.Client{Timeout: 8 * time.Second},
		keys:       map[string]*rsa.PublicKey{},
		minRefresh: 30 * time.Second,
	}
}

func audienceContains(value any, expected string) bool {
	switch typed := value.(type) {
	case string:
		return typed == expected
	case []any:
		for _, item := range typed {
			if text, ok := item.(string); ok && text == expected {
				return true
			}
		}
	}
	return false
}

func (v *oidcVerifier) verify(ctx context.Context, raw string) (oidcClaims, error) {
	var claims oidcClaims
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return claims, errors.New("malformed JWT")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return claims, errors.New("invalid JWT header")
	}
	var header struct {
		Algorithm string `json:"alg"`
		KeyID     string `json:"kid"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return claims, errors.New("invalid JWT header")
	}
	if header.Algorithm != "RS256" {
		return claims, fmt.Errorf("unsupported JWT algorithm %q", header.Algorithm)
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return claims, errors.New("invalid JWT payload")
	}
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return claims, errors.New("invalid JWT claims")
	}
	now := time.Now()
	if claims.Issuer != v.issuer {
		return claims, fmt.Errorf("unexpected issuer %q", claims.Issuer)
	}
	if !audienceContains(claims.Audience, v.audience) {
		return claims, errors.New("unexpected audience")
	}
	if claims.ExpiresAt == 0 || now.Unix() > claims.ExpiresAt+60 {
		return claims, errors.New("token expired")
	}
	if claims.NotBefore != 0 && claims.NotBefore > now.Unix()+60 {
		return claims, errors.New("token not yet valid")
	}
	key, err := v.key(ctx, header.KeyID)
	if err != nil {
		return claims, err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return claims, errors.New("invalid JWT signature encoding")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return claims, errors.New("invalid JWT signature")
	}
	return claims, nil
}

func (v *oidcVerifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if key, ok := v.keys[kid]; ok {
		return key, nil
	}
	if !v.fetched.IsZero() && time.Since(v.fetched) < v.minRefresh {
		return nil, fmt.Errorf("unknown signing key %q", kid)
	}
	keys, err := v.fetchLocked(ctx)
	if err != nil {
		return nil, err
	}
	v.keys = keys
	v.fetched = time.Now()
	if key, ok := keys[kid]; ok {
		return key, nil
	}
	return nil, fmt.Errorf("unknown signing key %q", kid)
}

func (v *oidcVerifier) fetchLocked(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ele-a-be-hub/"+version)
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch JWKS: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch JWKS: HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read JWKS: %w", err)
	}
	var document struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			Alg string `json:"alg"`
			Use string `json:"use"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, errors.New("invalid JWKS document")
	}
	keys := make(map[string]*rsa.PublicKey, len(document.Keys))
	for _, entry := range document.Keys {
		if entry.Kty != "RSA" || entry.Kid == "" {
			continue
		}
		if entry.Alg != "" && entry.Alg != "RS256" {
			continue
		}
		if entry.Use != "" && entry.Use != "sig" {
			continue
		}
		modulusBytes, err := base64.RawURLEncoding.DecodeString(entry.N)
		if err != nil {
			continue
		}
		exponentBytes, err := base64.RawURLEncoding.DecodeString(entry.E)
		if err != nil || len(exponentBytes) == 0 || len(exponentBytes) > 4 {
			continue
		}
		exponent := 0
		for _, b := range exponentBytes {
			exponent = exponent<<8 | int(b)
		}
		if exponent < 3 {
			continue
		}
		publicKey := &rsa.PublicKey{N: new(big.Int).SetBytes(modulusBytes), E: exponent}
		if publicKey.N.BitLen() < 2048 {
			continue
		}
		keys[entry.Kid] = publicKey
	}
	if len(keys) == 0 {
		return nil, errors.New("JWKS has no usable RSA keys")
	}
	return keys, nil
}
