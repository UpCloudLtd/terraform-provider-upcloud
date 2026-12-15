package containerregistry

import (
	"context"
	"net/http"
	"regexp"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"
	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &registryResource{}
	_ resource.ResourceWithConfigure   = &registryResource{}
	_ resource.ResourceWithImportState = &registryResource{}
)

func NewContainerRegistryResource() resource.Resource {
	return &registryResource{}
}

type registryResource struct {
	client *v9.ClientWithResponses
}

// registryProperties is the properties object of a registry request.
type registryProperties = struct {
	AnonymousPullsAllowed *bool `json:"anonymous_pulls_allowed,omitempty"`
}

type registryModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Region                types.String `tfsdk:"region"`
	Tier                  types.String `tfsdk:"tier"`
	Labels                types.Map    `tfsdk:"labels"`
	AnonymousPullsAllowed types.Bool   `tfsdk:"anonymous_pulls_allowed"`
	AccessMode            types.String `tfsdk:"access_mode"`
	ConfiguredStatus      types.String `tfsdk:"configured_status"`
	OperationalState      types.String `tfsdk:"operational_state"`
	RegistryURL           types.String `tfsdk:"registry_url"`
	RepoLimit             types.Int64  `tfsdk:"repo_limit"`
	StorageUsedBytes      types.Int64  `tfsdk:"storage_used_bytes"`
	TotalRepos            types.Int64  `tfsdk:"total_repos"`
	CreatedAt             types.String `tfsdk:"created_at"`
	UpdatedAt             types.String `tfsdk:"updated_at"`
	DeletedAt             types.String `tfsdk:"deleted_at"`
}

func (r *registryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_container_registry"
}

func (r *registryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client, resp.Diagnostics = utils.GetV9ClientFromProviderData(req.ProviderData)
}

func registrySchema() schema.Schema {
	labels := utils.LabelsAttributeWithValidators("container registry",
		[]validator.String{stringvalidator.LengthBetween(1, 63)},
		[]validator.String{stringvalidator.LengthBetween(0, 255)},
	).(*schema.MapAttribute)
	labels.Validators = append(labels.Validators, mapvalidator.SizeAtMost(50))

	return schema.Schema{
		Description: "Manages a Managed Container Registry. Its users, webhooks, IP allowlist and network peerings are separate resources.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "UUID of the container registry.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description:   "DNS-1123 compliant name. Capped at 46 so the derived private hostname label {name}-{uuid8}-private stays within the 63-char DNS label limit.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.LengthBetween(3, 46),
					stringvalidator.RegexMatches(regexp.MustCompile("^[a-z0-9]([a-z0-9-]*[a-z0-9])?$"), "must be lowercase alphanumerics and dashes, and start and end alphanumeric"),
				},
			},
			"region": schema.StringAttribute{
				Description:   "Region identifier for the service.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"tier": schema.StringAttribute{
				Description: "Service tier. Which of these are currently available is decided by the plan catalogue; an unavailable tier is rejected at validation.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.OneOf(string(v9.ContainerRegistryTierStarterBeta), string(v9.ContainerRegistryTierProBeta))},
			},
			"labels": labels,
			"anonymous_pulls_allowed": schema.BoolAttribute{
				Description:   "Allow unauthenticated docker pulls. Pushes always require htpasswd auth. Defaults to false.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"access_mode": schema.StringAttribute{
				Description:   "Network access mode for the service.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:    []validator.String{stringvalidator.OneOf("public", "private", "dual")},
			},
			"configured_status": schema.StringAttribute{
				Description:   "Desired status of the registry. Set started to start a registry that the platform stopped, for example when the account ran out of credit. A registry cannot be stopped.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:    []validator.String{stringvalidator.OneOf("started")},
			},
			"operational_state": schema.StringAttribute{
				Description: "Customer-facing operational state of the service.",
				Computed:    true,
			},
			"registry_url": schema.StringAttribute{
				Description:   "URL of the container registry endpoint.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"repo_limit": schema.Int64Attribute{
				Description: "Maximum number of repositories allowed by the plan. 0 means unlimited.",
				Computed:    true,
			},
			"storage_used_bytes": schema.Int64Attribute{
				Description: "Storage currently used, in bytes.",
				Computed:    true,
			},
			"total_repos": schema.Int64Attribute{
				Description: "Number of repositories in the registry.",
				Computed:    true,
			},
			"created_at": schema.StringAttribute{
				Description:   "Timestamp when the service was created.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				Description: "Timestamp when the service was last updated.",
				Computed:    true,
			},
			"deleted_at": schema.StringAttribute{
				Description:   "Timestamp when the service was deleted, null if active.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *registryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = registrySchema()
}

