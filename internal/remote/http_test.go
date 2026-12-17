package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shoshins/asc-cli-mcp/internal/asc"
	"github.com/shoshins/asc-cli-mcp/internal/server"
)

type fixtureBackend struct {
	calls chan asc.Request
}

func (f *fixtureBackend) ListOperations(context.Context) ([]asc.Operation, error) {
	return []asc.Operation{{Method: "GET", Path: "/v1/apps"}, {Method: "PATCH", Path: "/v1/apps/{id}"}}, nil
}

func (f *fixtureBackend) DescribeOperation(_ context.Context, op asc.Operation) (json.RawMessage, error) {
	return json.Marshal([]asc.Operation{op})
}

func (f *fixtureBackend) Execute(_ context.Context, req asc.Request, confirmed bool) (json.RawMessage, error) {
	if req.Operation.Method != "GET" && !confirmed {
		return nil, asc.ErrUnconfirmed
	}
	f.calls <- req
	return json.RawMessage(`{"data":[]}`), nil
}

type authTransport struct {
	base  http.RoundTripper
	host  string
	token string
}

func (a authTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Host = a.host
	req.Header.Set("Authorization", "Bearer "+a.token)
	return a.base.RoundTrip(req)
}

func TestHTTPResourceAuthentication(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	config := testConfig()
	public, err := config.validate()
	if err != nil {
		t.Fatal(err)
	}
	v, key := testVerifier(t, config)
	backend := &fixtureBackend{calls: make(chan asc.Request, 10)}
	h, err := newHandler(ctx, config, public, backend, v.verify)
	if err != nil {
		t.Fatal(err)
	}
	token := signToken(t, key, makeClaims(config, "client-a", server.ReadScope+" "+server.WriteScope), "at+jwt")
	noScope := signToken(t, key, makeClaims(config, "client-a", ""), "at+jwt")
	for _, item := range []struct {
		name, host, path, bearer, origin string
		want                             int
	}{
		{"metadata", public.Host, metadataPath, "", "", http.StatusOK},
		{"root metadata", public.Host, rootMetadataPath, "", "", http.StatusOK},
		{"anonymous", public.Host, resourcePath, "", "", http.StatusUnauthorized},
		{"bad token", public.Host, resourcePath, "wrong-token", "", http.StatusUnauthorized},
		{"missing read scope", public.Host, resourcePath, noScope, "", http.StatusForbidden},
		{"host spoofing", "evil.example.test", resourcePath, token, "", http.StatusForbidden},
		{"origin spoofing", public.Host, resourcePath, token, "https://evil.example.test", http.StatusForbidden},
		{"token query", public.Host, resourcePath + "?access_token=fixture", "", "", http.StatusBadRequest},
		{"unknown path", public.Host, "/unknown", "", "", http.StatusNotFound},
	} {
		t.Run(item.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "https://"+item.host+item.path, nil)
			if item.bearer != "" {
				req.Header.Set("Authorization", "Bearer "+item.bearer)
			}
			if item.origin != "" {
				req.Header.Set("Origin", item.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != item.want {
				t.Fatalf("got %d, want %d: %s", rec.Code, item.want, rec.Body.String())
			}
			if rec.Code == http.StatusUnauthorized && !strings.Contains(rec.Header().Get("WWW-Authenticate"), origin(public)+metadataPath) {
				t.Fatal("missing discovery challenge")
			}
			if rec.Code == http.StatusOK {
				var metadata struct {
					Resource             string   `json:"resource"`
					AuthorizationServers []string `json:"authorization_servers"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &metadata); err != nil || metadata.Resource != config.PublicURL ||
					len(metadata.AuthorizationServers) != 1 || metadata.AuthorizationServers[0] != config.Issuer {
					t.Fatal("invalid protected resource metadata")
				}
			}
		})
	}
	if len(backend.calls) != 0 {
		t.Fatal("authentication tests invoked Apple backend")
	}
}

func TestHTTPMCPScopesAndConfirmationIsolation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	config := testConfig()
	public, err := config.validate()
	if err != nil {
		t.Fatal(err)
	}
	v, key := testVerifier(t, config)
	backend := &fixtureBackend{calls: make(chan asc.Request, 10)}
	h, err := newHandler(ctx, config, public, backend, v.verify)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h)
	defer ts.Close()
	connect := func(clientID, scopes string) *mcp.ClientSession {
		t.Helper()
		token := signToken(t, key, makeClaims(config, clientID, scopes), "at+jwt")
		client := mcp.NewClient(&mcp.Implementation{Name: "integration", Version: "1.0.0"}, nil)
		s, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint:             ts.URL + resourcePath,
			HTTPClient:           &http.Client{Transport: authTransport{base: ts.Client().Transport, host: public.Host, token: token}},
			DisableStandaloneSSE: true,
			MaxRetries:           -1,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	readOnly := connect("client-a", server.ReadScope)
	writer := connect("client-a", server.ReadScope+" "+server.WriteScope)
	other := connect("client-b", server.ReadScope+" "+server.WriteScope)
	list, err := readOnly.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 5 {
		t.Fatalf("tool discovery failed: %v", err)
	}
	for _, tool := range list.Tools {
		if _, ok := tool.Meta["securitySchemes"]; !ok {
			t.Fatalf("missing OAuth metadata for %s", tool.Name)
		}
	}
	call := func(client *mcp.ClientSession, name string, args map[string]any, wantError bool) *mcp.CallToolResult {
		t.Helper()
		got, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || got.IsError != wantError {
			t.Fatalf("%s: %v, %+v", name, err, got)
		}
		return got
	}
	call(readOnly, "read_operation", map[string]any{"operation_id": "GET /v1/apps"}, false)
	<-backend.calls
	body := `{"data":{"type":"apps","id":"123"}}`
	args := map[string]any{"operation_id": "PATCH /v1/apps/{id}", "ids": []string{"123"}, "body": body}
	denied := call(readOnly, "prepare_write", args, true)
	if _, ok := denied.Meta["mcp/www_authenticate"]; !ok {
		t.Fatal("missing scope challenge")
	}
	preview := call(writer, "prepare_write", args, false)
	b, err := json.Marshal(preview.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var parsed server.Preview
	if err := json.Unmarshal(b, &parsed); err != nil || parsed.ConfirmationToken == "" {
		t.Fatal("missing confirmation token")
	}
	execute := map[string]any{"confirmation_token": parsed.ConfirmationToken}
	call(readOnly, "execute_write", execute, true)
	call(other, "execute_write", execute, true)
	if len(backend.calls) != 0 {
		t.Fatal("unauthorized or unconfirmed write executed")
	}
	// Reauthorization of the same principal can execute the exact preview.
	refreshed := connect("client-a", server.ReadScope+" "+server.WriteScope)
	call(refreshed, "execute_write", execute, false)
	written := <-backend.calls
	if written.Body != body || written.IDs[0] != "123" {
		t.Fatalf("prepared request changed: %+v", written)
	}
	call(writer, "execute_write", execute, true)
	if len(backend.calls) != 0 {
		t.Fatal("replayed write executed")
	}
}

func TestInvalidConfiguration(t *testing.T) {
	for _, change := range []func(*Config){
		func(c *Config) { c.PublicURL = "http://mcp.example.test/mcp" },
		func(c *Config) { c.PublicURL = "https://mcp.example.test/wrong" },
		func(c *Config) { c.Issuer = "http://auth.example.test" },
		func(c *Config) { c.JWKSURL = "https://fixture-user@auth.example.test/jwks" },
		func(c *Config) { c.Subject = "" },
		func(c *Config) { c.ListenAddr = ":8080" },
	} {
		config := testConfig()
		change(&config)
		if _, err := config.validate(); err == nil {
			t.Fatal("invalid remote configuration accepted")
		}
	}
}
