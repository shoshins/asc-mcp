package remote

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/auth"
)

func testConfig() Config {
	return Config{
		PublicURL: "https://mcp.example.test/mcp",
		Issuer:    "https://auth.example.test/",
		JWKSURL:   "https://auth.example.test/jwks",
		Subject:   "operator",
	}
}

func makeClaims(c Config, clientID, scope string) accessClaims {
	now := time.Now().Truncate(time.Second)
	return accessClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    c.Issuer,
			Audience:  jwt.ClaimStrings{c.PublicURL},
			Subject:   c.Subject,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
			ID:        time.Now().Format(time.RFC3339Nano),
		},
		ClientID: clientID,
		Scope:    scope,
	}
}

func signToken(t *testing.T, key *rsa.PrivateKey, claims accessClaims, typ string) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["typ"] = typ
	token.Header["kid"] = "fixture"
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func testVerifier(t *testing.T, c Config) (*tokenVerifier, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	v := &tokenVerifier{
		config: c,
		keyForContext: func(context.Context) jwt.Keyfunc {
			return func(*jwt.Token) (any, error) { return &key.PublicKey, nil }
		},
	}
	return v, key
}

func TestTokenVerification(t *testing.T) {
	config := testConfig()
	v, key := testVerifier(t, config)
	good := makeClaims(config, "client-a", "asc:read asc:write")
	info, err := v.verify(context.Background(), signToken(t, key, good, "at+jwt"), nil)
	if err != nil || info.UserID == "" || len(info.Scopes) != 2 {
		t.Fatalf("valid token rejected: %v", err)
	}
	newClient := good
	newClient.ClientID = "client-b"
	other, err := v.verify(context.Background(), signToken(t, key, newClient, "at+jwt"), nil)
	if err != nil || other.UserID == info.UserID {
		t.Fatal("OAuth clients must have distinct principals")
	}
	for _, item := range []struct {
		name   string
		mutate func(*accessClaims)
	}{
		{"issuer", func(c *accessClaims) { c.Issuer = "https://wrong.example.test/" }},
		{"audience", func(c *accessClaims) { c.Audience = jwt.ClaimStrings{"https://other.example.test/mcp"} }},
		{"missing audience", func(c *accessClaims) { c.Audience = nil }},
		{"subject", func(c *accessClaims) { c.Subject = "another-user" }},
		{"expiry", func(c *accessClaims) { c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute)) }},
		{"missing expiry", func(c *accessClaims) { c.ExpiresAt = nil }},
		{"missing issued at", func(c *accessClaims) { c.IssuedAt = nil }},
		{"future issued at", func(c *accessClaims) { c.IssuedAt = jwt.NewNumericDate(time.Now().Add(time.Minute)) }},
		{"not before", func(c *accessClaims) { c.NotBefore = jwt.NewNumericDate(time.Now().Add(time.Minute)) }},
		{"long lifetime", func(c *accessClaims) { c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(25 * time.Hour)) }},
		{"missing client", func(c *accessClaims) { c.ClientID = "" }},
		{"missing jti", func(c *accessClaims) { c.ID = "" }},
	} {
		t.Run(item.name, func(t *testing.T) {
			claims := good
			item.mutate(&claims)
			if _, err := v.verify(context.Background(), signToken(t, key, claims, "at+jwt"), nil); !errors.Is(err, auth.ErrInvalidToken) {
				t.Fatalf("invalid token accepted: %v", err)
			}
		})
	}
	if _, err := v.verify(context.Background(), signToken(t, key, good, "JWT"), nil); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatal("ID token accepted")
	}
	hmac := jwt.NewWithClaims(jwt.SigningMethodHS256, good)
	hmac.Header["typ"] = "at+jwt"
	hmac.Header["kid"] = "fixture"
	signed, err := hmac.SignedString([]byte("fixture-only-secret"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.verify(context.Background(), signed, nil); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatal("HMAC algorithm accepted")
	}
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.verify(context.Background(), signToken(t, otherKey, good, "at+jwt"), nil); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatal("wrong signing key accepted")
	}
	v.config.ClientID = "client-a"
	if _, err := v.verify(context.Background(), signToken(t, key, newClient, "at+jwt"), nil); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatal("disallowed OAuth client accepted")
	}
}

func TestTrustedJWKS(t *testing.T) {
	config := testConfig()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "fixture",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB",
		}}})
	}))
	defer jwks.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	config.JWKSURL = jwks.URL
	v, err := newTokenVerifierWithClient(ctx, config, jwks.Client())
	if err != nil {
		t.Fatal(err)
	}
	raw := signToken(t, key, makeClaims(config, "client-a", "asc:read"), "at+jwt")
	if _, err := v.verify(ctx, raw, nil); err != nil {
		t.Fatalf("trusted JWKS signature rejected: %v", err)
	}
}
