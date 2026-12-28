package database

import (
	"context"
	"fmt"
	"net/http"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

var (
	_ resource.Resource                   = &integrationEndpointResource{}
	_ resource.ResourceWithConfigure      = &integrationEndpointResource{}
	_ resource.ResourceWithImportState    = &integrationEndpointResource{}
	_ resource.ResourceWithValidateConfig = &integrationEndpointResource{}
)

const (
	endpointTypeRsyslog    = "rsyslog"
	endpointTypePrometheus = "prometheus"
)

func NewIntegrationEndpointResource() resource.Resource {
	return &integrationEndpointResource{}
}

type integrationEndpointResource struct {
	client *v9.ClientWithResponses
}

func (r *integrationEndpointResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_database_integration_endpoint"
}

// Configure adds the provider configured client to the resource.
func (r *integrationEndpointResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client, resp.Diagnostics = utils.GetV9ClientFromProviderData(req.ProviderData)
}

type integrationEndpointModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	Type                 types.String `tfsdk:"type"`
	RsyslogProperties    types.Object `tfsdk:"rsyslog_properties"`
	PrometheusProperties types.Object `tfsdk:"prometheus_properties"`
}

type rsyslogPropertiesModel struct {
	Server         types.String `tfsdk:"server"`
	Port           types.Int64  `tfsdk:"port"`
	TLS            types.Bool   `tfsdk:"tls"`
	Format         types.String `tfsdk:"format"`
	MaxMessageSize types.Int64  `tfsdk:"max_message_size"`
	SD             types.String `tfsdk:"sd"`
	Logline        types.String `tfsdk:"logline"`
	CA             types.String `tfsdk:"ca"`
	Cert           types.String `tfsdk:"cert"`
	Key            types.String `tfsdk:"key"`
}

type prometheusPropertiesModel struct {
	BasicAuthUsername types.String `tfsdk:"basic_auth_username"`
	BasicAuthPassword types.String `tfsdk:"basic_auth_password"`
}

var rsyslogPropertiesAttrTypes = map[string]attr.Type{
	"server":           types.StringType,
	"port":             types.Int64Type,
	"tls":              types.BoolType,
	"format":           types.StringType,
	"max_message_size": types.Int64Type,
	"sd":               types.StringType,
	"logline":          types.StringType,
	"ca":               types.StringType,
	"cert":             types.StringType,
	"key":              types.StringType,
}

var prometheusPropertiesAttrTypes = map[string]attr.Type{
	"basic_auth_username": types.StringType,
	"basic_auth_password": types.StringType,
}

func (r *integrationEndpointResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "This resource represents an integration endpoint of managed databases. Integration endpoints define external destinations, for example a Prometheus scrape endpoint or a remote syslog server, that managed databases can be connected to with `upcloud_managed_database_integration` resources. Define the properties of the endpoint in the attribute that matches the `type` of the endpoint.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "UUID of the integration endpoint.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Description: "Name of the integration endpoint.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Type of the integration endpoint. Available types are `prometheus` and `rsyslog`.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(endpointTypePrometheus, endpointTypeRsyslog),
				},
			},
			"prometheus_properties": schema.SingleNestedAttribute{
				MarkdownDescription: "Properties of a `prometheus` integration endpoint. Required if `type` is `prometheus`.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"basic_auth_username": schema.StringAttribute{
						Description: "Username for the HTTP basic authentication of the Prometheus scrape endpoint.",
						Required:    true,
					},
					"basic_auth_password": schema.StringAttribute{
						Description: "Password for the HTTP basic authentication of the Prometheus scrape endpoint.",
						Required:    true,
						Sensitive:   true,
					},
				},
			},
			"rsyslog_properties": schema.SingleNestedAttribute{
				MarkdownDescription: "Properties of a `rsyslog` integration endpoint. Required if `type` is `rsyslog`.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"server": schema.StringAttribute{
						Description: "Hostname or IP address of the syslog server.",
						Required:    true,
					},
					"port": schema.Int64Attribute{
						Description: "Port of the syslog server.",
						Required:    true,
						Validators: []validator.Int64{
							int64validator.Between(1, 65535),
						},
					},
					"format": schema.StringAttribute{
						MarkdownDescription: "Message format. Available formats are `rfc5424`, `rfc3164` and `custom`. Use `logline` to define the template of the `custom` format.",
						Required:            true,
						Validators: []validator.String{
							stringvalidator.OneOf("rfc5424", "rfc3164", "custom"),
						},
					},
					"tls": schema.BoolAttribute{
						Description: "Use TLS when connecting to the syslog server.",
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(false),
					},
					"max_message_size": schema.Int64Attribute{
						Description: "Maximum message size in bytes. If not set, the default value of the API is used.",
						Optional:    true,
						Computed:    true,
						Validators: []validator.Int64{
							int64validator.Between(2048, 2147483647),
						},
						PlanModifiers: []planmodifier.Int64{
							int64planmodifier.UseStateForUnknown(),
						},
					},
					"sd": schema.StringAttribute{
						MarkdownDescription: "Structured data block for the message. Can be used only if `format` is `rfc5424`. If not set, the value in the API is kept. Set to an empty string to clear the value.",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
					"logline": schema.StringAttribute{
						MarkdownDescription: "Template of the message. Required if `format` is `custom`. If not set, the value in the API is kept.",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
					"ca": schema.StringAttribute{
						Description: "CA certificate in PEM format. Can be used only if `tls` is `true`. Removing the value forces replacement of the endpoint.",
						Optional:    true,
						PlanModifiers: []planmodifier.String{
							requiresReplaceIfRemoved(),
						},
					},
					"cert": schema.StringAttribute{
						Description: "Client certificate in PEM format. Can be used only if `tls` is `true`. Removing the value forces replacement of the endpoint.",
						Optional:    true,
						PlanModifiers: []planmodifier.String{
							requiresReplaceIfRemoved(),
						},
					},
					"key": schema.StringAttribute{
						Description: "Client private key in PEM format. Can be used only if `tls` is `true`. Removing the value forces replacement of the endpoint.",
						Optional:    true,
						PlanModifiers: []planmodifier.String{
							requiresReplaceIfRemoved(),
						},
						Sensitive: true,
					},
				},
			},
		},
	}
}

