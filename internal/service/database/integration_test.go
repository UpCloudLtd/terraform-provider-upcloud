package database

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIntegrationSchemas(t *testing.T) {
	t.Parallel()

	for _, r := range []resource.Resource{&integrationResource{}, &integrationEndpointResource{}} {
		var resp resource.SchemaResponse
		r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	}
}

func TestRsyslogPropertiesValidate(t *testing.T) {
	t.Parallel()

	base := rsyslogPropertiesModel{
		Server: types.StringValue("syslog.example.com"),
		Port:   types.Int64Value(514),
		Format: types.StringValue("rfc3164"),
		TLS:    types.BoolValue(false),
	}
	with := func(modify func(p *rsyslogPropertiesModel)) rsyslogPropertiesModel {
		p := base
		modify(&p)
		return p
	}

	tests := []struct {
		name  string
		props rsyslogPropertiesModel
		want  []string
	}{
		{"valid", base, nil},
		{"custom without logline", with(func(p *rsyslogPropertiesModel) { p.Format = types.StringValue("custom") }), []string{"logline"}},
		{"custom with logline", with(func(p *rsyslogPropertiesModel) {
			p.Format = types.StringValue("custom")
			p.Logline = types.StringValue("%msg%")
		}), nil},
		{"logline with other format", with(func(p *rsyslogPropertiesModel) { p.Logline = types.StringValue("%msg%") }), []string{"logline"}},
		{"sd with rfc3164", with(func(p *rsyslogPropertiesModel) { p.SD = types.StringValue("sd") }), []string{"sd"}},
		{"sd with rfc5424", with(func(p *rsyslogPropertiesModel) {
			p.Format = types.StringValue("rfc5424")
			p.SD = types.StringValue("sd")
		}), nil},
		{"certificates without tls", with(func(p *rsyslogPropertiesModel) {
			p.TLS = types.BoolNull()
			p.CA = types.StringValue("ca")
			p.Key = types.StringValue("key")
		}), []string{"ca", "key"}},
		{"certificates with tls", with(func(p *rsyslogPropertiesModel) {
			p.TLS = types.BoolValue(true)
			p.CA = types.StringValue("ca")
		}), nil},
		{"unknown values", with(func(p *rsyslogPropertiesModel) {
			p.Format = types.StringUnknown()
			p.TLS = types.BoolUnknown()
			p.CA = types.StringValue("ca")
		}), nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, d := range tt.props.validate(path.Root("rsyslog_properties")).Errors() {
				got = append(got, d.(interface{ Path() path.Path }).Path().String())
			}
			var want []string
			for _, w := range tt.want {
				want = append(want, "rsyslog_properties."+w)
			}
			assert.ElementsMatch(t, want, got)
		})
	}
}

func TestRsyslogPropertiesToAPI(t *testing.T) {
	t.Parallel()

	props := rsyslogPropertiesModel{
		Server:         types.StringValue("syslog.example.com"),
		Port:           types.Int64Value(514),
		Format:         types.StringValue("rfc5424"),
		TLS:            types.BoolValue(false),
		MaxMessageSize: types.Int64Unknown(),
		SD:             types.StringUnknown(),
		Logline:        types.StringUnknown(),
	}

	// Unknown computed values and unset optional values are not sent.
	assert.Equal(t, map[string]any{"server": "syslog.example.com", "port": int64(514), "format": "rfc5424", "tls": false}, props.toAPI())
}

