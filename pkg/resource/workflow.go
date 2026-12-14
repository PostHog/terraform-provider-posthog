package resource

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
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

	// PostHog stores the exit condition a run actually follows, rather than the one it was sent.
	// It re-checks only event and cohort triggers before each step, so on any other trigger it
	// replaces the conditions that need that check. Triggers that start a run with no person
	// attached always get exit_only_at_end. See exit_condition_that_runs and
	// ROW_SCOPED_TRIGGER_TYPES in PostHog's workflows product.
	workflowRecheckedTriggers            = []string{"event", "cohort"}
	workflowRowScopedTriggers            = []string{"data-warehouse-table", "data-warehouse-view", "internal-event"}
	workflowExitConditionsWithoutRecheck = map[string]string{
		"exit_on_trigger_not_matched":               "exit_only_at_end",
		"exit_on_trigger_not_matched_or_conversion": "exit_on_conversion",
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
					setvalidator.ValueStringsAre(canonicalNameValidator{summary: "Invalid tag", names: "Tags"}),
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
					"PostHog picks `exit_on_conversion` when unset. The two `exit_on_trigger_not_matched` conditions need an `event` or `cohort` trigger, " +
					"and triggers that start a run with no person attached (`" + strings.Join(workflowRowScopedTriggers, "`, `") + "`) only allow `exit_only_at_end`.",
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
			"variables_json": schema.StringAttribute{
				Optional:   true,
				CustomType: core.NormalizedJSONType{},
				MarkdownDescription: "JSON array of workflow variables, each `{key, label, type, default}`. " +
					"PostHog stores every value as a string, so write a number variable's default as `default = \"5\"`.",
				Validators: []validator.String{
					workflowVariablesValidator{},
				},
			},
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

// ModifyResourcePlan checks the secrets and the exit condition against the steps,
// which needs more than one attribute, and warns before a change to a running workflow.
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
	if core.IsKnown(config.ExitCondition) && core.IsKnown(config.ActionsJSON) {
		if detail := workflowExitConditionProblem(config.ExitCondition.ValueString(), config.ActionsJSON.ValueString()); detail != "" {
			resp.Diagnostics.AddAttributeError(path.Root("exit_condition"), "Invalid exit_condition", detail)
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

// workflowExitConditionProblem explains why PostHog would store a different exit
// condition than the configured one for the workflow's trigger, which would fail the
// apply. It returns "" when PostHog keeps the configured one.
func workflowExitConditionProblem(exitCondition, actionsJSON string) string {
	actions, err := core.DecodeJSONKeepingNumbers(actionsJSON)
	if err != nil {
		return ""
	}
	var triggerType string
	for _, item := range asList(actions) {
		if action := asObject(item); action["type"] == "trigger" {
			triggerType, _ = asObject(action["config"])["type"].(string)
			break
		}
	}
	switch {
	case triggerType == "":
		return ""
	case slices.Contains(workflowRowScopedTriggers, triggerType):
		if exitCondition == "exit_only_at_end" {
			return ""
		}
		return fmt.Sprintf("A %q trigger starts runs with no person attached, so PostHog always stores exit_only_at_end. "+
			"Set exit_condition to exit_only_at_end, or leave it out.", triggerType)
	case slices.Contains(workflowRecheckedTriggers, triggerType):
		return ""
	}
	if stored, needsRecheck := workflowExitConditionsWithoutRecheck[exitCondition]; needsRecheck {
		return fmt.Sprintf("PostHog only re-checks event and cohort triggers before each step, so with a %q trigger it stores %s instead. "+
			"Set exit_condition to %s, or leave it out.", triggerType, stored, stored)
	}
	return ""
}

// workflowActionsRequest builds the actions to send, with the secrets merged in.
func workflowActionsRequest(actionsJSON core.NormalizedJSON, secretsJSON types.String) (json.RawMessage, error) {
	actions, err := core.DecodeJSONKeepingNumbers(actionsJSON.ValueString())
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
	encoded, err := marshalJSON(actions)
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
	read := func(name string, target *core.NormalizedJSON, raw json.RawMessage, prune func(value, reference any) any) {
		// A field missing from PostHog's response reads the same as JSON null.
		if len(raw) == 0 {
			raw = json.RawMessage("null")
		}
		value, err := core.DecodeJSONKeepingNumbers(string(raw))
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
			reference, err = core.DecodeJSONKeepingNumbers(target.ValueString())
			if err != nil {
				diags.AddError("Failed to read "+name, err.Error())
				return
			}
		}
		encoded, err := marshalJSON(prune(value, reference))
		if err != nil {
			diags.AddError("Failed to read "+name, err.Error())
			return
		}
		*target = core.NewNormalizedJSONValue(encoded)
	}
	read("actions", &model.ActionsJSON, resp.Actions, pruneWorkflowActions)
	read("edges", &model.EdgesJSON, resp.Edges, keepConfigured)
	read("variables", &model.VariablesJSON, resp.Variables, keepConfigured)
	read("conversion", &model.ConversionJSON, resp.Conversion, pruneWorkflowConversion)
	read("trigger_masking", &model.TriggerMaskingJSON, resp.TriggerMasking, pruneWorkflowTriggerMasking)
	read("email_sending_rate_limit", &model.EmailSendingRateLimitJSON, resp.EmailSendingRateLimit, keepConfigured)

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

// workflowVariablesValidator checks variables_json against how PostHog stores a
// variable: every value as a string, without surrounding whitespace. A number or a
// padded string would come back changed and fail the apply, and PostHog rejects a
// boolean or null.
type workflowVariablesValidator struct{}

func (v workflowVariablesValidator) Description(_ context.Context) string {
	return "must be a JSON array of objects whose values are all strings without surrounding whitespace"
}

func (v workflowVariablesValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v workflowVariablesValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !core.IsKnown(req.ConfigValue) {
		return
	}
	fail := func(detail string) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid variables_json", detail)
	}
	value, err := core.DecodeJSONKeepingNumbers(req.ConfigValue.ValueString())
	variables, isList := value.([]any)
	if err != nil || !isList {
		fail("variables_json " + v.Description(ctx) + ".")
		return
	}
	for i, item := range variables {
		variable, isObject := item.(map[string]any)
		if !isObject {
			fail("variables_json " + v.Description(ctx) + ".")
			return
		}
		for _, key := range slices.Sorted(maps.Keys(variable)) {
			if text, isString := variable[key].(string); isString && text == strings.TrimSpace(text) {
				continue
			}
			got, _ := marshalJSON(variable[key])
			fail(fmt.Sprintf("Variable %d has %q set to %s. PostHog stores every value of a variable as a string "+
				"without surrounding whitespace, such as default = \"5\" for a number variable.", i+1, key, got))
			return
		}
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
	value, err := core.DecodeJSONKeepingNumbers(req.ConfigValue.ValueString())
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
