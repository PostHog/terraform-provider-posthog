---
"terraform-provider-posthog": patch
---

**`posthog_alert`, `posthog_logs_alert`:** Importing an alert no longer marks it as managed by Terraform in PostHog until the import is applied. The reads an import makes send `X-PostHog-Managed-Read: skip`, so running `terraform plan` with an `import` block and never applying it leaves the alert as it was. The first refresh after the import is applied marks it as usual.
