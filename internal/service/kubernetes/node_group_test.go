package kubernetes

import (
	"testing"

	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

func TestReconcileNodeGroupStorageEncryption(t *testing.T) {
	t.Parallel()

	none := v9.KubernetesStorageEncryptionNone
	dataAtRest := v9.KubernetesStorageEncryptionDataAtRest

	tests := []struct {
		name     string
		current  types.String
		apiValue *v9.KubernetesStorageEncryption
		expected types.String
	}{
		{
			name:     "preserves configured none when api omits value",
			current:  types.StringValue(string(none)),
			apiValue: nil,
			expected: types.StringValue(string(none)),
		},
		{
			name:     "uses api value when present",
			current:  types.StringValue(string(none)),
			apiValue: &dataAtRest,
			expected: types.StringValue(string(dataAtRest)),
		},
		{
			name:     "ends up with null for omitted unconfigured create value",
			current:  types.StringUnknown(),
			apiValue: nil,
			expected: types.StringNull(),
		},
		{
			name:     "ends up with null for omitted unconfigured import value",
			current:  types.StringNull(),
			apiValue: nil,
			expected: types.StringNull(),
		},
		{
			name:     "replaces legacy empty string with null",
			current:  types.StringValue(""),
			apiValue: nil,
			expected: types.StringNull(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := setNodeGroupStorageEncryption(tt.current, tt.apiValue)
			require.Equal(t, tt.expected, got)
		})
	}
}
