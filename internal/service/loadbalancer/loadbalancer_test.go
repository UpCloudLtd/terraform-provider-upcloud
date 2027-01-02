package loadbalancer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud"
	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud/client"
	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud/service"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newLoadBalancerTestResource(t *testing.T, handler http.HandlerFunc) (*loadBalancerResource, resource.SchemaResponse) {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	svc := service.New(client.New("", "", client.WithBaseURL(srv.URL)))
	r := &loadBalancerResource{client: svc}

	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	return r, schemaResp
}

func newLoadBalancerModel(t *testing.T, schemaResp resource.SchemaResponse, id, configuredStatus types.String) loadBalancerModel {
	t.Helper()

	ctx := context.Background()
	networksElemType := schemaResp.Schema.Blocks["networks"].Type().(types.ListType).ElemType
	ipAddressesElemType := schemaResp.Schema.Attributes["ip_addresses"].GetType().(types.SetType).ElemType
	nodesElemType := schemaResp.Schema.Attributes["nodes"].GetType().(types.ListType).ElemType

	networks, diags := types.ListValueFrom(ctx, networksElemType, []loadbalancerNetworkModel{
		{
			Name:    types.StringValue("public"),
			Type:    types.StringValue(string(upcloud.LoadBalancerNetworkTypePublic)),
			Family:  types.StringValue(string(upcloud.LoadBalancerAddressFamilyIPv4)),
			DNSName: types.StringUnknown(),
			ID:      types.StringUnknown(),
			Network: types.StringNull(),
		},
	})
	require.False(t, diags.HasError(), diags)

	return loadBalancerModel{
		Backends:         types.ListUnknown(types.StringType),
		ConfiguredStatus: configuredStatus,
		DNSName:          types.StringUnknown(),
		Frontends:        types.ListUnknown(types.StringType),
		ID:               id,
		IPAddresses:      types.SetNull(ipAddressesElemType),
		Labels:           types.MapNull(types.StringType),
		MaintenanceDOW:   types.StringUnknown(),
		MaintenanceTime:  types.StringUnknown(),
		Name:             types.StringValue("test-lb"),
		Network:          types.StringValue(""),
		Networks:         networks,
		Nodes:            types.ListUnknown(nodesElemType),
		OperationalState: types.StringUnknown(),
		Plan:             types.StringValue("development"),
		Resolvers:        types.ListUnknown(types.StringType),
		Zone:             types.StringValue("fi-hel2"),
	}
}

func testLoadBalancerAPIResponse(id string, configuredStatus upcloud.LoadBalancerConfiguredStatus, opState upcloud.LoadBalancerOperationalState, nodes []upcloud.LoadBalancerNode) upcloud.LoadBalancer {
	return upcloud.LoadBalancer{
		UUID:             id,
		Name:             "test-lb",
		Zone:             "fi-hel2",
		Plan:             "development",
		DNSName:          "lb.example.upcloudlb.com",
		ConfiguredStatus: configuredStatus,
		OperationalState: opState,
		MaintenanceDOW:   upcloud.LoadBalancerMaintenanceDOWSunday,
		MaintenanceTime:  "22:00:00Z",
		Networks: []upcloud.LoadBalancerNetwork{
			{
				Name:    "public",
				Type:    upcloud.LoadBalancerNetworkTypePublic,
				Family:  upcloud.LoadBalancerAddressFamilyIPv4,
				DNSName: "public.example.upcloudlb.com",
			},
		},
		Nodes: nodes,
	}
}

