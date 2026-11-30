package httpclient

import "encoding/json"

type ErrorTrackingRuleAssignee struct {
	Type string          `json:"type"`
	ID   json.RawMessage `json:"id"`
}

type ErrorTrackingAssignmentRule struct {
	ErrorTrackingRuleFields
	Assignee *ErrorTrackingRuleAssignee `json:"assignee"`
}

type ErrorTrackingAssignmentRuleRequest struct {
	Filters  json.RawMessage           `json:"filters"`
	Assignee ErrorTrackingRuleAssignee `json:"assignee"`
}
