package httpclient

import (
	"context"
	"encoding/json"
	"fmt"
)

type ErrorTrackingGroupingRule struct {
	ID       string          `json:"id"`
	Filters  json.RawMessage `json:"filters"`
	OrderKey int64           `json:"order_key"`
}

type ErrorTrackingGroupingRuleRequest struct {
	Filters json.RawMessage `json:"filters"`
}

func (c *PosthogClient) CreateErrorTrackingGroupingRule(ctx context.Context, projectID string, input ErrorTrackingGroupingRuleRequest) (ErrorTrackingGroupingRule, error) {
	result, _, err := doPost[ErrorTrackingGroupingRule](c, ctx, groupingRulePath(projectID), input)
	return result, err
}

func (c *PosthogClient) GetErrorTrackingGroupingRule(ctx context.Context, projectID, id string) (ErrorTrackingGroupingRule, HTTPStatusCode, error) {
	return doGet[ErrorTrackingGroupingRule](c, ctx, groupingRulePath(projectID)+id+"/")
}

func (c *PosthogClient) UpdateErrorTrackingGroupingRule(ctx context.Context, projectID, id string, input ErrorTrackingGroupingRuleRequest) (ErrorTrackingGroupingRule, HTTPStatusCode, error) {
	if status, err := doPutNoContent(c, ctx, groupingRulePath(projectID)+id+"/", input); err != nil {
		return ErrorTrackingGroupingRule{}, status, err
	}
	return c.GetErrorTrackingGroupingRule(ctx, projectID, id)
}

func (c *PosthogClient) DeleteErrorTrackingGroupingRule(ctx context.Context, projectID, id string) (HTTPStatusCode, error) {
	return doDelete(c, ctx, groupingRulePath(projectID)+id+"/")
}

func groupingRulePath(projectID string) string {
	return fmt.Sprintf("/api/projects/%s/error_tracking/grouping_rules/", projectID)
}
