package util

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseJSONStringMap(t *testing.T) {
	tests := map[string]struct {
		input        types.String
		expectError  bool
		expectKeys   []string
		expectEmpty  bool
		expectNilMap bool
	}{
		"valid json": {
			input:      types.StringValue(`{"host":"localhost","port":5432}`),
			expectKeys: []string{"host", "port"},
		},
		"empty string": {
			input:       types.StringValue(""),
			expectEmpty: true,
		},
		"null": {
			input:        types.StringNull(),
			expectNilMap: true,
		},
		"unknown": {
			input:        types.StringUnknown(),
			expectNilMap: true,
		},
		"invalid": {
			input:       types.StringValue(`not-json`),
			expectError: true,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, diags := ParseJSONStringMap("test_field", tc.input)
			if tc.expectError {
				require.True(t, diags.HasError())
				assert.Contains(t, diags.Errors()[0].Summary(), "Invalid test_field")
				return
			}
			require.False(t, diags.HasError())
			if tc.expectNilMap {
				assert.Nil(t, got)
				return
			}
			if tc.expectEmpty {
				assert.Empty(t, got)
				return
			}
			for _, k := range tc.expectKeys {
				assert.Contains(t, got, k)
			}
		})
	}
}

func TestKeepConfiguredFields(t *testing.T) {
	keys := map[string]struct{}{"version": {}}
	tests := map[string]struct {
		configured interface{}
		stored     interface{}
		expected   interface{}
	}{
		"configured value replaces the stored one": {
			configured: map[string]interface{}{"kind": "TrendsQuery", "version": float64(2)},
			stored:     map[string]interface{}{"kind": "TrendsQuery", "version": float64(4)},
			expected:   map[string]interface{}{"kind": "TrendsQuery", "version": float64(2)},
		},
		"configured key the server dropped is put back": {
			configured: map[string]interface{}{"version": float64(2)},
			stored:     map[string]interface{}{},
			expected:   map[string]interface{}{"version": float64(2)},
		},
		"stored key the configuration does not set stays": {
			configured: map[string]interface{}{"kind": "TrendsQuery"},
			stored:     map[string]interface{}{"kind": "TrendsQuery", "version": float64(4)},
			expected:   map[string]interface{}{"kind": "TrendsQuery", "version": float64(4)},
		},
		"other keys keep the stored value": {
			configured: map[string]interface{}{"kind": "Old"},
			stored:     map[string]interface{}{"kind": "New"},
			expected:   map[string]interface{}{"kind": "New"},
		},
		"nested maps and arrays are matched by key and index": {
			configured: map[string]interface{}{
				"source": map[string]interface{}{"version": float64(1)},
				"series": []interface{}{map[string]interface{}{"version": float64(1)}},
			},
			stored: map[string]interface{}{
				"source": map[string]interface{}{"version": float64(3)},
				"series": []interface{}{
					map[string]interface{}{"version": float64(3)},
					map[string]interface{}{"version": float64(3)},
				},
			},
			expected: map[string]interface{}{
				"source": map[string]interface{}{"version": float64(1)},
				"series": []interface{}{
					map[string]interface{}{"version": float64(1)},
					map[string]interface{}{"version": float64(3)},
				},
			},
		},
		"a configured key whose parent the server dropped is not added": {
			configured: map[string]interface{}{"source": map[string]interface{}{"version": float64(1)}},
			stored:     map[string]interface{}{},
			expected:   map[string]interface{}{},
		},
		"different types leave stored as is": {
			configured: map[string]interface{}{"version": float64(1)},
			stored:     []interface{}{"a"},
			expected:   []interface{}{"a"},
		},
		"nothing configured leaves stored as is": {
			configured: nil,
			stored:     map[string]interface{}{"version": float64(4)},
			expected:   map[string]interface{}{"version": float64(4)},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.expected, KeepConfiguredFields(tt.configured, tt.stored, keys))
		})
	}
}
