package containerregistry_test

import (
	"context"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/service/containerregistry"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestContainerRegistryUpdateSendsConfiguredStatus checks that the modify body carries
// configured_status only when the plan sets a known value that differs from the state.
func TestContainerRegistryUpdateSendsConfiguredStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		plan, prior types.String
		send        bool
	}{
		{"start a stopped registry", types.StringValue("started"), types.StringValue("stopped"), true},
		{"unchanged", types.StringValue("started"), types.StringValue("started"), false},
		{"null in plan", types.StringNull(), types.StringValue("stopped"), false},
		{"unknown in plan", types.StringUnknown(), types.StringValue("stopped"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := containerregistry.ContainerRegistryModel{ConfiguredStatus: tc.plan}
			prior := containerregistry.ContainerRegistryModel{ConfiguredStatus: tc.prior}
			var d diag.Diagnostics
			b := containerregistry.BuildUpdateContainerRegistryRequest(context.Background(), &m, &prior, &d)
			if d.HasError() {
				t.Fatal(d)
			}
			if got := b.ConfiguredStatus != nil; got != tc.send {
				t.Fatalf("sent configured_status: %v, want %v", got, tc.send)
			}
			if tc.send && string(*b.ConfiguredStatus) != tc.plan.ValueString() {
				t.Fatalf("sent %q, want %q", *b.ConfiguredStatus, tc.plan.ValueString())
			}
		})
	}
}
