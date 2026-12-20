package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	return key
}

func signTestJWT(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	headerBytes, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": kid})
	payloadBytes, _ := json.Marshal(claims)
	header := base64.RawURLEncoding.EncodeToString(headerBytes)
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	digest := sha256.Sum256([]byte(header + "." + payload))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("SignPKCS1v15: %v", err)
	}
	return header + "." + payload + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func testJWKSServer(t *testing.T, kid string, key *rsa.PublicKey) *httptest.Server {
	t.Helper()
	exponent := big.NewInt(int64(key.E)).Bytes()
	document := map[string]any{
		"keys": []map[string]any{{
			"kty": "RSA",
			"kid": kid,
			"alg": "RS256",
			"use": "sig",
			"n":   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(exponent),
		}},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(document)
	}))
	t.Cleanup(server.Close)
	return server
}

func baseOIDCClaims() map[string]any {
	now := time.Now()
	return map[string]any{
		"iss":          "https://issuer.test",
		"aud":          "ele-a-be-hub",
		"exp":          now.Add(5 * time.Minute).Unix(),
		"nbf":          now.Add(-10 * time.Second).Unix(),
		"iat":          now.Unix(),
		"repository":   "ele-a-be/hello",
		"ref":          "refs/heads/main",
		"event_name":   "push",
		"actor":        "ele-a-be",
		"workflow_ref": "ele-a-be/hello/.github/workflows/preview.yml@refs/heads/main",
	}
}

func TestOIDCVerifierAcceptsValidGitHubActionsToken(t *testing.T) {
	key := testRSAKey(t)
	server := testJWKSServer(t, "kid-1", &key.PublicKey)
	verifier := newOIDCVerifier("https://issuer.test", "ele-a-be-hub", server.URL)
	token := signTestJWT(t, key, "kid-1", baseOIDCClaims())
	claims, err := verifier.verify(context.Background(), token)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.Repository != "ele-a-be/hello" || claims.Ref != "refs/heads/main" || claims.EventName != "push" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}

func TestOIDCVerifierRejectsInvalidTokens(t *testing.T) {
	key := testRSAKey(t)
	otherKey := testRSAKey(t)
	server := testJWKSServer(t, "kid-1", &key.PublicKey)
	verifier := newOIDCVerifier("https://issuer.test", "ele-a-be-hub", server.URL)

	mutate := func(name string, edit func(map[string]any)) {
		t.Run(name, func(t *testing.T) {
			claims := baseOIDCClaims()
			edit(claims)
			if _, err := verifier.verify(context.Background(), signTestJWT(t, key, "kid-1", claims)); err == nil {
				t.Fatalf("expected verification failure for %s", name)
			}
		})
	}
	mutate("wrong issuer", func(c map[string]any) { c["iss"] = "https://evil.test" })
	mutate("wrong audience", func(c map[string]any) { c["aud"] = "other-audience" })
	mutate("expired", func(c map[string]any) { c["exp"] = time.Now().Add(-10 * time.Minute).Unix() })
	mutate("missing exp", func(c map[string]any) { delete(c, "exp") })
	mutate("future nbf", func(c map[string]any) { c["nbf"] = time.Now().Add(10 * time.Minute).Unix() })

	if _, err := verifier.verify(context.Background(), signTestJWT(t, otherKey, "kid-1", baseOIDCClaims())); err == nil {
		t.Fatalf("expected wrong-key signature rejection")
	}
	if _, err := verifier.verify(context.Background(), signTestJWT(t, key, "unknown-kid", baseOIDCClaims())); err == nil {
		t.Fatalf("expected unknown-kid rejection")
	}
	if _, err := verifier.verify(context.Background(), "not-a-jwt"); err == nil {
		t.Fatalf("expected malformed token rejection")
	}
}

func TestDeployAuthMatchesRepo(t *testing.T) {
	if !deployAuthMatchesRepo(nil, "ele-a-be/hello") {
		t.Fatalf("shared token auth should match any repo")
	}
	claims := &oidcClaims{Repository: "Ele-A-Be/Hello"}
	if !deployAuthMatchesRepo(claims, "ele-a-be/hello") {
		t.Fatalf("OIDC repo matching should be case-insensitive")
	}
	if deployAuthMatchesRepo(claims, "ele-a-be/playground") {
		t.Fatalf("OIDC token for hello must not authorize playground")
	}
	if deployAuthMatchesRepo(&oidcClaims{}, "ele-a-be/hello") {
		t.Fatalf("empty OIDC repository claim must not authorize")
	}
}

func TestVerifyDeployTokenSupportsSharedAndOIDC(t *testing.T) {
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "deploy-token")
	if err := os.WriteFile(tokenFile, []byte("shared-secret\n"), 0o600); err != nil {
		t.Fatalf("write token: %v", err)
	}
	key := testRSAKey(t)
	server := testJWKSServer(t, "kid-1", &key.PublicKey)
	manager := &DeployManager{
		cfg:  config{deployTokenFile: tokenFile},
		oidc: newOIDCVerifier("https://issuer.test", "ele-a-be-hub", server.URL),
	}
	claims, err := manager.verifyDeployToken(context.Background(), "shared-secret")
	if err != nil || claims != nil {
		t.Fatalf("shared token: claims=%+v err=%v", claims, err)
	}
	oidcToken := signTestJWT(t, key, "kid-1", baseOIDCClaims())
	claims, err = manager.verifyDeployToken(context.Background(), oidcToken)
	if err != nil || claims == nil || claims.Repository != "ele-a-be/hello" {
		t.Fatalf("OIDC token: claims=%+v err=%v", claims, err)
	}
	if _, err := manager.verifyDeployToken(context.Background(), "wrong-secret"); err == nil {
		t.Fatalf("expected invalid token error")
	}

	missing := &DeployManager{cfg: config{deployTokenFile: filepath.Join(dir, "missing")}}
	if _, err := missing.verifyDeployToken(context.Background(), "anything"); !errors.Is(err, errDeployTokenNotConfigured) {
		t.Fatalf("missing token file err = %v, want errDeployTokenNotConfigured", err)
	}
}
