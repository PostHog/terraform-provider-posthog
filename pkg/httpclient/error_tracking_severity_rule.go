package httpclient

import "encoding/json"

type ErrorTrackingSeverityRule struct {
	ErrorTrackingRuleFields
	Severity string `json:"severity"`
}

type ErrorTrackingSeverityRuleRequest struct {
	Filters  json.RawMessage `json:"filters"`
	Severity string          `json:"severity"`
}
