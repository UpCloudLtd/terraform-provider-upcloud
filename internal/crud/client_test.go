package crud

import (
	"context"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// TestConfigure checks that managed and ephemeral resources take the v9 client from the
// upstream provider data, ignore nil data, and reject another type.
func TestConfigure(t *testing.T) {
	t.Parallel()
	v9, err := upcloud.NewClientWithResponses("http://localhost")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		data any
		want Client
		err  bool
	}{
		"nil":        {},
		"valid":      {data: utils.ServiceWithV9Client{V9Client: v9}, want: v9},
		"raw client": {data: v9, err: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			managed := &res[struct{}]{}
			var mresp resource.ConfigureResponse
			managed.Configure(context.Background(), resource.ConfigureRequest{ProviderData: tc.data}, &mresp)
			eph := &ephemeralResource[struct{}]{}
			var eresp ephemeral.ConfigureResponse
			eph.Configure(context.Background(), ephemeral.ConfigureRequest{ProviderData: tc.data}, &eresp)
			if managed.client != tc.want || eph.client != tc.want {
				t.Errorf("client = %p and %p, want %p", managed.client, eph.client, tc.want)
			}
			if mresp.Diagnostics.HasError() != tc.err || eresp.Diagnostics.HasError() != tc.err {
				t.Errorf("errors = %v and %v, want %v", mresp.Diagnostics, eresp.Diagnostics, tc.err)
			}
		})
	}
}
