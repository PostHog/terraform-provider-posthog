package tests

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/posthog/terraform-provider/pkg/httpclient"
)

// testAccCheckHogFunctionDestroy verifies the hog function has been destroyed (soft deleted).
func testAccCheckHogFunctionDestroy(s *terraform.State) error {
	client := httpclient.NewDefaultClient(
		os.Getenv("POSTHOG_HOST"),
		os.Getenv("POSTHOG_API_KEY"),
		"test",
	)
	projectID := os.Getenv("POSTHOG_PROJECT_ID")

	for _, rs := range s.RootModule().Resources {
		if rs.Type != "posthog_hog_function" {
			continue
		}

		_, status, err := client.GetHogFunction(context.Background(), projectID, rs.Primary.ID)
		if err == nil {
			return fmt.Errorf("hog_function %s still exists", rs.Primary.ID)
		}
		if status != httpclient.HTTPStatusCode(http.StatusNotFound) {
			return fmt.Errorf("expected 404, got %d", status)
		}
	}

	return nil
}

// TestHogFunction_WebhookDestination tests creating a webhook destination hog function.
func TestHogFunction_WebhookDestination(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccHogFunctionWebhook(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "true"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "id"),
				),
			},
		},
	})
}

// TestHogFunction_WithFilters tests creating a hog function with event filters.
func TestHogFunction_WithFilters(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccHogFunctionWithFilters(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "filters_json"),
				),
			},
		},
	})
}

// TestHogFunction_Update tests updating a hog function.
func TestHogFunction_Update(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			// Create
			{
				Config: testAccHogFunctionWebhook(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "true"),
				),
			},
			// Update name
			{
				Config: testAccHogFunctionWebhook(rName + "-updated"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName+"-updated"),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "true"),
				),
			},
			// Disable
			{
				Config: testAccHogFunctionDisabled(rName + "-updated"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName+"-updated"),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "false"),
				),
			},
		},
	})
}

// TestHogFunction_TemplateDescription tests that a function created from a template
// takes the template's description when the config leaves it out, and that removing
// a configured description keeps it.
func TestHogFunction_TemplateDescription(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")
	const address = "posthog_hog_function.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccHogFunctionTemplateDescription(rName, ""),
				Check:  resource.TestMatchResourceAttr(address, "description", regexp.MustCompile(`\S`)),
			},
			// An unrelated update keeps it
			{
				Config: testAccHogFunctionTemplateDescription(rName+"-updated", ""),
				Check:  resource.TestMatchResourceAttr(address, "description", regexp.MustCompile(`\S`)),
			},
			{
				Config: testAccHogFunctionTemplateDescription(rName+"-updated", `description = "Custom"`),
				Check:  resource.TestCheckResourceAttr(address, "description", "Custom"),
			},
			// Removed from the config
			{
				Config: testAccHogFunctionTemplateDescription(rName+"-updated", ""),
				Check:  resource.TestCheckResourceAttr(address, "description", "Custom"),
			},
			// Cleared
			{
				Config: testAccHogFunctionTemplateDescription(rName+"-updated", `description = ""`),
				Check:  resource.TestCheckResourceAttr(address, "description", ""),
			},
		},
	})
}

