resource "posthog_error_tracking_severity_rule" "checkout" {
  severity = "high"

  filters_json = jsonencode({
    type = "AND"
    values = [
      {
        type     = "event"
        key      = "$exception_handled"
        operator = "exact"
        value    = false
      },
      {
        type     = "event"
        key      = "$exception_sources"
        operator = "icontains"
        value    = ["src/checkout/"]
      }
    ]
  })
}
