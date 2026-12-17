package llm

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testLearnerIssuer = "https://learning.example/auth/v1"
	testLearnerID     = "123e4567-e89b-42d3-a456-426614174000"
)

func TestLearnerAuthenticatorChecksSignatureAndClaims(t *testing.T) {
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	next, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	otherEC, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	jwks, err := json.Marshal(map[string][]learnerJWK{"keys": {
		{ID: "current", Type: "EC", Algorithm: "ES256", Curve: "P-256", X: encode(ec.X.FillBytes(make([]byte, 32))), Y: encode(ec.Y.FillBytes(make([]byte, 32)))},
		{ID: "next", Type: "RSA", Algorithm: "RS256", Modulus: encode(next.N.Bytes()), Exponent: "AQAB"},
	}})
	if err != nil {
		t.Fatal(err)
	}

	verify := newLearnerAuthenticator(testLearnerIssuer, string(jwks))
	for _, tc := range []struct {
		name         string
		changeClaims func(*learnerClaims)
		method       jwt.SigningMethod
		keyID        string
		key          crypto.PrivateKey
		valid        bool
	}{
		{name: "current key", valid: true},
		{name: "next key during rotation", method: jwt.SigningMethodRS256, keyID: "next", key: next, valid: true},
		{name: "unknown key", keyID: "unknown"},
		{name: "forged signature", method: jwt.SigningMethodES256, key: otherEC},
		{name: "algorithm mismatch", method: jwt.SigningMethodRS256, keyID: "current", key: next},
		{name: "legacy symmetric token", method: jwt.SigningMethodHS256, key: []byte("legacy-test-key")},
		{name: "other project", changeClaims: func(c *learnerClaims) { c.Issuer = "https://other.example/auth/v1" }},
		{name: "OAuth token cannot serve as a first-party session", changeClaims: func(c *learnerClaims) { c.ClientID = "registered-oauth-client" }},
		{name: "wrong audience", changeClaims: func(c *learnerClaims) { c.Audience = jwt.ClaimStrings{"anon"} }},
		{name: "expired", changeClaims: func(c *learnerClaims) { c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute)) }},
		{name: "missing expiration", changeClaims: func(c *learnerClaims) { c.ExpiresAt = nil }},
		{name: "anonymous user", changeClaims: func(c *learnerClaims) { c.IsAnonymous = true }},
		{name: "service role", changeClaims: func(c *learnerClaims) { c.Role = "service_role" }},
		{name: "invalid learner ID", changeClaims: func(c *learnerClaims) { c.Subject = "other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := learnerClaims{RegisteredClaims: jwt.RegisteredClaims{
				Issuer: testLearnerIssuer, Subject: testLearnerID, Audience: jwt.ClaimStrings{"authenticated"},
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
			}, Role: "authenticated"}
			if tc.changeClaims != nil {
				tc.changeClaims(&claims)
			}
			method, key, keyID := tc.method, tc.key, tc.keyID
			if method == nil {
				method, key = jwt.SigningMethodES256, ec
			}
			if keyID == "" {
				keyID = "current"
			}
			token := jwt.NewWithClaims(method, claims)
			token.Header["kid"] = keyID
			raw, err := token.SignedString(key)
			if err != nil {
				t.Fatal(err)
			}
			id, err := verify(context.Background(), raw)
			if tc.valid {
				if err != nil || id != testLearnerID {
					t.Fatalf("expected verified learner, got %q, %v", id, err)
				}
				return
			}
			var failure *providerFailure
			if id != "" || !errors.As(err, &failure) || failure.status != http.StatusUnauthorized {
				t.Fatalf("expected sign-in failure, got %q, %v", id, err)
			}
		})
	}
}

func TestLearnerAuthenticatorFailsClosedWithoutPublicKeys(t *testing.T) {
	verify := newLearnerAuthenticator(testLearnerIssuer, `{"keys":[]}`)
	id, err := verify(context.Background(), "token")
	var failure *providerFailure
	if id != "" || !errors.As(err, &failure) || failure.status != http.StatusServiceUnavailable {
		t.Fatalf("expected auth unavailable, got %q, %v", id, err)
	}
}

func TestMCPOAuthAuthenticatorRequiresResourceClientAndPermission(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	jwks, err := json.Marshal(map[string][]learnerJWK{"keys": {
		{ID: "oauth", Type: "EC", Algorithm: "ES256", Curve: "P-256",
			X: encode(key.X.FillBytes(make([]byte, 32))), Y: encode(key.Y.FillBytes(make([]byte, 32)))},
	}})
	if err != nil {
		t.Fatal(err)
	}
	const resource = "https://learning.example/mcp/oauth"
	verify, err := NewMCPOAuthAuthenticator(testLearnerIssuer, string(jwks), resource, "registered-client")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name               string
		audience           jwt.ClaimStrings
		client, permission string
		valid              bool
	}{
		{"matching OAuth token", jwt.ClaimStrings{resource}, "registered-client", "mcp:connect", true},
		{"ordinary audience", jwt.ClaimStrings{"authenticated"}, "registered-client", "mcp:connect", false},
		{"multiple resources", jwt.ClaimStrings{resource, "authenticated"}, "registered-client", "mcp:connect", false},
		{"other OAuth client", jwt.ClaimStrings{resource}, "other-client", "mcp:connect", false},
		{"missing signed permission", jwt.ClaimStrings{resource}, "registered-client", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := learnerClaims{RegisteredClaims: jwt.RegisteredClaims{
				Issuer: testLearnerIssuer, Subject: testLearnerID, Audience: tc.audience,
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
			}, Role: "authenticated", ClientID: tc.client, MCPScope: tc.permission}
			token := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
			token.Header["kid"] = "oauth"
			raw, err := token.SignedString(key)
			if err != nil {
				t.Fatal(err)
			}
			id, err := verify(context.Background(), raw)
			if tc.valid && (err != nil || id != testLearnerID) {
				t.Fatalf("expected verified learner, got %q, %v", id, err)
			}
			if !tc.valid && (err == nil || id != "") {
				t.Fatalf("unexpectedly accepted bearer: %q", id)
			}
		})
	}
}
