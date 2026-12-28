package database

import (
	"context"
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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

var (
	_ resource.Resource                   = &integrationResource{}
	_ resource.ResourceWithConfigure      = &integrationResource{}
	_ resource.ResourceWithImportState    = &integrationResource{}
	_ resource.ResourceWithValidateConfig = &integrationResource{}
)

const integrationTypeLogs = "logs"

func NewIntegrationResource() resource.Resource {
	return &integrationResource{}
}

type integrationResource struct {
	client *v9.ClientWithResponses
}

func (r *integrationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_database_integration"
}

// Configure adds the provider configured client to the resource.
func (r *integrationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client, resp.Diagnostics = utils.GetV9ClientFromProviderData(req.ProviderData)
}

type integrationModel struct {
	ID              types.String `tfsdk:"id"`
	Service         types.String `tfsdk:"service"`
	Type            types.String `tfsdk:"type"`
	DestinationUUID types.String `tfsdk:"destination_uuid"`
	LogsProperties  types.Object `tfsdk:"logs_properties"`
}

type logsPropertiesModel struct {
	OpensearchIndexPrefix  types.String `tfsdk:"opensearch_index_prefix"`
	OpensearchIndexDaysMax types.Int64  `tfsdk:"opensearch_index_days_max"`
}

var logsPropertiesAttrTypes = map[string]attr.Type{
	"opensearch_index_prefix":   types.StringType,
	"opensearch_index_days_max": types.Int64Type,
}

func (r *integrationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "This resource represents an integration between a managed database and a destination. For example, an integration that exposes the metrics of a managed database to Prometheus, or sends the logs of the database to a remote syslog server or to a managed OpenSearch database. Define the properties of the integration in the attribute that matches the `type` of the integration.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "ID of the integration. ID is in {service UUID}/{integration UUID} format.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"service": schema.StringAttribute{
				Description: "UUID of the managed database service that is the source of the integration.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: integrationTypeDescription,
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(integrationTypeLogs, endpointTypePrometheus, endpointTypeRsyslog),
				},
			},
			"destination_uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the destination of the integration. For `prometheus` and `rsyslog` integrations, this is the ID of an `upcloud_managed_database_integration_endpoint` resource of the same type. For `logs` integrations, this is the ID of a managed OpenSearch database.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"logs_properties": schema.SingleNestedAttribute{
				MarkdownDescription: "Properties of a `logs` integration. Required if `type` is `logs`.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"opensearch_index_prefix": schema.StringAttribute{
						Description: "Prefix of the OpenSearch indices that the logs are stored in.",
						Required:    true,
						Validators: []validator.String{
							stringvalidator.LengthAtLeast(1),
						},
					},
					"opensearch_index_days_max": schema.Int64Attribute{
						Description: "Retention period of the OpenSearch indices in days.",
						Optional:    true,
						Computed:    true,
						Default:     int64default.StaticInt64(3),
						Validators: []validator.Int64{
							int64validator.Between(1, 1024),
						},
					},
				},
			},
		},
	}
}

func (r *integrationResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var integrationType types.String
	var logs types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("type"), &integrationType)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("logs_properties"), &logs)...)
	if resp.Diagnostics.HasError() || integrationType.IsNull() || integrationType.IsUnknown() || logs.IsUnknown() {
		return
	}

	isLogs := integrationType.ValueString() == integrationTypeLogs
	switch {
	case isLogs && logs.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("logs_properties"), "Missing properties", "`logs_properties` is required when `type` is `logs`.")
	case !isLogs && !logs.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("logs_properties"), "Unexpected properties", "`logs_properties` can be used only when `type` is `logs`.")
	}
}

func (m integrationModel) propertiesToAPI(ctx context.Context) (*map[string]any, diag.Diagnostics) {
	if m.LogsProperties.IsNull() {
		return nil, nil
	}

	var logs logsPropertiesModel
	diags := m.LogsProperties.As(ctx, &logs, basetypes.ObjectAsOptions{})

	props := map[string]any{}
	setString(props, "opensearch_index_prefix", logs.OpensearchIndexPrefix)
	setInt64(props, "opensearch_index_days_max", logs.OpensearchIndexDaysMax)
	return &props, diags
}

func parseIntegrationID(id string) (serviceUUID, integrationUUID uuid.UUID, diags diag.Diagnostics) {
	var serviceStr, integrationStr string
	diags.Append(utils.UnmarshalIDDiag(id, &serviceStr, &integrationStr)...)
	if diags.HasError() {
		return
	}

	var err error
	serviceUUID, err = uuid.Parse(serviceStr)
	if err != nil {
		diags.AddError("Unable to parse database service UUID", utils.ErrorDiagnosticDetail(err))
		return
	}

	integrationUUID, err = uuid.Parse(integrationStr)
	if err != nil {
		diags.AddError("Unable to parse integration UUID", utils.ErrorDiagnosticDetail(err))
	}
	return
}

