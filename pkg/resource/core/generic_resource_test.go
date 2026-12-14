package core

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/posthog/terraform-provider/pkg/httpclient"
)

type writeOnlyModel struct {
	BaseStringIdentifiable
	Secret types.String `tfsdk:"secret"`
}

// writeOnlyOps fails to build every request, and records whether ApplyConfig ran.
type writeOnlyOps struct{ configApplied *bool }

var errNotCalled = errors.New("the API is not called when the request cannot be built")

func (writeOnlyOps) ResourceName() string { return "test" }

func (writeOnlyOps) Schema() schema.Schema {
	return schema.Schema{Attributes: map[string]schema.Attribute{
		"id":     schema.StringAttribute{Computed: true},
		"secret": schema.StringAttribute{Optional: true},
	}}
}

func (writeOnlyOps) BuildCreateRequest(context.Context, writeOnlyModel) (string, diag.Diagnostics) {
	return "", diag.Diagnostics{diag.NewErrorDiagnostic("Invalid request", "")}
}

func (o writeOnlyOps) BuildUpdateRequest(ctx context.Context, plan, _ writeOnlyModel) (string, diag.Diagnostics) {
	return o.BuildCreateRequest(ctx, plan)
}

func (o writeOnlyOps) ApplyConfig(context.Context, writeOnlyModel, *writeOnlyModel, *string) diag.Diagnostics {
	*o.configApplied = true
	return nil
}

func (writeOnlyOps) MapResponseToModel(context.Context, string, *writeOnlyModel) diag.Diagnostics {
	return nil
}

func (writeOnlyOps) Create(context.Context, httpclient.PosthogClient, writeOnlyModel, string) (string, error) {
	return "", errNotCalled
}

func (writeOnlyOps) Read(context.Context, httpclient.PosthogClient, writeOnlyModel) (string, httpclient.HTTPStatusCode, error) {
	return "", 0, errNotCalled
}

func (writeOnlyOps) Update(context.Context, httpclient.PosthogClient, writeOnlyModel, string) (string, httpclient.HTTPStatusCode, error) {
	return "", 0, errNotCalled
}

func (writeOnlyOps) Delete(context.Context, httpclient.PosthogClient, writeOnlyModel) (httpclient.HTTPStatusCode, error) {
	return 0, errNotCalled
}

// When the request cannot be built, the write-only values are not added to it: ApplyConfig
// could only report the same problem again.
func TestGenericResourceSkipsApplyConfigWhenTheRequestFails(t *testing.T) {
	ctx := context.Background()
	ops := writeOnlyOps{configApplied: new(bool)}
	r := NewGenericResource[writeOnlyModel, string, string](ops, nil)

	model := writeOnlyModel{BaseStringIdentifiable{ID: types.StringValue("1")}, types.StringValue("s3cret")}
	plan := tfsdk.Plan{Schema: ops.Schema()}
	require.False(t, plan.Set(ctx, model).HasError())
	state := tfsdk.State{Schema: ops.Schema()}
	require.False(t, state.Set(ctx, model).HasError())

	created := &resource.CreateResponse{}
	r.Create(ctx, resource.CreateRequest{Plan: plan, Config: tfsdk.Config(plan)}, created)
	updated := &resource.UpdateResponse{}
	r.Update(ctx, resource.UpdateRequest{Plan: plan, Config: tfsdk.Config(plan), State: state}, updated)

	for name, diags := range map[string]diag.Diagnostics{"create": created.Diagnostics, "update": updated.Diagnostics} {
		require.Len(t, diags.Errors(), 1, name)
		assert.Equal(t, "Invalid request", diags.Errors()[0].Summary(), name)
	}
	assert.False(t, *ops.configApplied)
}
