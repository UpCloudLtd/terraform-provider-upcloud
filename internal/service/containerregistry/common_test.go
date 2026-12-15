package containerregistry

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestUUIDValue(t *testing.T) {
	t.Parallel()
	id := uuid.MustParse("abcdefab-1234-4567-89ab-abcdefabcdef")
	for _, tc := range []struct {
		current types.String
		want    string
	}{
		{types.StringValue("ABCDEFAB-1234-4567-89AB-ABCDEFABCDEF"), "ABCDEFAB-1234-4567-89AB-ABCDEFABCDEF"},
		{types.StringNull(), id.String()},
		{types.StringValue(uuid.NewString()), id.String()},
	} {
		if got := uuidValue(tc.current, id).ValueString(); got != tc.want {
			t.Errorf("uuidValue(%s) = %q, want %q", tc.current, got, tc.want)
		}
	}
}

func TestIPv4CIDR(t *testing.T) {
	t.Parallel()
	for cidr, want := range map[string]bool{"10.0.0.0/24": true, "10x0x0x0/24": false, "10.0.0.0": false} {
		if got := ipv4CIDR.MatchString(cidr); got != want {
			t.Errorf("ipv4CIDR matches %q: %v, want %v", cidr, got, want)
		}
	}
}
