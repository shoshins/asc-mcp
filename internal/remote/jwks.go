package remote

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/MicahParks/jwkset"
	"github.com/golang-jwt/jwt/v5"
)

const (
	jwksRefreshInterval = 5 * time.Minute
	jwksMaxAge          = 15 * time.Minute
	jwksRetryInterval   = 30 * time.Second
	jwksHTTPTimeout     = 5 * time.Second
	maxJWKSBytes        = 1 << 20
	maxJWKSKeys         = 128
)

// jwksCache owns a bounded snapshot of trusted RSA signing keys. Refreshes
// replace the entire snapshot, including when the provider removes all keys.
type jwksCache struct {
	mu          sync.Mutex
	url         string
	client      *http.Client
	now         func() time.Time
	keys        map[string]*rsa.PublicKey
	fetchedAt   time.Time
	nextAttempt time.Time
	unhealthy   bool
}

func newJWKSCache(ctx context.Context, endpoint string, client *http.Client, now func() time.Time) (*jwksCache, error) {
	// Preserve a caller's TLS trust configuration but never follow redirects.
	httpClient := &http.Client{
		Transport: client.Transport,
		Timeout:   jwksHTTPTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	c := &jwksCache{url: endpoint, client: httpClient, now: now}
	if err := c.refresh(ctx); err != nil || len(c.keys) == 0 {
		return nil, errors.New("no trusted signing keys available")
	}
	return c, nil
}

func (c *jwksCache) keyFunc(ctx context.Context) jwt.Keyfunc {
	return func(token *jwt.Token) (any, error) {
		kid, _ := token.Header["kid"].(string)
		if !validIdentifier(kid) || len(kid) > 256 || token.Method.Alg() != "RS256" {
			return nil, errors.New("invalid signing key reference")
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		now := c.now()
		_, known := c.keys[kid]
		if (!known || !now.Before(c.fetchedAt.Add(jwksRefreshInterval))) &&
			!now.Before(c.nextAttempt) {
			// A failed refresh may retain a recent snapshot, but never extends
			// its maximum lifetime. The next request retries after backoff.
			_ = c.refresh(ctx)
		}
		if !c.now().Before(c.fetchedAt.Add(jwksMaxAge)) {
			return nil, errors.New("trusted signing keys are stale")
		}
		key, found := c.keys[kid]
		if !found {
			return nil, errors.New("unknown signing key")
		}
		return key, nil
	}
}

// refresh is serialized by the caller; startup invokes it before publication.
func (c *jwksCache) refresh(ctx context.Context) error {
	keys, err := c.fetch(ctx)
	c.nextAttempt = c.now().Add(jwksRetryInterval)
	if err != nil {
		c.unhealthy = true
		// Do not log URLs, provider bodies, JWT contents or key identifiers.
		slog.Warn("Trusted JWKS refresh failed; cached keys have a bounded lifetime")
		return err
	}
	if c.unhealthy {
		slog.Info("Trusted JWKS refresh recovered")
		c.unhealthy = false
	}
	c.keys = keys
	c.fetchedAt = c.now()
	return nil
}

func (c *jwksCache) fetch(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	ctx, cancel := context.WithTimeout(ctx, jwksHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return nil, errors.New("cannot create trusted JWKS request")
	}
	req.Header.Set("Accept", "application/json, application/jwk-set+json")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, errors.New("trusted JWKS request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("trusted JWKS returned an unexpected status")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxJWKSBytes+1))
	if err != nil || len(data) > maxJWKSBytes {
		return nil, errors.New("invalid trusted JWKS response size")
	}
	return parseSigningKeys(data)
}

func parseSigningKeys(data []byte) (map[string]*rsa.PublicKey, error) {
	var set jwkset.JWKSMarshal
	if err := json.Unmarshal(data, &set); err != nil || set.Keys == nil || len(set.Keys) > maxJWKSKeys {
		return nil, errors.New("invalid trusted JWKS document")
	}
	keys := make(map[string]*rsa.PublicKey)
	for _, entry := range set.Keys {
		// Only public RSA verification keys can be used. Never resolve x5u
		// references or parse encryption-only keys.
		if entry.KTY != jwkset.KtyRSA || (entry.USE != "" && entry.USE != jwkset.UseSig) ||
			(entry.ALG != "" && entry.ALG != jwkset.AlgRS256) ||
			(entry.KEYOPS != nil && !slices.Contains(entry.KEYOPS, jwkset.KeyOpsVerify)) ||
			entry.X5U != "" || entry.D != "" || entry.P != "" || entry.Q != "" ||
			entry.DP != "" || entry.DQ != "" || entry.QI != "" || len(entry.OTH) != 0 || entry.K != "" {
			continue
		}
		if !validIdentifier(entry.KID) || len(entry.KID) > 256 {
			continue
		}
		if _, exists := keys[entry.KID]; exists {
			return nil, errors.New("duplicate trusted signing key identifier")
		}
		key, err := jwkset.NewJWKFromMarshal(entry, jwkset.JWKMarshalOptions{}, jwkset.JWKValidateOptions{})
		if err != nil {
			return nil, errors.New("invalid trusted RSA signing key")
		}
		public, ok := key.Key().(*rsa.PublicKey)
		if !ok || public.N == nil || public.N.BitLen() < 2048 || public.N.BitLen() > 8192 {
			continue
		}
		keys[entry.KID] = public
	}
	return keys, nil
}
