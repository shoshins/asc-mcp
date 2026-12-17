package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shoshins/asc-cli-mcp/internal/asc"
)

type fakeBackend struct {
	calls chan asc.Request
}

func (f *fakeBackend) ListOperations(context.Context) ([]asc.Operation, error) {
	return []asc.Operation{{Method: "GET", Path: "/v1/apps"}, {Method: "GET", Path: "/v1/apps/{id}"}, {Method: "PATCH", Path: "/v1/apps/{id}"}}, nil
}

func (f *fakeBackend) DescribeOperation(_ context.Context, op asc.Operation) (json.RawMessage, error) {
	return json.Marshal([]asc.Operation{op})
}

func (f *fakeBackend) Execute(_ context.Context, req asc.Request, confirmed bool) (json.RawMessage, error) {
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
	call("prepare_write", map[string]any{"operation_id": "PATCH /v1/apps/{id}", "ids": []string{"123"}, "body": `{"data":{"id":"123","\u0069d":"456"}}`}, true)
	if len(backend.calls) != 0 {
		t.Fatal("ambiguous write was dispatched")
	}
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
	success := call("execute_write", map[string]any{"confirmation_token": preview.ConfirmationToken}, false)
	raw, err := json.Marshal(success.StructuredContent)
	var outcome WriteOutcome
	if err != nil || json.Unmarshal(raw, &outcome) != nil || outcome.Outcome != "cli_succeeded" || outcome.JSON == "" {
		t.Fatalf("unexpected write success: %s", raw)
	}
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
	for _, id := range []string{"timeout", "invalid-output", "exit-error", "not-dispatched"} {
		b, err := json.Marshal(call("prepare_write", map[string]any{
			"operation_id": "PATCH /v1/apps/{id}", "ids": []string{id},
		}, false).StructuredContent)
		var preview Preview
		if err != nil || json.Unmarshal(b, &preview) != nil || preview.ConfirmationToken == "" {
			t.Fatal("missing write confirmation")
		}
		execute := map[string]any{"confirmation_token": preview.ConfirmationToken}
		raw, err := json.Marshal(call("execute_write", execute, false).StructuredContent)
		var outcome WriteOutcome
		if err != nil || json.Unmarshal(raw, &outcome) != nil || outcome.JSON != "" ||
			outcome.Method != "PATCH" || outcome.Path != "/v1/apps/"+id ||
			len(outcome.Reconcile) != 1 || outcome.Reconcile[0].OperationID != "GET /v1/apps/{id}" ||
			len(outcome.Reconcile[0].IDs) != 1 || outcome.Reconcile[0].IDs[0] != id {
			t.Fatalf("invalid write outcome: %s", raw)
		}
		if id == "not-dispatched" {
			if outcome.Outcome != "not_dispatched" || len(backend.calls) != 0 {
				t.Fatal("pre-dispatch failure was misclassified")
			}
		} else {
			if outcome.Outcome != "unknown" || !strings.Contains(outcome.Message, "Do not retry automatically") ||
				len(backend.calls) != 1 {
				t.Fatalf("ambiguous write was misclassified: %s", raw)
			}
			<-backend.calls
		}
		call("execute_write", execute, true)
		if len(backend.calls) != 0 {
			t.Fatal("failed write confirmation was replayed")
		}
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

func TestReconciliationDoesNotInventGet(t *testing.T) {
	s := &service{operations: map[string]asc.Operation{
		"POST /v1/betaGroups": {Method: "POST", Path: "/v1/betaGroups"},
	}}
	req := asc.Request{Operation: s.operations["POST /v1/betaGroups"]}
	if got := s.reconciliationReads(req); len(got) != 0 {
		t.Fatalf("invented reconciliation read: %+v", got)
	}
}
