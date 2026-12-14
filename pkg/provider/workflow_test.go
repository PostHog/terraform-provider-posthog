package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/go-version"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const workflowID = "01900000-0000-7000-8000-0000000000d1"

// workflowServer stores a workflow the way PostHog does: it adds defaults and compiled
// code, lowercases tags, and keeps secret inputs apart, never returning them.
type workflowServer struct {
	*httptest.Server
	mu       sync.Mutex
	workflow map[string]any
	secret   string
	deleted  bool
}

func (s *workflowServer) storedSecret() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.secret
}

// edit changes the stored workflow, as someone working in the PostHog app would.
func (s *workflowServer) edit(change func(workflow map[string]any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s.workflow)
}

func (s *workflowServer) store(body map[string]any) {
	for key, value := range body {
		s.workflow[key] = value
	}
	if tags, ok := body["tags"].([]any); ok {
		lowered := make([]string, len(tags))
		for i, tag := range tags {
			lowered[i] = strings.ToLower(tag.(string))
		}
		slices.Sort(lowered)
		s.workflow["tags"] = lowered
	}
	actions, ok := body["actions"].([]any)
	if !ok {
		return
	}
	for _, item := range actions {
		action := item.(map[string]any)
		for key, value := range map[string]any{"description": "", "on_error": nil, "filters": nil, "output_variable": nil} {
			if _, set := action[key]; !set {
				action[key] = value
			}
		}
		config := action["config"].(map[string]any)
		if filters, ok := config["filters"].(map[string]any); ok {
			filters["source"] = "events"
			filters["bytecode"] = []any{"_H", 1}
		}
		inputs, ok := config["inputs"].(map[string]any)
		if !ok {
			continue
		}
		if secret, set := inputs["signing_secret"].(map[string]any); set {
			if value, ok := secret["value"].(string); ok {
				s.secret = value
			}
		}
		for _, input := range inputs {
			input.(map[string]any)["order"] = 0
			input.(map[string]any)["bytecode"] = []any{"_H", 1}
		}
		delete(inputs, "signing_secret")
		if s.secret != "" {
			inputs["signing_secret"] = map[string]any{"secret": true}
		}
	}
}

func newWorkflowServer(t *testing.T) *workflowServer {
	s := &workflowServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		var body map[string]any
		if raw, err := io.ReadAll(r.Body); err == nil && len(raw) > 0 {
			assert.NoError(t, json.Unmarshal(raw, &body))
		}
		switch {
		case r.Method == http.MethodPost:
			s.workflow = map[string]any{
				"id": workflowID, "version": 1, "exit_condition": "exit_on_conversion", "tags": []string{},
				"variables": []any{}, "conversion": nil, "trigger_masking": nil, "email_sending_rate_limit": nil,
				"created_at": "2026-12-01T00:00:00Z", "updated_at": "2026-12-01T00:00:00Z",
			}
			s.deleted = false
			s.store(body)
			w.WriteHeader(http.StatusCreated)
		case s.deleted || s.workflow == nil:
			w.WriteHeader(http.StatusNotFound)
			return
		case r.Method == http.MethodPatch:
			s.store(body)
		case r.Method == http.MethodDelete:
			s.deleted = true
			w.WriteHeader(http.StatusNoContent)
			return
		}
		assert.NoError(t, json.NewEncoder(w).Encode(s.workflow))
	}))
	t.Cleanup(s.Close)
	return s
}

type workflowConfig struct {
	name, status, tag, extra string
	secret, secretVersion    int
}

