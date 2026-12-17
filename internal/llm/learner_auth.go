package llm

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type learnerClaims struct {
	jwt.RegisteredClaims
	Role        string `json:"role"`
	IsAnonymous bool   `json:"is_anonymous"`
	ClientID    string `json:"client_id"`
	MCPScope    string `json:"mcp_scope"`
}

type learnerSigningKey struct {
	algorithm string
	publicKey crypto.PublicKey
}

type learnerJWK struct {
	ID        string `json:"kid"`
	Type      string `json:"kty"`
	Algorithm string `json:"alg"`
	Use       string `json:"use"`
	Curve     string `json:"crv"`
	X         string `json:"x"`
	Y         string `json:"y"`
	Modulus   string `json:"n"`
	Exponent  string `json:"e"`
}

func (key learnerJWK) verificationKey() (learnerSigningKey, error) {
	decode := func(value string) *big.Int {
		decoded, err := base64.RawURLEncoding.DecodeString(value)
		if err != nil || len(decoded) == 0 {
			return nil
		}
		return new(big.Int).SetBytes(decoded)
	}

	switch key.Type {
	case "EC":
		if key.Curve == "P-256" && (key.Algorithm == "" || key.Algorithm == "ES256") {
			curve := elliptic.P256()
			x, y := decode(key.X), decode(key.Y)
			if x != nil && y != nil && curve.IsOnCurve(x, y) {
				return learnerSigningKey{"ES256", &ecdsa.PublicKey{Curve: curve, X: x, Y: y}}, nil
			}
		}
	case "RSA":
		if key.Algorithm == "" || key.Algorithm == "RS256" {
			n, e := decode(key.Modulus), decode(key.Exponent)
			if n != nil && n.BitLen() >= 2048 && e != nil && e.BitLen() <= 31 && e.Int64() >= 3 && e.Bit(0) == 1 {
				return learnerSigningKey{"RS256", &rsa.PublicKey{N: n, E: int(e.Int64())}}, nil
			}
		}
	}
	return learnerSigningKey{}, errors.New("unsupported or invalid public signing key")
}

func newLearnerAuthenticator(issuer, jwks string) func(context.Context, string) (string, error) {
	authenticate, err := NewLearnerAuthenticator(issuer, jwks)
	if err != nil {
		log.Printf("Learner authentication unavailable: %s", err)
		return func(context.Context, string) (string, error) {
			return "", connectionError("AUTH_UNAVAILABLE", "Sign-in verification is unavailable", http.StatusServiceUnavailable)
		}
	}
	return authenticate
}

// NewLearnerAuthenticator verifies existing learner JWTs using a configured public key set.
func NewLearnerAuthenticator(issuer, jwks string) (func(context.Context, string) (string, error), error) {
	return newLearnerTokenVerifier(issuer, jwks, "authenticated", "")
}

// NewMCPOAuthAuthenticator verifies a resource-bound token issued to a registered OAuth client.
func NewMCPOAuthAuthenticator(issuer, jwks, resource, clientID string) (func(context.Context, string) (string, error), error) {
	if strings.TrimSpace(clientID) == "" {
		return nil, errors.New("set MCP_OAUTH_CLIENT_ID to the registered OAuth client ID")
	}
	if resource == "" || resource == "authenticated" {
		return nil, errors.New("set a distinct MCP OAuth audience")
	}
	return newLearnerTokenVerifier(issuer, jwks, resource, clientID)
}

func newLearnerTokenVerifier(issuer, jwks, audience, clientID string) (func(context.Context, string) (string, error), error) {
	keys, err := loadLearnerSigningKeys(issuer, jwks)
	if err != nil {
		return nil, err
	}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{"ES256", "RS256"}),
		jwt.WithIssuer(issuer),
		jwt.WithAudience(audience),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithStrictDecoding(),
	)
	return func(_ context.Context, bearer string) (string, error) {
		claims := &learnerClaims{}
		token, err := parser.ParseWithClaims(bearer, claims, func(token *jwt.Token) (any, error) {
			keyID, _ := token.Header["kid"].(string)
			key, ok := keys[keyID]
			if !ok || token.Method.Alg() != key.algorithm {
				return nil, errors.New("unrecognized signing key")
			}
			return key.publicKey, nil
		})
		id, subjectErr := uuid.Parse(claims.Subject)
		if err != nil || !token.Valid || subjectErr != nil || id == uuid.Nil || claims.Role != "authenticated" || claims.IsAnonymous {
			return "", connectionError("SIGN_IN_REQUIRED", "Sign in again", http.StatusUnauthorized)
		}
		if claims.ClientID != clientID || (clientID != "" && (claims.MCPScope != "mcp:connect" || len(claims.Audience) != 1)) {
			return "", connectionError("SIGN_IN_REQUIRED", "Sign in again", http.StatusUnauthorized)
		}
		return id.String(), nil
	}, nil
}

func loadLearnerSigningKeys(issuer, jwks string) (map[string]learnerSigningKey, error) {
	issuerURL, err := url.Parse(issuer)
	if err != nil || issuerURL.Scheme != "https" || issuerURL.Hostname() == "" || issuerURL.User != nil || issuerURL.RawQuery != "" || issuerURL.Fragment != "" {
		return nil, errors.New("set LEARNER_JWT_ISSUER to the HTTPS token issuer")
	}
	var set struct {
		Keys []learnerJWK `json:"keys"`
	}
	if json.Unmarshal([]byte(jwks), &set) != nil || len(set.Keys) == 0 {
		return nil, errors.New("set LEARNER_JWT_JWKS to a non-empty public signing key set")
	}
	keys := make(map[string]learnerSigningKey, len(set.Keys))
	for _, jwk := range set.Keys {
		if jwk.Use != "" && jwk.Use != "sig" {
			continue
		}
		if jwk.ID == "" {
			return nil, errors.New("signing keys must include a key ID")
		}
		if _, duplicate := keys[jwk.ID]; duplicate {
			return nil, errors.New("signing keys must have unique IDs")
		}
		key, err := jwk.verificationKey()
		if err != nil {
			return nil, err
		}
		keys[jwk.ID] = key
	}
	if len(keys) == 0 {
		return nil, errors.New("no public signing keys configured")
	}
	return keys, nil
}
