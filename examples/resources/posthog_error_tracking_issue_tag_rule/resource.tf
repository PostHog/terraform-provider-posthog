resource "posthog_error_tracking_issue_tag_rule" "catalog" {
  label       = "Catalog"
  description = "Errors from the catalog code."

  filters_json = jsonencode({
    type = "AND"
    values = [{
      type     = "event"
      key      = "$exception_sources"
      operator = "icontains"
      value    = ["src/catalog/"]
    }]
  })
}