func testAccHogFunctionTemplateDescription(name, description string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  type        = "destination"
  enabled     = false
  template_id = "template-webhook"
  %s

  inputs_json = jsonencode({
    url = { value = "https://example.com/webhook" }
  })

  filters_json = jsonencode({
    events = [{
      id   = "$pageview"
      type = "events"
    }]
  })
}
`, name, description)
}

// TestHogFunction_EnableDisable tests enabling and disabling a hog function.
func TestHogFunction_EnableDisable(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			// Create enabled
			{
				Config: testAccHogFunctionWithEnabled(rName, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "true"),
				),
			},
			// Disable
			{
				Config: testAccHogFunctionWithEnabled(rName, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "false"),
				),
			},
			// Re-enable
			{
				Config: testAccHogFunctionWithEnabled(rName, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "true"),
				),
			},
		},
	})
}

// TestHogFunction_Import tests importing an existing hog function by ID.
func TestHogFunction_Import(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			// Create
			{
				Config: testAccHogFunctionWebhook(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
				),
			},
			// Import
			{
				ResourceName:            "posthog_hog_function.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"hog", "inputs_json", "inputs_schema_json", "filters_json"},
			},
		},
	})
}

// TestHogFunction_ServerComputedFields covers the fields PostHog adds when it
// compiles filters and inputs (bytecode, bytecode_contract, bytecode_error, order).
// A configuration that lists them, such as one generated with
// `terraform plan -generate-config-out` by an earlier provider version, keeps its
// values and plans clean even though the server computes different ones. An
// import stores none of them, so a configuration without them plans clean too.
func TestHogFunction_ServerComputedFields(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccHogFunctionWithServerFields(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("posthog_hog_function.test", "filters_json",
						regexp.MustCompile(`"bytecode_contract":"from-an-old-import"`)),
					resource.TestMatchResourceAttr("posthog_hog_function.test", "inputs_json",
						regexp.MustCompile(`"bytecode_contract":"from-an-old-import"`)),
				),
			},
			{
				Config:   testAccHogFunctionWithServerFields(rName),
				PlanOnly: true,
			},
			{
				ResourceName:            "posthog_hog_function.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"hog", "inputs_json", "inputs_schema_json", "filters_json"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					for _, attr := range []string{"filters_json", "inputs_json"} {
						value := states[0].Attributes[attr]
						if value == "" {
							return fmt.Errorf("imported %s is empty", attr)
						}
						if strings.Contains(value, "bytecode") || strings.Contains(value, `"order"`) {
							return fmt.Errorf("imported %s keeps a server-computed field: %s", attr, value)
						}
					}
					return nil
				},
			},
		},
	})
}

// TestHogFunction_ImportWithHogCode tests importing a hog function with explicit hog code.
// This verifies that the hog attribute is properly populated during import.
func TestHogFunction_ImportWithHogCode(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			// Create with explicit hog code
			{
				Config: testAccHogFunctionWithHogCode(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "hog"),
				),
			},
			// Import and verify hog is preserved (not ignored)
			{
				ResourceName:            "posthog_hog_function.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"inputs_json", "filters_json"},
			},
		},
	})
}

// TestHogFunction_AlertWebhookIntegration tests the full chain:
// insight → alert → hog_function webhook notification when alert fires.
func TestHogFunction_AlertWebhookIntegration(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccHogFunctionAlertWebhookIntegration(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					// Verify insight
					resource.TestCheckResourceAttr("posthog_insight.test", "name", rName+"-insight"),
					resource.TestCheckResourceAttrSet("posthog_insight.test", "id"),
					// Verify alert
					resource.TestCheckResourceAttr("posthog_alert.test", "name", rName+"-alert"),
					resource.TestCheckResourceAttr("posthog_alert.test", "threshold_type", "absolute"),
					resource.TestCheckResourceAttr("posthog_alert.test", "threshold_upper", "1000"),
					resource.TestCheckResourceAttr("posthog_alert.test", "calculation_interval", "daily"),
					resource.TestCheckResourceAttr("posthog_alert.test", "skip_weekend", "false"),
					resource.TestCheckResourceAttrSet("posthog_alert.test", "id"),
					// Verify hog function
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName+"-webhook"),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "type", "internal_destination"),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "true"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "id"),
				),
			},
		},
	})
}

// TestHogFunction_InsightAlertNotification proves that insight-alert Slack/webhook
// notifications (issue #130) can be managed today with the existing resources - no
// new resource and no schema change required. When a posthog_alert fires, PostHog
// emits the internal event $insight_alert_firing; routing it to a destination is a
// Hog function of type "internal_destination" that subscribes to that event and is
// filtered to the firing alert's id. This test wires the full chain:
// posthog_insight -> posthog_alert -> posthog_hog_function (hermetic webhook, which
// only needs a URL).
//
// The second step is PlanOnly and asserts an empty plan, proving there is no
// perpetual diff after apply (the server enriches filters with `bytecode`,
// which the provider strips away).
func TestHogFunction_InsightAlertNotification(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			// Create the insight -> alert -> internal_destination chain.
			{
				Config: testAccHogFunctionInsightAlertNotification(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					// Verify insight
					resource.TestCheckResourceAttr("posthog_insight.test", "name", rName+"-insight"),
					resource.TestCheckResourceAttrSet("posthog_insight.test", "id"),
					// Verify alert
					resource.TestCheckResourceAttr("posthog_alert.test", "name", rName+"-alert"),
					resource.TestCheckResourceAttr("posthog_alert.test", "threshold_type", "absolute"),
					resource.TestCheckResourceAttr("posthog_alert.test", "threshold_upper", "1000"),
					resource.TestCheckResourceAttr("posthog_alert.test", "calculation_interval", "daily"),
					resource.TestCheckResourceAttr("posthog_alert.test", "skip_weekend", "false"),
					resource.TestCheckResourceAttrSet("posthog_alert.test", "id"),
					// Verify hog function
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName+"-webhook"),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "type", "internal_destination"),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "true"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "id"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "filters_json"),
					// The subscription event is what makes this an alert notification.
					resource.TestMatchResourceAttr("posthog_hog_function.test", "filters_json",
						regexp.MustCompile(`\$insight_alert_firing`)),
				),
			},
			// Re-plan with the same config: must be a no-op (no perpetual diff).
			{
				Config:   testAccHogFunctionInsightAlertNotification(rName),
				PlanOnly: true,
			},
		},
	})
}

// TestHogFunction_ErrorTrackingAlert proves that PostHog error-tracking alerts
// (issue #131) can be managed today with the existing posthog_hog_function
// resource - no new resource required. An error-tracking alert is simply a Hog
// function of type "internal_destination" whose filters subscribe to one of the
// internal error-tracking events ($error_tracking_issue_created / _reopened /
// _spiking) and which forwards to a destination (here: the hermetic webhook
// template, which only needs a URL).
//
// The second step is PlanOnly and asserts an empty plan, proving there is no
// perpetual diff after apply (the server enriches filters with `source` and
// `bytecode`, which the provider strips/normalizes away).
func TestHogFunction_ErrorTrackingAlert(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			// Create the internal_destination alert.
			{
				Config: testAccHogFunctionErrorTrackingAlert(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "type", "internal_destination"),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "true"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "id"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "filters_json"),
					// The subscription event is what makes this an error-tracking alert.
					resource.TestMatchResourceAttr("posthog_hog_function.test", "filters_json",
						regexp.MustCompile(`\$error_tracking_issue_created`)),
				),
			},
			// Re-plan with the same config: must be a no-op (no perpetual diff).
			{
				Config:   testAccHogFunctionErrorTrackingAlert(rName),
				PlanOnly: true,
			},
		},
	})
}

func testAccHogFunctionErrorTrackingAlert(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

# Error-tracking alert: an internal_destination Hog function subscribing to the
# internal $error_tracking_issue_created event and forwarding to a webhook.
resource "posthog_hog_function" "test" {
  name        = %q
  description = "Alert on newly created error-tracking issues"
  type        = "internal_destination"
  enabled     = true
  template_id = "template-webhook"

  filters_json = jsonencode({
    events = [{
      id   = "$error_tracking_issue_created"
      type = "events"
    }]
  })

  inputs_json = jsonencode({
    url = {
      value      = "https://example.com/hooks/posthog-error-tracking"
      templating = "hog"
    }
    method = {
      value = "POST"
    }
    body = {
      value = {
        issue_id = "{event.properties.issue_id}"
        name     = "{event.properties.name}"
        event    = "{event.event}"
      }
      templating = "hog"
    }
  })
}
`, name)
}

