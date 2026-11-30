package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestErrorTrackingSeverityRuleLifecycle(t *testing.T) {
	const name = "posthog_error_tracking_severity_rule"
	const address = name + ".test"
	server := newErrorTrackingRuleServer(t, "severity_rules", "severity")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: errorTrackingRuleProviders(),
		CheckDestroy:             server.checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: errorTrackingRuleConfig(server.URL, name, "checkout failed", `severity = "high"`),
				Check:  resource.TestCheckResourceAttr(address, "severity", "high"),
			},
			{
				Config: errorTrackingRuleConfig(server.URL, name, "checkout failed", `severity = "critical"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", errorTrackingRuleID),
					resource.TestCheckResourceAttr(address, "severity", "critical"),
				),
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateId:     "123/" + errorTrackingRuleID,
				ImportStateVerify: true,
			},
		},
	})
}
