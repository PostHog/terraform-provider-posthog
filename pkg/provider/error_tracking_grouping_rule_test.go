package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestErrorTrackingGroupingRuleLifecycle(t *testing.T) {
	const address = "posthog_error_tracking_grouping_rule.test"
	server := newErrorTrackingRuleServer(t, "grouping_rules")
	config := func(message string) string {
		return errorTrackingRuleConfig(server.URL, "posthog_error_tracking_grouping_rule", message, "")
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: errorTrackingRuleProviders(),
		CheckDestroy:             server.checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("catalog request failed"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", errorTrackingRuleID),
					resource.TestCheckResourceAttr(address, "order_key", "0"),
				),
			},
			{
				Config: config("catalog request timed out"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", errorTrackingRuleID),
					resource.TestCheckResourceAttr(address, "filters_json", errorTrackingRuleFilters("catalog request timed out")),
				),
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateId:     errorTrackingRuleID,
				ImportStateVerify: true,
			},
		},
	})
}