// TestHogFunction_SensitiveInputs tests creating a hog function with both
// inputs_json and sensitive_inputs_json, verifying the split/merge works
// correctly through create and update without "inconsistent result" errors.
func TestHogFunction_SensitiveInputs(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			// Create with both inputs_json and sensitive_inputs_json
			{
				Config: testAccHogFunctionWithSensitiveInputs(rName, "https://example.com/webhook", "secret-token-1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "true"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "id"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "inputs_json"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "sensitive_inputs_json"),
				),
			},
			// Update the sensitive input value — must not cause inconsistency error
			{
				Config: testAccHogFunctionWithSensitiveInputs(rName, "https://example.com/webhook", "secret-token-2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "sensitive_inputs_json"),
				),
			},
			// Update the non-sensitive input as well
			{
				Config: testAccHogFunctionWithSensitiveInputs(rName, "https://example.com/updated-webhook", "secret-token-2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "inputs_json"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "sensitive_inputs_json"),
				),
			},
		},
	})
}

// TestHogFunction_SensitiveInputsOnly tests using only sensitive_inputs_json
// without inputs_json. This exercises the code path where inputs_json is null
// and verifies sensitive values don't leak into inputs_json state.
func TestHogFunction_SensitiveInputsOnly(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccHogFunctionSensitiveOnly(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "id"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "sensitive_inputs_json"),
					resource.TestCheckNoResourceAttr("posthog_hog_function.test", "inputs_json"),
				),
			},
		},
	})
}