func TestRsyslogEndpointComputedValues(t *testing.T) {
	t.Parallel()

	const id = "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

	tests := []struct {
		name, properties string
		sd, logline      types.String
		maxMessageSize   types.Int64
		wantError        bool
	}{
		{
			"returned by API", `{"max_message_size": 8192, "sd": "data", "logline": "tmpl"}`,
			types.StringValue("data"), types.StringValue("tmpl"), types.Int64Value(8192), false,
		},
		{
			"sd and logline not set", `{"max_message_size": 8192, "sd": ""}`,
			types.StringNull(), types.StringNull(), types.Int64Value(8192), false,
		},
		{
			"missing max_message_size", `{}`,
			types.StringNull(), types.StringNull(), types.Int64Null(), true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if req.Method == http.MethodPost {
					w.WriteHeader(http.StatusCreated)
				}
				fmt.Fprintf(w, `{"uuid": %q, "name": "syslog", "type": "rsyslog", "properties": %s}`, id, tt.properties)
			}))
			defer server.Close()

			ctx := context.Background()
			client, err := v9.NewClientWithResponses(server.URL)
			require.NoError(t, err)
			r := &integrationEndpointResource{client: client}

			var schemaResp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			empty := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)

			planned := func(id types.String) tfsdk.Plan {
				rsyslog, diags := types.ObjectValueFrom(ctx, rsyslogPropertiesAttrTypes, rsyslogPropertiesModel{
					Server:         types.StringValue("syslog.example.com"),
					Port:           types.Int64Value(514),
					Format:         types.StringValue("rfc5424"),
					TLS:            types.BoolValue(false),
					MaxMessageSize: types.Int64Unknown(),
					SD:             types.StringUnknown(),
					Logline:        types.StringUnknown(),
				})
				require.False(t, diags.HasError())

				plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: empty}
				require.False(t, plan.Set(ctx, &integrationEndpointModel{
					ID:                   id,
					Name:                 types.StringValue("syslog"),
					Type:                 types.StringValue("rsyslog"),
					RsyslogProperties:    rsyslog,
					PrometheusProperties: types.ObjectNull(prometheusPropertiesAttrTypes),
				}).HasError())
				return plan
			}

			check := func(diags diag.Diagnostics, state tfsdk.State) {
				assert.Equal(t, tt.wantError, diags.HasError(), diags)
				assert.True(t, state.Raw.IsFullyKnown())

				var data integrationEndpointModel
				require.False(t, state.Get(ctx, &data).HasError())
				var rsyslog rsyslogPropertiesModel
				require.False(t, data.RsyslogProperties.As(ctx, &rsyslog, basetypes.ObjectAsOptions{}).HasError())
				assert.Equal(t, id, data.ID.ValueString())
				assert.Equal(t, tt.sd, rsyslog.SD)
				assert.Equal(t, tt.logline, rsyslog.Logline)
				assert.Equal(t, tt.maxMessageSize, rsyslog.MaxMessageSize)
			}

			createResp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: empty}}
			r.Create(ctx, resource.CreateRequest{Plan: planned(types.StringUnknown())}, createResp)
			check(createResp.Diagnostics, createResp.State)

			updateResp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: empty}}
			r.Update(ctx, resource.UpdateRequest{Plan: planned(types.StringValue(id))}, updateResp)
			check(updateResp.Diagnostics, updateResp.State)
		})
	}
}

// Reading a state that only has an ID, as after an import, sets the properties objects.
func TestIntegrationReadAfterImport(t *testing.T) {
	t.Parallel()

	const id = "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

	tests := []struct {
		name, id, response, attribute string
		resource                      resource.Resource
		want                          map[string]attr.Value
	}{
		{
			"rsyslog endpoint", id, `{"type": "rsyslog", "properties": {"server": "syslog.example.com"}}`, "rsyslog_properties",
			&integrationEndpointResource{},
			map[string]attr.Value{"server": types.StringValue("syslog.example.com"), "port": types.Int64Null()},
		},
		{
			"prometheus endpoint", id, `{"type": "prometheus", "properties": {"basic_auth_username": "scraper"}}`, "prometheus_properties",
			&integrationEndpointResource{},
			map[string]attr.Value{"basic_auth_username": types.StringValue("scraper")},
		},
		{
			"logs integration", id + "/" + id, `{"type": "logs", "properties": {"opensearch_index_prefix": "logs-", "opensearch_index_days_max": 7}}`, "logs_properties",
			&integrationResource{},
			map[string]attr.Value{"opensearch_index_prefix": types.StringValue("logs-"), "opensearch_index_days_max": types.Int64Value(7)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, tt.response)
			}))
			defer server.Close()

			ctx := context.Background()
			client, err := v9.NewClientWithResponses(server.URL)
			require.NoError(t, err)
			switch r := tt.resource.(type) {
			case *integrationEndpointResource:
				r.client = client
			case *integrationResource:
				r.client = client
			}

			var schemaResp resource.SchemaResponse
			tt.resource.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
			require.False(t, state.SetAttribute(ctx, path.Root("id"), tt.id).HasError())

			resp := &resource.ReadResponse{State: state}
			tt.resource.Read(ctx, resource.ReadRequest{State: state}, resp)
			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)

			var properties types.Object
			require.False(t, resp.State.GetAttribute(ctx, path.Root(tt.attribute), &properties).HasError())
			for name, want := range tt.want {
				assert.Equal(t, want, properties.Attributes()[name], name)
			}
		})
	}
}

