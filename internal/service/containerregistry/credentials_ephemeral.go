package containerregistry

import (
	"context"
	"net/http"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ ephemeral.EphemeralResource              = &credentialsEphemeral{}
	_ ephemeral.EphemeralResourceWithConfigure = &credentialsEphemeral{}
)

func NewContainerRegistryCredentialsEphemeral() ephemeral.EphemeralResource {
	return &credentialsEphemeral{}
}

type credentialsEphemeral struct {
	client *v9.ClientWithResponses
}

type credentialsModel struct {
	ID                 types.String `tfsdk:"id"`
	RegistryID         types.String `tfsdk:"registry_id"`
	Username           types.String `tfsdk:"username"`
	Password           types.String `tfsdk:"password"`
	RegistryURL        types.String `tfsdk:"registry_url"`
	DockerLoginCommand types.String `tfsdk:"docker_login_command"`
}

func (e *credentialsEphemeral) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_container_registry_credentials"
}

func (e *credentialsEphemeral) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	e.client, resp.Diagnostics = utils.GetV9ClientFromProviderData(req.ProviderData)
}

func credentialsSchema() schema.Schema {
	return schema.Schema{
		Description: "Reads the admin credentials of a Managed Container Registry. Terraform does not store them in the plan or the state. Needs Terraform 1.10 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "UUID of the container registry.",
				Computed:    true,
			},
			"registry_id": schema.StringAttribute{
				Description: "UUID of the container registry.",
				Required:    true,
			},
			"username": schema.StringAttribute{
				Description: "Username for registry authentication.",
				Computed:    true,
			},
			"password": schema.StringAttribute{
				Description: "Password for registry authentication.",
				Computed:    true,
				Sensitive:   true,
			},
			"registry_url": schema.StringAttribute{
				Description: "URL of the container registry.",
				Computed:    true,
			},
			"docker_login_command": schema.StringAttribute{
				Description: "Pre-formatted docker login command.",
				Computed:    true,
				Sensitive:   true,
			},
		},
	}
}

func (e *credentialsEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = credentialsSchema()
}

func (e *credentialsEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var data credentialsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registry := parseUUID(data.RegistryID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := retryBusy(ctx,
		func() (*v9.GetContainerRegistryCredentialsResp, error) {
			return e.client.GetContainerRegistryCredentialsWithResponse(ctx, registry)
		},
		func(resp *v9.GetContainerRegistryCredentialsResp) []byte { return resp.Body },
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read container registry credentials", utils.ErrorDiagnosticDetail(err))
		return
	}
	if apiResp.StatusCode() == http.StatusNotFound {
		resp.Diagnostics.AddError("Container registry not found", "container registry "+registry.String()+" does not exist")
		return
	}
	if apiResp.JSON200 == nil {
		addStatusError(&resp.Diagnostics, "Unable to read container registry credentials", apiResp.Status(), apiResp.Body)
		return
	}

	creds := apiResp.JSON200
	data.ID = data.RegistryID
	data.Username = types.StringValue(creds.Username)
	data.Password = types.StringValue(creds.Password)
	data.RegistryURL = types.StringValue(creds.RegistryUrl)
	data.DockerLoginCommand = types.StringValue(creds.DockerLoginCommand)
	resp.Diagnostics.Append(resp.Result.Set(ctx, &data)...)
}
