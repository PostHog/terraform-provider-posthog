package resource

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/posthog/terraform-provider/pkg/httpclient"
	"github.com/posthog/terraform-provider/pkg/resource/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type workflowGraph struct {
	Actions json.RawMessage `json:"actions"`
	Edges   json.RawMessage `json:"edges"`
}

func readWorkflowGraph(t *testing.T, name string) workflowGraph {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	var graph workflowGraph
	require.NoError(t, json.Unmarshal(raw, &graph))
	return graph
}

func mapWorkflow(t *testing.T, resp httpclient.Workflow, model *WorkflowResourceTFModel) {
	t.Helper()
	diags := WorkflowOps{}.MapResponseToModel(context.Background(), resp, model)
	require.False(t, diags.HasError(), diags)
}

// Each response was recorded from PostHog after creating the configured graph:
// "webhook" with a webhook signing secret added, and "email" with PostHog's email
// defaults (templating, the designer's layout and UTM settings) added.
func TestWorkflowReadsBackAsConfigured(t *testing.T) {
	for _, name := range []string{"workflow", "workflow_email"} {
		t.Run(name, func(t *testing.T) {
			config := readWorkflowGraph(t, name+"_config.json")
			response := readWorkflowGraph(t, name+"_response.json")

			model := WorkflowResourceTFModel{
				ActionsJSON: core.NewNormalizedJSONValue(string(config.Actions)),
				EdgesJSON:   core.NewNormalizedJSONValue(string(config.Edges)),
			}
			mapWorkflow(t, httpclient.Workflow{ID: "1", Actions: response.Actions, Edges: response.Edges}, &model)

			assert.JSONEq(t, string(config.Actions), model.ActionsJSON.ValueString())
			assert.JSONEq(t, string(config.Edges), model.EdgesJSON.ValueString())
			assert.True(t, model.ConversionJSON.IsNull())
			assert.True(t, model.VariablesJSON.IsNull())
		})
	}
}

func TestWorkflowImportLeavesOutServerAdditions(t *testing.T) {
	response := readWorkflowGraph(t, "workflow_response.json")

	var model WorkflowResourceTFModel
	mapWorkflow(t, httpclient.Workflow{ID: "1", Actions: response.Actions, Edges: response.Edges, Variables: json.RawMessage(`[]`)}, &model)

	actions := model.ActionsJSON.ValueString()
	for _, added := range []string{"bytecode", "order", "secret", "output_variable", "on_error", `"source"`} {
		assert.NotContains(t, actions, added)
	}
	assert.True(t, model.VariablesJSON.IsNull())
}

func TestWorkflowKeepsChangesMadeElsewhere(t *testing.T) {
	model := WorkflowResourceTFModel{
		ActionsJSON: core.NewNormalizedJSONValue(`[{"id":"a","on_error":"continue","config":{` +
			`"filters":{"source":"events"},` +
			`"inputs":{"body":{"templating":"hog","value":{"order":1,"bytecode":"x","url":"u"}}}}}]`),
	}
	mapWorkflow(t, httpclient.Workflow{ID: "1", Actions: json.RawMessage(`[
		{
			"id": "a",
			"on_error": "abort",
			"description": "only set in the app",
			"config": {
				"filters": {"source": "person-updates", "bytecode": [1]},
				"inputs": {"body": {"value": {"order": 9007199254740993, "bytecode": "mine", "url": "<a&b>", "design": {}}, "templating": "liquid", "order": 0}},
				"utm_tags_enabled": false
			}
		},
		{"id": "b", "name": "Added in the app", "description": "", "on_error": null, "config": {"inputs": {"url": {"value": "v", "order": 0}}}}
	]`)}, &model)

	// Configured values changed in the app show, and the input's value is the user's data,
	// so nothing configured inside it is removed or rounded. Keys only the app sets are not
	// tracked. A step added in the app shows, without the defaults PostHog adds. HTML
	// characters are escaped as Terraform's jsonencode escapes them, so configuration
	// generated on import matches the state exactly.
	assert.Equal(t, `[{"config":{"filters":{"source":"person-updates"},"inputs":{"body":{"templating":"liquid",`+
		`"value":{"bytecode":"mine","order":9007199254740993,"url":"\u003ca\u0026b\u003e"}}}},"id":"a","on_error":"abort"},`+
		`{"config":{"inputs":{"url":{"value":"v"}}},"id":"b","name":"Added in the app"}]`,
		model.ActionsJSON.ValueString())
}