func (r *integrationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data integrationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceUUID, err := uuid.Parse(data.Service.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("service"), "Unable to parse database service UUID", utils.ErrorDiagnosticDetail(err))
		return
	}

	destinationUUID, err := uuid.Parse(data.DestinationUUID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("destination_uuid"), "Unable to parse destination UUID", utils.ErrorDiagnosticDetail(err))
		return
	}

	properties, diags := data.propertiesToAPI(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiReq := v9.CreateDatabaseIntegrationJSONRequestBody{
		Type:            v9.DatabaseServiceIntegration(data.Type.ValueString()),
		DestinationUuid: &destinationUUID,
		Properties:      properties,
	}

	apiResp, err := r.client.CreateDatabaseIntegrationWithResponse(ctx, serviceUUID, apiReq)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create integration", utils.ErrorDiagnosticDetail(err))
		return
	}

	if apiResp.StatusCode() != http.StatusCreated || apiResp.JSON201 == nil || apiResp.JSON201.Uuid == nil {
		resp.Diagnostics.AddError("Unable to create integration", unexpectedStatusDetail(apiResp.StatusCode(), apiResp.Body))
		return
	}

	data.ID = types.StringValue(utils.MarshalID(serviceUUID.String(), apiResp.JSON201.Uuid.String()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *integrationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data integrationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceUUID, integrationUUID, diags := parseIntegrationID(data.ID.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := r.client.GetDatabaseIntegrationWithResponse(ctx, serviceUUID, integrationUUID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read integration", utils.ErrorDiagnosticDetail(err))
		return
	}

	if apiResp.StatusCode() == http.StatusNotFound {
		resp.State.RemoveResource(ctx)
		return
	}

	if apiResp.StatusCode() != http.StatusOK || apiResp.JSON200 == nil {
		resp.Diagnostics.AddError("Unable to read integration", unexpectedStatusDetail(apiResp.StatusCode(), apiResp.Body))
		return
	}

	data.Service = types.StringValue(serviceUUID.String())
	data.Type = types.StringPointerValue(apiResp.JSON200.Type)
	if apiResp.JSON200.DestinationUuid != nil {
		data.DestinationUUID = types.StringValue(apiResp.JSON200.DestinationUuid.String())
	} else {
		data.DestinationUUID = types.StringNull()
	}

	if data.Type.ValueString() == integrationTypeLogs {
		// Prior values are null on import.
		var prior logsPropertiesModel
		resp.Diagnostics.Append(data.LogsProperties.As(ctx, &prior, basetypes.ObjectAsOptions{UnhandledNullAsEmpty: true})...)
		if resp.Diagnostics.HasError() {
			return
		}

		props := responseProperties(apiResp.JSON200.Properties)
		data.LogsProperties, diags = types.ObjectValueFrom(ctx, logsPropertiesAttrTypes, logsPropertiesModel{
			OpensearchIndexPrefix:  stringOrPrior(props, "opensearch_index_prefix", prior.OpensearchIndexPrefix),
			OpensearchIndexDaysMax: int64OrPrior(props, "opensearch_index_days_max", prior.OpensearchIndexDaysMax),
		})
		resp.Diagnostics.Append(diags...)
	} else {
		data.LogsProperties = types.ObjectNull(logsPropertiesAttrTypes)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *integrationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data integrationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceUUID, integrationUUID, diags := parseIntegrationID(data.ID.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	properties, diags := data.propertiesToAPI(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := r.client.ModifyDatabaseIntegrationWithResponse(ctx, serviceUUID, integrationUUID, v9.ModifyDatabaseIntegrationJSONRequestBody{Properties: properties})
	if err != nil {
		resp.Diagnostics.AddError("Unable to modify integration", utils.ErrorDiagnosticDetail(err))
		return
	}

	if apiResp.StatusCode() != http.StatusOK {
		resp.Diagnostics.AddError("Unable to modify integration", unexpectedStatusDetail(apiResp.StatusCode(), apiResp.Body))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *integrationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data integrationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceUUID, integrationUUID, diags := parseIntegrationID(data.ID.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := r.client.DeleteDatabaseIntegrationWithResponse(ctx, serviceUUID, integrationUUID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete integration", utils.ErrorDiagnosticDetail(err))
		return
	}

	if status := apiResp.StatusCode(); (status < 200 || status >= 300) && status != http.StatusNotFound {
		resp.Diagnostics.AddError("Unable to delete integration", unexpectedStatusDetail(status, apiResp.Body))
	}
}

func (r *integrationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
