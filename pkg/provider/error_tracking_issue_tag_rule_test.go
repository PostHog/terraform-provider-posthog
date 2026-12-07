package provider

import (
	"fmt"
	"maps"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestErrorTrackingIssueTagRuleLifecycle(t *testing.T) {
	const name = "posthog_error_tracking_issue_tag_rule"
	const address = name + ".test"
	const filters = `{"type":"AND","values":[{"key":"$exception_sources","value":["src/catalog/"]}]}`
	const storedFilters = `{"type":"AND","values":[{"key":"$exception_sources","operator":"exact","type":"event","value":["src/catalog/"]}]}`
	const tagKey = "catalog-tag"
	server := newErrorTrackingRuleServerWithResponse(t, "tag_rules", func(rule map[string]any) map[string]any {
		response := maps.Clone(rule)
		group := maps.Clone(rule["filters"].(map[string]any))
		leaf := maps.Clone(group["values"].([]any)[0].(map[string]any))
		if _, ok := leaf["type"]; !ok {
			leaf["type"] = "event"
		}
		if _, ok := leaf["operator"]; !ok {
			leaf["operator"] = "exact"
		}
		group["values"] = []any{leaf}
		response["filters"] = group
		response["key"] = tagKey
		return response
	}, "label", "description")
	config := func(filters, fields string) string {
		return errorTrackingRuleConfigWithFilters(server.URL, name, fmt.Sprintf("%q", filters), fields)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: errorTrackingRuleProviders(),
		CheckDestroy:             server.checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(filters, "label = \"Catalog\"\n  description = \"Catalog errors\""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "key", tagKey),
					resource.TestCheckResourceAttr(address, "filters_json", filters),
				),
			},
			{
				Config: config(storedFilters, `label = "Catalog errors"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", errorTrackingRuleID),
					resource.TestCheckResourceAttr(address, "label", "Catalog errors"),
					resource.TestCheckResourceAttr(address, "description", ""),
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
