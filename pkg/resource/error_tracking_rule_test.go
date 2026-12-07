package resource

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestErrorTrackingFilterGroupValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		errAt string
	}{
		{"explicit match all", `{"type":"AND","values":[]}`, ""},
		{"nested property groups", `{"type":"AND","values":[{"type":"OR","values":[{"key":"$exception_values","type":"event","operator":"icontains","value":["timeout"]}]}]}`, ""},
		{"keyless event", `{"type":"AND","values":[{"type":"event","operator":"icontains","value":["timeout"]}]}`, "values[0]"},
		{"keyless nested event", `{"type":"AND","values":[{"type":"OR","values":[{"type":"event","value":["timeout"]}]}]}`, "values[0].values[0]"},
		{"wrong key casing", `{"type":"AND","values":[{"type":"event","Key":"$exception_values"}]}`, "values[0]"},
		{"group missing values", `{"type":"AND","values":[{"type":"OR"}]}`, "values[0]"},
		{"group missing type", `{"type":"AND","values":[{"values":[]}]}`, "values[0]"},
		{"null entry", `{"type":"AND","values":[null]}`, "values[0]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resp validator.StringResponse
			errorTrackingFilterGroupValidator{}.ValidateString(context.Background(), validator.StringRequest{
				Path:        path.Root("filters_json"),
				ConfigValue: types.StringValue(tc.input),
			}, &resp)
			if tc.errAt == "" {
				if resp.Diagnostics.HasError() {
					t.Fatalf("valid filters rejected: %v", resp.Diagnostics)
				}
				return
			}
			for _, d := range resp.Diagnostics.Errors() {
				if strings.Contains(d.Detail(), tc.errAt) {
					return
				}
			}
			t.Fatalf("expected an error at %s, got %v", tc.errAt, resp.Diagnostics)
		})
	}
}
