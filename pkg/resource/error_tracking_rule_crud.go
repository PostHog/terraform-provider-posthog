package resource

import (
	"context"

	"github.com/posthog/terraform-provider/pkg/httpclient"
)

type errorTrackingProjectRule interface {
	GetID() string
	ruleProjectID() string
}

type errorTrackingRuleCRUD[Model errorTrackingProjectRule, Request, Rule any] struct {
	api httpclient.ErrorTrackingRuleClient[Request, Rule]
}

func (r errorTrackingRuleCRUD[Model, Request, Rule]) Create(ctx context.Context, c httpclient.PosthogClient, model Model, input Request) (Rule, error) {
	return r.api.Create(ctx, c, model.ruleProjectID(), input)
}

func (r errorTrackingRuleCRUD[Model, Request, Rule]) Read(ctx context.Context, c httpclient.PosthogClient, model Model) (Rule, httpclient.HTTPStatusCode, error) {
	return r.api.Read(ctx, c, model.ruleProjectID(), model.GetID())
}

func (r errorTrackingRuleCRUD[Model, Request, Rule]) Update(ctx context.Context, c httpclient.PosthogClient, model Model, input Request) (Rule, httpclient.HTTPStatusCode, error) {
	return r.api.Update(ctx, c, model.ruleProjectID(), model.GetID(), input)
}

func (r errorTrackingRuleCRUD[Model, Request, Rule]) Delete(ctx context.Context, c httpclient.PosthogClient, model Model) (httpclient.HTTPStatusCode, error) {
	return r.api.Delete(ctx, c, model.ruleProjectID(), model.GetID())
}

func (m errorTrackingRuleModel) ruleProjectID() string {
	return m.GetEffectiveProjectID()
}
