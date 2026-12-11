package resource

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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

type errorTrackingIssueTagRuleModel struct {
	errorTrackingRuleModel
	Key         types.String `tfsdk:"key"`
	Label       types.String `tfsdk:"label"`
	Description types.String `tfsdk:"description"`
}

type errorTrackingIssueTagRuleOps struct {
	errorTrackingRuleCRUD[errorTrackingIssueTagRuleModel, httpclient.ErrorTrackingIssueTagRuleRequest, httpclient.ErrorTrackingIssueTagRule]
}

func NewErrorTrackingIssueTagRule() resource.Resource {
	ops := errorTrackingIssueTagRuleOps{}
	ops.api = httpclient.NewErrorTrackingRuleClient[httpclient.ErrorTrackingIssueTagRuleRequest, httpclient.ErrorTrackingIssueTagRule]("tag_rules")
	return core.NewGenericResource(ops, core.ProjectScopedImportParser[errorTrackingIssueTagRuleModel]())
}

func (errorTrackingIssueTagRuleOps) ResourceName() string {
	return "error_tracking_issue_tag_rule"
}

func (errorTrackingIssueTagRuleOps) Schema() schema.Schema {
	attributes := errorTrackingRuleAttributes("Property-group filters that select which issues get the tag. Provide at least one event property filter. Groups can be nested one level deep.")
	attributes["key"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Tag key assigned by PostHog. It changes when the rule starts reading a different set of properties.",
	}
	attributes["label"] = schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "Display name of the tag.",
		Validators:          []validator.String{stringvalidator.LengthBetween(1, 128)},
	}
	attributes["description"] = schema.StringAttribute{
		Optional:            true,
		Computed:            true,
		Default:             emptyIssueTagDescription{},
		MarkdownDescription: "Description shown with the tag. Defaults to an empty string.",
		Validators:          []validator.String{stringvalidator.LengthAtMost(1000)},
	}
	return schema.Schema{
		MarkdownDescription: "Apply a tag to matching Error Tracking issues. Issue tags must be available for this project. " +
			"Changing which properties the filters read removes tags applied by the old rule. Destroying the rule removes the tags it applied.",
		Attributes: attributes,
	}
}

func (errorTrackingIssueTagRuleOps) BuildCreateRequest(_ context.Context, plan errorTrackingIssueTagRuleModel) (httpclient.ErrorTrackingIssueTagRuleRequest, diag.Diagnostics) {
	filters := rawFromNormalized(plan.FiltersJSON)
	diags := validateErrorTrackingFilters(string(filters), path.Root("filters_json"))
	label, description := plan.Label.ValueString(), plan.Description.ValueString()
	if label == "" || label != strings.TrimSpace(label) {
		diags.AddAttributeError(path.Root("label"), "Invalid issue tag label", "Use a non-empty label with no leading or trailing whitespace.")
	}
	if description != strings.TrimSpace(description) {
		diags.AddAttributeError(path.Root("description"), "Invalid issue tag description", "Remove leading or trailing whitespace.")
	}
	return httpclient.ErrorTrackingIssueTagRuleRequest{Filters: filters, Label: label, Description: description}, diags
}

func (o errorTrackingIssueTagRuleOps) BuildUpdateRequest(ctx context.Context, plan, state errorTrackingIssueTagRuleModel) (httpclient.ErrorTrackingIssueTagRuleRequest, diag.Diagnostics) {
	input, diags := o.BuildCreateRequest(ctx, plan)
	sameFilters, comparisonDiags := plan.FiltersJSON.StringSemanticEquals(ctx, state.FiltersJSON)
	diags.Append(comparisonDiags...)
	if sameFilters {
		input.Filters = nil
	}
	return input, diags
}

func (errorTrackingIssueTagRuleOps) MapResponseToModel(ctx context.Context, result httpclient.ErrorTrackingIssueTagRule, model *errorTrackingIssueTagRuleModel) diag.Diagnostics {
	configured := model.FiltersJSON
	model.setRuleState(result.ID, result.Filters, result.OrderKey)
	model.Key = types.StringValue(result.Key)
	model.Label = types.StringValue(result.Label)
	model.Description = types.StringValue(result.Description)

	if !core.IsKnown(configured) {
		return nil
	}
	normalized, err := normalizeIssueTagFilters(rawFromNormalized(configured))
	if err != nil {
		return nil
	}
	// Keep the configured JSON only if the API returned the same filters with its defaults applied.
	same, diags := model.FiltersJSON.StringSemanticEquals(ctx, core.NewNormalizedJSONValue(string(normalized)))
	if same {
		model.FiltersJSON = configured
	}
	return diags
}

func normalizeIssueTagFilters(raw json.RawMessage) (json.RawMessage, error) {
	var entry map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, err
	}
	if valuesJSON, ok := entry["values"]; ok {
		var values []json.RawMessage
		if err := json.Unmarshal(valuesJSON, &values); err != nil {
			return nil, err
		}
		for i, value := range values {
			normalized, err := normalizeIssueTagFilters(value)
			if err != nil {
				return nil, err
			}
			values[i] = normalized
		}
		encoded, err := json.Marshal(values)
		if err != nil {
			return nil, err
		}
		entry["values"] = encoded
	} else if entry != nil {
		if _, ok := entry["type"]; !ok {
			entry["type"] = json.RawMessage(`"event"`)
		}
		if _, ok := entry["operator"]; !ok {
			entry["operator"] = json.RawMessage(`"exact"`)
		}
		for key, value := range entry {
			if string(value) == "null" {
				delete(entry, key)
			}
		}
	}
	return json.Marshal(entry)
}

type emptyIssueTagDescription struct{}

func (emptyIssueTagDescription) Description(context.Context) string {
	return "Use an empty description."
}

func (d emptyIssueTagDescription) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (emptyIssueTagDescription) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue("")
}