// TestHogFunction_ImportWithSensitiveInputs tests that importing a hog function
// that was created with sensitive_inputs_json populates inputs_json with all
// inputs (since the API doesn't distinguish sensitive from non-sensitive).
// After import, the user must manually split secrets into sensitive_inputs_json.
func TestHogFunction_ImportWithSensitiveInputs(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			// Create with both fields
			{
				Config: testAccHogFunctionWithSensitiveInputs(rName, "https://example.com/webhook", "secret-token"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "inputs_json"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "sensitive_inputs_json"),
				),
			},
			// Import — sensitive_inputs_json will be lost (API doesn't distinguish)
			{
				ResourceName:            "posthog_hog_function.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"hog", "inputs_json", "sensitive_inputs_json", "inputs_schema_json", "filters_json"},
			},
		},
	})
}

// TestHogFunction_InputsSchemaWithInputsJSON tests inputs_schema_json with
// inputs_json only (no sensitive_inputs_json).
func TestHogFunction_InputsSchemaWithInputsJSON(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccHogFunctionInputsSchemaWithInputsJSON(rName, "us-east-1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "true"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "id"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "inputs_schema_json"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "inputs_json"),
					resource.TestCheckNoResourceAttr("posthog_hog_function.test", "sensitive_inputs_json"),
				),
			},
			// Update the custom input value
			{
				Config: testAccHogFunctionInputsSchemaWithInputsJSON(rName, "eu-west-1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "inputs_schema_json"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "inputs_json"),
				),
			},
		},
	})
}

// TestHogFunction_InputsSchemaJSON tests creating a hog function with a custom
// inputs_schema_json that extends the template's default schema.
func TestHogFunction_InputsSchemaJSON(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			// Create with inputs_schema_json
			{
				Config: testAccHogFunctionWithInputsSchema(rName, "secret-token-1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttr("posthog_hog_function.test", "enabled", "true"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "id"),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "inputs_schema_json"),
				),
			},
			// Update the sensitive input value
			{
				Config: testAccHogFunctionWithInputsSchema(rName, "secret-token-2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("posthog_hog_function.test", "name", rName),
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "inputs_schema_json"),
				),
			},
		},
	})
}

func testAccHogFunctionWithInputsSchema(name, secret string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  description = "Test webhook with custom inputs schema"
  type        = "destination"
  enabled     = true
  template_id = "template-webhook"

  inputs_schema_json = jsonencode([
    {
      key      = "url"
      type     = "string"
      label    = "URL"
      required = true
    },
    {
      key      = "method"
      type     = "string"
      label    = "Method"
      required = true
    },
    {
      key      = "apiKey"
      type     = "string"
      label    = "API Key"
      secret   = true
      required = true
    }
  ])

  inputs_json = jsonencode({
    url = {
      value      = "https://example.com/webhook"
      templating = "hog"
    }
    method = {
      value      = "POST"
      templating = "hog"
    }
  })

  sensitive_inputs_json = jsonencode({
    apiKey = {
      value = "%s"
    }
  })

  filters_json = jsonencode({
    source = "events"
    events = [{
      id   = "$pageview"
      name = "$pageview"
      type = "events"
    }]
    filter_test_accounts = false
  })
}
`, name, secret)
}

func testAccHogFunctionInputsSchemaWithInputsJSON(name, region string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  description = "Test webhook with custom inputs schema and inputs_json only"
  type        = "destination"
  enabled     = true
  template_id = "template-webhook"

  inputs_schema_json = jsonencode([
    {
      key      = "url"
      type     = "string"
      label    = "URL"
      required = true
    },
    {
      key      = "method"
      type     = "string"
      label    = "Method"
      required = true
    },
    {
      key      = "region"
      type     = "string"
      label    = "Region"
      required = true
    }
  ])

  inputs_json = jsonencode({
    url = {
      value      = "https://example.com/webhook"
      templating = "hog"
    }
    method = {
      value      = "POST"
      templating = "hog"
    }
    region = {
      value = "%s"
    }
  })

  filters_json = jsonencode({
    source = "events"
    events = [{
      id   = "$pageview"
      name = "$pageview"
      type = "events"
    }]
    filter_test_accounts = false
  })
}
`, name, region)
}

