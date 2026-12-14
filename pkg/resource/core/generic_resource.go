package core

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/posthog/terraform-provider/pkg/data"
	"github.com/posthog/terraform-provider/pkg/httpclient"
)

type ProviderDefaults struct {
	ProjectID      string
	OrganizationID string
}

// ImportIDParser parses an import ID string and returns a model with the appropriate IDs set.
// This allows different resources to use different import ID formats.
type ImportIDParser[TFModel Identifiable] func(importID string, defaults ProviderDefaults) (TFModel, error)

// ResourceOperations defines the resource-specific operations that must be provided.
// This interface bridges the generic CRUD flow and resource-specific logic.
type ResourceOperations[TFModel Identifiable, APIRequest, APIResponse any] interface {
	ResourceName() string
	Schema() schema.Schema

	// BuildCreateRequest converts the plan model to an API request for creation.
	BuildCreateRequest(ctx context.Context, model TFModel) (APIRequest, diag.Diagnostics)

	// BuildUpdateRequest converts the plan model to an API request for update.
	// Both plan and current state are provided in case differential updates are needed.
	BuildUpdateRequest(ctx context.Context, plan, state TFModel) (APIRequest, diag.Diagnostics)

	// MapResponseToModel maps an API response to the Terraform resource model.
	MapResponseToModel(ctx context.Context, resp APIResponse, model *TFModel) diag.Diagnostics

	Create(ctx context.Context, client httpclient.PosthogClient, model TFModel, req APIRequest) (APIResponse, error)
	Read(ctx context.Context, client httpclient.PosthogClient, model TFModel) (APIResponse, httpclient.HTTPStatusCode, error)
	Update(ctx context.Context, client httpclient.PosthogClient, model TFModel, req APIRequest) (APIResponse, httpclient.HTTPStatusCode, error)
	Delete(ctx context.Context, client httpclient.PosthogClient, model TFModel) (httpclient.HTTPStatusCode, error)
}

// ResourcePlanModifier is an optional interface. If the ops struct implements it,
// GenericResource delegates ModifyPlan calls to it.
type ResourcePlanModifier interface {
	ModifyResourcePlan(context.Context, resource.ModifyPlanRequest, *resource.ModifyPlanResponse)
}

// ResourceStateMover is an optional interface. If the ops struct implements it, GenericResource
// accepts `moved` blocks from the resource types its movers handle. Terraform does not configure
// the provider before a move, so a mover cannot call the API. It works from the source state alone.
type ResourceStateMover interface {
	StateMovers() []resource.StateMover
}

// ConfigAwareOps is an optional interface for resources with write-only attributes. Terraform
// leaves their values out of the plan and state, so only the configuration holds them. After
// building a create or update request, GenericResource passes the configuration to ApplyConfig to
// add them to the request. state is nil on create.
type ConfigAwareOps[TFModel, APIRequest any] interface {
	ApplyConfig(ctx context.Context, config TFModel, state *TFModel, request *APIRequest) diag.Diagnostics
}

// ManagedReadMarker is an optional interface for resources whose reads PostHog uses to mark the
// object as managed by Terraform (alerts). GenericResource then sends
// httpclient.ManagedReadHeader on the reads that belong to an import, so a planned import that is
// never applied does not mark the object.
type ManagedReadMarker interface {
	MarksManagedOnRead()
}

// unconfirmedImportKey is the private state key ImportState sets for a ManagedReadMarker. The Read
// that follows the import in the same run sees it, skips the mark, and clears it. Terraform saves
// the private state Read returns, so the key must not outlive that Read: a later read would also
// skip the mark.
const unconfirmedImportKey = "unconfirmed_import"

// GenericResource implements resource.Resource using the provided operations.
type GenericResource[TFModel Identifiable, APIRequest, APIResponse any] struct {
	client       httpclient.PosthogClient
	defaults     ProviderDefaults
	ops          ResourceOperations[TFModel, APIRequest, APIResponse]
	importParser ImportIDParser[TFModel]
}

var (
	_ resource.Resource                = (*GenericResource[Identifiable, any, any])(nil)
	_ resource.ResourceWithImportState = (*GenericResource[Identifiable, any, any])(nil)
	_ resource.ResourceWithModifyPlan  = (*GenericResource[Identifiable, any, any])(nil)
	_ resource.ResourceWithMoveState   = (*GenericResource[Identifiable, any, any])(nil)
)

func NewGenericResource[TFModel Identifiable, APIRequest, APIResponse any](
	ops ResourceOperations[TFModel, APIRequest, APIResponse],
	importParser ImportIDParser[TFModel],
) resource.Resource {
	return &GenericResource[TFModel, APIRequest, APIResponse]{
		ops:          ops,
		importParser: importParser,
	}
}

func (r *GenericResource[TFModel, APIRequest, APIResponse]) Metadata(
	ctx context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = fmt.Sprintf("%s_%s", req.ProviderTypeName,
		strings.ReplaceAll(strings.ToLower(r.ops.ResourceName()), " ", "_"),
	)
}

