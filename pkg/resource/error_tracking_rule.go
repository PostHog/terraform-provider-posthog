package resource

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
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
	return "Use a JSON object with type AND or OR and a values array. Each property filter must have a non-empty key."
}

func (v errorTrackingFilterGroupValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (errorTrackingFilterGroupValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if core.IsKnown(req.ConfigValue) {
		resp.Diagnostics.Append(validateErrorTrackingFilters(req.ConfigValue.ValueString(), req.Path)...)
	}
}

func validateErrorTrackingFilters(filters string, attrPath path.Path) diag.Diagnostics {
	var diags diag.Diagnostics
	if err := validateErrorTrackingFilterEntry(json.RawMessage(filters), attrPath.String(), true); err != nil {
		diags.AddAttributeError(attrPath, "Invalid filter group", err.Error())
	}
	return diags
}

func validateErrorTrackingFilterEntry(raw json.RawMessage, location string, root bool) error {
	var entry map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entry); err != nil || entry == nil {
		return fmt.Errorf("%s must be a JSON object", location)
	}

	var kind string
	if rawType, ok := entry["type"]; ok {
		if err := json.Unmarshal(rawType, &kind); err != nil {
			return fmt.Errorf("%s.type must be a string", location)
		}
	}
	valuesJSON, hasValues := entry["values"]
	if root || hasValues || kind == "AND" || kind == "OR" {
		if kind != "AND" && kind != "OR" {
			return fmt.Errorf("%s.type must be AND or OR", location)
		}
		var values []json.RawMessage
		if err := json.Unmarshal(valuesJSON, &values); err != nil || values == nil {
			return fmt.Errorf("%s.values must be an array", location)
		}
		for i, value := range values {
			if err := validateErrorTrackingFilterEntry(value, fmt.Sprintf("%s.values[%d]", location, i), false); err != nil {
				return err
			}
		}
		return nil
	}

	// PostHog can interpret a group of keyless entries as a match-all rule.
	var key string
	if err := json.Unmarshal(entry["key"], &key); err != nil || strings.TrimSpace(key) == "" {
		return fmt.Errorf("%s.key must be a non-empty string", location)
	}
	return nil
}