func TestRsyslogFromAPI(t *testing.T) {
	t.Parallel()

	api := map[string]any{
		"server": "syslog.example.com", "port": float64(514), "tls": true, "format": "rfc5424",
		"max_message_size": float64(8192), "sd": "", "ca": "api-ca", "cert": "api-cert", "key": "api-key",
	}

	// Import: everything is read from the API, empty strings are mapped to null only for values that are not set.
	imported := rsyslogFromAPI(rsyslogPropertiesModel{}, api)
	assert.Equal(t, int64(514), imported.Port.ValueInt64())
	assert.Equal(t, int64(8192), imported.MaxMessageSize.ValueInt64())
	assert.True(t, imported.TLS.ValueBool())
	assert.True(t, imported.SD.IsNull())
	assert.Equal(t, "api-ca", imported.CA.ValueString())

	// Refresh: secret values in state are kept, other values are read from the API.
	prior := rsyslogPropertiesModel{
		Server: types.StringValue("old.example.com"),
		SD:     types.StringValue(""),
		CA:     types.StringValue("configured-ca"),
		Key:    types.StringValue("configured-key"),
	}
	refreshed := rsyslogFromAPI(prior, api)
	assert.Equal(t, "syslog.example.com", refreshed.Server.ValueString())
	assert.Equal(t, "", refreshed.SD.ValueString())
	assert.False(t, refreshed.SD.IsNull())
	assert.Equal(t, "configured-ca", refreshed.CA.ValueString())
	assert.Equal(t, "configured-key", refreshed.Key.ValueString())
	assert.Equal(t, "api-cert", refreshed.Cert.ValueString())
}

func TestPrometheusPropertiesFromAPI(t *testing.T) {
	t.Parallel()

	api := map[string]any{"basic_auth_username": "scraper", "basic_auth_password": "masked"}

	refreshed := prometheusFromAPI(prometheusPropertiesModel{
		BasicAuthUsername: types.StringValue("old"),
		BasicAuthPassword: types.StringValue("secret"),
	}, api)
	assert.Equal(t, "scraper", refreshed.BasicAuthUsername.ValueString())
	assert.Equal(t, "secret", refreshed.BasicAuthPassword.ValueString())

	imported := prometheusFromAPI(prometheusPropertiesModel{}, api)
	assert.Equal(t, "masked", imported.BasicAuthPassword.ValueString())
}

func TestDatabaseComponentModels(t *testing.T) {
	t.Parallel()

	assert.Empty(t, databaseComponentModels(nil))

	port := int32(9273)
	component, host, route, usage := "prometheus", "prom.example.com", "dynamic", "primary"
	got := databaseComponentModels(&[]v9.DatabaseServiceComponentResponse{
		{Component: &component, Host: &host, Port: &port, Route: &route, Usage: &usage},
		{Component: &component},
	})
	require.Len(t, got, 2)
	assert.Equal(t, int64(9273), got[0].Port.ValueInt64())
	assert.Equal(t, "prom.example.com", got[0].Host.ValueString())
	assert.True(t, got[1].Port.IsNull())
	assert.True(t, got[1].Host.IsNull())
}

func TestComponentsDataSourceSchema(t *testing.T) {
	t.Parallel()

	var resp datasource.SchemaResponse
	(&componentsDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
}

func TestRequiresReplaceIfRemoved(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		state, plan types.String
		want        bool
	}{
		{"removed", types.StringValue("pem"), types.StringNull(), true},
		{"changed", types.StringValue("pem"), types.StringValue("new"), false},
		{"added", types.StringNull(), types.StringValue("pem"), false},
		{"unset", types.StringNull(), types.StringNull(), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resp := &planmodifier.StringResponse{}
			requiresReplaceIfRemoved().PlanModifyString(context.Background(), planmodifier.StringRequest{
				State:       tfsdk.State{Raw: tftypes.NewValue(tftypes.String, "x")},
				StateValue:  tt.state,
				PlanValue:   tt.plan,
				Plan:        tfsdk.Plan{Raw: tftypes.NewValue(tftypes.String, "x")},
				ConfigValue: tt.plan,
			}, resp)
			assert.Equal(t, tt.want, resp.RequiresReplace)
		})
	}
}
