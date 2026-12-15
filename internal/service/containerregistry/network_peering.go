package containerregistry

import (
	"context"
	"fmt"
	"net/http"
	"regexp"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &networkPeeringResource{}
	_ resource.ResourceWithConfigure   = &networkPeeringResource{}
	_ resource.ResourceWithImportState = &networkPeeringResource{}
)

// ipv4CIDR matches an IPv4 CIDR block, as the API checks it.
var ipv4CIDR = regexp.MustCompile(`^([0-9]{1,3}\.){3}[0-9]{1,3}/[0-9]{1,2}$`)

func NewContainerRegistryNetworkPeeringResource() resource.Resource {
	return &networkPeeringResource{}
}

type networkPeeringResource struct {
	client *v9.ClientWithResponses
}

type networkPeeringModel struct {
	ID                 types.String `tfsdk:"id"`
	RegistryID         types.String `tfsdk:"registry_id"`
	UUID               types.String `tfsdk:"uuid"`
	NetworkUUID        types.String `tfsdk:"network_uuid"`
	NetworkCIDR        types.String `tfsdk:"network_cidr"`
	Zone               types.String `tfsdk:"zone"`
	GatewayNetworkUUID types.String `tfsdk:"gateway_network_uuid"`
	GatewayNetworkCIDR types.String `tfsdk:"gateway_network_cidr"`
	PrivateHostname    types.String `tfsdk:"private_hostname"`
	Status             types.String `tfsdk:"status"`
	StatusMessage      types.String `tfsdk:"status_message"`
	CreatedAt          types.String `tfsdk:"created_at"`
	UpdatedAt          types.String `tfsdk:"updated_at"`
}

func (r *networkPeeringResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_container_registry_network_peering"
}

func (r *networkPeeringResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client, resp.Diagnostics = utils.GetV9ClientFromProviderData(req.ProviderData)
}

