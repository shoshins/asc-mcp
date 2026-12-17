package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shoshins/asc-cli-mcp/internal/asc"
)

type fakeBackend struct {
	calls chan asc.Request
}

func (f *fakeBackend) ListOperations(context.Context) ([]asc.Operation, error) {
	return []asc.Operation{{Method: "GET", Path: "/v1/apps"}, {Method: "PATCH", Path: "/v1/apps/{id}"}}, nil
}

func (f *fakeBackend) DescribeOperation(_ context.Context, op asc.Operation) (json.RawMessage, error) {
	return json.Marshal([]asc.Operation{op})
}

func (f *fakeBackend) Execute(_ context.Context, req asc.Request, confirmed bool) (json.RawMessage, error) {
	if req.Operation.Method != "GET" && !confirmed {
		return nil, asc.ErrUnconfirmed
	}
	f.calls <- req
	return json.RawMessage(`{"data":[]}`), nil
}

func TestMCPToolsAndConfirmation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	backend := &fakeBackend{calls: make(chan asc.Request, 10)}
	s, err := New(ctx, backend)
	if err != nil {
		t.Fatal(err)
	}
	ct, st := mcp.NewInMemoryTransports()
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	call := func(name string, args map[string]any, wantError bool) *mcp.CallToolResult {
		t.Helper()
		got, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if got.IsError != wantError {
			t.Fatalf("%s: unexpected tool result: %+v", name, got)
		}
		return got
	}
	call("search_operations", map[string]any{"query": "apps"}, false)
	call("describe_operation", map[string]any{"operation_id": "GET /v1/apps"}, false)
	call("read_operation", map[string]any{"operation_id": "GET /v1/apps"}, false)
	<-backend.calls
	call("read_operation", map[string]any{"operation_id": "PATCH /v1/apps/{id}", "ids": []string{"123"}}, true)
	call("execute_write", map[string]any{"confirmation_token": "unknown"}, true)
	body := `{"data":{"type":"apps","id":"123"}}`
	got := call("prepare_write", map[string]any{"operation_id": "PATCH /v1/apps/{id}", "ids": []string{"123"}, "body": body}, false)
	b, err := json.Marshal(got.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var preview Preview
	if err := json.Unmarshal(b, &preview); err != nil || preview.ConfirmationToken == "" || preview.Path != "/v1/apps/123" || preview.Body != body {
		t.Fatalf("incorrect preview: %s, %v", b, err)
	}
	select {
	case <-backend.calls:
		t.Fatal("prepare executed a request")
	default:
	}
	call("execute_write", map[string]any{"confirmation_token": preview.ConfirmationToken}, false)
	req := <-backend.calls
	if req.Body != body || req.IDs[0] != "123" {
		t.Fatalf("incorrect write: %+v", req)
	}
	call("execute_write", map[string]any{"confirmation_token": preview.ConfirmationToken}, true)
	select {
	case <-backend.calls:
		t.Fatal("replay executed a request")
	default:
	}
}

func TestExpiredConfirmation(t *testing.T) {
	backend := &fakeBackend{calls: make(chan asc.Request, 1)}
	s := &service{backend: backend, pending: map[string]pendingWrite{"old": {expires: time.Now().Add(-time.Second)}}}
	if _, _, err := s.execute(context.Background(), nil, ExecuteInput{ConfirmationToken: "old"}); err == nil {
		t.Fatal("expired token accepted")
	}
	if len(backend.calls) != 0 || len(s.pending) != 0 {
		t.Fatal("expired confirmation was not discarded")
	}
}
