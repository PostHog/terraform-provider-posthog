---
"terraform-provider-posthog": patch
---

**`posthog_workload_trust_policy`:** New resource to track a Trusted Workload policy. It is import-only, because PostHog only lets an organization admin or owner change a policy in the app: import an existing policy, and `terraform plan` shows when it no longer matches your configuration.