func (r *registryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data registryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := v9.CreateContainerRegistryJSONRequestBody{
		Name:   data.Name.ValueString(),
		Region: data.Region.ValueString(),
		Tier:   v9.ContainerRegistryTier(data.Tier.ValueString()),
	}
	if isKnown(data.Labels) {
		body.Labels = expandLabels(ctx, data.Labels, &resp.Diagnostics)
	}
	if isKnown(data.AnonymousPullsAllowed) {
		body.Properties = &registryProperties{AnonymousPullsAllowed: data.AnonymousPullsAllowed.ValueBoolPointer()}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := retryBusy(ctx,
		func() (*v9.CreateContainerRegistryResp, error) {
			return r.client.CreateContainerRegistryWithResponse(ctx, body)
		},
		func(resp *v9.CreateContainerRegistryResp) []byte { return resp.Body },
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create container registry", utils.ErrorDiagnosticDetail(err))
		return
	}
	if apiResp.JSON202 == nil {
		addStatusError(&resp.Diagnostics, "Unable to create container registry", apiResp.Status(), apiResp.Body)
		return
	}
	id := apiResp.JSON202.Uuid
	// Save the id first, so a failed wait keeps the registry in the state: Terraform taints it.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id.String())...)

	resp.Diagnostics.Append(waitForRegistryRunning(ctx, r.client, id, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if isKnown(data.AccessMode) {
		resp.Diagnostics.Append(r.setAccessMode(ctx, id, data.AccessMode.ValueString())...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	resp.Diagnostics.Append(r.mustRead(ctx, id, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *registryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data registryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if data.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	id := parseUUID(data.ID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	found, diags := r.read(ctx, id, &data)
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

func (r *registryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data, state registryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := parseUUID(state.ID.ValueString(), &resp.Diagnostics)
	body, changed := buildModifyRequest(ctx, &data, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if changed {
		apiResp, err := retryBusy(ctx,
			func() (*v9.ModifyContainerRegistryResp, error) {
				return r.client.ModifyContainerRegistryWithResponse(ctx, id, body)
			},
			func(resp *v9.ModifyContainerRegistryResp) []byte { return resp.Body },
		)
		if err != nil {
			resp.Diagnostics.AddError("Unable to modify container registry", utils.ErrorDiagnosticDetail(err))
			return
		}
		if !isSuccess(apiResp.StatusCode()) {
			addStatusError(&resp.Diagnostics, "Unable to modify container registry", apiResp.Status(), apiResp.Body)
			return
		}
		// The registry can read stopped at first after configured_status = "started".
		resp.Diagnostics.Append(waitForRegistryRunning(ctx, r.client, id, true)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	if isKnown(data.AccessMode) && !data.AccessMode.Equal(state.AccessMode) {
		resp.Diagnostics.Append(r.setAccessMode(ctx, id, data.AccessMode.ValueString())...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	resp.Diagnostics.Append(r.mustRead(ctx, id, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *registryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data registryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := parseUUID(data.ID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := retryBusy(ctx,
		func() (*v9.DeleteContainerRegistryResp, error) {
			return r.client.DeleteContainerRegistryWithResponse(ctx, id)
		},
		func(resp *v9.DeleteContainerRegistryResp) []byte { return resp.Body },
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete container registry", utils.ErrorDiagnosticDetail(err))
		return
	}
	if apiResp.StatusCode() == http.StatusNotFound {
		return
	}
	if !isSuccess(apiResp.StatusCode()) {
		addStatusError(&resp.Diagnostics, "Unable to delete container registry", apiResp.Status(), apiResp.Body)
		return
	}
	resp.Diagnostics.Append(waitForRegistryDeleted(ctx, r.client, id)...)
}

func (r *registryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// buildModifyRequest returns the modify request of the attributes that differ between plan and
// state, and whether it holds any change.
func buildModifyRequest(ctx context.Context, plan, state *registryModel, diags *diag.Diagnostics) (body v9.ModifyContainerRegistryJSONRequestBody, changed bool) {
	if isKnown(plan.Labels) && !plan.Labels.Equal(state.Labels) {
		body.Labels = expandLabels(ctx, plan.Labels, diags)
		changed = true
	}
	if isKnown(plan.AnonymousPullsAllowed) && !plan.AnonymousPullsAllowed.Equal(state.AnonymousPullsAllowed) {
		body.Properties = &registryProperties{AnonymousPullsAllowed: plan.AnonymousPullsAllowed.ValueBoolPointer()}
		changed = true
	}
	if isKnown(plan.Tier) && !plan.Tier.Equal(state.Tier) {
		body.Tier = stringPointer[v9.ContainerRegistryTier](plan.Tier)
		changed = true
	}
	if isKnown(plan.ConfiguredStatus) && !plan.ConfiguredStatus.Equal(state.ConfiguredStatus) {
		body.ConfiguredStatus = stringPointer[v9.ContainerRegistryServiceModifyConfiguredStatus](plan.ConfiguredStatus)
		changed = true
	}
	return body, changed
}

func (r *registryResource) setAccessMode(ctx context.Context, id uuid.UUID, mode string) (diags diag.Diagnostics) {
	apiResp, err := retryBusy(ctx,
		func() (*v9.ModifyContainerRegistryAccessModeResp, error) {
			return r.client.ModifyContainerRegistryAccessModeWithResponse(ctx, id, v9.ModifyContainerRegistryAccessModeJSONRequestBody{
				AccessMode: v9.ContainerRegistryAccessModeModifyAccessMode(mode),
			})
		},
		func(resp *v9.ModifyContainerRegistryAccessModeResp) []byte { return resp.Body },
	)
	if err != nil {
		diags.AddError("Unable to modify container registry access mode", utils.ErrorDiagnosticDetail(err))
		return diags
	}
	if !isSuccess(apiResp.StatusCode()) {
		addStatusError(&diags, "Unable to modify container registry access mode", apiResp.Status(), apiResp.Body)
		return diags
	}
	return waitForRegistryRunning(ctx, r.client, id, true)
}

// mustRead reads the registry after a change. A missing registry is an error.
func (r *registryResource) mustRead(ctx context.Context, id uuid.UUID, data *registryModel) diag.Diagnostics {
	found, diags := r.read(ctx, id, data)
	if !found && !diags.HasError() {
		diags.AddError("Container registry not found", "container registry "+id.String()+" is gone after the change")
	}
	return diags
}

// read reads the registry into data. It reports false when the registry does not exist.
func (r *registryResource) read(ctx context.Context, id uuid.UUID, data *registryModel) (found bool, diags diag.Diagnostics) {
	apiResp, err := getRegistry(ctx, r.client, id)
	if err != nil {
		diags.AddError("Unable to read container registry", utils.ErrorDiagnosticDetail(err))
		return false, diags
	}
	if apiResp.StatusCode() == http.StatusNotFound {
		return false, diags
	}
	if apiResp.JSON200 == nil {
		addStatusError(&diags, "Unable to read container registry", apiResp.Status(), apiResp.Body)
		return false, diags
	}

	reg := apiResp.JSON200
	data.ID = types.StringValue(reg.Uuid.String())
	data.Name = types.StringValue(reg.Name)
	data.Region = types.StringValue(reg.RegionName)
	data.Tier = types.StringValue(string(reg.Tier))
	data.Labels = flattenLabels(reg.Labels)
	data.AnonymousPullsAllowed = types.BoolValue(false)
	if reg.Properties != nil && reg.Properties.AnonymousPullsAllowed != nil {
		data.AnonymousPullsAllowed = types.BoolValue(*reg.Properties.AnonymousPullsAllowed)
	}
	data.AccessMode = types.StringNull()
	if reg.AccessMode != nil {
		data.AccessMode = types.StringValue(string(*reg.AccessMode))
	}
	data.ConfiguredStatus = types.StringValue(string(reg.ConfiguredStatus))
	data.OperationalState = types.StringValue(string(reg.OperationalState))
	data.RegistryURL = types.StringValue(reg.RegistryUrl)
	data.RepoLimit = intPointerValue(reg.RepoLimit)
	data.StorageUsedBytes = intPointerValue(reg.StorageUsedBytes)
	data.TotalRepos = intPointerValue(reg.TotalRepos)
	data.CreatedAt = timeValue(reg.CreatedAt)
	data.UpdatedAt = timeValue(reg.UpdatedAt)
	data.DeletedAt = nullableTimeValue(reg.DeletedAt)
	return true, diags
}

func getRegistry(ctx context.Context, client *v9.ClientWithResponses, id uuid.UUID) (*v9.GetContainerRegistryResp, error) {
	return retryBusy(ctx,
		func() (*v9.GetContainerRegistryResp, error) {
			return client.GetContainerRegistryWithResponse(ctx, id)
		},
		func(resp *v9.GetContainerRegistryResp) []byte { return resp.Body },
	)
}