// requiresReplaceIfRemoved forces replacement when a value is removed from the configuration, as the API cannot clear the value with a modify request.
func requiresReplaceIfRemoved() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull() && req.PlanValue.IsNull()
		},
		"Value cannot be cleared in place. Removing it from the configuration forces replacement of the resource.",
		"Value cannot be cleared in place. Removing it from the configuration forces replacement of the resource.",
	)
}

func (r *integrationEndpointResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var endpointType types.String
	var rsyslog, prometheus types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("type"), &endpointType)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("rsyslog_properties"), &rsyslog)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("prometheus_properties"), &prometheus)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !endpointType.IsNull() && !endpointType.IsUnknown() {
		for _, p := range []struct {
			endpointType string
			attr         string
			value        types.Object
		}{
			{endpointTypeRsyslog, "rsyslog_properties", rsyslog},
			{endpointTypePrometheus, "prometheus_properties", prometheus},
		} {
			if p.value.IsUnknown() {
				continue
			}

			switch {
			case p.endpointType == endpointType.ValueString() && p.value.IsNull():
				resp.Diagnostics.AddAttributeError(path.Root(p.attr), "Missing properties", fmt.Sprintf("`%s` is required when `type` is `%s`.", p.attr, p.endpointType))
			case p.endpointType != endpointType.ValueString() && !p.value.IsNull():
				resp.Diagnostics.AddAttributeError(path.Root(p.attr), "Unexpected properties", fmt.Sprintf("`%s` can be used only when `type` is `%s`.", p.attr, p.endpointType))
			}
		}
	}

	if rsyslog.IsNull() || rsyslog.IsUnknown() {
		return
	}

	var props rsyslogPropertiesModel
	diags := rsyslog.As(ctx, &props, basetypes.ObjectAsOptions{})
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	resp.Diagnostics.Append(props.validate(path.Root("rsyslog_properties"))...)
}

func (p rsyslogPropertiesModel) validate(base path.Path) diag.Diagnostics {
	var diags diag.Diagnostics

	if !p.Format.IsNull() && !p.Format.IsUnknown() {
		custom := p.Format.ValueString() == "custom"
		if custom && p.Logline.IsNull() {
			diags.AddAttributeError(base.AtName("logline"), "Missing logline", "`logline` is required when `format` is `custom`.")
		}
		if !custom && !p.Logline.IsNull() && !p.Logline.IsUnknown() {
			diags.AddAttributeError(base.AtName("logline"), "Unexpected logline", "`logline` can be used only when `format` is `custom`.")
		}
		if p.Format.ValueString() != "rfc5424" && !p.SD.IsNull() && !p.SD.IsUnknown() {
			diags.AddAttributeError(base.AtName("sd"), "Unexpected sd", "`sd` can be used only when `format` is `rfc5424`.")
		}
	}

	if !p.TLS.IsUnknown() && !p.TLS.ValueBool() {
		for name, v := range map[string]types.String{"ca": p.CA, "cert": p.Cert, "key": p.Key} {
			if !v.IsNull() && !v.IsUnknown() {
				diags.AddAttributeError(base.AtName(name), "Unexpected TLS property", fmt.Sprintf("`%s` can be used only when `tls` is `true`.", name))
			}
		}
	}

	return diags
}

