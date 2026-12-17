package remote

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func fixtureRSA(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func jwkFixture(t *testing.T, kid string, key *rsa.PrivateKey) map[string]any {
	t.Helper()
	return map[string]any{
		"kty": "RSA", "alg": "RS256", "kid": kid,
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB",
	}
}

func jwksFixture(t *testing.T, keys ...map[string]any) []byte {
	t.Helper()
	if keys == nil {
		keys = []map[string]any{}
	}
	data, err := json.Marshal(map[string]any{"keys": keys})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestJWKSKeyOperations(t *testing.T) {
	key := fixtureRSA(t)
	valid := jwkFixture(t, "valid", key)
	valid["key_ops"] = []string{"verify"}
	encrypt := jwkFixture(t, "encrypt", key)
	encrypt["key_ops"] = []string{"encrypt"}
	empty := jwkFixture(t, "empty", key)
	empty["key_ops"] = []string{}
	referenced := jwkFixture(t, "referenced", key)
	referenced["x5u"] = "https://untrusted.example.test/cert"
	unspecified := jwkFixture(t, "unspecified", key)
	keys, err := parseSigningKeys(jwksFixture(t, valid, encrypt, empty, referenced, unspecified))
	if err != nil || len(keys) != 2 || keys["valid"] == nil || keys["unspecified"] == nil {
		t.Fatalf("incorrect eligible keys: %v, %v", keys, err)
	}
	if _, err := parseSigningKeys(jwksFixture(t, valid, valid)); err == nil {
		t.Fatal("duplicate signing key accepted")
	}
	if _, err := parseSigningKeys([]byte("{}")); err == nil {
		t.Fatal("missing keys field accepted")
	}
}

func TestJWKSRotationAndOutage(t *testing.T) {
	oldKey := fixtureRSA(t)
	newKey := fixtureRSA(t)
	oldSet := jwksFixture(t, jwkFixture(t, "old", oldKey))
	newSet := jwksFixture(t, jwkFixture(t, "new", newKey))
	var mu sync.Mutex
	body := oldSet
	status := http.StatusOK
	requests := 0
	endpoint := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		requests++
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	defer endpoint.Close()
	now := time.Now()
	ctx := context.Background()
	cache, err := newJWKSCache(ctx, endpoint.URL, endpoint.Client(), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(kid string) (any, error) {
		token := jwt.New(jwt.SigningMethodRS256)
		token.Header["kid"] = kid
		return cache.keyFunc(ctx)(token)
	}
	if k, err := lookup("old"); err != nil || !oldKey.PublicKey.Equal(k) {
		t.Fatalf("initial signing key rejected: %v", err)
	}
	mu.Lock()
	body = newSet
	mu.Unlock()
	now = now.Add(jwksRetryInterval)
	if k, err := lookup("new"); err != nil || !newKey.PublicKey.Equal(k) {
		t.Fatalf("rotated key rejected: %v", err)
	}
	if _, err := lookup("old"); err == nil {
		t.Fatal("revoked signing key accepted after successful refresh")
	}
	mu.Lock()
	before := requests
	mu.Unlock()
	for i := 0; i < 10; i++ {
		if _, err := lookup("unknown"); err == nil {
			t.Fatal("unknown signing key accepted")
		}
	}
	mu.Lock()
	if requests != before {
		t.Error("unknown key bypassed refresh backoff")
	}
	status = http.StatusServiceUnavailable
	mu.Unlock()
	now = now.Add(jwksRefreshInterval)
	if _, err := lookup("new"); err != nil || !cache.unhealthy {
		t.Fatalf("recent snapshot unavailable during bounded outage: %v", err)
	}
	now = now.Add(jwksMaxAge - jwksRefreshInterval)
	if _, err := lookup("new"); err == nil {
		t.Fatal("stale signing key accepted after maximum age")
	}
	mu.Lock()
	status = http.StatusOK
	body = oldSet
	mu.Unlock()
	now = now.Add(jwksRetryInterval)
	if _, err := lookup("old"); err != nil || cache.unhealthy {
		t.Fatalf("refresh did not recover: %v", err)
	}
	mu.Lock()
	body = jwksFixture(t)
	mu.Unlock()
	now = now.Add(jwksRefreshInterval)
	if _, err := lookup("old"); err == nil {
		t.Fatal("empty replacement key set retained a revoked key")
	}
}

func TestJWKSInvalidResponse(t *testing.T) {
	for _, item := range []struct {
		name string
		body string
		code int
	}{
		{"redirect", "", http.StatusFound},
		{"too large", strings.Repeat(" ", maxJWKSBytes+1), http.StatusOK},
		{"provider failure", "", http.StatusServiceUnavailable},
	} {
		t.Run(item.name, func(t *testing.T) {
			endpoint := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", "https://untrusted.example.test/jwks")
				w.WriteHeader(item.code)
				_, _ = w.Write([]byte(item.body))
			}))
			defer endpoint.Close()
			if _, err := newJWKSCache(context.Background(), endpoint.URL, endpoint.Client(), time.Now); err == nil {
				t.Fatal("invalid JWKS response accepted")
			}
		})
	}
}
