package httpclient

import "encoding/json"

type ErrorTrackingIssueTagRule struct {
	ErrorTrackingRuleFields
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type ErrorTrackingIssueTagRuleRequest struct {
	Filters     json.RawMessage `json:"filters,omitempty"`
	Label       string          `json:"label"`
	Description string          `json:"description"`
}
