---
"terraform-provider-posthog": patch
---

**`posthog_workflow`:** New resource to manage workflows: trigger, steps and settings. Secret step inputs go in the write-only `sensitive_inputs_wo` attribute, which needs Terraform 1.11 or later and keeps them out of state.
