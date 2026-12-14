package provider

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const workloadTrustPolicyID = "01900000-0000-7000-8000-0000000000b1"

type workloadTrustPolicyServer struct {
	*httptest.Server
	mu      sync.Mutex
	changes map[string]any
	deleted bool
	writes  []string
}

// set replaces what differs from the policy as first imported, as an edit in the PostHog app would.
func (s *workloadTrustPolicyServer) set(changes map[string]any, deleted bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changes, s.deleted = changes, deleted
}

func newWorkloadTrustPolicyServer(t *testing.T) *workloadTrustPolicyServer {
	s := &workloadTrustPolicyServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.Method != http.MethodGet {
			s.writes = append(s.writes, r.Method+" "+r.URL.Path)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if s.deleted || r.URL.Path != "/api/projects/123/workload_trust_policies/"+workloadTrustPolicyID+"/" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		policy := map[string]any{
			"id":              workloadTrustPolicyID,
			"name":            "Upload source maps",
			"issuer":          "https://token.actions.githubusercontent.com",
			"provider":        "github_actions",
			"subject":         "123456789",
			"subject_name":    "example/app",
			"conditions":      map[string]any{"environment": "production"},
			"scopes":          []string{"error_tracking:write"},
			"enabled":         true,
			"service_account": map[string]any{"id": "01900000-0000-7000-8000-0000000000c1", "name": "CI", "is_active": true},
			"created_at":      "2026-12-01T00:00:00Z",
			"updated_at":      "2026-12-01T00:00:00Z",
		}
		maps.Copy(policy, s.changes)
		w.Header().Set("Content-Type", "application/json")
		assert.NoError(t, json.NewEncoder(w).Encode(policy))
	}))
	t.Cleanup(s.Close)
	return s
}

// TestWorkloadTrustPolicyImportOnly walks the lifecycle of an import-only policy: adopt it with a
// clean plan, see changes made in the app, and never write to PostHog.
func TestWorkloadTrustPolicyImportOnly(t *testing.T) {
	server := newWorkloadTrustPolicyServer(t)
	providerBlock := fmt.Sprintf(`
provider "posthog" {
  host            = %q
  api_key         = "test-api-key"
  project_id      = "123"
  organization_id = ""
}
`, server.URL)
	policy := providerBlock + `
resource "posthog_workload_trust_policy" "test" {
  name         = "Upload source maps"
  issuer       = "https://token.actions.githubusercontent.com"
  subject      = "123456789"
  subject_name = "example/app"
  conditions   = { environment = "production" }
  scopes       = ["error_tracking:write"]
  service_account_id = "01900000-0000-7000-8000-0000000000c1"
}
`
	withoutServiceAccount := strings.Replace(policy, `  service_account_id = "01900000-0000-7000-8000-0000000000c1"`, "", 1)
	require.NotEqual(t, policy, withoutServiceAccount)
	imported := policy + `
import {
  to = posthog_workload_trust_policy.test
  id = "` + workloadTrustPolicyID + `"
}
`
	removed := providerBlock + `
removed {
  from = posthog_workload_trust_policy.test
  lifecycle {
    destroy = false
  }
}
`
	const address = "posthog_workload_trust_policy.test"
	driftStep := func(changes map[string]any) resource.TestStep {
		return resource.TestStep{
			PreConfig:          func() { server.set(changes, false) },
			Config:             policy,
			PlanOnly:           true,
			ExpectNonEmptyPlan: true,
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: errorTrackingRuleProviders(),
		Steps: []resource.TestStep{
			{
				Config:      policy,
				ExpectError: regexp.MustCompile(`can't be created with Terraform`),
			},
			{
				Config: imported,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionNoop)},
				},
				Check: resource.TestCheckResourceAttr(address, "workload_provider", "github_actions"),
			},
			{Config: policy, PlanOnly: true},
			{
				// Leaving the service account out of the configuration shows the policy's one as a difference,
				// so a service account changed in the app can't go unnoticed.
				Config:             withoutServiceAccount,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPreRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(address, tfjsonpath.New("service_account_id"), knownvalue.Null()),
					},
				},
			},
			driftStep(map[string]any{"scopes": []string{"error_tracking:write", "feature_flag:write"}}),
			driftStep(map[string]any{"conditions": map[string]any{}}),
			driftStep(map[string]any{"enabled": false}),
			driftStep(map[string]any{"service_account": map[string]any{"id": "01900000-0000-7000-8000-0000000000c2"}}),
			{
				Config:      policy,
				ExpectError: regexp.MustCompile(`can't be changed with Terraform`),
			},
			{
				// Changed back in the app: the refresh clears the difference.
				PreConfig: func() { server.set(nil, false) },
				Config:    policy,
			},
			{
				Config:      policy,
				Destroy:     true,
				ExpectError: regexp.MustCompile(`(?s)can't be deleted with\s+Terraform`),
			},
			{
				PreConfig:   func() { server.set(nil, true) },
				Config:      policy,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`can't be created with Terraform`),
			},
			{
				PreConfig: func() { server.set(nil, false) },
				Config:    removed,
			},
		},
	})

	assert.Empty(t, server.writes, "the provider must not write to PostHog")
}
