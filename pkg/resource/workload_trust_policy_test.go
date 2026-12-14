package resource

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/posthog/terraform-provider/pkg/httpclient"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkloadTrustPolicyMapResponse(t *testing.T) {
	// Fields the resource does not manage must not break decoding.
	var response httpclient.WorkloadTrustPolicy
	require.NoError(t, json.Unmarshal([]byte(`{
		"id": "01900000-0000-7000-8000-0000000000b1",
		"name": "Deploy",
		"issuer": "https://token.actions.githubusercontent.com",
		"provider": "github_actions",
		"subject": "123456789",
		"subject_name": "example/app",
		"conditions": {},
		"scopes": ["feature_flag:write", "error_tracking:write"],
		"enabled": false,
		"service_account": {"id": "01900000-0000-7000-8000-0000000000c1"},
		"claim_labels": {"subject": "Repository ID"}
	}`), &response))

	var model WorkloadTrustPolicyResourceTFModel
	diags := WorkloadTrustPolicyOps{}.MapResponseToModel(context.Background(), response, &model)
	require.False(t, diags.HasError(), diags)

	assert.Equal(t, "01900000-0000-7000-8000-0000000000c1", model.ServiceAccountID.ValueString())
	assert.False(t, model.Enabled.ValueBool())
	assert.False(t, model.Conditions.IsNull(), "no conditions reads as an empty map, matching the schema default")
	assert.Empty(t, model.Conditions.Elements())
	assert.Len(t, model.Scopes.Elements(), 2)
	assert.True(t, model.CreatedAt.IsNull())
}

func TestWorkloadTrustPolicyMapResponseWithoutServiceAccount(t *testing.T) {
	var response httpclient.WorkloadTrustPolicy
	require.NoError(t, json.Unmarshal([]byte(`{"id": "01900000-0000-7000-8000-0000000000b1", "scopes": ["insight:read"]}`), &response))

	var model WorkloadTrustPolicyResourceTFModel
	diags := WorkloadTrustPolicyOps{}.MapResponseToModel(context.Background(), response, &model)
	require.False(t, diags.HasError(), diags)

	assert.True(t, model.ServiceAccountID.IsNull())
}

func TestWorkloadTrustPolicyConditionValues(t *testing.T) {
	for name, tc := range map[string]struct {
		value attr.Value
		valid bool
	}{
		"one character":  {types.StringValue("a"), true},
		"200 characters": {types.StringValue(strings.Repeat("é", 200)), true},
		"unknown":        {types.StringUnknown(), true},
		"null":           {types.StringNull(), false},
		"empty":          {types.StringValue(""), false},
		"201 characters": {types.StringValue(strings.Repeat("a", 201)), false},
	} {
		t.Run(name, func(t *testing.T) {
			var resp validator.MapResponse
			conditionValuesValidator{}.ValidateMap(context.Background(), validator.MapRequest{
				Path:        path.Root("conditions"),
				ConfigValue: types.MapValueMust(types.StringType, map[string]attr.Value{"environment": tc.value}),
			}, &resp)
			assert.Equal(t, tc.valid, !resp.Diagnostics.HasError(), resp.Diagnostics)
		})
	}
}

func TestWorkloadTrustPolicyNeverWrites(t *testing.T) {
	ops := WorkloadTrustPolicyOps{}
	ctx := context.Background()
	var model WorkloadTrustPolicyResourceTFModel
	// A zero client would panic if any of these sent a request.
	var client httpclient.PosthogClient

	_, diags := ops.BuildCreateRequest(ctx, model)
	assert.True(t, diags.HasError())
	_, diags = ops.BuildUpdateRequest(ctx, model, model)
	assert.True(t, diags.HasError())

	_, err := ops.Create(ctx, client, model, struct{}{})
	assert.Error(t, err)
	_, _, err = ops.Update(ctx, client, model, struct{}{})
	assert.Error(t, err)
	_, err = ops.Delete(ctx, client, model)
	assert.ErrorContains(t, err, "keeps minting tokens while it is enabled")
}
