package resource

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/posthog/terraform-provider/pkg/httpclient"
	"github.com/posthog/terraform-provider/pkg/resource/core"
)

const workflowStatusActive = "active"

var (
	workflowStatuses       = []string{"draft", workflowStatusActive, "archived"}
	workflowExitConditions = []string{
		"exit_on_conversion",
		"exit_on_trigger_not_matched",
		"exit_on_trigger_not_matched_or_conversion",
		"exit_only_at_end",
	}
)

func NewWorkflow() resource.Resource {
	return core.NewGenericResource[WorkflowResourceTFModel, httpclient.WorkflowRequest, httpclient.Workflow](
		WorkflowOps{},
		core.ProjectScopedImportParser[WorkflowResourceTFModel](),
	)
}

type WorkflowResourceTFModel struct {
	core.BaseStringIdentifiable
	core.BaseProjectID
	Name                      types.String        `tfsdk:"name"`
	Description               types.String        `tfsdk:"description"`
	Tags                      types.Set           `tfsdk:"tags"`
	Status                    types.String        `tfsdk:"status"`
	ExitCondition             types.String        `tfsdk:"exit_condition"`
	ActionsJSON               core.NormalizedJSON `tfsdk:"actions_json"`
	EdgesJSON                 core.NormalizedJSON `tfsdk:"edges_json"`
	VariablesJSON             core.NormalizedJSON `tfsdk:"variables_json"`
	ConversionJSON            core.NormalizedJSON `tfsdk:"conversion_json"`
	TriggerMaskingJSON        core.NormalizedJSON `tfsdk:"trigger_masking_json"`
	EmailSendingRateLimitJSON core.NormalizedJSON `tfsdk:"email_sending_rate_limit_json"`
	SensitiveInputsWO         types.String        `tfsdk:"sensitive_inputs_wo"`
	SensitiveInputsWOVersion  types.Int64         `tfsdk:"sensitive_inputs_wo_version"`
	Version                   types.Int64         `tfsdk:"version"`
	CreatedAt                 types.String        `tfsdk:"created_at"`
	UpdatedAt                 types.String        `tfsdk:"updated_at"`
}

type WorkflowOps struct{}

func (o WorkflowOps) ResourceName() string {
	return "workflow"
}

func (o WorkflowOps) Schema() schema.Schema {
	optionalJSON := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional:            true,
			CustomType:          core.NormalizedJSONType{},
			MarkdownDescription: description,
		}
	}

	return schema.Schema{
		MarkdownDescription: "Manage a PostHog workflow: a trigger and the steps that run after it.\n\n" +
			"Changes apply straight to the workflow, not to a draft, so a change to an `active` workflow takes effect immediately. " +
			"Unpublished edits made in the PostHog app are not visible to Terraform, and publishing them later overwrites what Terraform applied.\n\n" +
			"PostHog validates the whole workflow on every write, including a `draft` one. " +
			"The API key needs the `hog_flow:read` and `hog_flow:write` scopes.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UUID of the workflow.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": core.ProjectIDSchemaAttribute(),
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the workflow.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "Description of the workflow.",
			},
			"tags": schema.SetAttribute{
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				Default:             setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
				MarkdownDescription: "Tags, in lowercase.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(lowercaseValidator{}),
				},
			},
			"status": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("draft"),
				MarkdownDescription: "`draft` (does not run), `active` (runs) or `archived`. Defaults to `draft`.",
				Validators: []validator.String{
					stringvalidator.OneOf(workflowStatuses...),
				},
			},
			"exit_condition": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "When a run leaves the workflow: `" + strings.Join(workflowExitConditions, "`, `") + "`. " +
					"PostHog picks `exit_on_conversion` when unset, and overrides this for triggers that run once per row or record.",
				Validators: []validator.String{
					stringvalidator.OneOf(workflowExitConditions...),
				},
			},
			"actions_json": schema.StringAttribute{
				Required:   true,
				CustomType: core.NormalizedJSONType{},
				MarkdownDescription: "JSON array of steps, each with `id`, `name`, `type` and `config`, including exactly one `trigger` step. " +
					"Put secrets in `sensitive_inputs_wo`: anything written here is stored in state.",
				Validators: []validator.String{
					workflowActionsValidator{},
				},
			},
			"edges_json": schema.StringAttribute{
				Required:   true,
				CustomType: core.NormalizedJSONType{},
				MarkdownDescription: "JSON array connecting the steps: `{from, to, type, index}`, where `type` is `continue` or `branch`. " +
					"A `branch` edge needs the `index` of the branch it follows.",
			},
			"variables_json":                optionalJSON("JSON array of workflow variables."),
			"conversion_json":               optionalJSON("JSON object describing the conversion goal: `filters`, `events` and `window`."),
			"trigger_masking_json":          optionalJSON("JSON object limiting how often the trigger fires: `hash`, `ttl` and `threshold`."),
			"email_sending_rate_limit_json": optionalJSON("JSON object limiting email sends: `count`, and `period` set to `minute` or `hour`."),
			"sensitive_inputs_wo": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				WriteOnly: true,
				MarkdownDescription: "Secret step inputs, as JSON shaped `{\"step_id\": {\"input_name\": {\"value\": ...}}}`. " +
					"Write-only: it is never stored in the plan or state, which needs Terraform 1.11 or later. " +
					"It is sent when the workflow is created and when `sensitive_inputs_wo_version` changes, " +
					"so change the version whenever you change this, including when you add an input. " +
					"Removing an input from here does not clear it in PostHog, and PostHog never returns secrets, so Terraform cannot detect one changed elsewhere.",
				Validators: []validator.String{
					stringvalidator.AlsoRequires(path.MatchRoot("sensitive_inputs_wo_version")),
				},
			},
			"sensitive_inputs_wo_version": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Any number. Change it whenever `sensitive_inputs_wo` changes, so that Terraform sends the new value.",
				Validators: []validator.Int64{
					int64validator.AlsoRequires(path.MatchRoot("sensitive_inputs_wo")),
				},
			},
			"version": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Revision number, which PostHog raises when the workflow's content changes.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the workflow was created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the workflow was last changed.",
			},
		},
	}
}

