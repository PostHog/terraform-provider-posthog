# Import using: project_id/workflow_id
terraform import posthog_workflow.example 12345/01900000-0000-0000-0000-000000000000

# If project_id is configured at the provider level, you can omit it:
terraform import posthog_workflow.example 01900000-0000-0000-0000-000000000000

# Secrets are not imported. Leave sensitive_inputs_wo and its version out to keep
# the ones PostHog holds. If you set them, the first apply sends your values.
