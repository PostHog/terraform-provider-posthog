# The secret is write-only: it is sent to PostHog and never stored in the plan or
# state. Write-only attributes need Terraform 1.11 or later.
variable "signing_secret" {
  type      = string
  sensitive = true
  ephemeral = true
}

# Wait up to three days after signup for a checkout, then nudge.
resource "posthog_workflow" "checkout_nudge" {
  name = "Checkout nudge"

  # Change to "active" to start running it.
  status = "draft"

  actions_json = jsonencode([
    {
      id   = "trigger_node"
      name = "Signed up"
      type = "trigger"
      config = {
        type = "event"
        filters = {
          events               = [{ id = "user_signed_up", name = "user_signed_up", type = "events" }]
          filter_test_accounts = true
        }
      }
    },
    {
      id   = "wait_checkout"
      name = "Wait for checkout"
      type = "wait_until_condition"
      config = {
        condition         = { filters = null }
        events            = [{ filters = { events = [{ id = "checkout_session_completed", name = "checkout_session_completed", type = "events" }] } }]
        max_wait_duration = "3d"
      }
    },
    {
      id   = "nudge"
      name = "Nudge"
      type = "function"
      config = {
        template_id = "template-webhook"
        inputs      = { url = { value = "https://example.com/nudge" } }
      }
    },
    { id = "exit_node", name = "Exit", type = "exit", config = {} },
  ])

  # The "branch" edge is taken when the checkout happens, "continue" when the wait runs out.
  edges_json = jsonencode([
    { from = "trigger_node", to = "wait_checkout", type = "continue" },
    { from = "wait_checkout", to = "exit_node", type = "branch", index = 0 },
    { from = "wait_checkout", to = "nudge", type = "continue" },
    { from = "nudge", to = "exit_node", type = "continue" },
  ])

  # Secret inputs, keyed by step id and then input name. They are sent when the workflow
  # is created and when the version changes.
  sensitive_inputs_wo = jsonencode({
    nudge = { signing_secret = { value = var.signing_secret } }
  })
  sensitive_inputs_wo_version = 1
}
