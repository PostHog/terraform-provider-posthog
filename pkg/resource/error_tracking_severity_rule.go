package resource

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/posthog/terraform-provider/pkg/httpclient"
	"github.com/posthog/terraform-provider/pkg/resource/core"
)

type errorTrackingSeverityRuleModel struct {
	errorTrackingRuleModel
	Severity types.String `tfsdk:"severity"`
}

type errorTrackingSeverityRuleOps struct {
	errorTrackingRuleCRUD[errorTrackingSeverityRuleModel, httpclient.ErrorTrackingSeverityRuleRequest, httpclient.ErrorTrackingSeverityRule]
}

func NewErrorTrackingSeverityRule() resource.Resource {
	ops := errorTrackingSeverityRuleOps{}
	ops.api = httpclient.NewErrorTrackingRuleClient[httpclient.ErrorTrackingSeverityRuleRequest, httpclient.ErrorTrackingSeverityRule]("severity_rules")
	return core.NewGenericResource(ops, core.ProjectScopedImportParser[errorTrackingSeverityRuleModel]())
}

func (errorTrackingSeverityRuleOps) ResourceName() string {
	return "error_tracking_severity_rule"
}

func (errorTrackingSeverityRuleOps) Schema() schema.Schema {
	attributes := errorTrackingRuleAttributes("Property-group filters evaluated against the event that creates an issue. An empty group matches every exception.")
	attributes["severity"] = schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "Severity to set: `low`, `medium`, `high`, or `critical`.",
		Validators:          []validator.String{stringvalidator.OneOf("low", "medium", "high", "critical")},
	}
	return schema.Schema{
		MarkdownDescription: "Assign a severity to newly created Error Tracking issues. Lower order keys run first, and the first matching rule wins.",
		Attributes:          attributes,
	}
}

func (errorTrackingSeverityRuleOps) BuildCreateRequest(_ context.Context, plan errorTrackingSeverityRuleModel) (httpclient.ErrorTrackingSeverityRuleRequest, diag.Diagnostics) {
	filters := rawFromNormalized(plan.FiltersJSON)
	return httpclient.ErrorTrackingSeverityRuleRequest{Filters: filters, Severity: plan.Severity.ValueString()},
		validateErrorTrackingFilters(string(filters), path.Root("filters_json"))
}

func (o errorTrackingSeverityRuleOps) BuildUpdateRequest(ctx context.Context, plan, _ errorTrackingSeverityRuleModel) (httpclient.ErrorTrackingSeverityRuleRequest, diag.Diagnostics) {
	return o.BuildCreateRequest(ctx, plan)
}

func (errorTrackingSeverityRuleOps) MapResponseToModel(_ context.Context, result httpclient.ErrorTrackingSeverityRule, model *errorTrackingSeverityRuleModel) diag.Diagnostics {
	model.setRuleState(result.ID, result.Filters, result.OrderKey)
	model.Severity = types.StringValue(result.Severity)
	return nil
}
