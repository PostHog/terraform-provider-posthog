package tests

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/posthog/terraform-provider/pkg/httpclient"
)

func testAccCheckEndpointDestroy(s *terraform.State) error {
	client := httpclient.NewDefaultClient(
		os.Getenv("POSTHOG_HOST"),
		os.Getenv("POSTHOG_API_KEY"),
		"test",
	)
	projectID := os.Getenv("POSTHOG_PROJECT_ID")

	for _, rs := range s.RootModule().Resources {
		if rs.Type != "posthog_endpoint" {
			continue
		}

		_, status, err := client.GetEndpoint(context.Background(), projectID, rs.Primary.ID)
		if err != nil {
			if status == httpclient.HTTPStatusCode(http.StatusNotFound) {
				continue
			}
			return fmt.Errorf("unexpected error checking endpoint %s: %w", rs.Primary.ID, err)
		}
		return fmt.Errorf("endpoint %s still exists", rs.Primary.ID)
	}

	return nil
}

// endpointTestName returns a name PostHog accepts: it must start with a letter
// and hold only letters, digits, hyphens and underscores.
func endpointTestName() string {
	return acctest.RandomWithPrefix("tf-acc-test")
}

func TestEndpoint_Basic(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEndpointDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccEndpointBasic(rName, "SELECT count() FROM events"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_endpoint.test", "id", rName),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "name", rName),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "current_version", "1"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "is_active", "true"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "is_materialized", "false"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "data_freshness_seconds", "86400"),
					resource.TestCheckResourceAttrSet("posthog_endpoint.test", "run_url"),
					resource.TestCheckResourceAttrSet("posthog_endpoint.test", "created_at"),
				),
			},
			{
				Config:   testAccEndpointBasic(rName, "SELECT count() FROM events"),
				PlanOnly: true,
			},
			{
				ResourceName:      "posthog_endpoint.test",
				ImportState:       true,
				ImportStateId:     rName,
				ImportStateVerify: true,
			},
		},
	})
}

// TestEndpoint_QueryChangeCreatesVersion pins that a changed query updates the
// endpoint in place and PostHog saves it as the next version.
func TestEndpoint_QueryChangeCreatesVersion(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEndpointDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccEndpointBasic(rName, "SELECT count() FROM events"),
				Check:  resource.TestCheckResourceAttr("posthog_endpoint.test", "current_version", "1"),
			},
			{
				Config: testAccEndpointBasic(rName, "SELECT count() FROM events WHERE event = '$pageview'"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("posthog_endpoint.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue("posthog_endpoint.test", tfjsonpath.New("current_version")),
					},
				},
				Check: resource.TestCheckResourceAttr("posthog_endpoint.test", "current_version", "2"),
			},
		},
	})
}

func TestEndpoint_RenameReplaces(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEndpointDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccEndpointBasic(rName, "SELECT 1"),
			},
			{
				Config: testAccEndpointBasic(rName+"-renamed", "SELECT 1"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("posthog_endpoint.test", plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
				Check: resource.TestCheckResourceAttr("posthog_endpoint.test", "id", rName+"-renamed"),
			},
		},
	})
}

// TestEndpoint_OptionalFields sets and then removes every optional attribute,
// so removing one clears it in PostHog instead of leaving the old value.
func TestEndpoint_OptionalFields(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEndpointDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccEndpointAllFields(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_endpoint.test", "description", "Events in the last day"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "data_freshness_seconds", "3600"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "is_active", "false"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "tags.#", "1"),
					resource.TestCheckTypeSetElemAttr("posthog_endpoint.test", "tags.*", "tf-acc"),
				),
			},
			{
				Config:   testAccEndpointAllFields(rName),
				PlanOnly: true,
			},
			{
				Config: testAccEndpointBasic(rName, "SELECT count() FROM events WHERE timestamp >= now() - INTERVAL 1 DAY"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("posthog_endpoint.test", "description"),
					resource.TestCheckNoResourceAttr("posthog_endpoint.test", "tags.#"),
					// Optional+Computed attributes keep their last value when removed.
					resource.TestCheckResourceAttr("posthog_endpoint.test", "data_freshness_seconds", "3600"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "is_active", "false"),
				),
			},
			{
				Config:   testAccEndpointBasic(rName, "SELECT count() FROM events WHERE timestamp >= now() - INTERVAL 1 DAY"),
				PlanOnly: true,
			},
		},
	})
}

