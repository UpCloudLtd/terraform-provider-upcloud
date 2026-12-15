package containerregistry

import (
	"context"
	"net/http"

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
	_ resource.Resource                = &ipAllowlistEntryResource{}
	_ resource.ResourceWithConfigure   = &ipAllowlistEntryResource{}
	_ resource.ResourceWithImportState = &ipAllowlistEntryResource{}
)

func NewContainerRegistryIPAllowlistEntryResource() resource.Resource {
	return &ipAllowlistEntryResource{}
}

type ipAllowlistEntryResource struct {
	client *v9.ClientWithResponses
}

type ipAllowlistEntryModel struct {
	ID          types.String `tfsdk:"id"`
	RegistryID  types.String `tfsdk:"registry_id"`
	UUID        types.String `tfsdk:"uuid"`
	CIDR        types.String `tfsdk:"cidr"`
	Description types.String `tfsdk:"description"`
	CreatedAt   types.String `tfsdk:"created_at"`
	CreatedBy   types.String `tfsdk:"created_by"`
}

func (r *ipAllowlistEntryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_container_registry_ip_allowlist_entry"
}

func (r *ipAllowlistEntryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client, resp.Diagnostics = utils.GetV9ClientFromProviderData(req.ProviderData)
}

func (r *ipAllowlistEntryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Allows an IP address range to reach a Managed Container Registry.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "ID of the entry: the registry UUID and the entry UUID, joined by a slash.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"registry_id": schema.StringAttribute{
				Description:   "UUID of the container registry.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"cidr": schema.StringAttribute{
				Description:   "CIDR block to allow.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.RegexMatches(ipv4CIDR, "must be an IPv4 CIDR block")},
			},
			"description": schema.StringAttribute{
				Description:   "Human-readable description of the allowlist entry.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthBetween(0, 255)},
			},
			"uuid": schema.StringAttribute{
				Description:   "UUID of the allowlist entry.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				Description:   "Timestamp when the entry was created.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				Description:   "Identifier of the user who created the entry.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *ipAllowlistEntryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ipAllowlistEntryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registry := parseUUID(data.RegistryID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := retryBusy(ctx,
		func() (*v9.CreateContainerRegistryIPAllowlistEntryResp, error) {
			return r.client.CreateContainerRegistryIPAllowlistEntryWithResponse(ctx, registry, v9.CreateContainerRegistryIPAllowlistEntryJSONRequestBody{
				Cidr:        data.CIDR.ValueString(),
				Description: stringPointer[string](data.Description),
			})
		},
		func(resp *v9.CreateContainerRegistryIPAllowlistEntryResp) []byte { return resp.Body },
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create container registry IP allowlist entry", utils.ErrorDiagnosticDetail(err))
		return
	}
	if apiResp.JSON201 == nil {
		addStatusError(&resp.Diagnostics, "Unable to create container registry IP allowlist entry", apiResp.Status(), apiResp.Body)
		return
	}
	entry := apiResp.JSON201.Uuid
	data.ID = types.StringValue(utils.MarshalID(registry.String(), entry.String()))
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), data.ID)...)

	resp.Diagnostics.Append(waitForRegistryRunning(ctx, r.client, registry, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, diags := r.read(ctx, registry, entry, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.Diagnostics.AddError("Container registry IP allowlist entry not found", "entry "+entry.String()+" is gone after the change")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ipAllowlistEntryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ipAllowlistEntryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if data.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	registry, key := splitID(data.ID.ValueString(), &resp.Diagnostics)
	entry := parseUUID(key, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	found, diags := r.read(ctx, registry, entry, &data)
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

// Update only saves the plan: every argument replaces the entry.
func (r *ipAllowlistEntryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data ipAllowlistEntryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ipAllowlistEntryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ipAllowlistEntryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registry, key := splitID(data.ID.ValueString(), &resp.Diagnostics)
	entry := parseUUID(key, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := retryBusy(ctx,
		func() (*v9.DeleteContainerRegistryIPAllowlistEntryResp, error) {
			return r.client.DeleteContainerRegistryIPAllowlistEntryWithResponse(ctx, registry, entry)
		},
		func(resp *v9.DeleteContainerRegistryIPAllowlistEntryResp) []byte { return resp.Body },
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete container registry IP allowlist entry", utils.ErrorDiagnosticDetail(err))
		return
	}
	if status := apiResp.StatusCode(); status != http.StatusNotFound && !isSuccess(status) {
		addStatusError(&resp.Diagnostics, "Unable to delete container registry IP allowlist entry", apiResp.Status(), apiResp.Body)
	}
}

func (r *ipAllowlistEntryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// read reads the entry into data. The API has no read of one entry, so read lists them.
// It reports false when the registry or the entry does not exist.
func (r *ipAllowlistEntryResource) read(ctx context.Context, registry, entry uuid.UUID, data *ipAllowlistEntryModel) (found bool, diags diag.Diagnostics) {
	apiResp, err := retryBusy(ctx,
		func() (*v9.ListContainerRegistryIPAllowlistResp, error) {
			return r.client.ListContainerRegistryIPAllowlistWithResponse(ctx, registry)
		},
		func(resp *v9.ListContainerRegistryIPAllowlistResp) []byte { return resp.Body },
	)
	if err != nil {
		diags.AddError("Unable to read container registry IP allowlist", utils.ErrorDiagnosticDetail(err))
		return false, diags
	}
	if apiResp.StatusCode() == http.StatusNotFound {
		return false, diags
	}
	if apiResp.JSON200 == nil {
		addStatusError(&diags, "Unable to read container registry IP allowlist", apiResp.Status(), apiResp.Body)
		return false, diags
	}

	for _, e := range apiResp.JSON200.Entries {
		if e.Uuid != entry {
			continue
		}
		data.ID = types.StringValue(utils.MarshalID(registry.String(), e.Uuid.String()))
		data.RegistryID = uuidValue(data.RegistryID, registry)
		data.UUID = types.StringValue(e.Uuid.String())
		data.CIDR = types.StringValue(e.Cidr)
		data.Description = nullableStringValue(e.Description)
		data.CreatedAt = timeValue(e.CreatedAt)
		data.CreatedBy = nullableStringValue(e.CreatedBy)
		return true, diags
	}
	return false, diags
}
