// Package server exposes the schema-backed App Store Connect MCP tools.
package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shoshins/asc-cli-mcp/internal/asc"
)

// Version is the server release version, set at build time with
// -ldflags "-X github.com/shoshins/asc-cli-mcp/internal/server.Version=...".
var Version = "0.1.0-dev"

const (
	confirmationTTL = 5 * time.Minute
	maxPending      = 64
	pageSize        = 50
)

type Backend interface {
	ListOperations(context.Context) ([]asc.Operation, error)
	DescribeOperation(context.Context, asc.Operation) (json.RawMessage, error)
	Execute(context.Context, asc.Request, bool) (json.RawMessage, error)
}

type pendingWrite struct {
	request   asc.Request
	workflow  *asc.WorkflowPlan
	expires   time.Time
	principal string
}

type service struct {
	metadataURL string
	backend     Backend
	workflows   workflowBackend
	operations  map[string]asc.Operation
	sorted      []string
	mu          sync.Mutex
	pending     map[string]pendingWrite
}

// New constructs a trusted local stdio server.
func New(ctx context.Context, backend Backend) (*mcp.Server, error) {
	return newServer(ctx, backend, "")
}

// NewRemote constructs a server that requires verified OAuth metadata on every call.
func NewRemote(ctx context.Context, backend Backend, metadataURL string) (*mcp.Server, error) {
	if metadataURL == "" {
		return nil, errors.New("OAuth resource metadata URL is required")
	}
	return newServer(ctx, backend, metadataURL)
}

func newServer(ctx context.Context, backend Backend, metadataURL string) (*mcp.Server, error) {
	ops, err := backend.ListOperations(ctx)
	if err != nil {
		return nil, err
	}
	s := &service{
		metadataURL: metadataURL,
		backend:     backend,
		operations:  make(map[string]asc.Operation, len(ops)),
		pending:     make(map[string]pendingWrite),
	}
	for _, op := range ops {
		if _, exists := s.operations[op.ID()]; exists {
			return nil, errors.New("duplicate operation in CLI catalog")
		}
		s.operations[op.ID()] = op
		s.sorted = append(s.sorted, op.ID())
	}
	slices.Sort(s.sorted)
	s.workflows, _ = backend.(workflowBackend)
	server := mcp.NewServer(&mcp.Implementation{Name: "asc-cli-mcp", Version: Version}, nil)
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true
	write := &mcp.ToolAnnotations{DestructiveHint: &destructive}
	mcp.AddTool(server, &mcp.Tool{Name: "search_operations", Meta: s.securityMeta(false), Annotations: readOnly, Description: "Search the pinned ASC API catalog by resource name or method. Returns exact operation IDs and paginated results."}, s.search)
	mcp.AddTool(server, &mcp.Tool{Name: "describe_operation", Meta: s.securityMeta(false), Annotations: readOnly, Description: "Inspect the query parameters, request attributes and relationships for an exact operation ID before calling it."}, s.describe)
	mcp.AddTool(server, &mcp.Tool{Name: "read_operation", Meta: s.securityMeta(false), Annotations: readOnly, Description: "Execute a catalog GET operation through the JSON API or a supported specialized CLI adapter. Returns one JSON response; use documented cursor parameters for further pages."}, s.read)
	mcp.AddTool(server, &mcp.Tool{Name: "prepare_write", Meta: s.securityMeta(true), Annotations: readOnly, Description: "Prepare a POST, PATCH or DELETE. Returns the exact proposed request and a short-lived single-use token. Does not send a request to Apple. Present the complete preview for user approval before executing."}, s.prepare)
	mcp.AddTool(server, &mcp.Tool{Name: "execute_write", Meta: s.securityMeta(true), Annotations: write, Description: "Execute a previously prepared write only after explicit user approval of its exact preview. The token expires after five minutes and is consumed even if execution fails. Inspect the structured outcome and reconciliation reads; never retry automatically."}, s.execute)
	if s.workflows != nil {
		mcp.AddTool(server, &mcp.Tool{Name: "artifact_namespace", Meta: s.securityMeta(false), Annotations: readOnly, Description: "Return the caller-specific operator staging namespace, if enabled. Never returns a filesystem path."}, s.artifactNamespace)
		mcp.AddTool(server, &mcp.Tool{Name: "prepare_workflow", Meta: s.securityMeta(true), Annotations: readOnly, Description: "Preview a typed media or build upload, release staging (source version or explicit metadata manifest) or review submission without calling Apple. Verify the target, artifact digest or manifest and effects; obtain explicit human approval before executing."}, s.prepareWorkflow)
		mcp.AddTool(server, &mcp.Tool{Name: "execute_workflow", Meta: s.securityMeta(true), Annotations: write, Description: "Execute an explicitly approved workflow once. If the outcome is uncertain, use the reconciliation reads; never retry automatically."}, s.executeWorkflow)
	}
	return server, nil
}

