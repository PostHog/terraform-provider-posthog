package resource

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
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

var assignmentRoleID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type errorTrackingAssignmentRuleModel struct {
	errorTrackingRuleModel
	AssigneeUserID types.Int64  `tfsdk:"assignee_user_id"`
	AssigneeRoleID types.String `tfsdk:"assignee_role_id"`
}

type errorTrackingAssignmentRuleOps struct {
	errorTrackingRuleCRUD[errorTrackingAssignmentRuleModel, httpclient.ErrorTrackingAssignmentRuleRequest, httpclient.ErrorTrackingAssignmentRule]
}

func NewErrorTrackingAssignmentRule() resource.Resource {
	ops := errorTrackingAssignmentRuleOps{}
	ops.api = httpclient.NewErrorTrackingRuleClient[httpclient.ErrorTrackingAssignmentRuleRequest, httpclient.ErrorTrackingAssignmentRule]("assignment_rules")
	return core.NewGenericResource(ops, core.ProjectScopedImportParser[errorTrackingAssignmentRuleModel]())
}

func (errorTrackingAssignmentRuleOps) ResourceName() string {
	return "error_tracking_assignment_rule"
}

func (errorTrackingAssignmentRuleOps) Schema() schema.Schema {
	attributes := errorTrackingRuleAttributes("Property-group filters that select which exceptions this rule assigns. An empty group matches every exception.")
	attributes["assignee_user_id"] = schema.Int64Attribute{
		Optional:            true,
		MarkdownDescription: "Numeric PostHog user ID. Set exactly one of `assignee_user_id` and `assignee_role_id`.",
		Validators: []validator.Int64{
			int64validator.AtLeast(1),
			int64validator.ExactlyOneOf(path.MatchRoot("assignee_role_id")),
		},
	}
	attributes["assignee_role_id"] = schema.StringAttribute{
		Optional:            true,
		MarkdownDescription: "PostHog role UUID. Set exactly one of `assignee_user_id` and `assignee_role_id`.",
		Validators: []validator.String{
			stringvalidator.RegexMatches(assignmentRoleID, "Use a lowercase role UUID."),
			stringvalidator.ExactlyOneOf(path.MatchRoot("assignee_user_id")),
		},
	}
	return schema.Schema{
		MarkdownDescription: "Automatically assign matching Error Tracking issues to a user or role. Lower order keys run first, and the first matching rule wins.",
		Attributes:          attributes,
	}
}

func (errorTrackingAssignmentRuleOps) BuildCreateRequest(_ context.Context, plan errorTrackingAssignmentRuleModel) (httpclient.ErrorTrackingAssignmentRuleRequest, diag.Diagnostics) {
	filters := rawFromNormalized(plan.FiltersJSON)
	diags := validateErrorTrackingFilters(string(filters), path.Root("filters_json"))
	input := httpclient.ErrorTrackingAssignmentRuleRequest{Filters: filters}
	hasUser, hasRole := core.IsKnown(plan.AssigneeUserID), core.IsKnown(plan.AssigneeRoleID)
	switch {
	case hasUser == hasRole:
		diags.AddError("Invalid assignee", "Set exactly one of assignee_user_id and assignee_role_id.")
	case hasUser:
		input.Assignee = httpclient.ErrorTrackingRuleAssignee{Type: "user", ID: json.RawMessage(strconv.FormatInt(plan.AssigneeUserID.ValueInt64(), 10))}
	case hasRole:
		input.Assignee = httpclient.ErrorTrackingRuleAssignee{Type: "role", ID: json.RawMessage(strconv.Quote(plan.AssigneeRoleID.ValueString()))}
	}
	return input, diags
}

func (o errorTrackingAssignmentRuleOps) BuildUpdateRequest(ctx context.Context, plan, _ errorTrackingAssignmentRuleModel) (httpclient.ErrorTrackingAssignmentRuleRequest, diag.Diagnostics) {
	return o.BuildCreateRequest(ctx, plan)
}

func (errorTrackingAssignmentRuleOps) MapResponseToModel(_ context.Context, result httpclient.ErrorTrackingAssignmentRule, model *errorTrackingAssignmentRuleModel) diag.Diagnostics {
	model.setRuleState(result.ID, result.Filters, result.OrderKey)
	model.AssigneeUserID = types.Int64Null()
	model.AssigneeRoleID = types.StringNull()
	var diags diag.Diagnostics
	if result.Assignee == nil {
		return diags
	}
	switch result.Assignee.Type {
	case "user":
		var id int64
		if err := json.Unmarshal(result.Assignee.ID, &id); err != nil || id <= 0 {
			diags.AddError("Invalid PostHog assignee", "The assignment rule API did not return a numeric user ID.")
		} else {
			model.AssigneeUserID = types.Int64Value(id)
		}
	case "role":
		var id string
		if err := json.Unmarshal(result.Assignee.ID, &id); err != nil || !assignmentRoleID.MatchString(id) {
			diags.AddError("Invalid PostHog assignee", "The assignment rule API did not return a role UUID.")
		} else {
			model.AssigneeRoleID = types.StringValue(id)
		}
	default:
		diags.AddError("Invalid PostHog assignee", "The assignment rule API did not return a user or role.")
	}
	return diags
}
