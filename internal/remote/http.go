package remote

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"github.com/shoshins/asc-cli-mcp/internal/server"
)

// New initializes a fail-closed resource server. It does not register OAuth
// clients or issue tokens, and does not start listening on a network socket.
func New(ctx context.Context, config Config, backend server.Backend) (*http.Server, error) {
	public, err := config.validate()
	if err != nil {
		return nil, err
	}
	verifier, err := newTokenVerifier(ctx, config)
	if err != nil {
		return nil, err
	}
	handler, err := newHandler(ctx, config, public, backend, verifier.verify)
	if err != nil {
		return nil, err
	}
	return &http.Server{
		Addr:              config.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      config.ExecutionTimeout + 15*time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}, nil
}

func newHandler(ctx context.Context, config Config, public *url.URL, backend server.Backend, verifier auth.TokenVerifier) (http.Handler, error) {
	if verifier == nil {
		return nil, errors.New("token verifier is required")
	}
	metadataURL := origin(public) + metadataPath
	s, err := server.NewRemote(ctx, backend, metadataURL)
	if err != nil {
		return nil, err
	}
	// Each POST gets an independent MCP session and newly verified bearer token.
	// There is no session ID to hijack and no persistent SSE subscription.
	transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		MaxRequestBodyBytes:          1 << 20,
		PropagateRequestCancellation: true,
		// The exact configured public Host check below replaces the SDK's
		// loopback-only check behind a private, trusted HTTPS reverse proxy.
		DisableLocalhostProtection: true,
	})
	protected := auth.RequireBearerToken(verifier, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: metadataURL,
		Scopes:              []string{server.ReadScope},
	})(transport)

	metadata := auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               config.PublicURL,
		AuthorizationServers:   []string{config.Issuer},
		ScopesSupported:        []string{server.ReadScope, server.WriteScope},
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "App Store Connect",
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !strings.EqualFold(r.Host, public.Host) {
			http.Error(w, "invalid host", http.StatusForbidden)
			return
		}
		// Exact path routing; avoid automatic redirects or path normalization.
		switch r.URL.EscapedPath() {
		case metadataPath, rootMetadataPath:
			metadata.ServeHTTP(w, r)
		case resourcePath:
			origins := r.Header.Values("Origin")
			if len(origins) > 1 || (len(origins) == 1 && origins[0] != origin(public)) {
				http.Error(w, "invalid origin", http.StatusForbidden)
				return
			}
			if r.URL.RawQuery != "" {
				http.Error(w, "query parameters are not accepted", http.StatusBadRequest)
				return
			}
			if len(r.Header.Values("Authorization")) > 1 {
				http.Error(w, "ambiguous authorization", http.StatusBadRequest)
				return
			}
			protected.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	}), nil
}