// TestEndpoint_Variables pins the documented variable wiring: the query names
// the variable by code name and declares it keyed by its UUID. PostHog adds the
// variable's value to the stored query, which must not show as drift.
func TestEndpoint_Variables(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := testAccCheckEndpointDestroy(s); err != nil {
				return err
			}
			return testAccCheckInsightVariableDestroy(s)
		},
		Steps: []resource.TestStep{
			{
				Config: testAccEndpointWithVariable(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_endpoint.test", "current_version", "1"),
					resource.TestCheckResourceAttrSet("posthog_endpoint.test", "query_json"),
				),
			},
			{
				Config:   testAccEndpointWithVariable(rName),
				PlanOnly: true,
			},
			{
				ResourceName:      "posthog_endpoint.test",
				ImportState:       true,
				ImportStateId:     rName,
				ImportStateVerify: true,
			},
		},
	})
}

// TestEndpoint_UndeclaredVariable pins that a query may name a variable only in
// its SQL. PostHog fills in query.variables from the code name, which must not
// show as drift.
func TestEndpoint_UndeclaredVariable(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := testAccCheckEndpointDestroy(s); err != nil {
				return err
			}
			return testAccCheckInsightVariableDestroy(s)
		},
		Steps: []resource.TestStep{
			{
				Config: testAccEndpointWithUndeclaredVariable(rName),
				Check:  resource.TestCheckResourceAttr("posthog_endpoint.test", "current_version", "1"),
			},
			{
				Config:   testAccEndpointWithUndeclaredVariable(rName),
				PlanOnly: true,
			},
		},
	})
}

// TestEndpoint_InsightQuery pins that an endpoint can run an insight query, and
// that the defaults PostHog adds to the stored query do not show as drift.
func TestEndpoint_InsightQuery(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEndpointDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccEndpointTrends(rName, "day"),
				Check:  resource.TestCheckResourceAttr("posthog_endpoint.test", "current_version", "1"),
			},
			{
				Config:   testAccEndpointTrends(rName, "day"),
				PlanOnly: true,
			},
			{
				Config: testAccEndpointTrends(rName, "week"),
				Check:  resource.TestCheckResourceAttr("posthog_endpoint.test", "current_version", "2"),
			},
		},
	})
}

// TestEndpoint_OptionalBreakdownProperties changes the query of an endpoint that
// has optional breakdowns. PostHog drops an optional breakdown the new query no
// longer has, so the apply must either keep the configured list or fail with
// PostHog's error.
func TestEndpoint_OptionalBreakdownProperties(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEndpointDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccEndpointBreakdown(rName, "day", "$browser", "$browser"),
				Check:  resource.TestCheckTypeSetElemAttr("posthog_endpoint.test", "optional_breakdown_properties.*", "$browser"),
			},
			{
				Config:   testAccEndpointBreakdown(rName, "day", "$browser", "$browser"),
				PlanOnly: true,
			},
			{
				Config: testAccEndpointBreakdown(rName, "week", "$browser", "$browser"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_endpoint.test", "current_version", "2"),
					resource.TestCheckTypeSetElemAttr("posthog_endpoint.test", "optional_breakdown_properties.*", "$browser"),
				),
			},
			{
				Config: testAccEndpointBreakdown(rName, "week", "$os", "$os"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_endpoint.test", "current_version", "3"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "optional_breakdown_properties.#", "1"),
					resource.TestCheckTypeSetElemAttr("posthog_endpoint.test", "optional_breakdown_properties.*", "$os"),
				),
			},
			{
				Config:      testAccEndpointBreakdown(rName, "week", "$browser", "$os"),
				ExpectError: regexp.MustCompile(`Unknown breakdown\s+property`),
			},
		},
	})
}