// A step whose configuration leaves out keys PostHog fills in still reads back as
// configured. A configured key PostHog does not return shows as removed.
func TestWorkflowTracksOnlyConfiguredKeys(t *testing.T) {
	model := WorkflowResourceTFModel{
		ActionsJSON:        core.NewNormalizedJSONValue(`[{"id":"a","config":{"template_id":"t","inputs":{"email":{"value":{"subject":"Hi","cc":"x"}}}}}]`),
		VariablesJSON:      core.NewNormalizedJSONValue(`[{"key":"plan","default":"free"}]`),
		TriggerMaskingJSON: core.NewNormalizedJSONValue(`{"ttl":60}`),
	}
	mapWorkflow(t, httpclient.Workflow{
		ID: "1",
		Actions: json.RawMessage(`[{"id":"a","config":{"template_id":"t","utm_params":{},` +
			`"inputs":{"email":{"templating":"liquid","value":{"subject":"Hi","design":{"rows":[]}}}}}}]`),
		Variables:      json.RawMessage(`[{"key":"plan","default":"free","added":"by PostHog"}]`),
		TriggerMasking: json.RawMessage(`{"ttl":60,"hash":"{person.id}"}`),
	}, &model)

	assert.Equal(t, `[{"config":{"inputs":{"email":{"value":{"subject":"Hi"}}},"template_id":"t"},"id":"a"}]`, model.ActionsJSON.ValueString())
	assert.Equal(t, `[{"default":"free","key":"plan"}]`, model.VariablesJSON.ValueString())
	assert.Equal(t, `{"ttl":60}`, model.TriggerMaskingJSON.ValueString())
}

func TestWorkflowExitConditionMatchesTrigger(t *testing.T) {
	actions := func(triggerType string) string {
		return `[{"id":"t","type":"trigger","config":{"type":"` + triggerType + `"}},{"id":"x","type":"exit","config":{}}]`
	}
	for name, tc := range map[string]struct {
		trigger, exitCondition string
		problem                string
	}{
		"event, trigger not matched":           {"event", "exit_on_trigger_not_matched", ""},
		"cohort, trigger not matched":          {"cohort", "exit_on_trigger_not_matched_or_conversion", ""},
		"webhook, trigger not matched":         {"webhook", "exit_on_trigger_not_matched", "stores exit_only_at_end"},
		"webhook, not matched or conversion":   {"webhook", "exit_on_trigger_not_matched_or_conversion", "stores exit_on_conversion"},
		"webhook, conversion":                  {"webhook", "exit_on_conversion", ""},
		"warehouse row, conversion":            {"data-warehouse-table", "exit_on_conversion", "always stores exit_only_at_end"},
		"warehouse row, only at end":           {"data-warehouse-table", "exit_only_at_end", ""},
		"no trigger type, trigger not matched": {"", "exit_on_trigger_not_matched", ""},
	} {
		t.Run(name, func(t *testing.T) {
			problem := workflowExitConditionProblem(tc.exitCondition, actions(tc.trigger))
			if tc.problem == "" {
				assert.Empty(t, problem)
			} else {
				assert.Contains(t, problem, tc.problem)
			}
		})
	}

	// The check runs at plan time.
	ctx := context.Background()
	ops := WorkflowOps{}
	plan := tfsdk.Plan{Schema: ops.Schema()}
	require.False(t, plan.Set(ctx, WorkflowResourceTFModel{
		Tags:          types.SetNull(types.StringType),
		ExitCondition: types.StringValue("exit_on_trigger_not_matched"),
		ActionsJSON:   core.NewNormalizedJSONValue(actions("webhook")),
	}).HasError())
	resp := &resource.ModifyPlanResponse{Plan: plan}
	ops.ModifyResourcePlan(ctx, resource.ModifyPlanRequest{
		Config: tfsdk.Config(plan),
		State:  tfsdk.State{Schema: plan.Schema, Raw: tftypes.NewValue(plan.Raw.Type(), nil)},
		Plan:   plan,
	}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Invalid exit_condition", resp.Diagnostics.Errors()[0].Summary())
}

func TestWorkflowValidatesVariablesAndTags(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		variables string
		valid     bool
	}{
		"string values":     {`[{"key":"limit","type":"number","default":"5"}]`, true},
		"blank default":     {`[{"key":"plan","default":""}]`, true},
		"number default":    {`[{"key":"limit","type":"number","default":5}]`, false},
		"boolean default":   {`[{"key":"on","type":"boolean","default":true}]`, false},
		"null default":      {`[{"key":"plan","default":null}]`, false},
		"padded value":      {`[{"key":" plan"}]`, false},
		"not a list":        {`{"key":"plan"}`, false},
		"entry not object":  {`["plan"]`, false},
		"empty list":        {`[]`, true},
		"not JSON at all":   {`nope`, false},
		"several variables": {`[{"key":"a"},{"key":"b","default":"1"}]`, true},
	} {
		t.Run("variables "+name, func(t *testing.T) {
			resp := &validator.StringResponse{}
			workflowVariablesValidator{}.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(tc.variables)}, resp)
			assert.Equal(t, tc.valid, !resp.Diagnostics.HasError(), resp.Diagnostics)
		})
	}

	// PostHog trims and lowercases tags.
	for tag, valid := range map[string]bool{"growth": true, "Growth": false, " growth": false} {
		t.Run("tag "+tag, func(t *testing.T) {
			resp := &validator.StringResponse{}
			canonicalNameValidator{summary: "Invalid tag", names: "Tags"}.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(tag)}, resp)
			assert.Equal(t, valid, !resp.Diagnostics.HasError(), resp.Diagnostics)
		})
	}
}

