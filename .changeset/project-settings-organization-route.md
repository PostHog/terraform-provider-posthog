---
"terraform-provider-posthog": patch
---

**`posthog_project_settings`:** With an organization set on the provider or on the resource's new `organization_id`, settings are read and written through `/api/organizations/{organization_id}/projects/{id}/`. A personal API key scoped to that organization now works whichever organization its user last opened in PostHog. Before, every read and write used `/api/environments/{id}/`, where PostHog takes the organization from the one the user last opened, so a scoped key failed with "API key does not have access to the requested organization" whenever that was another organization, including on `terraform import`.
  - A project that is not in that organization still uses `/api/environments/{id}/`, as before.
  - Without an organization, nothing changes.
