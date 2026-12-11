# Import using: project_id/endpoint_name
terraform import posthog_endpoint.example 12345/daily-signups

# If project_id is configured at the provider level, you can omit it:
terraform import posthog_endpoint.example daily-signups

# The first plan after an import can show an in-place update of query_json,
# because PostHog stores defaults and variables that the configuration leaves
# out. Applying it does not change the endpoint or create a new version.
