# Workload trust policies are import-only. Create the policy in the PostHog app,
# then import it. To have Terraform write the matching resource block for you,
# leave it out, add `provider = posthog` to the import block, and run
# `terraform plan -generate-config-out=generated.tf`. Remove the `provider` line
# once the file is written, because Terraform rejects it after that.
import {
  to = posthog_workload_trust_policy.deploy
  id = "01900000-0000-7000-8000-000000000000"
}

# Lets a GitHub Actions job deploying to production upload source maps.
resource "posthog_workload_trust_policy" "deploy" {
  name         = "Upload source maps"
  issuer       = "https://token.actions.githubusercontent.com"
  subject      = "123456789" # GitHub's repository ID
  subject_name = "example-org/example-app"

  conditions = {
    environment = "production"
  }

  scopes = ["error_tracking:write"]

  # The service account that tokens from this policy act as.
  service_account_id = "01900000-0000-7000-8000-000000000001"
}
