---
"terraform-provider-posthog": patch
---

**`posthog_hog_function`:** importing a function no longer stores `bytecode_contract` or `bytecode_error` in `filters_json`, `inputs_json`, `mappings_json` or `masking_json`, so the first plan after an import no longer tries to remove them. PostHog adds those fields when it compiles a function. A configuration that lists one of these fields, or `bytecode` or `order`, such as one generated with `terraform plan -generate-config-out`, keeps its value and plans clean: PostHog computes these fields itself on every save. Existing configurations do not need a change. State imported with an earlier version shows the removal once more; applying it leaves the function as it is.
