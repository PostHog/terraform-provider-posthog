data "posthog_role" "billing" {
  name = "Billing"
}

resource "posthog_error_tracking_assignment_rule" "billing" {
  assignee_role_id = data.posthog_role.billing.id

  filters_json = jsonencode({
    type = "AND"
    values = [{
      type     = "event"
      key      = "$exception_sources"
      operator = "icontains"
      value    = ["src/billing/"]
    }]
  })
}