func testAccHogFunctionWithSensitiveInputs(name, url, secret string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  description = "Test webhook with sensitive inputs"
  type        = "destination"
  enabled     = true
  template_id = "template-webhook"

  inputs_json = jsonencode({
    url = {
      value      = %q
      templating = "hog"
    }
    method = {
      value      = "POST"
      templating = "hog"
    }
    body = {
      value = {
        event     = "{event.event}"
        timestamp = "{event.timestamp}"
      }
      templating = "hog"
    }
  })

  sensitive_inputs_json = jsonencode({
    headers = {
      value = {
        "Content-Type"  = "application/json"
        "Authorization" = "Bearer %s"
      }
      templating = "hog"
    }
  })

  filters_json = jsonencode({
    source = "events"
    events = [{
      id   = "$pageview"
      name = "$pageview"
      type = "events"
    }]
    filter_test_accounts = false
  })
}
`, name, url, secret)
}

func testAccHogFunctionSensitiveOnly(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  description = "Test webhook with only sensitive inputs"
  type        = "destination"
  enabled     = true
  template_id = "template-webhook"

  sensitive_inputs_json = jsonencode({
    url = {
      value      = "https://example.com/secret-webhook"
      templating = "hog"
    }
    method = {
      value      = "POST"
      templating = "hog"
    }
    headers = {
      value = {
        "Content-Type"  = "application/json"
        "Authorization" = "Bearer top-secret-token"
      }
      templating = "hog"
    }
  })

  filters_json = jsonencode({
    source = "events"
    events = [{
      id   = "$pageview"
      name = "$pageview"
      type = "events"
    }]
    filter_test_accounts = false
  })
}
`, name)
}

func testAccHogFunctionWebhook(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  description = "Test webhook destination"
  type        = "destination"
  enabled     = true
  template_id = "template-webhook"

  inputs_json = jsonencode({
    url = {
      value      = "https://example.com/webhook"
      templating = "hog"
    }
    method = {
      value      = "POST"
      templating = "hog"
    }
    body = {
      value = {
        event     = "{event.event}"
        timestamp = "{event.timestamp}"
      }
      templating = "hog"
    }
    headers = {
      value = {
        "Content-Type" = "application/json"
      }
      templating = "hog"
    }
  })

  filters_json = jsonencode({
    source = "events"
    events = [{
      id   = "$pageview"
      name = "$pageview"
      type = "events"
    }]
    filter_test_accounts = false
  })
}
`, name)
}

func testAccHogFunctionWithServerFields(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  type        = "destination"
  enabled     = true
  template_id = "template-webhook"

  inputs_json = jsonencode({
    url = {
      value             = "https://example.com/webhook"
      templating        = "hog"
      bytecode_contract = "from-an-old-import"
    }
  })

  filters_json = jsonencode({
    source               = "events"
    events               = [{ id = "$pageview", name = "$pageview", type = "events" }]
    filter_test_accounts = false
    bytecode_contract    = "from-an-old-import"
  })
}
`, name)
}

func testAccHogFunctionWithFilters(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  description = "Test webhook with filters"
  type        = "destination"
  enabled     = true
  template_id = "template-webhook"

  inputs_json = jsonencode({
    url = {
      value      = "https://example.com/webhook"
      templating = "hog"
    }
    method = {
      value      = "POST"
      templating = "hog"
    }
  })

  filters_json = jsonencode({
    source = "events"
    events = [
      {
        id   = "$pageview"
        name = "$pageview"
        type = "events"
      },
      {
        id   = "custom_event"
        name = "custom_event"
        type = "events"
      }
    ]
    filter_test_accounts = false
  })
}
`, name)
}

func testAccHogFunctionDisabled(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  description = "Test webhook destination"
  type        = "destination"
  enabled     = false
  template_id = "template-webhook"

  inputs_json = jsonencode({
    url = {
      value      = "https://example.com/webhook"
      templating = "hog"
    }
    method = {
      value      = "POST"
      templating = "hog"
    }
  })

  filters_json = jsonencode({
    source = "events"
    events = [{
      id   = "$pageview"
      name = "$pageview"
      type = "events"
    }]
    filter_test_accounts = false
  })
}
`, name)
}

