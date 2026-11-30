package httpclient

import (
	"context"
	"encoding/json"
	"fmt"
)

type ErrorTrackingRuleFields struct {
	ID       string          `json:"id"`
	Filters  json.RawMessage `json:"filters"`
	OrderKey int64           `json:"order_key"`
}

type ErrorTrackingRuleClient[Request, Rule any] struct {
	collection string
}

func NewErrorTrackingRuleClient[Request, Rule any](collection string) ErrorTrackingRuleClient[Request, Rule] {
	return ErrorTrackingRuleClient[Request, Rule]{collection: collection}
}

func (r ErrorTrackingRuleClient[Request, Rule]) Create(ctx context.Context, c PosthogClient, projectID string, input Request) (Rule, error) {
	result, _, err := doPost[Rule](&c, ctx, r.path(projectID, ""), input)
	return result, err
}

func (r ErrorTrackingRuleClient[Request, Rule]) Read(ctx context.Context, c PosthogClient, projectID, id string) (Rule, HTTPStatusCode, error) {
	return doGet[Rule](&c, ctx, r.path(projectID, id))
}

func (r ErrorTrackingRuleClient[Request, Rule]) Update(ctx context.Context, c PosthogClient, projectID, id string, input Request) (Rule, HTTPStatusCode, error) {
	if status, err := doPutNoContent(&c, ctx, r.path(projectID, id), input); err != nil {
		var empty Rule
		return empty, status, err
	}
	return r.Read(ctx, c, projectID, id)
}

func (r ErrorTrackingRuleClient[Request, Rule]) Delete(ctx context.Context, c PosthogClient, projectID, id string) (HTTPStatusCode, error) {
	return doDelete(&c, ctx, r.path(projectID, id))
}

func (r ErrorTrackingRuleClient[Request, Rule]) path(projectID, id string) string {
	collection := fmt.Sprintf("/api/projects/%s/error_tracking/%s/", projectID, r.collection)
	if id == "" {
		return collection
	}
	return collection + id + "/"
}
