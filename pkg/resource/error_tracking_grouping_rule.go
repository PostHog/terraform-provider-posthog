package resource

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/posthog/terraform-provider/pkg/httpclient"
	"github.com/posthog/terraform-provider/pkg/resource/core"
)

func NewErrorTrackingGroupingRule() resource.Resource {
	return core.NewGenericResource(
		errorTrackingGroupingRuleOps{},
		core.ProjectScopedImportParser[errorTrackingRuleModel](),
	)
}

type errorTrackingGroupingRuleOps struct{}

func (errorTrackingGroupingRuleOps) ResourceName() string {
	return "error_tracking_grouping_rule"
}

func (errorTrackingGroupingRuleOps) Schema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "A custom PostHog Error Tracking rule that groups matching exceptions into the same issue. " +
			"Terraform manages the filters. The rule description and assignee are not managed by this resource.",
		Attributes: errorTrackingRuleAttributes("Property-group filters that select exceptions to group. Provide at least one filter."),
	}
}

func (errorTrackingGroupingRuleOps) BuildCreateRequest(_ context.Context, plan errorTrackingRuleModel) (httpclient.ErrorTrackingGroupingRuleRequest, diag.Diagnostics) {
	filters := rawFromNormalized(plan.FiltersJSON)
	return httpclient.ErrorTrackingGroupingRuleRequest{Filters: filters}, validateErrorTrackingFilters(string(filters), path.Root("filters_json"))
}

func (o errorTrackingGroupingRuleOps) BuildUpdateRequest(ctx context.Context, plan, _ errorTrackingRuleModel) (httpclient.ErrorTrackingGroupingRuleRequest, diag.Diagnostics) {
	return o.BuildCreateRequest(ctx, plan)
}

func (errorTrackingGroupingRuleOps) MapResponseToModel(_ context.Context, result httpclient.ErrorTrackingGroupingRule, model *errorTrackingRuleModel) diag.Diagnostics {
	model.setRuleState(result.ID, result.Filters, result.OrderKey)
	return nil
}

func (errorTrackingGroupingRuleOps) Create(ctx context.Context, client httpclient.PosthogClient, model errorTrackingRuleModel, input httpclient.ErrorTrackingGroupingRuleRequest) (httpclient.ErrorTrackingGroupingRule, error) {
	return client.CreateErrorTrackingGroupingRule(ctx, model.GetEffectiveProjectID(), input)
}

func (errorTrackingGroupingRuleOps) Read(ctx context.Context, client httpclient.PosthogClient, model errorTrackingRuleModel) (httpclient.ErrorTrackingGroupingRule, httpclient.HTTPStatusCode, error) {
	return client.GetErrorTrackingGroupingRule(ctx, model.GetEffectiveProjectID(), model.GetID())
}

func (errorTrackingGroupingRuleOps) Update(ctx context.Context, client httpclient.PosthogClient, model errorTrackingRuleModel, input httpclient.ErrorTrackingGroupingRuleRequest) (httpclient.ErrorTrackingGroupingRule, httpclient.HTTPStatusCode, error) {
	return client.UpdateErrorTrackingGroupingRule(ctx, model.GetEffectiveProjectID(), model.GetID(), input)
}

func (errorTrackingGroupingRuleOps) Delete(ctx context.Context, client httpclient.PosthogClient, model errorTrackingRuleModel) (httpclient.HTTPStatusCode, error) {
	return client.DeleteErrorTrackingGroupingRule(ctx, model.GetEffectiveProjectID(), model.GetID())
}