func (p rsyslogPropertiesModel) toAPI() map[string]any {
	props := map[string]any{}
	setString(props, "server", p.Server)
	setInt64(props, "port", p.Port)
	setBool(props, "tls", p.TLS)
	setString(props, "format", p.Format)
	setInt64(props, "max_message_size", p.MaxMessageSize)
	setString(props, "sd", p.SD)
	setString(props, "logline", p.Logline)
	setString(props, "ca", p.CA)
	setString(props, "cert", p.Cert)
	setString(props, "key", p.Key)
	return props
}

// rsyslogFromAPI returns the rsyslog properties for state. Prior is the current state, with null values on import.
func rsyslogFromAPI(prior rsyslogPropertiesModel, props map[string]any) rsyslogPropertiesModel {
	tls := prior.TLS
	if b, ok := propBool(props, "tls"); ok {
		tls = types.BoolValue(b)
	}

	return rsyslogPropertiesModel{
		Server:         stringOrPrior(props, "server", prior.Server),
		Port:           int64OrPrior(props, "port", prior.Port),
		TLS:            tls,
		Format:         stringOrPrior(props, "format", prior.Format),
		MaxMessageSize: int64OrPrior(props, "max_message_size", prior.MaxMessageSize),
		SD:             optionalString(props, "sd", prior.SD),
		Logline:        optionalString(props, "logline", prior.Logline),
		CA:             secretString(props, "ca", prior.CA),
		Cert:           secretString(props, "cert", prior.Cert),
		Key:            secretString(props, "key", prior.Key),
	}
}

func (p prometheusPropertiesModel) toAPI() map[string]any {
	props := map[string]any{}
	setString(props, "basic_auth_username", p.BasicAuthUsername)
	setString(props, "basic_auth_password", p.BasicAuthPassword)
	return props
}

// prometheusFromAPI returns the Prometheus properties for state. Prior is the current state, with null values on import.
func prometheusFromAPI(prior prometheusPropertiesModel, props map[string]any) prometheusPropertiesModel {
	return prometheusPropertiesModel{
		BasicAuthUsername: stringOrPrior(props, "basic_auth_username", prior.BasicAuthUsername),
		BasicAuthPassword: secretString(props, "basic_auth_password", prior.BasicAuthPassword),
	}
}

func (m integrationEndpointModel) propertiesToAPI(ctx context.Context) (map[string]any, diag.Diagnostics) {
	switch {
	case !m.RsyslogProperties.IsNull():
		var rsyslog rsyslogPropertiesModel
		diags := m.RsyslogProperties.As(ctx, &rsyslog, basetypes.ObjectAsOptions{})
		return rsyslog.toAPI(), diags
	case !m.PrometheusProperties.IsNull():
		var prometheus prometheusPropertiesModel
		diags := m.PrometheusProperties.As(ctx, &prometheus, basetypes.ObjectAsOptions{})
		return prometheus.toAPI(), diags
	default:
		return nil, nil
	}
}