// TestEndpoint_EmptyDescriptionAndQueryVersion pins two values that read back
// differently from what was configured. PostHog returns an empty description
// for an endpoint without one, and it upgrades a query's schema version, which
// the PostHog UI adds to the queries it shows.
func TestEndpoint_EmptyDescriptionAndQueryVersion(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()
	config := fmt.Sprintf(`
provider "posthog" {}

resource "posthog_endpoint" "test" {
  name        = %[1]q
  description = ""
  query_json = jsonencode({
    kind    = "TrendsQuery"
    version = 2
    series  = [{ kind = "EventsNode", event = "$pageview", math = "total", version = 1 }]
  })
}
`, rName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEndpointDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr("posthog_endpoint.test", "description", ""),
			},
			{
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

// TestEndpoint_ActivationKnownAfterApply deactivates a materialized endpoint
// through a value Terraform only knows during apply. The plan cannot tell
// whether materialization survives, so it must not promise that it does.
func TestEndpoint_ActivationKnownAfterApply(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()
	config := func(active bool, attributes string) string {
		return fmt.Sprintf(`
resource "terraform_data" "active" {
  input = %[1]t
}
`, active) + testAccEndpointWithAttributes(rName, "is_active = terraform_data.active.output\n"+attributes)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := testAccCheckEndpointDestroy(s); err != nil {
				return err
			}
			return testAccCheckInsightVariableDestroy(s)
		},
		Steps: []resource.TestStep{
			{
				Config: config(true, "is_materialized = true"),
				Check:  resource.TestCheckResourceAttr("posthog_endpoint.test", "is_materialized", "true"),
			},
			{
				Config: config(true, ""),
				Check:  resource.TestCheckResourceAttr("posthog_endpoint.test", "is_materialized", "true"),
			},
			{
				Config: config(false, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_endpoint.test", "is_active", "false"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "is_materialized", "false"),
				),
			},
			{
				Config:   config(false, ""),
				PlanOnly: true,
			},
		},
	})
}

// TestEndpoint_Materialization turns materialization on with bucket overrides,
// removes the overrides, then turns materialization off. is_materialized must
// read true straight after the apply, before the first run has finished.
func TestEndpoint_Materialization(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := testAccCheckEndpointDestroy(s); err != nil {
				return err
			}
			return testAccCheckInsightVariableDestroy(s)
		},
		Steps: []resource.TestStep{
			{
				Config: testAccEndpointMaterialized(rName, true, `{ day = "hour" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_endpoint.test", "is_materialized", "true"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "bucket_overrides.day", "hour"),
				),
			},
			{
				Config:   testAccEndpointMaterialized(rName, true, `{ day = "hour" }`),
				PlanOnly: true,
			},
			{
				Config: testAccEndpointMaterialized(rName, true, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_endpoint.test", "is_materialized", "true"),
					resource.TestCheckNoResourceAttr("posthog_endpoint.test", "bucket_overrides.%"),
				),
			},
			{
				Config:   testAccEndpointMaterialized(rName, true, ""),
				PlanOnly: true,
			},
			{
				Config: testAccEndpointMaterialized(rName, false, ""),
				Check:  resource.TestCheckResourceAttr("posthog_endpoint.test", "is_materialized", "false"),
			},
		},
	})
}

// TestEndpoint_MaterializedUpdates changes a materialized endpoint without
// touching its materialization. A description change must keep the bucket
// overrides, and deactivating the endpoint must turn materialization off even
// though the configuration no longer mentions it.
func TestEndpoint_MaterializedUpdates(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := endpointTestName()
	materialized := func(description string) string {
		return testAccEndpointWithAttributes(rName, fmt.Sprintf(`
  description      = %q
  is_materialized  = true
  bucket_overrides = { day = "hour" }`, description))
	}
	deactivated := testAccEndpointWithAttributes(rName, `
  is_active = false`)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := testAccCheckEndpointDestroy(s); err != nil {
				return err
			}
			return testAccCheckInsightVariableDestroy(s)
		},
		Steps: []resource.TestStep{
			{
				Config: materialized("before"),
				Check:  resource.TestCheckResourceAttr("posthog_endpoint.test", "bucket_overrides.day", "hour"),
			},
			{
				Config: materialized("after"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_endpoint.test", "description", "after"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "is_materialized", "true"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "bucket_overrides.day", "hour"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "current_version", "1"),
				),
			},
			{
				Config:   materialized("after"),
				PlanOnly: true,
			},
			{
				Config: deactivated,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_endpoint.test", "is_active", "false"),
					resource.TestCheckResourceAttr("posthog_endpoint.test", "is_materialized", "false"),
					resource.TestCheckNoResourceAttr("posthog_endpoint.test", "bucket_overrides.%"),
				),
			},
			{
				Config:   deactivated,
				PlanOnly: true,
			},
		},
	})
}

func testAccEndpointBasic(name, sql string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_endpoint" "test" {
  name = %[1]q
  query_json = jsonencode({
    kind  = "HogQLQuery"
    query = %[2]q
  })
}
`, name, sql)
}

func testAccEndpointAllFields(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_endpoint" "test" {
  name                   = %[1]q
  description            = "Events in the last day"
  data_freshness_seconds = 3600
  is_active              = false
  tags                   = ["tf-acc"]
  query_json = jsonencode({
    kind  = "HogQLQuery"
    query = "SELECT count() FROM events WHERE timestamp >= now() - INTERVAL 1 DAY"
  })
}
`, name)
}

func testAccEndpointWithVariable(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_insight_variable" "event_name" {
  name               = "%[1]s event"
  type               = "String"
  default_value_json = jsonencode("$pageview")
}

resource "posthog_endpoint" "test" {
  name = %[1]q
  query_json = jsonencode({
    kind  = "HogQLQuery"
    query = "SELECT count() FROM events WHERE event = {variables.${posthog_insight_variable.event_name.code_name}}"
    variables = {
      (posthog_insight_variable.event_name.id) = {
        variableId = posthog_insight_variable.event_name.id
        code_name  = posthog_insight_variable.event_name.code_name
      }
    }
  })
}
`, name)
}

