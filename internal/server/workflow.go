package server

import (
	"context"
	"encoding/json"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shoshins/asc-cli-mcp/internal/asc"
)

type workflowBackend interface {
	ArtifactNamespace(string) asc.ArtifactNamespace
	PrepareWorkflow(context.Context, string, asc.WorkflowRequest) (asc.WorkflowPlan, error)
	ExecuteWorkflow(context.Context, string, asc.WorkflowPlan, bool) (json.RawMessage, error)
}

type WorkflowPreview struct {
	Plan              asc.WorkflowPlan `json:"plan"`
	ConfirmationToken string           `json:"confirmation_token"`
	ExpiresAt         string           `json:"expires_at"`
}

type ExecuteWorkflowInput struct {
	ConfirmationToken string `json:"confirmation_token" jsonschema:"Token returned by prepare_workflow for the explicitly approved plan"`
}

type WorkflowOutcome struct {
	Outcome   string             `json:"outcome"`
	JSON      string             `json:"json,omitempty"`
	Message   string             `json:"message,omitempty"`
	Reconcile []asc.WorkflowRead `json:"reconcile"`
}

func (s *service) artifactNamespace(_ context.Context, call *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, asc.ArtifactNamespace, error) {
	principal, denied := s.authorize(call, false)
	if denied != nil {
		return denied, asc.ArtifactNamespace{}, nil
	}
	return nil, s.workflows.ArtifactNamespace(principal), nil
}

func (s *service) prepareWorkflow(ctx context.Context, call *mcp.CallToolRequest, in asc.WorkflowRequest) (*mcp.CallToolResult, WorkflowPreview, error) {
	principal, denied := s.authorize(call, true)
	if denied != nil {
		return denied, WorkflowPreview{}, nil
	}
	plan, err := s.workflows.PrepareWorkflow(ctx, principal, in)
	if err != nil {
		return nil, WorkflowPreview{}, err
	}
	token, expires, err := s.remember(principal, pendingWrite{workflow: &plan})
	if err != nil {
		return nil, WorkflowPreview{}, err
	}
	return nil, WorkflowPreview{Plan: plan, ConfirmationToken: token, ExpiresAt: expires.UTC().Format(time.RFC3339)}, nil
}

func (s *service) executeWorkflow(ctx context.Context, call *mcp.CallToolRequest, in ExecuteWorkflowInput) (*mcp.CallToolResult, WorkflowOutcome, error) {
	principal, denied := s.authorize(call, true)
	if denied != nil {
		return denied, WorkflowOutcome{}, nil
	}
	p, err := s.consume(in.ConfirmationToken, principal, true)
	if err != nil {
		return nil, WorkflowOutcome{}, err
	}
	data, err := s.workflows.ExecuteWorkflow(ctx, principal, *p.workflow, true)
	out := WorkflowOutcome{Reconcile: p.workflow.Reconcile}
	if err != nil {
		// A failure may follow a successful reservation or transfer.
		out.Outcome = "unknown"
		out.Message = "The workflow did not report success. A remote change may have occurred; inspect reconciliation reads before preparing another write. Do not retry automatically."
		return nil, out, nil
	}
	out.Outcome = "cli_succeeded"
	out.JSON = string(data)
	out.Message = "The CLI reported success. Apple may still be processing the upload or review submission; inspect reconciliation reads for current state."
	return nil, out, nil
}