// setComputedProperties sets the computed values that are unknown in the plan from the API response.
func (m *integrationEndpointModel) setComputedProperties(ctx context.Context, props map[string]any) (diags diag.Diagnostics) {
	if m.RsyslogProperties.IsNull() {
		return
	}

	var rsyslog rsyslogPropertiesModel
	diags.Append(m.RsyslogProperties.As(ctx, &rsyslog, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return
	}

	if rsyslog.SD.IsUnknown() {
		rsyslog.SD = optionalString(props, "sd", types.StringNull())
	}
	if rsyslog.Logline.IsUnknown() {
		rsyslog.Logline = optionalString(props, "logline", types.StringNull())
	}
	if rsyslog.MaxMessageSize.IsUnknown() {
		if size, ok := propInt64(props, "max_message_size"); ok {
			rsyslog.MaxMessageSize = types.Int64Value(size)
		} else {
			rsyslog.MaxMessageSize = types.Int64Null()
			diags.AddError("Unable to read integration endpoint", "The API response does not contain max_message_size.")
		}
	}

	obj, d := types.ObjectValueFrom(ctx, rsyslogPropertiesAttrTypes, rsyslog)
	diags.Append(d...)
	m.RsyslogProperties = obj
	return
}

func responseProperties(props *map[string]any) map[string]any {
	if props == nil {
		return map[string]any{}
	}
	return *props
}

func (r *integrationEndpointResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data integrationEndpointModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	properties, diags := data.propertiesToAPI(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiReq := v9.CreateDatabaseIntegrationEndpointJSONRequestBody{
		Name:       data.Name.ValueString(),
		Type:       v9.DatabaseIntegrationEndpoint(data.Type.ValueString()),
		Properties: &properties,
	}

	apiResp, err := r.client.CreateDatabaseIntegrationEndpointWithResponse(ctx, apiReq)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create integration endpoint", utils.ErrorDiagnosticDetail(err))
		return
	}

	if apiResp.StatusCode() != http.StatusCreated || apiResp.JSON201 == nil || apiResp.JSON201.Uuid == nil {
		resp.Diagnostics.AddError("Unable to create integration endpoint", unexpectedStatusDetail(apiResp.StatusCode(), apiResp.Body))
		return
	}

	data.ID = types.StringValue(apiResp.JSON201.Uuid.String())
	resp.Diagnostics.Append(data.setComputedProperties(ctx, responseProperties(apiResp.JSON201.Properties))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *integrationEndpointResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data integrationEndpointModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := uuid.Parse(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to parse integration endpoint UUID", utils.ErrorDiagnosticDetail(err))
		return
	}

	apiResp, err := r.client.GetDatabaseIntegrationEndpointWithResponse(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read integration endpoint", utils.ErrorDiagnosticDetail(err))
		return
	}

	if apiResp.StatusCode() == http.StatusNotFound {
		resp.State.RemoveResource(ctx)
		return
	}

	if apiResp.StatusCode() != http.StatusOK || apiResp.JSON200 == nil {
		resp.Diagnostics.AddError("Unable to read integration endpoint", unexpectedStatusDetail(apiResp.StatusCode(), apiResp.Body))
		return
	}

	data.Name = types.StringPointerValue(apiResp.JSON200.Name)
	data.Type = types.StringPointerValue(apiResp.JSON200.Type)

	props := responseProperties(apiResp.JSON200.Properties)
	rsyslog := types.ObjectNull(rsyslogPropertiesAttrTypes)
	prometheus := types.ObjectNull(prometheusPropertiesAttrTypes)
	switch data.Type.ValueString() {
	case endpointTypeRsyslog:
		var prior rsyslogPropertiesModel
		resp.Diagnostics.Append(data.RsyslogProperties.As(ctx, &prior, basetypes.ObjectAsOptions{UnhandledNullAsEmpty: true})...)
		if resp.Diagnostics.HasError() {
			return
		}
		obj, diags := types.ObjectValueFrom(ctx, rsyslogPropertiesAttrTypes, rsyslogFromAPI(prior, props))
		resp.Diagnostics.Append(diags...)
		rsyslog = obj
	case endpointTypePrometheus:
		var prior prometheusPropertiesModel
		resp.Diagnostics.Append(data.PrometheusProperties.As(ctx, &prior, basetypes.ObjectAsOptions{UnhandledNullAsEmpty: true})...)
		if resp.Diagnostics.HasError() {
			return
		}
		obj, diags := types.ObjectValueFrom(ctx, prometheusPropertiesAttrTypes, prometheusFromAPI(prior, props))
		resp.Diagnostics.Append(diags...)
		prometheus = obj
	default:
		resp.Diagnostics.AddError("Unable to read integration endpoint", fmt.Sprintf("Unsupported integration endpoint type `%s`.", data.Type.ValueString()))
		return
	}
	data.RsyslogProperties = rsyslog
	data.PrometheusProperties = prometheus

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *integrationEndpointResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data integrationEndpointModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := uuid.Parse(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to parse integration endpoint UUID", utils.ErrorDiagnosticDetail(err))
		return
	}

	properties, diags := data.propertiesToAPI(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := r.client.ModifyDatabaseIntegrationEndpointWithResponse(ctx, id, v9.ModifyDatabaseIntegrationEndpointJSONRequestBody{Properties: &properties})
	if err != nil {
		resp.Diagnostics.AddError("Unable to modify integration endpoint", utils.ErrorDiagnosticDetail(err))
		return
	}

	if apiResp.StatusCode() != http.StatusOK || apiResp.JSON200 == nil {
		resp.Diagnostics.AddError("Unable to modify integration endpoint", unexpectedStatusDetail(apiResp.StatusCode(), apiResp.Body))
		return
	}

	resp.Diagnostics.Append(data.setComputedProperties(ctx, responseProperties(apiResp.JSON200.Properties))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *integrationEndpointResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data integrationEndpointModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := uuid.Parse(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to parse integration endpoint UUID", utils.ErrorDiagnosticDetail(err))
		return
	}

	apiResp, err := r.client.DeleteDatabaseIntegrationEndpointWithResponse(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete integration endpoint", utils.ErrorDiagnosticDetail(err))
		return
	}

	if status := apiResp.StatusCode(); (status < 200 || status >= 300) && status != http.StatusNotFound {
		resp.Diagnostics.AddError("Unable to delete integration endpoint", unexpectedStatusDetail(status, apiResp.Body))
	}
}

func (r *integrationEndpointResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