func testAccEndpointWithUndeclaredVariable(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_insight_variable" "event_name" {
  name               = "%[1]s event"
  type               = "String"
  default_value_json = jsonencode("$pageview")
}

resource "posthog_endpoint" "test" {
  name = %[1]q
  query_json = jsonencode({
    kind  = "HogQLQuery"
    query = "SELECT count() FROM events WHERE event = {variables.${posthog_insight_variable.event_name.code_name}}"
  })
}
`, name)
}

func testAccEndpointTrends(name, interval string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_endpoint" "test" {
  name = %[1]q
  query_json = jsonencode({
    kind      = "TrendsQuery"
    series    = [{ kind = "EventsNode", event = "$pageview", math = "total" }]
    dateRange = { date_from = "-30d" }
    interval  = %[2]q
  })
}
`, name, interval)
}

// testAccEndpointBreakdown is a trends endpoint broken down by one event
// property, with one optional breakdown property.
func testAccEndpointBreakdown(name, interval, breakdown, optional string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_endpoint" "test" {
  name                          = %[1]q
  optional_breakdown_properties = [%[4]q]
  query_json = jsonencode({
    kind            = "TrendsQuery"
    series          = [{ kind = "EventsNode", event = "$pageview", math = "total" }]
    interval        = %[2]q
    breakdownFilter = { breakdowns = [{ property = %[3]q, type = "event" }] }
  })
}
`, name, interval, breakdown, optional)
}

func testAccEndpointMaterialized(name string, materialized bool, overrides string) string {
	overridesLine := ""
	if overrides != "" {
		overridesLine = "bucket_overrides = " + overrides
	}
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_insight_variable" "since" {
  name               = "%[1]s since"
  type               = "String"
  default_value_json = jsonencode("2026-01-01")
}

resource "posthog_endpoint" "test" {
  name            = %[1]q
  is_materialized = %[2]t
  %[3]s
  query_json = jsonencode({
    kind  = "HogQLQuery"
    query = "SELECT toStartOfDay(timestamp) AS day, count() AS c FROM events WHERE timestamp >= {variables.${posthog_insight_variable.since.code_name}} GROUP BY day"
  })
}
`, name, materialized, overridesLine)
}

// testAccEndpointWithAttributes is an endpoint over a query PostHog can
// materialize, with the given attribute lines added.
func testAccEndpointWithAttributes(name, attributes string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_insight_variable" "since" {
  name               = "%[1]s since"
  type               = "String"
  default_value_json = jsonencode("2026-01-01")
}

resource "posthog_endpoint" "test" {
  name = %[1]q
  %[2]s
  query_json = jsonencode({
    kind  = "HogQLQuery"
    query = "SELECT toStartOfDay(timestamp) AS day, count() AS c FROM events WHERE timestamp >= {variables.${posthog_insight_variable.since.code_name}} GROUP BY day"
  })
}
`, name, attributes)
}