// ModifyResourcePlan checks the secrets against the steps, which needs both
// attributes, and warns before a change to a running workflow.
func (o WorkflowOps) ModifyResourcePlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}

	var config, plan WorkflowResourceTFModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(resp.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if core.IsKnown(config.SensitiveInputsWO) && core.IsKnown(config.ActionsJSON) {
		if _, err := workflowActionsRequest(config.ActionsJSON, config.SensitiveInputsWO); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("sensitive_inputs_wo"), "Invalid sensitive_inputs_wo", err.Error())
		}
	}

	if req.State.Raw.IsNull() || plan.Status.ValueString() != workflowStatusActive {
		return
	}
	var state WorkflowResourceTFModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if state.Status.ValueString() != workflowStatusActive {
		return
	}
	if !plan.ActionsJSON.Equal(state.ActionsJSON) || !plan.EdgesJSON.Equal(state.EdgesJSON) {
		resp.Diagnostics.AddWarning("This changes a running workflow",
			"The new steps take effect as soon as this is applied, including for runs already in progress.")
	}
}

// workflowActionsRequest builds the actions to send, with the secrets merged in.
func workflowActionsRequest(actionsJSON core.NormalizedJSON, secretsJSON types.String) (json.RawMessage, error) {
	actions, err := decodeWorkflowJSON([]byte(actionsJSON.ValueString()))
	if err != nil {
		return nil, fmt.Errorf("actions_json: %w", err)
	}
	if core.IsKnown(secretsJSON) {
		secrets, err := parseWorkflowSecrets(secretsJSON.ValueString())
		if err != nil {
			return nil, err
		}
		if err := mergeWorkflowSecrets(actions, secrets); err != nil {
			return nil, err
		}
	}
	encoded, err := encodeWorkflowJSON(actions)
	return json.RawMessage(encoded), err
}

