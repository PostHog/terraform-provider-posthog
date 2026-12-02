package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/posthog/terraform-provider/pkg/httpclient"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const managedReadAlertID = "01900000-0000-7000-8000-0000000000a1"

// TestAlertImportSkipsManagedRead checks that the reads belonging to an import carry
// X-PostHog-Managed-Read: skip, so PostHog does not mark an alert as Terraform-managed when an
// import is only planned, and that reads after the import is applied no longer carry it.
func TestAlertImportSkipsManagedRead(t *testing.T) {
	server := newManagedReadAlertServer(t)
	const importBlock = `
import {
  to = posthog_alert.test
  id = "123/` + managedReadAlertID + `"
}
`
	config := func(extra string) string {
		return fmt.Sprintf(`
provider "posthog" {
  host            = %q
  api_key         = "test-api-key"
  project_id      = "123"
  organization_id = ""
}
resource "posthog_alert" "test" {
  name            = "Imported alert"
  insight         = 42
  threshold_type  = "absolute"
  threshold_upper = 100
  condition_type   = "absolute_value"
  subscribed_users = [7]
  series_index     = 0
}
%s`, server.URL, extra)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: errorTrackingRuleProviders(),
		Steps: []resource.TestStep{
			{
				// terraform plan with an import block, never applied.
				PreConfig: func() { server.setPhase("plan-only import") },
				Config:    config(importBlock),
				PlanOnly:  true,
			},
			{
				// terraform apply with the same import block.
				PreConfig: func() { server.setPhase("apply import") },
				Config:    config(importBlock),
			},
			{
				// A later run once the import block is gone.
				PreConfig: func() { server.setPhase("later plan") },
				Config:    config(""),
				PlanOnly:  true,
			},
		},
	})

	// A plan-only step plans twice (with and without refresh); each plan runs ImportState and Read.
	planOnly := server.gets("plan-only import")
	require.NotEmpty(t, planOnly)
	for _, skipped := range planOnly {
		assert.True(t, skipped, "a read during a plan-only import was not marked skip")
	}

	// Applying the import: the plan's ImportState and Read carry the header. That ImportState runs
	// here at all shows the plan-only step saved nothing. Once Read clears
	// the private key, Terraform saves the state without it, so every read after that is unmarked.
	applied := server.gets("apply import")
	require.NotEmpty(t, applied)
	firstUnmarked := len(applied)
	for i, skipped := range applied {
		if !skipped {
			firstUnmarked = i
			break
		}
	}
	assert.Equal(t, 2, firstUnmarked, "expected exactly the import's ImportState and Read to be marked skip: %v", applied)
	for _, skipped := range applied[firstUnmarked:] {
		assert.False(t, skipped, "a read after the import was applied was still marked skip: %v", applied)
	}
	assert.Less(t, firstUnmarked, len(applied), "no unmarked read followed the applied import: %v", applied)

	later := server.gets("later plan")
	require.NotEmpty(t, later)
	for _, skipped := range later {
		assert.False(t, skipped, "a read in a later plan was marked skip")
	}

	for _, req := range server.all() {
		if req.method != http.MethodGet {
			assert.Empty(t, req.header, "%s %s carried %s", req.method, req.path, httpclient.ManagedReadHeader)
		}
	}
}

type managedReadRequest struct {
	phase  string
	method string
	path   string
	header string
}

type managedReadAlertServer struct {
	*httptest.Server
	mu       sync.Mutex
	phase    string
	requests []managedReadRequest
	alert    map[string]any
}

func (s *managedReadAlertServer) setPhase(phase string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase = phase
}

// gets returns, in order, whether each GET of the alert in the phase was marked skip.
func (s *managedReadAlertServer) gets(phase string) []bool {
	var skipped []bool
	for _, req := range s.all() {
		if req.phase == phase && req.method == http.MethodGet {
			skipped = append(skipped, req.header == httpclient.ManagedReadSkip)
		}
	}
	return skipped
}

func (s *managedReadAlertServer) all() []managedReadRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]managedReadRequest(nil), s.requests...)
}

func newManagedReadAlertServer(t *testing.T) *managedReadAlertServer {
	t.Helper()
	s := &managedReadAlertServer{
		alert: map[string]any{
			"id":               managedReadAlertID,
			"name":             "Imported alert",
			"insight":          map[string]any{"id": 42},
			"enabled":          true,
			"subscribed_users": []map[string]any{{"id": 7}},
			"threshold":        map[string]any{"configuration": map[string]any{"type": "absolute", "bounds": map[string]any{"upper": 100}}},
			"condition":        map[string]any{"type": "absolute_value"},
			"config":           map[string]any{"type": "TrendsAlertConfig", "series_index": 0, "check_ongoing_interval": false},
		},
	}
	detail := "/api/environments/123/alerts/" + managedReadAlertID + "/"
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.requests = append(s.requests, managedReadRequest{
			phase:  s.phase,
			method: r.Method,
			path:   r.URL.Path,
			header: r.Header.Get(httpclient.ManagedReadHeader),
		})

		switch {
		case r.URL.Path != detail:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		case r.Method == http.MethodGet && s.alert != nil:
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(s.alert); err != nil {
				t.Errorf("encode alert response: %v", err)
			}
		case r.Method == http.MethodDelete && s.alert != nil:
			s.alert = nil
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}