func TestLoadBalancerCreate(t *testing.T) {
	t.Parallel()

	const lbID = "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

	runningNodes := []upcloud.LoadBalancerNode{
		{
			OperationalState: upcloud.LoadBalancerNodeOperationalStateRunning,
			Networks: []upcloud.LoadBalancerNodeNetwork{
				{
					Name: "public",
					Type: upcloud.LoadBalancerNetworkTypePublic,
					IPAddresses: []upcloud.LoadBalancerIPAddress{
						{Address: "203.0.113.1", Listen: true},
					},
				},
			},
		},
	}

	tests := []struct {
		name             string
		configuredStatus types.String
		createResp       upcloud.LoadBalancer
		getResp          *upcloud.LoadBalancer
		getStatus        int
		wantWaitCalls    int32
		wantOpState      string
		wantNodeCount    int
		wantErrSummary   string
	}{
		{
			name:             "stopped skips wait and preserves create response",
			configuredStatus: types.StringValue(string(upcloud.LoadBalancerConfiguredStatusStopped)),
			createResp:       testLoadBalancerAPIResponse(lbID, upcloud.LoadBalancerConfiguredStatusStopped, upcloud.LoadBalancerOperationalStatePending, nil),
			wantWaitCalls:    0,
			wantOpState:      string(upcloud.LoadBalancerOperationalStatePending),
			wantNodeCount:    0,
		},
		{
			name:             "empty configured_status skips wait and preserves create response",
			configuredStatus: types.StringNull(),
			createResp:       testLoadBalancerAPIResponse(lbID, upcloud.LoadBalancerConfiguredStatusStopped, upcloud.LoadBalancerOperationalStatePending, nil),
			wantWaitCalls:    0,
			wantOpState:      string(upcloud.LoadBalancerOperationalStatePending),
			wantNodeCount:    0,
		},
		{
			name:             "started waits for running state and uses waited response",
			configuredStatus: types.StringValue(string(upcloud.LoadBalancerConfiguredStatusStarted)),
			createResp:       testLoadBalancerAPIResponse(lbID, upcloud.LoadBalancerConfiguredStatusStarted, upcloud.LoadBalancerOperationalStatePending, nil),
			getResp: func() *upcloud.LoadBalancer {
				lb := testLoadBalancerAPIResponse(lbID, upcloud.LoadBalancerConfiguredStatusStarted, upcloud.LoadBalancerOperationalStateRunning, runningNodes)
				return &lb
			}(),
			wantWaitCalls: 1,
			wantOpState:   string(upcloud.LoadBalancerOperationalStateRunning),
			wantNodeCount: 1,
		},
		{
			name:             "started returns diagnostic error when wait fails",
			configuredStatus: types.StringValue(string(upcloud.LoadBalancerConfiguredStatusStarted)),
			createResp:       testLoadBalancerAPIResponse(lbID, upcloud.LoadBalancerConfiguredStatusStarted, upcloud.LoadBalancerOperationalStatePending, nil),
			getStatus:        http.StatusBadRequest,
			wantWaitCalls:    1,
			wantErrSummary:   "Loadbalancer did not reach running state after creation",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var waitCalls atomic.Int32
			r, schemaResp := newLoadBalancerTestResource(t, func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case req.Method == http.MethodPost && req.URL.Path == "/1.3/load-balancer":
					w.WriteHeader(http.StatusCreated)
					assert.NoError(t, json.NewEncoder(w).Encode(tt.createResp))
				case req.Method == http.MethodGet && req.URL.Path == "/1.3/load-balancer/"+lbID:
					waitCalls.Add(1)
					if tt.getStatus != 0 {
						w.WriteHeader(tt.getStatus)
						return
					}
					if tt.getResp == nil {
						t.Errorf("unexpected GET %s when wait should be skipped", req.URL.Path)
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					assert.NoError(t, json.NewEncoder(w).Encode(tt.getResp))
				default:
					t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})

			ctx := context.Background()
			empty := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)

			plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: empty}
			model := newLoadBalancerModel(t, schemaResp, types.StringUnknown(), tt.configuredStatus)
			require.False(t, plan.Set(ctx, &model).HasError())

			resp := &resource.CreateResponse{
				State: tfsdk.State{Schema: schemaResp.Schema, Raw: empty},
			}
			r.Create(ctx, resource.CreateRequest{Plan: plan}, resp)

			assert.Equal(t, tt.wantWaitCalls, waitCalls.Load())
			if tt.wantErrSummary != "" {
				require.True(t, resp.Diagnostics.HasError())
				assert.Equal(t, tt.wantErrSummary, resp.Diagnostics.Errors()[0].Summary())
				return
			}

			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)

			var got loadBalancerModel
			require.False(t, resp.State.Get(ctx, &got).HasError())
			assert.Equal(t, lbID, got.ID.ValueString())
			assert.Equal(t, string(tt.createResp.ConfiguredStatus), got.ConfiguredStatus.ValueString())
			assert.Equal(t, tt.wantOpState, got.OperationalState.ValueString())
			assert.Len(t, got.Nodes.Elements(), tt.wantNodeCount)
		})
	}
}

