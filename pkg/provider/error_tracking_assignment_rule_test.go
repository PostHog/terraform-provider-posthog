package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestErrorTrackingAssignmentRuleLifecycle(t *testing.T) {
	const name = "posthog_error_tracking_assignment_rule"
	const address = name + ".test"
	const roleID = "01900000-0000-7000-8000-000000000001"
	server := newErrorTrackingRuleServer(t, "assignment_rules", "assignee")
	config := func(extra string) string {
		return errorTrackingRuleConfig(server.URL, name, "billing failed", extra)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: errorTrackingRuleProviders(),
		CheckDestroy:             server.checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("assignee_user_id = 42"),
				Check:  resource.TestCheckResourceAttr(address, "assignee_user_id", "42"),
			},
			{
				Config: config(`assignee_role_id = "` + roleID + `"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", errorTrackingRuleID),
					resource.TestCheckResourceAttr(address, "assignee_role_id", roleID),
					resource.TestCheckNoResourceAttr(address, "assignee_user_id"),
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
