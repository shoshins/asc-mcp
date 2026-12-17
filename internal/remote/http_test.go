package remote

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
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
	return []asc.Operation{{Method: "GET", Path: "/v1/apps"}, {Method: "GET", Path: "/v1/apps/{id}"}, {Method: "PATCH", Path: "/v1/apps/{id}"}}, nil
}

func (f *fixtureBackend) DescribeOperation(_ context.Context, op asc.Operation) (json.RawMessage, error) {
	return json.Marshal([]asc.Operation{op})
}

func (f *fixtureBackend) Execute(_ context.Context, req asc.Request, confirmed bool) (json.RawMessage, error) {
	if req.Operation.Method != "GET" && !confirmed {
		return nil, asc.ErrUnconfirmed
	}
	if len(req.IDs) == 1 && req.IDs[0] == "not-dispatched" {
		return nil, asc.ErrNotDispatched
	}
	f.calls <- req
	if len(req.IDs) == 1 {
		switch req.IDs[0] {
		case "timeout":
			return nil, context.DeadlineExceeded
		case "invalid-output":
			return nil, asc.ErrInvalidJSON
		case "exit-error":
			return nil, &asc.ExitError{Code: 3}
		}
	}
	return json.RawMessage(`{"data":[]}`), nil
}

type workflowBackendFixture struct {
	*fixtureBackend
	owner         string
	workflowCalls chan asc.WorkflowPlan
}

func (f *workflowBackendFixture) ArtifactNamespace(principal string) asc.ArtifactNamespace {
	return asc.ArtifactNamespace{Enabled: true, Namespace: principal}
}

func (f *workflowBackendFixture) PrepareWorkflow(_ context.Context, principal string, req asc.WorkflowRequest) (asc.WorkflowPlan, error) {
	if principal != f.owner {
		return asc.WorkflowPlan{}, errors.New("artifact unavailable")
	}
	if req.Kind == "stage_release_metadata" {
		return asc.WorkflowPlan{Request: req, Effects: []string{"Apply fixture metadata"}, Reconcile: []asc.WorkflowRead{{OperationID: "GET /v1/apps", IDs: []string{}}}}, nil
	}
	return asc.WorkflowPlan{
		Request: req,
		Artifact: &asc.ArtifactInfo{
			ID: req.ArtifactID, SHA256: strings.TrimSuffix(req.ArtifactID, ".png"),
			SizeBytes: 10, ContentType: "image/png", ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		},
		Effects:   []string{"Append a fixture screenshot"},
		Reconcile: []asc.WorkflowRead{{OperationID: "GET /v1/apps", IDs: []string{}}},
	}, nil
}