func testAccHogFunctionWithEnabled(name string, enabled bool) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  description = "Test webhook destination"
  type        = "destination"
  enabled     = %t
  template_id = "template-webhook"

  inputs_json = jsonencode({
    url = {
      value      = "https://example.com/webhook"
      templating = "hog"
    }
    method = {
      value      = "POST"
      templating = "hog"
    }
  })

  filters_json = jsonencode({
    source = "events"
    events = [{
      id   = "$pageview"
      name = "$pageview"
      type = "events"
    }]
    filter_test_accounts = false
  })
}
`, name, enabled)
}

func testAccHogFunctionAlertWebhookIntegration(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

# Step 1: Create an insight to monitor
resource "posthog_insight" "test" {
  name = "%[1]s-insight"

  query_json = jsonencode({
    kind   = "InsightVizNode"
    source = {
      kind   = "TrendsQuery"
      series = [{
        kind  = "EventsNode"
        name  = "$pageview"
        event = "$pageview"
        math  = "total"
      }]
    }
  })
}

# Step 2: Create an alert on the insight
resource "posthog_alert" "test" {
  name                 = "%[1]s-alert"
  insight              = posthog_insight.test.id
  subscribed_users     = []
  threshold_type       = "absolute"
  threshold_upper      = 1000
  condition_type       = "absolute_value"
  series_index         = 0
  calculation_interval = "daily"
  skip_weekend         = false

  depends_on = [posthog_insight.test]
}

# Step 3: Create a webhook that fires when the alert triggers
resource "posthog_hog_function" "test" {
  name        = "%[1]s-webhook"
  description = "Webhook notification when alert fires"
  type        = "internal_destination"
  enabled     = true
  template_id = "template-webhook"

  inputs_json = jsonencode({
    url = {
      value      = "https://example.com/alert-webhook"
      templating = "hog"
    }
    method = {
      value      = "POST"
      templating = "hog"
    }
    body = {
      value = {
        alert_name = "{event.properties.alert_name}"
        alert_id   = "{event.properties.alert_id}"
        value      = "{event.properties.alert_calculated_value}"
      }
      templating = "hog"
    }
    headers = {
      value = {
        "Content-Type" = "application/json"
      }
      templating = "hog"
    }
    debug = {
      value      = false
      templating = "hog"
    }
  })

  filters_json = jsonencode({
    source = "internal-events"
    events = [{
      id   = "$insight_alert_firing"
      type = "events"
    }]
    properties = [{
      key      = "alert_id"
      type     = "event"
      value    = posthog_alert.test.id
      operator = "exact"
    }]
  })

  depends_on = [posthog_alert.test]
}
`, name)
}