// OAuth scopes are enforced in addition to Apple API key permissions.
const (
	ReadScope  = "asc:read"
	WriteScope = "asc:write"
)

func (s *service) scopes(write bool) []string {
	scopes := []string{ReadScope}
	if write {
		scopes = append(scopes, WriteScope)
	}
	return scopes
}

func (s *service) securityMeta(write bool) mcp.Meta {
	if s.metadataURL == "" {
		return nil
	}
	return mcp.Meta{"securitySchemes": []map[string]any{{"type": "oauth2", "scopes": s.scopes(write)}}}
}

// authorize checks the per-request token information provided by the SDK's
// transport, never client-supplied tool arguments or a session's initial token.
func (s *service) authorize(req *mcp.CallToolRequest, write bool) (string, *mcp.CallToolResult) {
	if s.metadataURL == "" {
		return "local", nil
	}
	code := "invalid_token"
	description := "A valid access token is required."
	if req != nil && req.Extra != nil && req.Extra.TokenInfo != nil {
		info := req.Extra.TokenInfo
		if info.UserID != "" && time.Now().Before(info.Expiration) {
			allowed := true
			for _, scope := range s.scopes(write) {
				if !slices.Contains(info.Scopes, scope) {
					allowed = false
					break
				}
			}
			if allowed {
				return info.UserID, nil
			}
			code = "insufficient_scope"
			description = "The access token is missing a required operation scope."
		}
	}
	challenge := fmt.Sprintf("Bearer resource_metadata=%q, scope=%q, error=%q, error_description=%q",
		s.metadataURL, strings.Join(s.scopes(write), " "), code, description)
	return "", &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: description}},
		Meta:    mcp.Meta{"mcp/www_authenticate": []string{challenge}},
	}
}

type SearchInput struct {
	Query  string `json:"query,omitempty" jsonschema:"Case-insensitive substring of method and path"`
	Offset int    `json:"offset,omitempty" jsonschema:"Zero-based result offset; page size is 50"`
}

type CatalogEntry struct {
	OperationID    string `json:"operation_id"`
	Method         string `json:"method"`
	Path           string `json:"path"`
	ResponseSchema string `json:"response_schema,omitempty"`
	JSONSupported  bool   `json:"json_supported"`
	Adapter        string `json:"adapter"`
}

type SearchOutput struct {
	Operations []CatalogEntry `json:"operations"`
	Total      int            `json:"total"`
	NextOffset int            `json:"next_offset,omitempty"`
}

