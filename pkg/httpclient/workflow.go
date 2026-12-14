package httpclient

import (
	"context"
	"encoding/json"
	"fmt"
)

// Workflow is a PostHog workflow, which the API calls a hog flow. The graph and
// its settings stay raw JSON so that large numbers keep their precision.
type Workflow struct {
	ID                    string          `json:"id"`
	Name                  *string         `json:"name,omitempty"`
	Description           *string         `json:"description,omitempty"`
	Tags                  []string        `json:"tags"`
	Status                *string         `json:"status,omitempty"`
	ExitCondition         *string         `json:"exit_condition,omitempty"`
	Actions               json.RawMessage `json:"actions,omitempty"`
	Edges                 json.RawMessage `json:"edges,omitempty"`
	Variables             json.RawMessage `json:"variables,omitempty"`
	Conversion            json.RawMessage `json:"conversion,omitempty"`
	TriggerMasking        json.RawMessage `json:"trigger_masking,omitempty"`
	EmailSendingRateLimit json.RawMessage `json:"email_sending_rate_limit,omitempty"`
	Version               *int64          `json:"version,omitempty"`
	CreatedAt             *string         `json:"created_at,omitempty"`
	UpdatedAt             *string         `json:"updated_at,omitempty"`
}

// WorkflowRequest creates or updates a workflow. A nil field is left out of the
// request, and an explicit JSON null or empty list clears the stored value.
type WorkflowRequest struct {
	Name                  *string         `json:"name,omitempty"`
	Description           *string         `json:"description,omitempty"`
	Tags                  *[]string       `json:"tags,omitempty"`
	Status                *string         `json:"status,omitempty"`
	ExitCondition         *string         `json:"exit_condition,omitempty"`
	Actions               json.RawMessage `json:"actions,omitempty"`
	Edges                 json.RawMessage `json:"edges,omitempty"`
	Variables             json.RawMessage `json:"variables,omitempty"`
	Conversion            json.RawMessage `json:"conversion,omitempty"`
	TriggerMasking        json.RawMessage `json:"trigger_masking,omitempty"`
	EmailSendingRateLimit json.RawMessage `json:"email_sending_rate_limit,omitempty"`
}

func (c *PosthogClient) CreateWorkflow(ctx context.Context, projectID string, input WorkflowRequest) (Workflow, error) {
	path := fmt.Sprintf("/api/projects/%s/hog_flows/", projectID)
	result, _, err := doPost[Workflow](c, ctx, path, input)
	return result, err
}

func (c *PosthogClient) GetWorkflow(ctx context.Context, projectID, id string) (Workflow, HTTPStatusCode, error) {
	path := fmt.Sprintf("/api/projects/%s/hog_flows/%s/", projectID, id)
	return doGet[Workflow](c, ctx, path)
}

func (c *PosthogClient) UpdateWorkflow(ctx context.Context, projectID, id string, input WorkflowRequest) (Workflow, HTTPStatusCode, error) {
	path := fmt.Sprintf("/api/projects/%s/hog_flows/%s/", projectID, id)
	return doPatch[Workflow](c, ctx, path, input)
}

func (c *PosthogClient) DeleteWorkflow(ctx context.Context, projectID, id string) (HTTPStatusCode, error) {
	path := fmt.Sprintf("/api/projects/%s/hog_flows/%s/", projectID, id)
	return doDelete(c, ctx, path)
}
