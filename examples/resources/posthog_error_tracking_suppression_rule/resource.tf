resource "posthog_error_tracking_suppression_rule" "example" {
  filters_json = jsonencode({
    type = "AND"
    values = [{
      type     = "event"
      key      = "$exception_message"
      operator = "exact"
      value    = ["Optional demo widget timed out"]
    }]
  })
  sampling_rate = 1
}
