package httpclient

import (
	"context"
	"fmt"
)

// WorkloadTrustPolicy lets a workload, such as a CI job, exchange its OIDC token
// for a PostHog token. PostHog only accepts writes from a browser session, so
// the client can only read policies.
type WorkloadTrustPolicy struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Issuer      string            `json:"issuer"`
	Provider    *string           `json:"provider,omitempty"`
	Subject     string            `json:"subject"`
	SubjectName string            `json:"subject_name"`
	Conditions  map[string]string `json:"conditions"`
	Scopes      []string          `json:"scopes"`
	Enabled     bool              `json:"enabled"`
	// ServiceAccount is the account the policy's tokens act as.
	ServiceAccount *WorkloadServiceAccount `json:"service_account,omitempty"`
	CreatedAt      *string                 `json:"created_at,omitempty"`
	UpdatedAt      *string                 `json:"updated_at,omitempty"`
}

type WorkloadServiceAccount struct {
	ID string `json:"id"`
}

func (c *PosthogClient) GetWorkloadTrustPolicy(ctx context.Context, projectID, id string) (WorkloadTrustPolicy, HTTPStatusCode, error) {
	path := fmt.Sprintf("/api/projects/%s/workload_trust_policies/%s/", projectID, id)
	return doGet[WorkloadTrustPolicy](c, ctx, path)
}
