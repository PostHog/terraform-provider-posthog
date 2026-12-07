package resource

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/posthog/terraform-provider/pkg/httpclient"
	"github.com/posthog/terraform-provider/pkg/resource/core"
)

func NewErrorTrackingSuppressionRule() resource.Resource {
	return core.NewGenericResource(
		errorTrackingSuppressionRuleOps{},
		core.ProjectScopedImportParser[errorTrackingSuppressionRuleModel](),
	)
}

type errorTrackingSuppressionRuleModel struct {
	errorTrackingRuleModel
	SamplingRate types.Float64 `tfsdk:"sampling_rate"`
}

type errorTrackingSuppressionRuleOps struct{}

func (errorTrackingSuppressionRuleOps) ResourceName() string {
	return "error_tracking_suppression_rule"
}

func (errorTrackingSuppressionRuleOps) Schema() schema.Schema {
	attributes := errorTrackingRuleAttributes("Property-group filters that select exceptions to suppress. An empty group matches every exception.")
	attributes["sampling_rate"] = schema.Float64Attribute{
		Optional:            true,
		Computed:            true,
		Default:             suppressionSamplingRateDefault{},
		MarkdownDescription: "Fraction of matching exceptions to drop, from 0 to 1. Defaults to 1 (drop all matches). Use 0 to drop none.",
		Validators:          []validator.Float64{suppressionSamplingRateValidator{}},
	}
	return schema.Schema{
		MarkdownDescription: "A custom PostHog Error Tracking rule that drops matching exceptions before they are stored.",
		Attributes:          attributes,
	}
}

func (errorTrackingSuppressionRuleOps) BuildCreateRequest(_ context.Context, plan errorTrackingSuppressionRuleModel) (httpclient.ErrorTrackingSuppressionRuleRequest, diag.Diagnostics) {
	filters := rawFromNormalized(plan.FiltersJSON)
	return httpclient.ErrorTrackingSuppressionRuleRequest{
		Filters:      filters,
		SamplingRate: plan.SamplingRate.ValueFloat64(),
	}, validateErrorTrackingFilters(string(filters), path.Root("filters_json"))
}

func (o errorTrackingSuppressionRuleOps) BuildUpdateRequest(ctx context.Context, plan, _ errorTrackingSuppressionRuleModel) (httpclient.ErrorTrackingSuppressionRuleRequest, diag.Diagnostics) {
	return o.BuildCreateRequest(ctx, plan)
}

func (errorTrackingSuppressionRuleOps) MapResponseToModel(_ context.Context, result httpclient.ErrorTrackingSuppressionRule, model *errorTrackingSuppressionRuleModel) diag.Diagnostics {
	model.setRuleState(result.ID, result.Filters, result.OrderKey)
	model.SamplingRate = types.Float64Value(result.SamplingRate)
	return nil
}

func (errorTrackingSuppressionRuleOps) Create(ctx context.Context, client httpclient.PosthogClient, model errorTrackingSuppressionRuleModel, input httpclient.ErrorTrackingSuppressionRuleRequest) (httpclient.ErrorTrackingSuppressionRule, error) {
	return client.CreateErrorTrackingSuppressionRule(ctx, model.GetEffectiveProjectID(), input)
}

func (errorTrackingSuppressionRuleOps) Read(ctx context.Context, client httpclient.PosthogClient, model errorTrackingSuppressionRuleModel) (httpclient.ErrorTrackingSuppressionRule, httpclient.HTTPStatusCode, error) {
	return client.GetErrorTrackingSuppressionRule(ctx, model.GetEffectiveProjectID(), model.GetID())
}

func (errorTrackingSuppressionRuleOps) Update(ctx context.Context, client httpclient.PosthogClient, model errorTrackingSuppressionRuleModel, input httpclient.ErrorTrackingSuppressionRuleRequest) (httpclient.ErrorTrackingSuppressionRule, httpclient.HTTPStatusCode, error) {
	return client.UpdateErrorTrackingSuppressionRule(ctx, model.GetEffectiveProjectID(), model.GetID(), input)
}

func (errorTrackingSuppressionRuleOps) Delete(ctx context.Context, client httpclient.PosthogClient, model errorTrackingSuppressionRuleModel) (httpclient.HTTPStatusCode, error) {
	return client.DeleteErrorTrackingSuppressionRule(ctx, model.GetEffectiveProjectID(), model.GetID())
}

type suppressionSamplingRateDefault struct{}

func (suppressionSamplingRateDefault) Description(context.Context) string {
	return "Drop all matching exceptions."
}

func (d suppressionSamplingRateDefault) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (suppressionSamplingRateDefault) DefaultFloat64(_ context.Context, _ defaults.Float64Request, resp *defaults.Float64Response) {
	resp.PlanValue = types.Float64Value(1)
}

type suppressionSamplingRateValidator struct{}

func (suppressionSamplingRateValidator) Description(context.Context) string {
	return "Value must be between 0 and 1, inclusive."
}

func (v suppressionSamplingRateValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v suppressionSamplingRateValidator) ValidateFloat64(ctx context.Context, req validator.Float64Request, resp *validator.Float64Response) {
	if !core.IsKnown(req.ConfigValue) {
		return
	}
	if rate := req.ConfigValue.ValueFloat64(); rate < 0 || rate > 1 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid suppression rate", v.Description(ctx))
	}
}
