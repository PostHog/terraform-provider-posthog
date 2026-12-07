package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const errorTrackingRuleID = "01900000-0000-7000-8000-000000000000"

func TestErrorTrackingSuppressionRuleLifecycle(t *testing.T) {
	const address = "posthog_error_tracking_suppression_rule.test"
	server := newErrorTrackingRuleServer(t, "suppression_rules", "sampling_rate")
	config := func(message, extra string) string {
		return errorTrackingRuleConfig(server.URL, "posthog_error_tracking_suppression_rule", message, extra)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: errorTrackingRuleProviders(),
		CheckDestroy:             server.checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("demo timeout", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", errorTrackingRuleID),
					resource.TestCheckResourceAttr(address, "sampling_rate", "1"),
					resource.TestCheckResourceAttr(address, "order_key", "0"),
				),
			},
			{
				Config: config("updated demo timeout", "sampling_rate = 0"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", errorTrackingRuleID),
					resource.TestCheckResourceAttr(address, "sampling_rate", "0"),
					resource.TestCheckResourceAttr(address, "filters_json", errorTrackingRuleFilters("updated demo timeout")),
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

func TestErrorTrackingSuppressionRuleRejectsDeferredKeylessFilter(t *testing.T) {
	server := newErrorTrackingRuleServer(t, "suppression_rules", "sampling_rate")
	const malformed = `{"type":"AND","values":[{"type":"event","value":["timeout"]}]}`
	config := errorTrackingRuleConfigWithFilters(server.URL, "posthog_error_tracking_suppression_rule", "terraform_data.filters.output", "")
	config += fmt.Sprintf("\nresource \"terraform_data\" \"filters\" {\n  input = %q\n}\n", malformed)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: errorTrackingRuleProviders(),
		CheckDestroy:             server.checkDestroy,
		Steps: []resource.TestStep{{
			Config:      config,
			ExpectError: regexp.MustCompile(`values\[0\]\.key must be a non-empty string`),
		}},
	})
}

func errorTrackingRuleConfig(host, resourceType, message, extra string) string {
	return errorTrackingRuleConfigWithFilters(host, resourceType, fmt.Sprintf("%q", errorTrackingRuleFilters(message)), extra)
}

func errorTrackingRuleConfigWithFilters(host, resourceType, filters, extra string) string {
	return fmt.Sprintf(`
provider "posthog" {
  host            = %q
  api_key         = "test-api-key"
  project_id      = "123"
  organization_id = ""
}
resource %q "test" {
  filters_json = %s
  %s
}
`, host, resourceType, filters, extra)
}

func errorTrackingRuleFilters(message string) string {
	return fmt.Sprintf(`{"type":"AND","values":[{"key":"$exception_values","operator":"icontains","type":"event","value":[%q]}]}`, message)
}

func errorTrackingRuleProviders() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"posthog": providerserver.NewProtocol6WithError(New("test")()),
	}
}

type errorTrackingRuleServer struct {
	*httptest.Server
	mu   sync.Mutex
	rule map[string]any
}

func (s *errorTrackingRuleServer) checkDestroy(_ *terraform.State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rule != nil {
		return fmt.Errorf("rule %s still exists after destroy", errorTrackingRuleID)
	}
	return nil
}

func newErrorTrackingRuleServer(t *testing.T, endpoint string, extraWriteFields ...string) *errorTrackingRuleServer {
	return newErrorTrackingRuleServerWithResponse(t, endpoint, nil, extraWriteFields...)
}

func newErrorTrackingRuleServerWithResponse(t *testing.T, endpoint string, transform func(map[string]any) map[string]any, extraWriteFields ...string) *errorTrackingRuleServer {
	t.Helper()
	s := &errorTrackingRuleServer{}
	collection := "/api/projects/123/error_tracking/" + endpoint + "/"
	detail := collection + errorTrackingRuleID + "/"
	allowed := map[string]bool{"filters": true}
	for _, field := range extraWriteFields {
		allowed[field] = true
	}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()

		switch {
		case r.Method == http.MethodPost && r.URL.Path == collection && s.rule == nil,
			r.Method == http.MethodPut && r.URL.Path == detail && s.rule != nil:
			var input map[string]any
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Errorf("decode rule request: %v", err)
				http.Error(w, "invalid JSON", http.StatusBadRequest)
				return
			}
			if _, ok := input["filters"].(map[string]any); !ok {
				t.Error("rule request did not send a filter object")
				http.Error(w, "missing filters", http.StatusBadRequest)
				return
			}
			for key := range input {
				if !allowed[key] {
					t.Errorf("unexpected write field %q", key)
					http.Error(w, "unexpected field", http.StatusBadRequest)
					return
				}
			}
			if r.Method == http.MethodPut {
				for key, value := range input {
					s.rule[key] = value
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			s.rule = input
			s.rule["id"] = errorTrackingRuleID
			s.rule["order_key"] = 0
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodGet && r.URL.Path == detail:
			if s.rule == nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
		case r.Method == http.MethodDelete && r.URL.Path == detail:
			s.rule = nil
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		response := s.rule
		if transform != nil {
			response = transform(response)
		}
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Errorf("encode rule response: %v", err)
		}
	}))
	t.Cleanup(s.Close)
	return s
}
