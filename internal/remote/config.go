// Package remote provides an authenticated Streamable HTTP resource server.
package remote

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shoshins/asc-cli-mcp/internal/asc"
)

const (
	resourcePath     = "/mcp"
	metadataPath     = "/.well-known/oauth-protected-resource/mcp"
	rootMetadataPath = "/.well-known/oauth-protected-resource"
)

// Config contains only operator-controlled OAuth resource settings.
// Apple API credentials are configured independently.
type Config struct {
	PublicURL        string
	Issuer           string
	JWKSURL          string
	Subject          string
	ClientID         string
	ListenAddr       string
	ExecutionTimeout time.Duration
}

func httpsURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || u.Opaque != "" ||
		strings.ContainsAny(value, "\r\n\t ") {
		return nil, errors.New("expected an absolute HTTPS URL without credentials, query or fragment")
	}
	return u, nil
}

func (c *Config) validate() (*url.URL, error) {
	public, err := httpsURL(c.PublicURL)
	if err != nil || public.Path != resourcePath || public.String() != c.PublicURL {
		return nil, errors.New("MCP_PUBLIC_URL must be an absolute HTTPS URL ending in /mcp")
	}
	if _, err := httpsURL(c.Issuer); err != nil {
		return nil, errors.New("MCP_AUTH_ISSUER must be an absolute HTTPS issuer URL")
	}
	if _, err := httpsURL(c.JWKSURL); err != nil {
		return nil, errors.New("MCP_AUTH_JWKS_URL must be an absolute HTTPS JWKS URL")
	}
	if !validIdentifier(c.Subject) || (c.ClientID != "" && !validIdentifier(c.ClientID)) {
		return nil, errors.New("MCP_AUTH_SUBJECT and optional MCP_AUTH_CLIENT_ID must be valid identifiers")
	}
	if c.ExecutionTimeout == 0 {
		c.ExecutionTimeout = asc.DefaultExecutionTimeout
	}
	if c.ExecutionTimeout < 0 || c.ExecutionTimeout > asc.MaxExecutionTimeout {
		return nil, errors.New("invalid MCP execution timeout")
	}
	if c.ListenAddr == "" {
		c.ListenAddr = "127.0.0.1:8080"
	}
	host, port, err := net.SplitHostPort(c.ListenAddr)
	n, portErr := strconv.Atoi(port)
	if err != nil || host == "" || portErr != nil || n < 1 || n > 65535 {
		return nil, errors.New("MCP_LISTEN_ADDR must contain an explicit host and port")
	}
	return public, nil
}

func validIdentifier(s string) bool {
	return s != "" && len(s) <= 1024 && !strings.ContainsAny(s, "\x00\r\n\t ")
}

func origin(u *url.URL) string {
	return u.Scheme + "://" + u.Host
}
