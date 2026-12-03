package httpclient

import (
	"context"
	"encoding/json"
	"fmt"
)

type ErrorTrackingSuppressionRule struct {
	ID           string          `json:"id"`
	Filters      json.RawMessage `json:"filters"`
	OrderKey     int64           `json:"order_key"`
	SamplingRate float64         `json:"sampling_rate"`
}

type ErrorTrackingSuppressionRuleRequest struct {
	Filters      json.RawMessage `json:"filters"`
	SamplingRate float64         `json:"sampling_rate"`
}

func (c *PosthogClient) CreateErrorTrackingSuppressionRule(ctx context.Context, projectID string, input ErrorTrackingSuppressionRuleRequest) (ErrorTrackingSuppressionRule, error) {
	result, _, err := doPost[ErrorTrackingSuppressionRule](c, ctx, suppressionRulePath(projectID), input)
	return result, err
}

func (c *PosthogClient) GetErrorTrackingSuppressionRule(ctx context.Context, projectID, id string) (ErrorTrackingSuppressionRule, HTTPStatusCode, error) {
	return doGet[ErrorTrackingSuppressionRule](c, ctx, suppressionRulePath(projectID)+id+"/")
}

func (c *PosthogClient) UpdateErrorTrackingSuppressionRule(ctx context.Context, projectID, id string, input ErrorTrackingSuppressionRuleRequest) (ErrorTrackingSuppressionRule, HTTPStatusCode, error) {
	if status, err := doPutNoContent(c, ctx, suppressionRulePath(projectID)+id+"/", input); err != nil {
		return ErrorTrackingSuppressionRule{}, status, err
	}
	return c.GetErrorTrackingSuppressionRule(ctx, projectID, id)
}

func (c *PosthogClient) DeleteErrorTrackingSuppressionRule(ctx context.Context, projectID, id string) (HTTPStatusCode, error) {
	return doDelete(c, ctx, suppressionRulePath(projectID)+id+"/")
}

func suppressionRulePath(projectID string) string {
	return fmt.Sprintf("/api/projects/%s/error_tracking/suppression_rules/", projectID)
}