func TestWorkflowLifecycle(t *testing.T) {
	server := newWorkflowServer(t)
	config := func(c workflowConfig) string {
		secrets := ""
		if c.secretVersion > 0 {
			secrets = fmt.Sprintf(`
  sensitive_inputs_wo         = jsonencode({ nudge = { signing_secret = { value = "s3cret-%d" } } })
  sensitive_inputs_wo_version = %d`, c.secret, c.secretVersion)
		}
		return fmt.Sprintf(`
provider "posthog" {
  host            = %q
  api_key         = "test-api-key"
  project_id      = "123"
  organization_id = ""
}

resource "posthog_workflow" "test" {
  name   = %q
  status = %q
  tags   = [%q]
  %s
  actions_json = jsonencode([
    { id = "trigger_node", name = "Signed up", type = "trigger", config = {
      type    = "event"
      filters = { events = [{ id = "user_signed_up", name = "user_signed_up", type = "events" }] }
    } },
    { id = "nudge", name = "Nudge", type = "function", config = {
      template_id = "template-webhook"
      inputs      = { url = { value = "https://example.invalid/nudge" } }
    } },
  ])
  edges_json = jsonencode([{ from = "trigger_node", to = "nudge", type = "continue" }])
  %s
}
`, server.URL, c.name, c.status, c.tag, c.extra, secrets)
	}

	const address = "posthog_workflow.test"
	base := workflowConfig{name: "Nudge", status: "draft", tag: "growth", secret: 1, secretVersion: 1}
	with := func(change func(*workflowConfig)) string {
		c := base
		change(&c)
		return config(c)
	}
	sent := func(want string) resource.TestCheckFunc {
		return func(state *terraform.State) error {
			assert.Equal(t, want, server.storedSecret())
			for key, value := range state.RootModule().Resources[address].Primary.Attributes {
				assert.NotContains(t, value, "s3cret", "secret stored in state attribute %s", key)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		// Write-only attributes arrived in Terraform 1.11.
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(version.Must(version.NewVersion("1.11.0")))},
		ProtoV6ProviderFactories: errorTrackingRuleProviders(),
		Steps: []resource.TestStep{
			{
				Config:      with(func(c *workflowConfig) { c.tag = "Growth" }),
				ExpectError: regexp.MustCompile(`must be lowercase`),
			},
			{
				Config:      strings.Replace(config(base), "signing_secret = {", "url = {", 1),
				ExpectError: regexp.MustCompile(`set in both`),
			},
			{Config: config(base), Check: sent("s3cret-1")},
			{Config: config(base), PlanOnly: true},
			{
				// A new secret without a new version is not sent.
				Config: with(func(c *workflowConfig) { c.secret = 2 }),
				Check:  sent("s3cret-1"),
			},
			{
				// Nor by an update to something else, which would undo a secret rotated in the app.
				Config: with(func(c *workflowConfig) { c.secret, c.name = 2, "Renamed" }),
				Check:  sent("s3cret-1"),
			},
			{
				Config: with(func(c *workflowConfig) { c.secret, c.secretVersion = 2, 2 }),
				Check:  sent("s3cret-2"),
			},
			{
				// Removing the secret from the configuration keeps it in PostHog.
				Config: with(func(c *workflowConfig) {
					c.secretVersion = 0
					c.status = "active"
					c.extra = `conversion_json = jsonencode({ window = "7d", filters = [] })`
				}),
				Check: resource.ComposeAggregateTestCheckFunc(sent("s3cret-2"), resource.TestCheckResourceAttrSet(address, "conversion_json")),
			},
			{
				Config: with(func(c *workflowConfig) { c.secretVersion, c.status, c.name = 0, "active", "Renamed" }),
				Check: resource.ComposeAggregateTestCheckFunc(
					sent("s3cret-2"),
					resource.TestCheckNoResourceAttr(address, "conversion_json"),
				),
			},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           workflowID,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"sensitive_inputs_wo", "sensitive_inputs_wo_version"},
			},
			{
				// A configured value changed in the app shows as a difference, and apply restores it.
				PreConfig: func() {
					server.edit(func(workflow map[string]any) {
						workflow["actions"].([]any)[1].(map[string]any)["name"] = "Changed in the app"
					})
				},
				Config:             with(func(c *workflowConfig) { c.secretVersion, c.status, c.name = 0, "active", "Renamed" }),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: with(func(c *workflowConfig) { c.secretVersion, c.status, c.name = 0, "active", "Renamed" }),
				Check:  sent("s3cret-2"),
			},
		},
	})

	server.mu.Lock()
	defer server.mu.Unlock()
	require.True(t, server.deleted, "destroy must delete the workflow")
}
