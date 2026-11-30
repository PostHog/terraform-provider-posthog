package resource

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/posthog/terraform-provider/pkg/resource/core"
)

type errorTrackingRuleModel struct {
	core.BaseStringIdentifiable
	core.BaseProjectID
	FiltersJSON core.NormalizedJSON `tfsdk:"filters_json"`
	OrderKey    types.Int64         `tfsdk:"order_key"`
}

func (m *errorTrackingRuleModel) setRuleState(id string, filters json.RawMessage, orderKey int64) {
	m.ID = types.StringValue(id)
	m.FiltersJSON = core.NewNormalizedJSONValue(string(filters))
	m.OrderKey = types.Int64Value(orderKey)
}

func errorTrackingRuleAttributes(filtersDescription string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Rule ID (UUID).",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"project_id": core.ProjectIDSchemaAttribute(),
		"filters_json": schema.StringAttribute{
			Required:            true,
			CustomType:          core.NormalizedJSONType{},
			MarkdownDescription: filtersDescription,
			Validators:          []validator.String{errorTrackingFilterGroupValidator{}},
		},
		"order_key": schema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Current evaluation order. Change the order in PostHog.",
		},
	}
}

type errorTrackingFilterGroupValidator struct{}

func (errorTrackingFilterGroupValidator) Description(context.Context) string {
	return "Use a JSON object with type AND or OR and a values array."
}

func (v errorTrackingFilterGroupValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v errorTrackingFilterGroupValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !core.IsKnown(req.ConfigValue) {
		return
	}
	var group struct {
		Type   string            `json:"type"`
		Values []json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &group); err != nil ||
		(group.Type != "AND" && group.Type != "OR") || group.Values == nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid filter group", v.Description(ctx))
	}
}
