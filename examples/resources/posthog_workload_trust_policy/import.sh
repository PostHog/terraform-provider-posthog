# The API lists the policies of a project with their IDs:
#   curl -H "Authorization: Bearer $POSTHOG_API_KEY" \
#     https://us.posthog.com/api/projects/12345/workload_trust_policies/

# Import using: project_id/policy_id
terraform import posthog_workload_trust_policy.example 12345/01900000-0000-7000-8000-000000000000

# If project_id is configured at the provider level, you can omit it:
terraform import posthog_workload_trust_policy.example 01900000-0000-7000-8000-000000000000
