package containerregistry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestCreatePeeringRequiresDualOrPrivateAccessMode(t *testing.T) {
	t.Parallel()
	const (
		registry = "04000000-0000-4000-8000-000000000001"
		network  = "04000000-0000-4000-8000-000000000002"
		peering  = "04000000-0000-4000-8000-000000000003"
		base     = "/1.3/container-registry/" + registry
		active   = `{"uuid":"` + peering + `","status":"active","customer_network_uuid":"` + network + `","customer_network_cidr":"172.16.1.0/24","customer_network_zone":"de-fra1"}`
	)
	type apiCall struct {
		method, path string
		status       int
		body         string
	}
	peeringRead := apiCall{
		http.MethodGet, base + "/networks/" + peering, http.StatusOK, active,
	}

	for _, tc := range []struct {
		name       string
		mode       string
		wantCreate bool
		wantError  string
	}{
		{name: "public access is rejected before create", mode: "public", wantError: `set it to "dual" or "private"`},
		{name: "dual access is allowed", mode: "dual", wantCreate: true},
		{name: "private access is allowed", mode: "private", wantCreate: true},
		{name: "missing access mode is rejected", wantError: `access_mode "unset"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mode := tc.mode
			if mode == "" {
				mode = "unset"
			}
			registryBody := `{"operational_state":"running"`
			if mode != "unset" {
				registryBody += `,"access_mode":"` + mode + `"`
			}
			registryBody += `}`
			requests := []apiCall{{http.MethodGet, base, http.StatusOK, registryBody}}
			if tc.wantCreate {
				requests = append(requests,
					apiCall{http.MethodPost, base + "/networks", http.StatusAccepted, `{"uuid":"` + peering + `"}`},
					peeringRead,
					peeringRead,
				)
			}

			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := int(calls.Add(1)) - 1
				if i >= len(requests) || r.Method != requests[i].method || r.URL.Path != requests[i].path {
					t.Errorf("unexpected request %d: %s %s", i+1, r.Method, r.URL.Path)
					http.Error(w, "unexpected request", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(requests[i].status)
				_, _ = w.Write([]byte(requests[i].body))
			}))
			defer server.Close()
			client, err := v9.NewClientWithResponses(server.URL, v9.WithHTTPClient(server.Client()))
			if err != nil {
				t.Fatal(err)
			}
			r := networkPeeringResource{client: client}
			ctx := context.Background()
			var schemaResp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			empty := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)
			plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: empty}
			if diags := plan.Set(ctx, &networkPeeringModel{
				RegistryID:  types.StringValue(registry),
				NetworkUUID: types.StringValue(network),
				NetworkCIDR: types.StringValue("172.16.1.0/24"),
				Zone:        types.StringValue("de-fra1"),
			}); diags.HasError() {
				t.Fatal(diags)
			}
			resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: empty}}
			r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
			if tc.wantError != "" {
				if !resp.Diagnostics.HasError() || len(resp.Diagnostics.Errors()) == 0 || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), tc.wantError) {
					t.Fatalf("want error containing %q, got %v", tc.wantError, resp.Diagnostics)
				}
				if got := int(calls.Load()); got != 1 {
					t.Errorf("rejected create made %d API calls, want only the registry preflight", got)
				}
				return
			}
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			if got := int(calls.Load()); got != len(requests) {
				t.Errorf("got %d requests, want %d", got, len(requests))
			}
			var id types.String
			if diags := resp.State.GetAttribute(ctx, path.Root("id"), &id); diags.HasError() {
				t.Fatal(diags)
			}
			if want := registry + "/" + peering; id.ValueString() != want {
				t.Errorf("peering ID = %q, want %q", id.ValueString(), want)
			}
		})
	}
}