func (r *networkPeeringResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Peers a Managed Container Registry with an SDN private network. The registry must have `dual` or `private` access mode before creating a peering.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "ID of the network peering: the registry UUID and the peering UUID, joined by a slash.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"registry_id": schema.StringAttribute{
				Description:   "UUID of the container registry.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"network_uuid": schema.StringAttribute{
				Description:   "UUID of the SDN private network to peer with.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"network_cidr": schema.StringAttribute{
				Description:   "CIDR block of the customer network.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.RegexMatches(ipv4CIDR, "must be an IPv4 CIDR block")},
			},
			"zone": schema.StringAttribute{
				Description:   "Zone of the network.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"uuid": schema.StringAttribute{
				Description:   "UUID of the network peering.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"gateway_network_uuid": schema.StringAttribute{
				Description:   "UUID of the gateway network.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"gateway_network_cidr": schema.StringAttribute{
				Description:   "CIDR block of the gateway network.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"private_hostname": schema.StringAttribute{
				Description:   "Private hostname for accessing the registry via peering.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Description:   "State of the network peering.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status_message": schema.StringAttribute{
				Description:   "Detailed message about the peering status.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				Description:   "Timestamp when the peering was created.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				Description:   "Timestamp when the peering was last updated.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *networkPeeringResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data networkPeeringModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registry := parseUUID(data.RegistryID.ValueString(), &resp.Diagnostics)
	network := parseUUID(data.NetworkUUID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	registryResp, err := getRegistry(ctx, r.client, registry)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read container registry before creating network peering", utils.ErrorDiagnosticDetail(err))
		return
	}
	if registryResp.StatusCode() == http.StatusNotFound {
		resp.Diagnostics.AddError("Container registry not found", "container registry "+registry.String()+" does not exist")
		return
	}
	if registryResp.JSON200 == nil {
		addStatusError(&resp.Diagnostics, "Unable to read container registry before creating network peering", registryResp.Status(), registryResp.Body)
		return
	}
	mode := registryResp.JSON200.AccessMode
	if mode == nil || (*mode != v9.ContainerRegistryAccessModeDual && *mode != v9.ContainerRegistryAccessModePrivate) {
		actual := "unset"
		if mode != nil {
			actual = string(*mode)
		}
		resp.Diagnostics.AddError(
			"Cannot create container registry network peering",
			fmt.Sprintf("container registry %s has access_mode %q; set it to \"dual\" or \"private\" before creating a network peering", registry, actual),
		)
		return
	}

	apiResp, err := retryBusy(ctx,
		func() (*v9.CreateContainerRegistryNetworkPeeringResp, error) {
			return r.client.CreateContainerRegistryNetworkPeeringWithResponse(ctx, registry, v9.CreateContainerRegistryNetworkPeeringJSONRequestBody{
				NetworkUuid: network,
				NetworkCidr: data.NetworkCIDR.ValueString(),
				Zone:        data.Zone.ValueString(),
			})
		},
		func(resp *v9.CreateContainerRegistryNetworkPeeringResp) []byte { return resp.Body },
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create container registry network peering", utils.ErrorDiagnosticDetail(err))
		return
	}
	if apiResp.JSON202 == nil {
		addStatusError(&resp.Diagnostics, "Unable to create container registry network peering", apiResp.Status(), apiResp.Body)
		return
	}
	peering := apiResp.JSON202.Uuid
	data.ID = types.StringValue(utils.MarshalID(registry.String(), peering.String()))
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), data.ID)...)

	resp.Diagnostics.Append(waitForPeeringActive(ctx, r.client, registry, peering)...)
	if resp.Diagnostics.HasError() {
		return
	}

	found, diags := r.read(ctx, registry, peering, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.Diagnostics.AddError("Container registry network peering not found", "network peering "+peering.String()+" is gone after the change")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *networkPeeringResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data networkPeeringModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if data.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	registry, key := splitID(data.ID.ValueString(), &resp.Diagnostics)
	peering := parseUUID(key, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	found, diags := r.read(ctx, registry, peering, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update only saves the plan: every argument replaces the peering.
func (r *networkPeeringResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data networkPeeringModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *networkPeeringResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data networkPeeringModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registry, key := splitID(data.ID.ValueString(), &resp.Diagnostics)
	peering := parseUUID(key, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := retryBusy(ctx,
		func() (*v9.DeleteContainerRegistryNetworkPeeringResp, error) {
			return r.client.DeleteContainerRegistryNetworkPeeringWithResponse(ctx, registry, peering)
		},
		func(resp *v9.DeleteContainerRegistryNetworkPeeringResp) []byte { return resp.Body },
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete container registry network peering", utils.ErrorDiagnosticDetail(err))
		return
	}
	if apiResp.StatusCode() == http.StatusNotFound {
		return
	}
	if !isSuccess(apiResp.StatusCode()) {
		addStatusError(&resp.Diagnostics, "Unable to delete container registry network peering", apiResp.Status(), apiResp.Body)
		return
	}
	resp.Diagnostics.Append(waitForPeeringDeleted(ctx, r.client, registry, peering)...)
}

func (r *networkPeeringResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// read reads the network peering into data. It reports false when the peering does not exist.
func (r *networkPeeringResource) read(ctx context.Context, registry, peering uuid.UUID, data *networkPeeringModel) (found bool, diags diag.Diagnostics) {
	apiResp, err := retryBusy(ctx,
		func() (*v9.GetContainerRegistryNetworkPeeringResp, error) {
			return r.client.GetContainerRegistryNetworkPeeringWithResponse(ctx, registry, peering)
		},
		func(resp *v9.GetContainerRegistryNetworkPeeringResp) []byte { return resp.Body },
	)
	if err != nil {
		diags.AddError("Unable to read container registry network peering", utils.ErrorDiagnosticDetail(err))
		return false, diags
	}
	if apiResp.StatusCode() == http.StatusNotFound {
		return false, diags
	}
	if apiResp.JSON200 == nil {
		addStatusError(&diags, "Unable to read container registry network peering", apiResp.Status(), apiResp.Body)
		return false, diags
	}

	p := apiResp.JSON200
	data.ID = types.StringValue(utils.MarshalID(registry.String(), p.Uuid.String()))
	data.RegistryID = uuidValue(data.RegistryID, registry)
	data.UUID = types.StringValue(p.Uuid.String())
	data.NetworkUUID = uuidValue(data.NetworkUUID, p.CustomerNetworkUuid)
	data.NetworkCIDR = types.StringValue(p.CustomerNetworkCidr)
	data.Zone = types.StringValue(p.CustomerNetworkZone)
	data.GatewayNetworkUUID = types.StringNull()
	if p.GatewayNetworkUuid != nil {
		data.GatewayNetworkUUID = types.StringValue(p.GatewayNetworkUuid.String())
	}
	data.GatewayNetworkCIDR = nullableStringValue(p.GatewayNetworkCidr)
	data.PrivateHostname = nullableStringValue(p.PrivateHostname)
	data.Status = types.StringValue(string(p.Status))
	data.StatusMessage = nullableStringValue(p.StatusMessage)
	data.CreatedAt = timeValue(p.CreatedAt)
	data.UpdatedAt = timeValue(p.UpdatedAt)
	return true, diags
}
