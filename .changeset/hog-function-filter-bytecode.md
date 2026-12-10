---
"terraform-provider-posthog": patch
---

**`posthog_hog_function`:** `filters_json`, `inputs_json`, `mappings_json` and `masking_json` no longer keep `bytecode_contract` or `bytecode_error`. PostHog adds those when it compiles a function, including after a save in the UI, and they came back on every apply. Existing configurations do not need a change.