func testAccHogFunctionInsightAlertNotification(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

# Step 1: Create an insight to monitor
resource "posthog_insight" "test" {
  name = "%[1]s-insight"

  query_json = jsonencode({
    kind   = "InsightVizNode"
    source = {
      kind   = "TrendsQuery"
      series = [{
        kind  = "EventsNode"
        name  = "$pageview"
        event = "$pageview"
        math  = "total"
      }]
    }
  })
}

# Step 2: Create an alert on the insight
resource "posthog_alert" "test" {
  name                 = "%[1]s-alert"
  insight              = posthog_insight.test.id
  subscribed_users     = []
  threshold_type       = "absolute"
  threshold_upper      = 1000
  condition_type       = "absolute_value"
  series_index         = 0
  calculation_interval = "daily"
  skip_weekend         = false

  depends_on = [posthog_insight.test]
}

# Step 3: Create a webhook that fires when the alert triggers
resource "posthog_hog_function" "test" {
  name        = "%[1]s-webhook"
  description = "Webhook notification when alert fires"
  type        = "internal_destination"
  enabled     = true
  template_id = "template-webhook"

  inputs_json = jsonencode({
    url = {
      value      = "https://example.com/alert-webhook"
      templating = "hog"
    }
    method = {
      value = "POST"
    }
    body = {
      value = {
        alert_name = "{event.properties.alert_name}"
        alert_id   = "{event.properties.alert_id}"
        value      = "{event.properties.alert_calculated_value}"
      }
      templating = "hog"
    }
  })

  filters_json = jsonencode({
    source = "internal-events"
    events = [{
      id   = "$insight_alert_firing"
      type = "events"
    }]
    properties = [{
      key      = "alert_id"
      type     = "event"
      value    = posthog_alert.test.id
      operator = "exact"
    }]
  })

  depends_on = [posthog_alert.test]
}
`, name)
}

func testAccHogFunctionWithHogCode(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  description = "Test hog function with explicit hog code"
  type        = "destination"
  enabled     = true
  template_id = "template-webhook"

  hog = chomp(<<-EOT
    let payload := {
      'headers': inputs.headers,
      'body': inputs.body,
      'method': inputs.method
    }

    if (inputs.debug) {
      print('Request', inputs.url, payload)
    }

    let res := fetch(inputs.url, payload);

    if (res.status >= 400) {
      throw Error(f'Webhook failed with status {res.status}: {res.body}');
    }

    if (inputs.debug) {
      print('Response', res.status, res.body);
    }
  EOT
  )

  inputs_json = jsonencode({
    url = {
      value      = "https://example.com/webhook"
      templating = "hog"
    }
    method = {
      value      = "POST"
      templating = "hog"
    }
    body = {
      value = {
        event     = "{event.event}"
        timestamp = "{event.timestamp}"
      }
      templating = "hog"
    }
    headers = {
      value = {
        "Content-Type" = "application/json"
      }
      templating = "hog"
    }
  })

  filters_json = jsonencode({
    source = "events"
    events = [{
      id   = "$pageview"
      name = "$pageview"
      type = "events"
    }]
    filter_test_accounts = false
  })
}
`, name)
}

// TestHogFunction_HogTrailingNewline is a regression test for issue #91. A raw
// `<<-EOT` heredoc carries a trailing newline, which PostHog strips server-side.
// Storing the server-trimmed value made the applied value differ from the known
// planned (config) value, producing "Provider produced inconsistent result after
// apply". The fix keeps the configured value in MapResponseToModel when it differs
// from the server's only by trailing whitespace (semantic equality), so apply is
// consistent and the post-apply plan is empty (terraform-plugin-testing fails the
// step otherwise) — no chomp() workaround needed.
func TestHogFunction_HogTrailingNewline(t *testing.T) {
	skipIfNotAcceptance(t)

	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckHogFunctionDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccHogFunctionHogTrailingNewline(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("posthog_hog_function.test", "id"),
					// The fix preserves the user's configured value (trailing newline
					// and all) so it stays semantically equal to the server's trimmed
					// value — that's what keeps apply consistent and the plan empty.
					resource.TestCheckResourceAttrWith("posthog_hog_function.test", "hog", func(v string) error {
						if !strings.HasSuffix(v, "\n") {
							return fmt.Errorf("expected hog to preserve its trailing newline, got %q", v)
						}
						return nil
					}),
				),
			},
		},
	})
}

// testAccHogFunctionHogTrailingNewline sets `hog` from a raw heredoc (no chomp),
// so the configured value ends in a newline. This is the exact shape that
// triggered issue #91 before the fix.
func testAccHogFunctionHogTrailingNewline(name string) string {
	return fmt.Sprintf(`
provider "posthog" {}

resource "posthog_hog_function" "test" {
  name        = %q
  description = "Regression test for trailing-newline hog code"
  type        = "destination"
  enabled     = true
  template_id = "template-webhook"

  hog = <<-EOT
    let res := fetch(inputs.url, { 'method': 'POST', 'body': inputs.body });
    if (res.status >= 400) {
      throw Error(f'Webhook failed with status {res.status}');
    }
  EOT

  inputs_json = jsonencode({
    url = {
      value      = "https://example.com/webhook"
      templating = "hog"
    }
    body = {
      value      = { event = "{event.event}" }
      templating = "hog"
    }
  })

  # Set explicitly so the template's default filters don't surface as a
  # null-vs-value inconsistency unrelated to the hog field under test.
  filters_json = jsonencode({
    source = "events"
    events = [{
      id   = "$pageview"
      name = "$pageview"
      type = "events"
    }]
    filter_test_accounts = false
  })
}
`, name)
}