func (r *GenericResource[TFModel, APIRequest, APIResponse]) Schema(
	ctx context.Context,
	req resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = r.ops.Schema()
}

func (r *GenericResource[TFModel, APIRequest, APIResponse]) Configure(
	ctx context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}

	providerData, ok := req.ProviderData.(data.ProviderData)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected ProviderData, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = providerData.Client
	r.defaults = ProviderDefaults{
		ProjectID:      providerData.DefaultProjectID,
		OrganizationID: providerData.DefaultOrganizationID,
	}
}

// initializeScope sets provider defaults on the model's embedded structs and
// populates the state fields. Call once early in each CRUD operation.
func (r *GenericResource[TFModel, APIRequest, APIResponse]) initializeScope(model *TFModel) {
	if init, ok := any(model).(ProjectIDInitializer); ok {
		init.InitializeProjectID(r.defaults.ProjectID)
	}
	if init, ok := any(model).(OrganizationIDInitializer); ok {
		init.InitializeOrganizationID(r.defaults.OrganizationID)
	}
}

func (r *GenericResource[TFModel, APIRequest, APIResponse]) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var plan TFModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build request using resource-specific logic
	request, diags := r.ops.BuildCreateRequest(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.applyConfig(ctx, req.Config, nil, &request)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, fmt.Sprintf("Creating PostHog %s", r.ops.ResourceName()))

	r.initializeScope(&plan)
	response, err := r.ops.Create(ctx, r.client, plan, request)
	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error creating %s", r.ops.ResourceName()),
			err.Error(),
		)
		return
	}

	// Map response to state using resource-specific logic
	resp.Diagnostics.Append(r.ops.MapResponseToModel(ctx, response, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, fmt.Sprintf("Created PostHog %s", r.ops.ResourceName()), map[string]any{
		"id": plan.GetID(),
	})

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *GenericResource[TFModel, APIRequest, APIResponse]) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var state TFModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !state.HasValidID() {
		resp.State.RemoveResource(ctx)
		return
	}

	tflog.Debug(ctx, fmt.Sprintf("Reading PostHog %s", r.ops.ResourceName()), map[string]any{
		"id": state.GetID(),
	})

	readCtx := ctx
	if r.marksManagedOnRead() {
		unconfirmed, diags := req.Private.GetKey(ctx, unconfirmedImportKey)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		if unconfirmed != nil {
			readCtx = httpclient.WithManagedReadSkip(ctx)
			resp.Diagnostics.Append(resp.Private.SetKey(ctx, unconfirmedImportKey, nil)...)
			if resp.Diagnostics.HasError() {
				return
			}
		}
	}

	r.initializeScope(&state)
	response, statusCode, err := r.ops.Read(readCtx, r.client, state)
	if err != nil {
		if statusCode == http.StatusNotFound && holdsLegacyOrganizationID(&state) {
			r.addLegacyOrganizationNotFoundError(&resp.Diagnostics, state)
			return
		}
		if statusCode == http.StatusNotFound {
			tflog.Warn(ctx, "Resource not found, removing from state", map[string]any{"id": state.GetID()})
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error reading %s", r.ops.ResourceName()),
			err.Error(),
		)
		return
	}

	// Map response to state using resource-specific logic
	resp.Diagnostics.Append(r.ops.MapResponseToModel(ctx, response, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *GenericResource[TFModel, APIRequest, APIResponse]) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var plan, state TFModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !state.HasValidID() {
		resp.Diagnostics.AddError("Invalid resource ID", "Resource ID is absent in state")
		return
	}

	tflog.Debug(ctx, fmt.Sprintf("Updating PostHog %s", r.ops.ResourceName()), map[string]any{
		"id": state.GetID(),
	})

	// Set provider defaults on embedded structs (use state for project_id as it shouldn't change)
	r.initializeScope(&state)
	r.initializeScope(&plan)
	legacyOrganization := holdsLegacyOrganizationID(&state)
	replaceLegacyOrganizationIDFromPlan(&state, &plan)
	if legacyOrganization && effectiveOrganizationID(&state) == "" {
		resp.Diagnostics.AddError(
			"Missing organization_id",
			fmt.Sprintf(`%s %s still holds organization_id "@current", and neither the resource nor the provider sets organization_id. `+
				"Set the provider's organization_id (or POSTHOG_ORGANIZATION_ID) to the organization's UUID, or set organization_id on the resource.",
				r.ops.ResourceName(), state.GetID()),
		)
		return
	}

	// Build request using resource-specific logic
	request, diags := r.ops.BuildUpdateRequest(ctx, plan, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.applyConfig(ctx, req.Config, &state, &request)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Use state's project_id for the API call (shouldn't change during update)
	response, statusCode, err := r.ops.Update(ctx, r.client, state, request)
	if err != nil {
		if statusCode == http.StatusNotFound && legacyOrganization {
			r.addLegacyOrganizationNotFoundError(&resp.Diagnostics, state)
			return
		}
		if statusCode == http.StatusNotFound {
			tflog.Warn(ctx, "Resource not found during update, removing from state", map[string]any{"id": state.GetID()})
			resp.Diagnostics.AddWarning(
				"Resource not found",
				fmt.Sprintf("%s with ID %s was deleted externally and will be recreated.", r.ops.ResourceName(), state.GetID()),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error updating %s", r.ops.ResourceName()),
			err.Error(),
		)
		return
	}

	// Map response to state using resource-specific logic
	resp.Diagnostics.Append(r.ops.MapResponseToModel(ctx, response, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, fmt.Sprintf("Updated PostHog %s", r.ops.ResourceName()), map[string]any{
		"id": plan.GetID(),
	})

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *GenericResource[TFModel, APIRequest, APIResponse]) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var state TFModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !state.HasValidID() {
		resp.Diagnostics.AddError("Invalid resource ID", "Resource ID is absent in state")
		return
	}

	tflog.Debug(ctx, fmt.Sprintf("Deleting PostHog %s", r.ops.ResourceName()), map[string]any{
		"id": state.GetID(),
	})

	r.initializeScope(&state)
	statusCode, err := r.ops.Delete(ctx, r.client, state)
	if err != nil {
		if statusCode == http.StatusNotFound && holdsLegacyOrganizationID(&state) {
			r.addLegacyOrganizationNotFoundError(&resp.Diagnostics, state)
			return
		}
		if statusCode == http.StatusNotFound {
			tflog.Warn(ctx, "Resource already deleted, removing from state", map[string]any{"id": state.GetID()})
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error deleting %s", r.ops.ResourceName()),
			err.Error(),
		)
		return
	}

	tflog.Debug(ctx, fmt.Sprintf("Deleted PostHog %s", r.ops.ResourceName()), map[string]any{
		"id": state.GetID(),
	})
}

// addLegacyOrganizationNotFoundError reports a 404 for a resource whose state held the retired
// "@current" alias. That alias named whichever organization the user last opened in the app, so
// the resource may live in another organization than the one looked up. Removing it from state
// would make the next apply create a duplicate there, so the operation fails instead.
func (r *GenericResource[TFModel, APIRequest, APIResponse]) addLegacyOrganizationNotFoundError(diags *diag.Diagnostics, model TFModel) {
	diags.AddError(
		fmt.Sprintf("%s not found in organization %s", r.ops.ResourceName(), effectiveOrganizationID(&model)),
		fmt.Sprintf(`%s %s was not found in organization %s. Its state holds organization_id "@current", which PostHog resolved to the organization last opened in the app, so it may belong to another organization. `+
			"If it does, set organization_id on the resource to that organization's UUID and run `terraform apply -refresh=false` once to record it. "+
			"If it was deleted, remove it from state with `terraform state rm`.",
			r.ops.ResourceName(), model.GetID(), effectiveOrganizationID(&model)),
	)
}

func (r *GenericResource[TFModel, APIRequest, APIResponse]) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	state, err := r.importParser(req.ID, r.defaults)
	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error importing %s", r.ops.ResourceName()),
			err.Error(),
		)
		return
	}

	readCtx := ctx
	if r.marksManagedOnRead() {
		readCtx = httpclient.WithManagedReadSkip(ctx)
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, unconfirmedImportKey, []byte("true"))...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	response, _, err := r.ops.Read(readCtx, r.client, state)
	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error reading %s during import", r.ops.ResourceName()),
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(r.ops.MapResponseToModel(ctx, response, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// MoveState returns no movers unless the ops struct implements ResourceStateMover, and Terraform
// then refuses a `moved` block into this type as it would for a resource without MoveState.
func (r *GenericResource[TFModel, APIRequest, APIResponse]) MoveState(ctx context.Context) []resource.StateMover {
	mover, ok := any(r.ops).(ResourceStateMover)
	if !ok {
		return nil
	}
	return mover.StateMovers()
}

func (r *GenericResource[TFModel, APIRequest, APIResponse]) applyConfig(ctx context.Context, config tfsdk.Config, state *TFModel, request *APIRequest) diag.Diagnostics {
	ops, ok := any(r.ops).(ConfigAwareOps[TFModel, APIRequest])
	if !ok {
		return nil
	}

	var model TFModel
	diags := config.Get(ctx, &model)
	if diags.HasError() {
		return diags
	}
	diags.Append(ops.ApplyConfig(ctx, model, state, request)...)
	return diags
}

func (r *GenericResource[TFModel, APIRequest, APIResponse]) marksManagedOnRead() bool {
	_, ok := any(r.ops).(ManagedReadMarker)
	return ok
}

func (r *GenericResource[TFModel, APIRequest, APIResponse]) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if pm, ok := any(r.ops).(ResourcePlanModifier); ok {
		pm.ModifyResourcePlan(ctx, req, resp)
	}
}
