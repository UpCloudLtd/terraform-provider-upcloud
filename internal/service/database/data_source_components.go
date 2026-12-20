package database

import (
	"context"
	"fmt"
	"net/http"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &componentsDataSource{}
	_ datasource.DataSourceWithConfigure = &componentsDataSource{}
)

func NewComponentsDataSource() datasource.DataSource {
	return &componentsDataSource{}
}

type componentsDataSource struct {
	client *v9.ClientWithResponses
}

type componentsDataSourceModel struct {
	ID         types.String             `tfsdk:"id"`
	Service    types.String             `tfsdk:"service"`
	Components []databaseComponentModel `tfsdk:"components"`
}

func (d *componentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_database_components"
}

func (d *componentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client, resp.Diagnostics = utils.GetV9ClientFromProviderData(req.ProviderData)
}

func (d *componentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Returns the components of a managed database service. Components describe how to connect to the service, for example, the host and port of the `prometheus` component that is available when the service has a `prometheus` integration.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "UUID of the managed database service.",
				Computed:    true,
			},
			"service": schema.StringAttribute{
				Description: "UUID of the managed database service.",
				Required:    true,
			},
			"components": schema.ListNestedAttribute{
				Description: "Service component information.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"component": schema.StringAttribute{
							Description: "Component name.",
							Computed:    true,
						},
						"host": schema.StringAttribute{
							Description: "Hostname of the component.",
							Computed:    true,
						},
						"port": schema.Int64Attribute{
							Description: "Port number of the component.",
							Computed:    true,
						},
						"route": schema.StringAttribute{
							Description: "Component network route type.",
							Computed:    true,
						},
						"usage": schema.StringAttribute{
							Description: "Usage of the component.",
							Computed:    true,
						},
					},
				},
			},
		},
	}
}

func (d *componentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data componentsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceUUID, err := uuid.Parse(data.Service.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("service"), "Unable to parse database service UUID", utils.ErrorDiagnosticDetail(err))
		return
	}

	apiResp, err := d.client.GetDatabaseWithResponse(ctx, serviceUUID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read managed database details", utils.ErrorDiagnosticDetail(err))
		return
	}

	if apiResp.StatusCode() != http.StatusOK || apiResp.JSON200 == nil {
		resp.Diagnostics.AddError("Unable to read managed database details", fmt.Sprintf("Unexpected API status code %d: %s", apiResp.StatusCode(), string(apiResp.Body)))
		return
	}

	data.ID = types.StringValue(serviceUUID.String())
	data.Components = databaseComponentModels(apiResp.JSON200.Components)
	if data.Components == nil {
		data.Components = []databaseComponentModel{}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