func (s *service) search(_ context.Context, call *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, SearchOutput, error) {
	if _, denied := s.authorize(call, false); denied != nil {
		return denied, SearchOutput{}, nil
	}
	out := SearchOutput{Operations: []CatalogEntry{}}
	if in.Offset < 0 || len(in.Query) > 256 {
		return nil, out, errors.New("invalid search parameters")
	}
	q := strings.ToLower(strings.TrimSpace(in.Query))
	for _, id := range s.sorted {
		if !strings.Contains(strings.ToLower(id), q) {
			continue
		}
		if out.Total >= in.Offset && len(out.Operations) < pageSize {
			op := s.operations[id]
			out.Operations = append(out.Operations, CatalogEntry{OperationID: id, Method: op.Method, Path: op.Path, ResponseSchema: op.ResponseSchema, JSONSupported: op.SupportsJSON(), Adapter: op.Adapter()})
		}
		out.Total++
	}
	if in.Offset < out.Total && len(out.Operations) < out.Total-in.Offset {
		out.NextOffset = in.Offset + len(out.Operations)
	}
	return nil, out, nil
}

type OperationInput struct {
	OperationID string `json:"operation_id" jsonschema:"Exact method and path template returned by search_operations"`
}

type RequestInput struct {
	OperationID string            `json:"operation_id" jsonschema:"Exact method and path template returned by search_operations"`
	IDs         []string          `json:"ids,omitempty" jsonschema:"Values of the path placeholders in left-to-right order"`
	Query       map[string]string `json:"query,omitempty" jsonschema:"Documented query parameters, with raw unescaped values"`
	Body        string            `json:"body,omitempty" jsonschema:"JSON object request body as a string; omit for GET or bodyless writes"`
}

type JSONOutput struct {
	JSON string `json:"json" jsonschema:"JSON response from the pinned CLI"`
}

func (s *service) lookup(id string) (asc.Operation, error) {
	op, ok := s.operations[id]
	if !ok {
		return asc.Operation{}, errors.New("unknown operation ID; use search_operations")
	}
	return op, nil
}

func (s *service) describe(ctx context.Context, call *mcp.CallToolRequest, in OperationInput) (*mcp.CallToolResult, JSONOutput, error) {
	if _, denied := s.authorize(call, false); denied != nil {
		return denied, JSONOutput{}, nil
	}
	op, err := s.lookup(in.OperationID)
	if err != nil {
		return nil, JSONOutput{}, err
	}
	data, err := s.backend.DescribeOperation(ctx, op)
	return nil, JSONOutput{JSON: string(data)}, err
}

func (s *service) request(in RequestInput) (asc.Request, error) {
	op, err := s.lookup(in.OperationID)
	if err != nil {
		return asc.Request{}, err
	}
	req := asc.Request{Operation: op, IDs: in.IDs, Query: in.Query, Body: in.Body}
	_, err = req.Validate()
	return req, err
}

func (s *service) read(ctx context.Context, call *mcp.CallToolRequest, in RequestInput) (*mcp.CallToolResult, JSONOutput, error) {
	if _, denied := s.authorize(call, false); denied != nil {
		return denied, JSONOutput{}, nil
	}
	req, err := s.request(in)
	if err != nil {
		return nil, JSONOutput{}, err
	}
	if req.Operation.Method != "GET" {
		return nil, JSONOutput{}, errors.New("read_operation accepts only GET")
	}
	data, err := s.backend.Execute(ctx, req, false)
	return nil, JSONOutput{JSON: string(data)}, err
}

type Preview struct {
	Method            string `json:"method"`
	Path              string `json:"path"`
	Body              string `json:"body,omitempty"`
	ConfirmationToken string `json:"confirmation_token"`
	ExpiresAt         string `json:"expires_at"`
}

func (s *service) prepare(_ context.Context, call *mcp.CallToolRequest, in RequestInput) (*mcp.CallToolResult, Preview, error) {
	principal, denied := s.authorize(call, true)
	if denied != nil {
		return denied, Preview{}, nil
	}
	req, err := s.request(in)
	if err != nil {
		return nil, Preview{}, err
	}
	if req.Operation.Method == "GET" {
		return nil, Preview{}, errors.New("prepare_write accepts only mutations")
	}
	path, err := req.Validate()
	if err != nil {
		return nil, Preview{}, err
	}
	token, expires, err := s.remember(principal, pendingWrite{request: req})
	if err != nil {
		return nil, Preview{}, err
	}
	return nil, Preview{Method: req.Operation.Method, Path: path, Body: req.Body, ConfirmationToken: token, ExpiresAt: expires.UTC().Format(time.RFC3339)}, nil
}