func (o WorkflowOps) BuildCreateRequest(ctx context.Context, model WorkflowResourceTFModel) (httpclient.WorkflowRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	req := httpclient.WorkflowRequest{
		Name:        model.Name.ValueStringPointer(),
		Description: model.Description.ValueStringPointer(),
		Status:      model.Status.ValueStringPointer(),
	}
	if core.IsKnown(model.ExitCondition) {
		req.ExitCondition = model.ExitCondition.ValueStringPointer()
	}
	if core.IsKnown(model.Tags) {
		tags := []string{}
		diags.Append(model.Tags.ElementsAs(ctx, &tags, false)...)
		req.Tags = &tags
	}

	rawJSON := func(name string, value core.NormalizedJSON) json.RawMessage {
		if !core.IsKnown(value) {
			return nil
		}
		if !json.Valid([]byte(value.ValueString())) {
			diags.AddError("Invalid "+name, name+" must be valid JSON")
			return nil
		}
		return json.RawMessage(value.ValueString())
	}
	req.Actions = rawJSON("actions_json", model.ActionsJSON)
	req.Edges = rawJSON("edges_json", model.EdgesJSON)
	req.Variables = rawJSON("variables_json", model.VariablesJSON)
	req.Conversion = rawJSON("conversion_json", model.ConversionJSON)
	req.TriggerMasking = rawJSON("trigger_masking_json", model.TriggerMaskingJSON)
	req.EmailSendingRateLimit = rawJSON("email_sending_rate_limit_json", model.EmailSendingRateLimitJSON)

	return req, diags
}

// BuildUpdateRequest sends the whole workflow, and clears settings that were
// removed from the configuration, because a PATCH keeps whatever it omits.
func (o WorkflowOps) BuildUpdateRequest(ctx context.Context, plan, _ WorkflowResourceTFModel) (httpclient.WorkflowRequest, diag.Diagnostics) {
	req, diags := o.BuildCreateRequest(ctx, plan)
	clearIfUnset := func(field *json.RawMessage, empty string) {
		if *field == nil {
			*field = json.RawMessage(empty)
		}
	}
	clearIfUnset(&req.Variables, "[]")
	clearIfUnset(&req.Conversion, "null")
	clearIfUnset(&req.TriggerMasking, "null")
	clearIfUnset(&req.EmailSendingRateLimit, "null")
	return req, diags
}

// ApplyConfig adds the write-only secrets, which only the configuration holds. They are sent on
// create and when their version changes. Otherwise they are left out, which keeps what PostHog
// stores, so an unrelated update does not undo a secret changed elsewhere.
func (o WorkflowOps) ApplyConfig(_ context.Context, config WorkflowResourceTFModel, state *WorkflowResourceTFModel, req *httpclient.WorkflowRequest) diag.Diagnostics {
	var diags diag.Diagnostics
	if !core.IsKnown(config.SensitiveInputsWO) || (state != nil && config.SensitiveInputsWOVersion.Equal(state.SensitiveInputsWOVersion)) {
		return diags
	}
	actions, err := workflowActionsRequest(config.ActionsJSON, config.SensitiveInputsWO)
	if err != nil {
		diags.AddError("Invalid sensitive_inputs_wo", err.Error())
		return diags
	}
	req.Actions = actions
	return diags
}

