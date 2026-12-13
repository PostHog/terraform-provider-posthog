package resource

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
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

// The response was recorded from PostHog after creating the configured graph, with a
// webhook signing secret added.
func TestWorkflowReadsBackAsConfigured(t *testing.T) {
	config := readWorkflowGraph(t, "workflow_config.json")
	response := readWorkflowGraph(t, "workflow_response.json")

	model := WorkflowResourceTFModel{
		ActionsJSON: core.NewNormalizedJSONValue(string(config.Actions)),
		EdgesJSON:   core.NewNormalizedJSONValue(string(config.Edges)),
	}
	mapWorkflow(t, httpclient.Workflow{ID: "1", Actions: response.Actions, Edges: response.Edges}, &model)

	assert.JSONEq(t, string(config.Actions), model.ActionsJSON.ValueString())
	assert.JSONEq(t, string(config.Edges), model.EdgesJSON.ValueString())
	assert.True(t, model.ConversionJSON.IsNull())
	assert.True(t, model.VariablesJSON.IsNull())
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
		ActionsJSON: core.NewNormalizedJSONValue(`[{"id":"a","config":{"filters":{},"inputs":{"body":{"value":{}}}}}]`),
	}
	mapWorkflow(t, httpclient.Workflow{ID: "1", Actions: json.RawMessage(`[{
		"id": "a",
		"on_error": "abort",
		"config": {
			"filters": {"source": "person-updates", "bytecode": [1]},
			"inputs": {"body": {"value": {"order": 9007199254740993, "bytecode": "mine", "url": "<a&b>"}, "templating": "liquid", "order": 0}}
		}
	}]`)}, &model)

	// The input's value is the user's data, so nothing inside it is removed or rounded.
	assert.Equal(t, `[{"config":{"filters":{"source":"person-updates"},"inputs":{"body":{"templating":"liquid",`+
		`"value":{"bytecode":"mine","order":9007199254740993,"url":"<a&b>"}}}},"id":"a","on_error":"abort"}]`,
		model.ActionsJSON.ValueString())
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
