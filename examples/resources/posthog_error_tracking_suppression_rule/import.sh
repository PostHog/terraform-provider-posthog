# Import using the project ID and rule UUID.
terraform import posthog_error_tracking_suppression_rule.example 12345/01900000-0000-7000-8000-000000000000

# Omit the project ID if the provider has a default project.
terraform import posthog_error_tracking_suppression_rule.example 01900000-0000-7000-8000-000000000000