func (o WorkflowOps) MapResponseToModel(ctx context.Context, resp httpclient.Workflow, model *WorkflowResourceTFModel) diag.Diagnostics {
	var diags, d diag.Diagnostics

	model.ID = types.StringValue(resp.ID)
	model.Name = types.StringPointerValue(resp.Name)
	model.Description = types.StringValue("")
	if resp.Description != nil {
		model.Description = types.StringValue(*resp.Description)
	}
	model.Status = types.StringPointerValue(resp.Status)
	model.ExitCondition = types.StringPointerValue(resp.ExitCondition)
	model.Version = types.Int64PointerValue(resp.Version)
	model.CreatedAt = types.StringPointerValue(resp.CreatedAt)
	model.UpdatedAt = types.StringPointerValue(resp.UpdatedAt)
	// Write-only values never go to state.
	model.SensitiveInputsWO = types.StringNull()

	tags := resp.Tags
	if tags == nil {
		tags = []string{}
	}
	model.Tags, d = types.SetValueFrom(ctx, types.StringType, tags)
	diags.Append(d...)

	// read replaces a JSON attribute with what PostHog returned, minus what it added.
	read := func(name string, target *core.NormalizedJSON, raw json.RawMessage, prune func(value, reference any)) {
		value, err := decodeWorkflowJSON(raw)
		if err != nil {
			diags.AddError("Failed to read "+name, err.Error())
			return
		}
		// An unset optional list stays unset when PostHog returns it empty.
		if name == "variables" && target.IsNull() && isEmptyList(value) {
			return
		}
		if value == nil {
			*target = core.NewNormalizedJSONNull()
			return
		}
		var reference any
		if core.IsKnown(*target) {
			reference, err = decodeWorkflowJSON([]byte(target.ValueString()))
			if err != nil {
				diags.AddError("Failed to read "+name, err.Error())
				return
			}
		}
		if prune != nil {
			prune(value, reference)
		}
		encoded, err := encodeWorkflowJSON(value)
		if err != nil {
			diags.AddError("Failed to read "+name, err.Error())
			return
		}
		*target = core.NewNormalizedJSONValue(encoded)
	}
	read("actions", &model.ActionsJSON, resp.Actions, pruneWorkflowActions)
	read("edges", &model.EdgesJSON, resp.Edges, nil)
	read("variables", &model.VariablesJSON, resp.Variables, nil)
	read("conversion", &model.ConversionJSON, resp.Conversion, pruneWorkflowConversion)
	read("trigger_masking", &model.TriggerMaskingJSON, resp.TriggerMasking, pruneWorkflowTriggerMasking)
	read("email_sending_rate_limit", &model.EmailSendingRateLimitJSON, resp.EmailSendingRateLimit, nil)

	return diags
}

func (o WorkflowOps) Create(ctx context.Context, client httpclient.PosthogClient, model WorkflowResourceTFModel, req httpclient.WorkflowRequest) (httpclient.Workflow, error) {
	return client.CreateWorkflow(ctx, model.GetEffectiveProjectID(), req)
}

func (o WorkflowOps) Read(ctx context.Context, client httpclient.PosthogClient, model WorkflowResourceTFModel) (httpclient.Workflow, httpclient.HTTPStatusCode, error) {
	return client.GetWorkflow(ctx, model.GetEffectiveProjectID(), model.GetID())
}

func (o WorkflowOps) Update(ctx context.Context, client httpclient.PosthogClient, model WorkflowResourceTFModel, req httpclient.WorkflowRequest) (httpclient.Workflow, httpclient.HTTPStatusCode, error) {
	return client.UpdateWorkflow(ctx, model.GetEffectiveProjectID(), model.GetID(), req)
}

func (o WorkflowOps) Delete(ctx context.Context, client httpclient.PosthogClient, model WorkflowResourceTFModel) (httpclient.HTTPStatusCode, error) {
	return client.DeleteWorkflow(ctx, model.GetEffectiveProjectID(), model.GetID())
}

// lowercaseValidator rejects uppercase tags, which PostHog would lowercase.
type lowercaseValidator struct{}

func (v lowercaseValidator) Description(_ context.Context) string { return "must be lowercase" }

func (v lowercaseValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v lowercaseValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !core.IsKnown(req.ConfigValue) {
		return
	}
	if value := req.ConfigValue.ValueString(); value != strings.ToLower(value) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid tag", fmt.Sprintf("Tag %q %s.", value, v.Description(ctx)))
	}
}

// workflowActionsValidator catches step shapes that would apply but never plan clean.
type workflowActionsValidator struct{}

func (v workflowActionsValidator) Description(_ context.Context) string {
	return "must be a JSON array of steps with unique ids"
}

func (v workflowActionsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v workflowActionsValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !core.IsKnown(req.ConfigValue) {
		return
	}
	fail := func(detail string) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid actions_json", detail)
	}
	value, err := decodeWorkflowJSON([]byte(req.ConfigValue.ValueString()))
	if _, isList := value.([]any); err != nil || !isList {
		fail("actions_json " + v.Description(ctx) + ".")
		return
	}
	seen := map[string]bool{}
	for _, item := range asList(value) {
		action := asObject(item)
		id, _ := action["id"].(string)
		if id == "" || seen[id] {
			fail("actions_json " + v.Description(ctx) + ".")
			return
		}
		seen[id] = true
		if _, set := asObject(action["config"])["filter_test_accounts"]; set && action["type"] == "trigger" {
			fail("Set filter_test_accounts under the trigger's config.filters. PostHog moves it there.")
		}
	}
}
