resource "posthog_error_tracking_grouping_rule" "example" {
  # Check $exception_sources on an event before choosing a path. It comes from
  # in-app stack frames and can be empty or contain bundled paths.
  filters_json = jsonencode({
    type = "AND"
    values = [
      {
        type     = "event"
        key      = "$exception_types"
        operator = "exact"
        value    = ["TimeoutError"]
      },
      {
        type     = "event"
        key      = "$exception_sources"
        operator = "icontains"
        value    = ["src/catalog/"]
      }
    ]
  })
}
