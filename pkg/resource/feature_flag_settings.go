package resource

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/posthog/terraform-provider/pkg/httpclient"
	"github.com/posthog/terraform-provider/pkg/resource/core"
)

// applyFeatureFlagSettings copies the flag settings the model knows into req. Omitted and unknown
// settings are left out of the request, so PostHog keeps its values for them.
func applyFeatureFlagSettings(ctx context.Context, model FeatureFlagTFModel, req *httpclient.FeatureFlagRequest) diag.Diagnostics {
	var diags diag.Diagnostics
	if core.IsKnown(model.EvaluationRuntime) {
		req.EvaluationRuntime = model.EvaluationRuntime.ValueStringPointer()
	}
	if core.IsKnown(model.BucketingIdentifier) {
		req.BucketingIdentifier = model.BucketingIdentifier.ValueStringPointer()
	}
	if core.IsKnown(model.Archived) {
		req.Archived = model.Archived.ValueBoolPointer()
	}
	if core.IsKnown(model.IsRemoteConfiguration) {
		req.IsRemoteConfiguration = model.IsRemoteConfiguration.ValueBoolPointer()
	}
	if core.IsKnown(model.EvaluationContexts) {
		// An empty set is sent as [] so it clears the flag's contexts.
		contexts := []string{}
		diags.Append(model.EvaluationContexts.ElementsAs(ctx, &contexts, false)...)
		req.EvaluationContexts = &contexts
	}
	if core.IsKnown(model.Tags) {
		// Likewise, `tags = []` removes the flag's tags.
		tags := []string{}
		diags.Append(model.Tags.ElementsAs(ctx, &tags, false)...)
		req.Tags = &tags
	}
	return diags
}

// checkEvaluationContextsApplied reports when PostHog accepted a create or update but kept the
// flag's previous evaluation contexts. PostHog skips them without an error unless evaluation
// contexts are enabled for the organization, which otherwise surfaces only as Terraform's
// generic "Provider produced inconsistent result after apply".
func checkEvaluationContextsApplied(req httpclient.FeatureFlagRequest, flag httpclient.FeatureFlag) error {
	if req.EvaluationContexts == nil {
		return nil
	}
	requested := slices.Sorted(slices.Values(*req.EvaluationContexts))
	applied := slices.Sorted(slices.Values(flag.EvaluationContexts))
	if slices.Equal(requested, applied) {
		return nil
	}
	return fmt.Errorf("PostHog did not apply evaluation_contexts (requested %q, the flag has %q); PostHog ignores evaluation contexts unless the feature is enabled for your organization", requested, applied)
}

// canonicalNameValidator rejects a name that PostHog would store lowercased and
// trimmed, such as a feature flag's evaluation context or a workflow's tag, because
// the stored name could never match the configuration.
type canonicalNameValidator struct {
	summary string // Diagnostic summary, such as "Invalid tag".
	names   string // What the values are, such as "Tags".
}

func (v canonicalNameValidator) Description(context.Context) string {
	return v.names + " must be lowercase without surrounding whitespace."
}

func (v canonicalNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v canonicalNameValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	if value != strings.ToLower(strings.TrimSpace(value)) {
		resp.Diagnostics.AddAttributeError(req.Path, v.summary, v.Description(ctx))
	}
}

func validateRemoteConfigurationCreate(plan FeatureFlagTFModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if !plan.IsRemoteConfiguration.ValueBool() {
		return diags
	}
	if core.IsKnown(plan.RolloutPercentage) && plan.RolloutPercentage.ValueInt64() == 0 {
		diags.AddAttributeError(path.Root("rollout_percentage"), "Invalid remote configuration rollout", "PostHog changes a zero rollout to 100 when creating remote configuration. Omit rollout_percentage or set a nonzero percentage.")
	}
	if plan.Filters.IsNull() || plan.Filters.IsUnknown() {
		return diags
	}
	var filters map[string]interface{}
	if json.Unmarshal([]byte(plan.Filters.ValueString()), &filters) != nil {
		return diags // The JSON type reports malformed JSON.
	}
	groups, _ := filters["groups"].([]interface{})
	valid := len(groups) > 0
	for index, group := range groups {
		condition, _ := group.(map[string]interface{})
		percentage, ok := condition["rollout_percentage"].(float64)
		// Both configured values must survive the API response unchanged.
		if index == 0 && core.IsKnown(plan.RolloutPercentage) && percentage != float64(plan.RolloutPercentage.ValueInt64()) {
			valid = false
		}
		if !ok || percentage == 0 {
			valid = false
		}
	}
	if !valid {
		diags.AddAttributeError(path.Root("filters"), "Invalid remote configuration filters", "On creation, omit filters to use PostHog's default, or include groups with explicit nonzero rollout_percentage values (typically 100). If top-level rollout_percentage is also configured, it must match the first group.")
	}
	return diags
}