func (f *workflowBackendFixture) ExecuteWorkflow(_ context.Context, principal string, plan asc.WorkflowPlan, confirmed bool) (json.RawMessage, error) {
	if !confirmed || principal != f.owner {
		return nil, asc.ErrUnconfirmed
	}
	f.workflowCalls <- plan
	if plan.Request.TargetID == "456" {
		return nil, errors.New("private fixture failure")
	}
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
	ownerHash := sha256.Sum256([]byte(config.Issuer + "\x00" + config.Subject + "\x00client-a"))
	backend := &workflowBackendFixture{
		fixtureBackend: &fixtureBackend{calls: make(chan asc.Request, 10)},
		owner:          hex.EncodeToString(ownerHash[:]),
		workflowCalls:  make(chan asc.WorkflowPlan, 10),
	}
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
	if err != nil || len(list.Tools) != 8 {
		t.Fatalf("tool discovery failed: %v", err)
	}
	for _, tool := range list.Tools {
		var schemes []struct {
			Type   string   `json:"type"`
			Scopes []string `json:"scopes"`
		}
		raw, err := json.Marshal(tool.Meta["securitySchemes"])
		want := []string{server.ReadScope}
		switch tool.Name {
		case "prepare_write", "execute_write", "prepare_workflow", "execute_workflow":
			want = append(want, server.WriteScope)
		}
		if err != nil || json.Unmarshal(raw, &schemes) != nil || len(schemes) != 1 ||
			schemes[0].Type != "oauth2" || !slices.Equal(schemes[0].Scopes, want) {
			t.Fatalf("incorrect OAuth metadata for %s: %s", tool.Name, raw)
		}
		if tool.Name == "execute_workflow" {
			schema, err := json.Marshal(tool.InputSchema)
			if err != nil || !strings.Contains(string(schema), "prepare_workflow") || strings.Contains(string(schema), "prepare_write") {
				t.Fatal("workflow confirmation schema does not describe its own token")
			}
		}
		if tool.Name == "artifact_namespace" || tool.Name == "prepare_workflow" || tool.Name == "execute_workflow" {
			if tool.OutputSchema == nil {
				t.Fatalf("missing structured output schema for %s", tool.Name)
			}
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
	call(writer, "prepare_write", map[string]any{"operation_id": "PATCH /v1/apps/{id}", "ids": []string{"123"}, "body": `{"data":{"id":"123","id":"456"}}`}, true)
	if len(backend.calls) != 0 {
		t.Fatal("ambiguous write was dispatched")
	}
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
	call(writer, "execute_workflow", execute, true)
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

	// Verify the same authorization and confirmation contract for typed workflows.
	decode := func(result *mcp.CallToolResult, out any) {
		t.Helper()
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil || json.Unmarshal(raw, out) != nil {
			t.Fatalf("invalid structured result: %s, %v", raw, err)
		}
	}

	for _, id := range []string{"timeout", "invalid-output", "exit-error", "not-dispatched"} {
		var preview server.Preview
		decode(call(writer, "prepare_write", map[string]any{
			"operation_id": "PATCH /v1/apps/{id}", "ids": []string{id},
		}, false), &preview)
		if preview.ConfirmationToken == "" {
			t.Fatal("missing write confirmation")
		}
		execute := map[string]any{"confirmation_token": preview.ConfirmationToken}
		var outcome server.WriteOutcome
		decode(call(refreshed, "execute_write", execute, false), &outcome)
		if outcome.JSON != "" || outcome.Method != "PATCH" || outcome.Path != "/v1/apps/"+id ||
			len(outcome.Reconcile) != 1 || outcome.Reconcile[0].OperationID != "GET /v1/apps/{id}" ||
			len(outcome.Reconcile[0].IDs) != 1 || outcome.Reconcile[0].IDs[0] != id {
			t.Fatalf("invalid write outcome: %+v", outcome)
		}
		if id == "not-dispatched" {
			if outcome.Outcome != "not_dispatched" || len(backend.calls) != 0 {
				t.Fatal("pre-dispatch failure was misclassified")
			}
		} else {
			if outcome.Outcome != "unknown" || !strings.Contains(outcome.Message, "Do not retry automatically") ||
				len(backend.calls) != 1 {
				t.Fatalf("ambiguous write was misclassified: %+v", outcome)
			}
			<-backend.calls
		}
		call(writer, "execute_write", execute, true)
		if len(backend.calls) != 0 {
			t.Fatal("failed write confirmation was replayed")
		}
	}
	assertChallenge := func(result *mcp.CallToolResult) {
		t.Helper()
		challenge, err := json.Marshal(result.Meta["mcp/www_authenticate"])
		if err != nil || !strings.Contains(string(challenge), server.WriteScope) ||
			!strings.Contains(string(challenge), "insufficient_scope") {
			t.Fatalf("missing write scope challenge: %s", challenge)
		}
	}
	var ownNamespace, otherNamespace, refreshedNamespace asc.ArtifactNamespace
	decode(call(readOnly, "artifact_namespace", map[string]any{}, false), &ownNamespace)
	decode(call(other, "artifact_namespace", map[string]any{}, false), &otherNamespace)
	decode(call(refreshed, "artifact_namespace", map[string]any{}, false), &refreshedNamespace)
	otherHash := sha256.Sum256([]byte(config.Issuer + "\x00" + config.Subject + "\x00client-b"))
	if !ownNamespace.Enabled || !otherNamespace.Enabled || ownNamespace.Namespace != backend.owner ||
		otherNamespace.Namespace != hex.EncodeToString(otherHash[:]) || ownNamespace != refreshedNamespace {
		t.Fatal("artifact namespaces are not bound to verified OAuth principals")
	}
	artifactID := strings.Repeat("a", 64) + ".png"
	workflowArgs := map[string]any{
		"kind": "screenshot", "target_id": "123", "artifact_id": artifactID, "device_type": "IPHONE_65",
	}
	assertChallenge(call(readOnly, "prepare_workflow", workflowArgs, true))
	call(other, "prepare_workflow", workflowArgs, true)
	var workflowPreview server.WorkflowPreview
	decode(call(writer, "prepare_workflow", workflowArgs, false), &workflowPreview)
	if workflowPreview.ConfirmationToken == "" || workflowPreview.Plan.Artifact == nil ||
		workflowPreview.Plan.Artifact.ID != artifactID || workflowPreview.Plan.Request.TargetID != "123" ||
		len(workflowPreview.Plan.Reconcile) == 0 || len(backend.workflowCalls) != 0 {
		t.Fatalf("invalid workflow preview: %+v", workflowPreview)
	}
	workflowToken := map[string]any{"confirmation_token": workflowPreview.ConfirmationToken}
	assertChallenge(call(readOnly, "execute_workflow", workflowToken, true))
	call(other, "execute_workflow", workflowToken, true)
	call(writer, "execute_write", workflowToken, true)
	if len(backend.workflowCalls) != 0 || len(backend.calls) != 0 {
		t.Fatal("unauthorized or cross-tool workflow executed")
	}
	var outcome server.WorkflowOutcome
	decode(call(refreshed, "execute_workflow", workflowToken, false), &outcome)
	if outcome.Outcome != "cli_succeeded" || len(outcome.Reconcile) == 0 || len(backend.workflowCalls) != 1 {
		t.Fatalf("unexpected workflow outcome: %+v", outcome)
	}
	executed := <-backend.workflowCalls
	expected, _ := json.Marshal(workflowPreview.Plan)
	actual, _ := json.Marshal(executed)
	if string(expected) != string(actual) {
		t.Fatal("executed workflow differs from approved plan")
	}
	call(writer, "execute_workflow", workflowToken, true)

	// The exact inline metadata manifest must survive the HTTP preview and
	// be executable only by the same verified principal, once.
	manifest := `{"version":{"en-US":{"description":"Approved text"}}}`
	metadataArgs := map[string]any{"kind": "stage_release_metadata", "target_id": "123", "metadata_json": manifest}
	assertChallenge(call(readOnly, "prepare_workflow", metadataArgs, true))
	workflowPreview = server.WorkflowPreview{}
	decode(call(writer, "prepare_workflow", metadataArgs, false), &workflowPreview)
	if workflowPreview.Plan.Request.MetadataJSON != manifest || workflowPreview.Plan.Artifact != nil || workflowPreview.ConfirmationToken == "" {
		t.Fatal("incorrect metadata preview")
	}
	metadataToken := map[string]any{"confirmation_token": workflowPreview.ConfirmationToken}
	call(other, "execute_workflow", metadataToken, true)
	assertChallenge(call(readOnly, "execute_workflow", metadataToken, true))
	decode(call(refreshed, "execute_workflow", metadataToken, false), &outcome)
	if outcome.Outcome != "cli_succeeded" || len(backend.workflowCalls) != 1 {
		t.Fatal("approved metadata workflow not executed")
	}
	if got := <-backend.workflowCalls; got.Request.MetadataJSON != manifest {
		t.Fatal("approved metadata manifest was changed")
	}
	call(writer, "execute_workflow", metadataToken, true)

	// A potentially partial upstream failure must require reconciliation, not retry.
	workflowArgs["target_id"] = "456"
	decode(call(writer, "prepare_workflow", workflowArgs, false), &workflowPreview)
	workflowToken = map[string]any{"confirmation_token": workflowPreview.ConfirmationToken}
	outcome = server.WorkflowOutcome{}
	decode(call(writer, "execute_workflow", workflowToken, false), &outcome)
	if outcome.Outcome != "unknown" || outcome.JSON != "" || len(outcome.Reconcile) == 0 ||
		!strings.Contains(outcome.Message, "Do not retry automatically") ||
		strings.Contains(outcome.Message, "private fixture failure") || len(backend.workflowCalls) != 1 {
		t.Fatalf("unexpected uncertain workflow outcome: %+v", outcome)
	}
	<-backend.workflowCalls
	call(writer, "execute_workflow", workflowToken, true)
	if len(backend.workflowCalls) != 0 || len(backend.calls) != 0 {
		t.Fatal("replayed workflow executed")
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
		func(c *Config) { c.ExecutionTimeout = -time.Second },
		func(c *Config) { c.ExecutionTimeout = asc.MaxExecutionTimeout + time.Second },
	} {
		config := testConfig()
		change(&config)
		if _, err := config.validate(); err == nil {
			t.Fatal("invalid remote configuration accepted")
		}
	}
}