func TestLoadBalancerUpdate(t *testing.T) {
	t.Parallel()

	const lbID = "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

	runningNodes := []upcloud.LoadBalancerNode{
		{
			OperationalState: upcloud.LoadBalancerNodeOperationalStateRunning,
		},
	}

	tests := []struct {
		name              string
		configuredStatus  types.String
		existingIPs       []upcloud.LoadBalancerFloatingIPAddress
		modifyResp        upcloud.LoadBalancer
		getResp           *upcloud.LoadBalancer
		wantWaitCalls     int32
		wantDeleteIPCalls int32
		wantOpState       string
		wantNodeCount     int
	}{
		{
			name:             "stopped skips wait and preserves modify response",
			configuredStatus: types.StringValue(string(upcloud.LoadBalancerConfiguredStatusStopped)),
			modifyResp:       testLoadBalancerAPIResponse(lbID, upcloud.LoadBalancerConfiguredStatusStopped, upcloud.LoadBalancerOperationalStatePending, nil),
			wantWaitCalls:    0,
			wantOpState:      string(upcloud.LoadBalancerOperationalStatePending),
			wantNodeCount:    0,
		},
		{
			name:             "stopped with IP removal skips wait and preserves modify response",
			configuredStatus: types.StringValue(string(upcloud.LoadBalancerConfiguredStatusStopped)),
			existingIPs: []upcloud.LoadBalancerFloatingIPAddress{
				{Address: "203.0.113.10", NetworkName: "public"},
			},
			modifyResp:        testLoadBalancerAPIResponse(lbID, upcloud.LoadBalancerConfiguredStatusStopped, upcloud.LoadBalancerOperationalStatePending, nil),
			wantWaitCalls:     0,
			wantDeleteIPCalls: 1,
			wantOpState:       string(upcloud.LoadBalancerOperationalStatePending),
			wantNodeCount:     0,
		},
		{
			name:             "started waits for running state and uses waited response",
			configuredStatus: types.StringValue(string(upcloud.LoadBalancerConfiguredStatusStarted)),
			modifyResp:       testLoadBalancerAPIResponse(lbID, upcloud.LoadBalancerConfiguredStatusStarted, upcloud.LoadBalancerOperationalStatePending, nil),
			getResp: func() *upcloud.LoadBalancer {
				lb := testLoadBalancerAPIResponse(lbID, upcloud.LoadBalancerConfiguredStatusStarted, upcloud.LoadBalancerOperationalStateRunning, runningNodes)
				return &lb
			}(),
			wantWaitCalls: 1,
			wantOpState:   string(upcloud.LoadBalancerOperationalStateRunning),
			wantNodeCount: 1,
		},
		{
			name:             "started with IP removal waits after removal and after modify",
			configuredStatus: types.StringValue(string(upcloud.LoadBalancerConfiguredStatusStarted)),
			existingIPs: []upcloud.LoadBalancerFloatingIPAddress{
				{Address: "203.0.113.10", NetworkName: "public"},
			},
			modifyResp: testLoadBalancerAPIResponse(lbID, upcloud.LoadBalancerConfiguredStatusStarted, upcloud.LoadBalancerOperationalStatePending, nil),
			getResp: func() *upcloud.LoadBalancer {
				lb := testLoadBalancerAPIResponse(lbID, upcloud.LoadBalancerConfiguredStatusStarted, upcloud.LoadBalancerOperationalStateRunning, runningNodes)
				return &lb
			}(),
			wantWaitCalls:     2,
			wantDeleteIPCalls: 1,
			wantOpState:       string(upcloud.LoadBalancerOperationalStateRunning),
			wantNodeCount:     1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var waitCalls, deleteIPCalls atomic.Int32
			r, schemaResp := newLoadBalancerTestResource(t, func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case req.Method == http.MethodGet && req.URL.Path == "/1.3/load-balancer/"+lbID+"/ip-addresses":
					ips := tt.existingIPs
					if ips == nil {
						ips = []upcloud.LoadBalancerFloatingIPAddress{}
					}
					assert.NoError(t, json.NewEncoder(w).Encode(ips))
				case req.Method == http.MethodDelete && req.URL.Path == "/1.3/load-balancer/"+lbID+"/ip-addresses/203.0.113.10":
					deleteIPCalls.Add(1)
					w.WriteHeader(http.StatusNoContent)
				case req.Method == http.MethodPatch && req.URL.Path == "/1.3/load-balancer/"+lbID:
					assert.NoError(t, json.NewEncoder(w).Encode(tt.modifyResp))
				case req.Method == http.MethodGet && req.URL.Path == "/1.3/load-balancer/"+lbID:
					waitCalls.Add(1)
					if tt.getResp == nil {
						t.Errorf("unexpected GET %s when wait should be skipped", req.URL.Path)
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					assert.NoError(t, json.NewEncoder(w).Encode(tt.getResp))
				default:
					t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})

			ctx := context.Background()
			empty := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)

			priorModel := newLoadBalancerModel(t, schemaResp, types.StringValue(lbID), types.StringValue(string(upcloud.LoadBalancerConfiguredStatusStarted)))
			planModel := newLoadBalancerModel(t, schemaResp, types.StringValue(lbID), tt.configuredStatus)

			state := tfsdk.State{Schema: schemaResp.Schema, Raw: empty}
			require.False(t, state.Set(ctx, &priorModel).HasError())

			plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: empty}
			require.False(t, plan.Set(ctx, &planModel).HasError())

			resp := &resource.UpdateResponse{
				State: tfsdk.State{Schema: schemaResp.Schema, Raw: empty},
			}
			r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, resp)

			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
			assert.Equal(t, tt.wantWaitCalls, waitCalls.Load())
			assert.Equal(t, tt.wantDeleteIPCalls, deleteIPCalls.Load())

			var got loadBalancerModel
			require.False(t, resp.State.Get(ctx, &got).HasError())
			assert.Equal(t, lbID, got.ID.ValueString())
			assert.Equal(t, string(tt.modifyResp.ConfiguredStatus), got.ConfiguredStatus.ValueString())
			assert.Equal(t, tt.wantOpState, got.OperationalState.ValueString())
			assert.Len(t, got.Nodes.Elements(), tt.wantNodeCount)
		})
	}
}
