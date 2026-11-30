resource "posthog_error_tracking_grouping_rule" "example" {
  filters_json = jsonencode({
    type = "AND"
    values = [{
      type     = "event"
      key      = "$exception_values"
      operator = "icontains"
      value    = ["Demo catalog request failed"]
    }]
  })
}
