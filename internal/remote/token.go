package remote

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/auth"
)

const (
	maxTokenBytes    = 16 << 10
	maxTokenLifetime = 24 * time.Hour
)

type accessClaims struct {
	jwt.RegisteredClaims
	ClientID string `json:"client_id"`
	Scope    string `json:"scope"`
}

type tokenVerifier struct {
	config        Config
	keyForContext func(context.Context) jwt.Keyfunc
}

func newTokenVerifier(ctx context.Context, config Config) (*tokenVerifier, error) {
	return newTokenVerifierWithClient(ctx, config, http.DefaultClient)
}

func newTokenVerifierWithClient(ctx context.Context, config Config, client *http.Client) (*tokenVerifier, error) {
	cache, err := newJWKSCache(ctx, config.JWKSURL, client, time.Now)
	if err != nil {
		return nil, errors.New("could not initialize trusted JWKS")
	}
	return &tokenVerifier{config: config, keyForContext: cache.keyFunc}, nil
}

// verify verifies RFC 9068 JWT access tokens. ID tokens, other signing
// algorithms, missing required claims and tokens for other resources fail closed.
func (v *tokenVerifier) verify(ctx context.Context, raw string, _ *http.Request) (*auth.TokenInfo, error) {
	if len(raw) == 0 || len(raw) > maxTokenBytes {
		return nil, auth.ErrInvalidToken
	}
	var claims accessClaims
	lookup := v.keyForContext(ctx)
	token, err := jwt.ParseWithClaims(raw, &claims, func(t *jwt.Token) (any, error) {
		typ, _ := t.Header["typ"].(string)
		kid, _ := t.Header["kid"].(string)
		if (!strings.EqualFold(typ, "at+jwt") && !strings.EqualFold(typ, "application/at+jwt")) ||
			!validIdentifier(kid) || len(kid) > 256 {
			return nil, auth.ErrInvalidToken
		}
		for _, header := range []string{"jku", "jwk", "x5u", "crit"} {
			if _, exists := t.Header[header]; exists {
				return nil, auth.ErrInvalidToken
			}
		}
		key, err := lookup(t)
		if err != nil {
			return nil, auth.ErrInvalidToken
		}
		rsaKey, ok := key.(*rsa.PublicKey)
		if !ok || rsaKey.N == nil || rsaKey.N.BitLen() < 2048 {
			return nil, auth.ErrInvalidToken
		}
		return rsaKey, nil
	}, jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(v.config.Issuer),
		jwt.WithAudience(v.config.PublicURL),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)
	if err != nil || !token.Valid {
		return nil, auth.ErrInvalidToken
	}
	if claims.Subject != v.config.Subject || !validIdentifier(claims.ClientID) ||
		(v.config.ClientID != "" && claims.ClientID != v.config.ClientID) ||
		!validIdentifier(claims.ID) || claims.IssuedAt == nil || claims.ExpiresAt == nil ||
		!claims.ExpiresAt.Time.After(claims.IssuedAt.Time) ||
		claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time) > maxTokenLifetime {
		return nil, auth.ErrInvalidToken
	}
	// A principal binds both the user and application. Token refresh preserves
	// pending confirmations for that principal; another OAuth client cannot use them.
	identity := sha256.Sum256([]byte(claims.Issuer + "\x00" + claims.Subject + "\x00" + claims.ClientID))
	return &auth.TokenInfo{
		UserID:     hex.EncodeToString(identity[:]),
		Scopes:     strings.Fields(claims.Scope),
		Expiration: claims.ExpiresAt.Time,
	}, nil
}