func TestWorkflowSecrets(t *testing.T) {
	actions := core.NewNormalizedJSONValue(`[{"id":"nudge","config":{"inputs":{"url":{"value":"u"}}}}]`)

	merged, err := workflowActionsRequest(actions, types.StringValue(`{"nudge":{"key":{"value":"s3cret"}}}`))
	require.NoError(t, err)
	assert.JSONEq(t, `[{"id":"nudge","config":{"inputs":{"url":{"value":"u"},"key":{"value":"s3cret"}}}}]`, string(merged))

	for name, secrets := range map[string]string{
		"unknown step":       `{"nope":{"key":{"value":"s3cret"}}}`,
		"set in both places": `{"nudge":{"url":{"value":"s3cret"}}}`,
		"not an object":      `"s3cret"`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := workflowActionsRequest(actions, types.StringValue(secrets))
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "s3cret")
		})
	}

	// Masks, including the per-entry mask of a secret dictionary, are not values.
	assert.True(t, isMaskedSecret(map[string]any{"secret": true}))
	assert.True(t, isMaskedSecret(map[string]any{"secret": true, "value": map[string]any{"Authorization": "********"}}))
	assert.False(t, isMaskedSecret(map[string]any{"secret": true, "value": "new"}))
}

func TestWorkflowUpdateClearsRemovedSettings(t *testing.T) {
	req, diags := WorkflowOps{}.BuildUpdateRequest(context.Background(), WorkflowResourceTFModel{
		Tags: types.SetValueMust(types.StringType, nil),
	}, WorkflowResourceTFModel{})
	require.False(t, diags.HasError(), diags)

	assert.Equal(t, "[]", string(req.Variables))
	assert.Equal(t, "null", string(req.Conversion))
	assert.Equal(t, "null", string(req.TriggerMasking))
	assert.Equal(t, "null", string(req.EmailSendingRateLimit))
	require.NotNil(t, req.Tags)
	assert.Empty(t, *req.Tags)
}

func TestWorkflowWarnsOnChangingARunningWorkflow(t *testing.T) {
	ctx := context.Background()
	ops := WorkflowOps{}
	workflowSchema := ops.Schema()
	model := func(status, actions string) WorkflowResourceTFModel {
		return WorkflowResourceTFModel{
			Status:      types.StringValue(status),
			Tags:        types.SetNull(types.StringType),
			ActionsJSON: core.NewNormalizedJSONValue(actions),
		}
	}

	for name, tc := range map[string]struct {
		state, plan string
		actions     string
		warns       bool
	}{
		"running and changed": {"active", "active", `[{"id":"b"}]`, true},
		"running, same steps": {"active", "active", `[{"id":"a"}]`, false},
		"being activated":     {"draft", "active", `[{"id":"b"}]`, false},
		"draft":               {"draft", "draft", `[{"id":"b"}]`, false},
	} {
		t.Run(name, func(t *testing.T) {
			state := tfsdk.State{Schema: workflowSchema}
			require.False(t, state.Set(ctx, model(tc.state, `[{"id":"a"}]`)).HasError())
			plan := tfsdk.Plan{Schema: workflowSchema}
			require.False(t, plan.Set(ctx, model(tc.plan, tc.actions)).HasError())

			resp := &resource.ModifyPlanResponse{Plan: plan}
			ops.ModifyResourcePlan(ctx, resource.ModifyPlanRequest{
				Config: tfsdk.Config{Schema: workflowSchema, Raw: plan.Raw},
				State:  state,
				Plan:   plan,
			}, resp)

			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
			assert.Equal(t, tc.warns, resp.Diagnostics.WarningsCount() == 1)
		})
	}
}

// actions_json and edges_json are required, so an import has to fill them even when empty.
func TestWorkflowImportKeepsAnEmptyGraph(t *testing.T) {
	var model WorkflowResourceTFModel
	mapWorkflow(t, httpclient.Workflow{ID: "1", Actions: json.RawMessage(`[]`), Edges: json.RawMessage(`[]`)}, &model)

	assert.Equal(t, "[]", model.ActionsJSON.ValueString())
	assert.Equal(t, "[]", model.EdgesJSON.ValueString())
}
