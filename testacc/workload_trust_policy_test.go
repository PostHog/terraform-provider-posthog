package tests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/posthog/terraform-provider/pkg/httpclient"
	"github.com/stretchr/testify/require"
)

// TestWorkloadTrustPolicy_Import imports an existing policy, because the API cannot create one.
// Set POSTHOG_WORKLOAD_TRUST_POLICY_ID to a policy in POSTHOG_PROJECT_ID, created in the PostHog app.
func TestWorkloadTrustPolicy_Import(t *testing.T) {
	skipIfNotAcceptance(t)
	policyID := os.Getenv("POSTHOG_WORKLOAD_TRUST_POLICY_ID")
	if policyID == "" {
		t.Skip("POSTHOG_WORKLOAD_TRUST_POLICY_ID is required for workload trust policy tests")
	}
	testAccPreCheck(t)

	client := httpclient.NewDefaultClient(os.Getenv("POSTHOG_HOST"), os.Getenv("POSTHOG_API_KEY"), "test")
	policy, _, err := client.GetWorkloadTrustPolicy(context.Background(), os.Getenv("POSTHOG_PROJECT_ID"), policyID)
	require.NoError(t, err)

	const address = "posthog_workload_trust_policy.test"
	config := testAccWorkloadTrustPolicyConfig(policy)
	imported := config + fmt.Sprintf(`
import {
  to = %s
  id = %q
}
`, address, policyID)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Configuration matching the policy imports without changing anything.
				Config: imported,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionNoop)},
				},
			},
			{Config: config, PlanOnly: true},
			{
				// Forget the policy so that teardown does not try to destroy it.
				Config: fmt.Sprintf(`
removed {
  from = %s
  lifecycle {
    destroy = false
  }
}
`, address),
			},
		},
	})
}

// testAccWorkloadTrustPolicyConfig writes the configuration that matches a policy as PostHog returns it.
func testAccWorkloadTrustPolicyConfig(policy httpclient.WorkloadTrustPolicy) string {
	// "${" and "%{" start a template sequence in an HCL string.
	escape := strings.NewReplacer("${", "$${", "%{", "%%{")
	quote := func(value string) string {
		return escape.Replace(fmt.Sprintf("%q", value))
	}

	var serviceAccountID string
	if policy.ServiceAccount != nil {
		serviceAccountID = policy.ServiceAccount.ID
	}

	var conditions, scopes strings.Builder
	for claim, value := range policy.Conditions {
		fmt.Fprintf(&conditions, "    %s = %s\n", quote(claim), quote(value))
	}
	for _, scope := range policy.Scopes {
		fmt.Fprintf(&scopes, "%s, ", quote(scope))
	}

	return fmt.Sprintf(`
resource "posthog_workload_trust_policy" "test" {
  name         = %s
  issuer       = %s
  subject      = %s
  subject_name = %s
  enabled      = %t
  service_account_id = %s
  conditions = {
%s  }
  scopes = [%s]
}
`, quote(policy.Name), quote(policy.Issuer), quote(policy.Subject), quote(policy.SubjectName),
		policy.Enabled, quote(serviceAccountID), conditions.String(), scopes.String())
}
