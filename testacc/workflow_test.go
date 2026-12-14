package tests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/go-version"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// TestWorkflow_Lifecycle keeps the workflow a draft, so it never runs, and points
// its webhook at a domain that cannot resolve.
func TestWorkflow_Lifecycle(t *testing.T) {
	skipIfNotAcceptance(t)
	testAccPreCheck(t)

	const address = "posthog_workflow.test"
	name := acctest.RandomWithPrefix("tf-acc-workflow")

	resource.Test(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(version.Must(version.NewVersion("1.11.0")))},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccWorkflowConfig(name, "3d", ""),
				Check:  resource.TestCheckResourceAttr(address, "status", "draft"),
			},
			{Config: testAccWorkflowConfig(name, "3d", ""), PlanOnly: true},
			{
				Config: testAccWorkflowConfig(name, "2d", `
  description     = "Updated"
  tags            = ["terraform", "acceptance"]
  exit_condition  = "exit_only_at_end"
  conversion_json = jsonencode({ window = "7d", filters = [{ key = "plan", value = "paid", operator = "exact", type = "person" }] })

  trigger_masking_json          = jsonencode({ hash = "{person.id}", ttl = 3600 })
  email_sending_rate_limit_json = jsonencode({ count = 10, period = "hour" })
  variables_json                = jsonencode([{ key = "plan", label = "Plan", type = "string", default = "free" }])`),
			},
			{
				// Removing the optional settings clears them.
				Config: testAccWorkflowConfig(name, "2d", ""),
				Check:  resource.TestCheckNoResourceAttr(address, "conversion_json"),
			},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"sensitive_inputs_wo", "sensitive_inputs_wo_version"},
			},
		},
	})
}

// TestWorkflow_EmailStep checks a step whose template makes PostHog add values the
// configuration leaves out: an email step gets a templating language, the email
// designer's layout and UTM settings. The workflow stays a draft, so it never sends.
func TestWorkflow_EmailStep(t *testing.T) {
	skipIfNotAcceptance(t)
	testAccPreCheck(t)

	const address = "posthog_workflow.email"
	name := acctest.RandomWithPrefix("tf-acc-workflow-email")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccWorkflowEmailConfig(name, "Welcome"),
				Check:  resource.TestCheckResourceAttr(address, "status", "draft"),
			},
			{Config: testAccWorkflowEmailConfig(name, "Welcome"), PlanOnly: true},
			{Config: testAccWorkflowEmailConfig(name, "Welcome aboard")},
			{Config: testAccWorkflowEmailConfig(name, "Welcome aboard"), PlanOnly: true},
		},
	})
}

func testAccWorkflowEmailConfig(name, subject string) string {
	return fmt.Sprintf(`
resource "posthog_workflow" "email" {
  name = %q

  variables_json = jsonencode([{ key = "credits", label = "Credits", type = "number", default = "5" }])

  actions_json = jsonencode([
    { id = "trigger_node", name = "Signed up", type = "trigger", config = {
      type    = "event"
      filters = { events = [{ id = "user_signed_up", name = "user_signed_up", type = "events" }] }
    } },
    { id = "welcome", name = "Welcome email", type = "function_email", config = {
      template_id = "template-email"
      inputs = { email = { value = {
        to      = { email = "{{ person.properties.email }}", name = "" }
        from    = { email = "hello@example.invalid", name = "Example" }
        subject = %q
        html    = "<p>Hi {{ person.properties.name }}</p>"
        text    = "Hi"
      } } }
    } },
    { id = "exit_node", name = "Exit", type = "exit", config = {} },
  ])

  edges_json = jsonencode([
    { from = "trigger_node", to = "welcome", type = "continue" },
    { from = "welcome", to = "exit_node", type = "continue" },
  ])
}
`, name, subject)
}

func testAccWorkflowConfig(name, wait, extra string) string {
	return fmt.Sprintf(`
resource "posthog_workflow" "test" {
  name = %q
  %s

  actions_json = jsonencode([
    { id = "trigger_node", name = "Signed up", type = "trigger", config = {
      type = "event"
      filters = {
        events               = [{ id = "user_signed_up", name = "user_signed_up", type = "events" }]
        filter_test_accounts = true
      }
    } },
    { id = "wait_checkout", name = "Wait for checkout", type = "wait_until_condition", config = {
      condition         = { filters = null }
      events            = [{ filters = { events = [{ id = "checkout_session_completed", name = "checkout_session_completed", type = "events" }] } }]
      max_wait_duration = %q
    } },
    { id = "nudge", name = "Nudge", type = "function", config = {
      template_id = "template-webhook"
      inputs      = { url = { value = "https://example.invalid/nudge" } }
    } },
    { id = "exit_node", name = "Exit", type = "exit", config = {} },
  ])

  edges_json = jsonencode([
    { from = "trigger_node", to = "wait_checkout", type = "continue" },
    { from = "wait_checkout", to = "exit_node", type = "branch", index = 0 },
    { from = "wait_checkout", to = "nudge", type = "continue" },
    { from = "nudge", to = "exit_node", type = "continue" },
  ])

  sensitive_inputs_wo         = jsonencode({ nudge = { signing_secret = { value = "tf-acc-not-a-real-secret" } } })
  sensitive_inputs_wo_version = 1
}
`, name, extra, wait)
}
