package server

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/shoshins/asc-cli-mcp/internal/asc"
)

type workflowFixture struct {
	fakeBackend
	calls int
	fail  bool
	last  asc.WorkflowPlan
}

func (f *workflowFixture) ArtifactNamespace(principal string) asc.ArtifactNamespace {
	return asc.ArtifactNamespace{Enabled: true, Namespace: principal}
}
func (f *workflowFixture) PrepareWorkflow(_ context.Context, _ string, req asc.WorkflowRequest) (asc.WorkflowPlan, error) {
	return asc.WorkflowPlan{Request: req, Effects: []string{"fixture"}, Reconcile: []asc.WorkflowRead{{OperationID: "GET /v1/apps", IDs: []string{}}}}, nil
}
func (f *workflowFixture) ExecuteWorkflow(_ context.Context, _ string, plan asc.WorkflowPlan, confirmed bool) (json.RawMessage, error) {
	if !confirmed {
		return nil, asc.ErrUnconfirmed
	}
	f.calls++
	f.last = plan
	if f.fail {
		return nil, errors.New("private fixture failure")
	}
	return json.RawMessage(`{"data":[]}`), nil
}

func TestWorkflowConfirmations(t *testing.T) {
	ctx := context.Background()
	f := &workflowFixture{}
	s := &service{workflows: f, pending: make(map[string]pendingWrite)}
	_, preview, err := s.prepareWorkflow(ctx, nil, asc.WorkflowRequest{Kind: "screenshot"})
	if err != nil || preview.ConfirmationToken == "" || f.calls != 0 {
		t.Fatalf("invalid preview: %+v, %v", preview, err)
	}
	input := ExecuteWorkflowInput{ConfirmationToken: preview.ConfirmationToken}
	if _, err := s.consume(input.ConfirmationToken, "other", true); err == nil {
		t.Fatal("cross-principal token accepted")
	}
	if _, _, err := s.execute(ctx, nil, ExecuteInput{ConfirmationToken: input.ConfirmationToken}); err == nil {
		t.Fatal("workflow token accepted by generic write tool")
	}
	_, out, err := s.executeWorkflow(ctx, nil, input)
	if err != nil || out.Outcome != "cli_succeeded" || f.calls != 1 {
		t.Fatalf("invalid outcome: %+v, %v", out, err)
	}
	if _, _, err := s.executeWorkflow(ctx, nil, input); err == nil || f.calls != 1 {
		t.Fatal("replay accepted")
	}
	f.fail = true
	_, preview, err = s.prepareWorkflow(ctx, nil, asc.WorkflowRequest{Kind: "submit_review"})
	if err != nil {
		t.Fatal(err)
	}
	input = ExecuteWorkflowInput{ConfirmationToken: preview.ConfirmationToken}
	_, out, err = s.executeWorkflow(ctx, nil, input)
	if err != nil || out.Outcome != "unknown" || out.JSON != "" || len(out.Reconcile) == 0 || f.calls != 2 {
		t.Fatalf("ambiguous failure not surfaced: %+v, %v", out, err)
	}
	if _, _, err := s.executeWorkflow(ctx, nil, input); err == nil || f.calls != 2 {
		t.Fatal("failed workflow replay accepted")
	}
}

func TestMetadataWorkflowPreviewBinding(t *testing.T) {
	ctx := context.Background()
	f := &workflowFixture{}
	s := &service{workflows: f, pending: make(map[string]pendingWrite)}
	request := asc.WorkflowRequest{Kind: "stage_release_metadata", MetadataJSON: `{"version":{"en-US":{"description":"Approved text"}}}`}
	_, preview, err := s.prepareWorkflow(ctx, nil, request)
	if err != nil || preview.Plan.Request != request || f.calls != 0 {
		t.Fatalf("incorrect preview: %+v, %v", preview, err)
	}
	input := ExecuteWorkflowInput{ConfirmationToken: preview.ConfirmationToken}
	_, outcome, err := s.executeWorkflow(ctx, nil, input)
	if err != nil || outcome.Outcome != "cli_succeeded" || f.last.Request != request || f.calls != 1 {
		t.Fatal("approved metadata manifest was not retained")
	}
	if _, _, err := s.executeWorkflow(ctx, nil, input); err == nil || f.calls != 1 {
		t.Fatal("metadata workflow confirmation was replayed")
	}
}