func (s *service) remember(principal string, p pendingWrite) (string, time.Time, error) {
	var tokenBytes [32]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return "", time.Time{}, errors.New("cannot generate confirmation token")
	}
	token := hex.EncodeToString(tokenBytes[:])
	now := time.Now()
	p.expires = now.Add(confirmationTTL)
	p.principal = principal
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, old := range s.pending {
		if !now.Before(old.expires) {
			delete(s.pending, key)
		}
	}
	if len(s.pending) >= maxPending {
		return "", time.Time{}, errors.New("too many pending writes; wait for expiration")
	}
	s.pending[token] = p
	return token, p.expires, nil
}

func (s *service) consume(token, principal string, workflow bool) (pendingWrite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pending[token]
	now := time.Now()
	valid := ok && p.principal == principal && now.Before(p.expires) && (p.workflow != nil) == workflow
	if valid || (ok && !now.Before(p.expires)) {
		delete(s.pending, token)
	}
	if !valid {
		return pendingWrite{}, errors.New("confirmation token is invalid, expired or already consumed")
	}
	return p, nil
}

type ExecuteInput struct {
	ConfirmationToken string `json:"confirmation_token" jsonschema:"Token returned by prepare_write for the explicitly approved request"`
}

// WriteOutcome separates CLI success from proven pre-dispatch failure and
// remote state that cannot be determined after a subprocess invocation.
type WriteOutcome struct {
	Outcome   string             `json:"outcome" jsonschema:"cli_succeeded, not_dispatched, or unknown"`
	JSON      string             `json:"json,omitempty"`
	Message   string             `json:"message"`
	Method    string             `json:"method"`
	Path      string             `json:"path"`
	Reconcile []asc.WorkflowRead `json:"reconcile"`
}

func (s *service) reconciliationReads(req asc.Request) []asc.WorkflowRead {
	reads := []asc.WorkflowRead{}
	// Only suggest a real GET template in the loaded catalog. A collection
	// read is a starting point, not proof of whether a POST was applied.
	id := "GET " + req.Operation.Path
	if op, ok := s.operations[id]; ok && op.Method == "GET" {
		reads = append(reads, asc.WorkflowRead{OperationID: id, IDs: append([]string{}, req.IDs...)})
	}
	return reads
}

func (s *service) execute(ctx context.Context, call *mcp.CallToolRequest, in ExecuteInput) (*mcp.CallToolResult, WriteOutcome, error) {
	principal, denied := s.authorize(call, true)
	if denied != nil {
		return denied, WriteOutcome{}, nil
	}
	p, err := s.consume(in.ConfirmationToken, principal, false)
	if err != nil {
		return nil, WriteOutcome{}, err
	}
	path, err := p.request.Validate()
	if err != nil {
		return nil, WriteOutcome{}, err
	}
	out := WriteOutcome{Method: p.request.Operation.Method, Path: path, Reconcile: s.reconciliationReads(p.request)}
	data, err := s.backend.Execute(ctx, p.request, true)
	switch {
	case err == nil:
		out.Outcome = "cli_succeeded"
		out.JSON = string(data)
		out.Message = "The CLI reported success. Inspect the current state if Apple is still processing the change."
	case errors.Is(err, asc.ErrNotDispatched), errors.Is(err, asc.ErrUnconfirmed):
		out.Outcome = "not_dispatched"
		out.Message = "The CLI request was not dispatched. The confirmation is consumed; obtain fresh approval before another attempt."
	default:
		out.Outcome = "unknown"
		out.Message = "A remote change may have occurred. Inspect the relevant App Store Connect state, using reconciliation reads when available, before preparing another write. Do not retry automatically."
	}
	return nil, out, nil
}
