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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &webhookResource{}
	_ resource.ResourceWithConfigure   = &webhookResource{}
	_ resource.ResourceWithImportState = &webhookResource{}
)

func NewContainerRegistryWebhookResource() resource.Resource {
	return &webhookResource{}
}

type webhookResource struct {
	client *v9.ClientWithResponses
}

type webhookModel struct {
	ID              types.String `tfsdk:"id"`
	RegistryID      types.String `tfsdk:"registry_id"`
	Name            types.String `tfsdk:"name"`
	URL             types.String `tfsdk:"url"`
	Headers         types.Map    `tfsdk:"headers"`
	SecretWO        types.String `tfsdk:"secret_wo"`
	SecretWOVersion types.Int64  `tfsdk:"secret_wo_version"`
	CreatedAt       types.String `tfsdk:"created_at"`
	CreatedBy       types.String `tfsdk:"created_by"`
	UpdatedAt       types.String `tfsdk:"updated_at"`
}

func (r *webhookResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_container_registry_webhook"
}

func (r *webhookResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client, resp.Diagnostics = utils.GetV9ClientFromProviderData(req.ProviderData)
}

func webhookSchema() schema.Schema {
	return schema.Schema{
		Description: "Manages a webhook of a Managed Container Registry. The secret is write-only and needs Terraform 1.11 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "ID of the webhook: the registry UUID and the webhook name, joined by a slash.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"registry_id": schema.StringAttribute{
				Description:   "UUID of the container registry.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Description:   "Unique webhook name within the service. It is the webhook's identity and cannot be changed; delete and recreate to rename.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthBetween(1, 64)},
			},
			"url": schema.StringAttribute{
				Description: "http or https endpoint we POST to on each event. https is strongly recommended: the secret travels as a bearer token, so plain http exposes it to anyone on the path.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(0, 2048)},
			},
			"headers": schema.MapAttribute{
				Description: "Extra HTTP headers sent with every delivery, for routing or tenancy tags. Set an empty map to clear them. Do not set `Authorization` here: the webhook secret is already sent in it, and a second value is appended rather than replacing ours, which most receivers ignore and some reject.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
			},
			"secret_wo": schema.StringAttribute{
				Description: "Shared secret the receiver authenticates deliveries with. It is sent as `Authorization: Bearer <secret>` on every delivery. It is not a signing key. Terraform sends it on create and never stores it. Pass it from an ephemeral variable or resource, as password_wo. To change it, set the new value and increase secret_wo_version: that replaces the webhook.",
				Required:    true,
				WriteOnly:   true,
				Sensitive:   true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 512)},
			},
			"secret_wo_version": schema.Int64Attribute{
				Description:   "Change it to replace the webhook with the current secret_wo. Any new number works.",
				Optional:      true,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"created_at": schema.StringAttribute{
				Description:   "Timestamp when the webhook was created.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				Description:   "User who created the webhook.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				Description: "Timestamp when the webhook was last updated.",
				Computed:    true,
			},
		},
	}
}

func (r *webhookResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = webhookSchema()
}

func (r *webhookResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data webhookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("secret_wo"), &data.SecretWO)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registry := parseUUID(data.RegistryID.ValueString(), &resp.Diagnostics)
	body := v9.CreateContainerRegistryWebhookJSONRequestBody{
		Name:    data.Name.ValueString(),
		Url:     data.URL.ValueString(),
		Secret:  stringPointer[string](data.SecretWO),
		Headers: expandStringMap(ctx, data.Headers, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := retryBusy(ctx,
		func() (*v9.CreateContainerRegistryWebhookResp, error) {
			return r.client.CreateContainerRegistryWebhookWithResponse(ctx, registry, body)
		},
		func(resp *v9.CreateContainerRegistryWebhookResp) []byte { return resp.Body },
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create container registry webhook", utils.ErrorDiagnosticDetail(err))
		return
	}
	if apiResp.JSON201 == nil {
		addStatusError(&resp.Diagnostics, "Unable to create container registry webhook", apiResp.Status(), apiResp.Body)
		return
	}
	name := apiResp.JSON201.Name
	data.ID = types.StringValue(utils.MarshalID(registry.String(), name))
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), data.ID)...)

	resp.Diagnostics.Append(waitForRegistryRunning(ctx, r.client, registry, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.readAndSet(ctx, registry, name, &data, &resp.State, &resp.Diagnostics)
}

func (r *webhookResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data webhookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if data.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	registry, name := splitID(data.ID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	found, diags := r.read(ctx, registry, name, &data)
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

func (r *webhookResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data, state webhookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registry, name := splitID(state.ID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	var body v9.ModifyContainerRegistryWebhookJSONRequestBody
	if isKnown(data.Headers) && !data.Headers.Equal(state.Headers) {
		body.Headers = expandStringMap(ctx, data.Headers, &resp.Diagnostics)
	}
	if isKnown(data.URL) && !data.URL.Equal(state.URL) {
		body.Url = stringPointer[string](data.URL)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if body.Headers != nil || body.Url != nil {
		apiResp, err := retryBusy(ctx,
			func() (*v9.ModifyContainerRegistryWebhookResp, error) {
				return r.client.ModifyContainerRegistryWebhookWithResponse(ctx, registry, name, body)
			},
			func(resp *v9.ModifyContainerRegistryWebhookResp) []byte { return resp.Body },
		)
		if err != nil {
			resp.Diagnostics.AddError("Unable to modify container registry webhook", utils.ErrorDiagnosticDetail(err))
			return
		}
		if !isSuccess(apiResp.StatusCode()) {
			addStatusError(&resp.Diagnostics, "Unable to modify container registry webhook", apiResp.Status(), apiResp.Body)
			return
		}
		resp.Diagnostics.Append(waitForRegistryRunning(ctx, r.client, registry, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	r.readAndSet(ctx, registry, name, &data, &resp.State, &resp.Diagnostics)
}

func (r *webhookResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data webhookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registry, name := splitID(data.ID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := retryBusy(ctx,
		func() (*v9.DeleteContainerRegistryWebhookResp, error) {
			return r.client.DeleteContainerRegistryWebhookWithResponse(ctx, registry, name)
		},
		func(resp *v9.DeleteContainerRegistryWebhookResp) []byte { return resp.Body },
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete container registry webhook", utils.ErrorDiagnosticDetail(err))
		return
	}
	if status := apiResp.StatusCode(); status != http.StatusNotFound && !isSuccess(status) {
		addStatusError(&resp.Diagnostics, "Unable to delete container registry webhook", apiResp.Status(), apiResp.Body)
	}
}

func (r *webhookResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// readAndSet reads the webhook after a change and saves it in the state without the secret.
func (r *webhookResource) readAndSet(ctx context.Context, registry uuid.UUID, name string, data *webhookModel, state stateSetter, diags *diag.Diagnostics) {
	found, d := r.read(ctx, registry, name, data)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	if !found {
		diags.AddError("Container registry webhook not found", "webhook "+name+" is gone after the change")
		return
	}
	data.SecretWO = types.StringNull()
	diags.Append(state.Set(ctx, data)...)
}

// read reads the webhook into data. The API has no read of one webhook, so read lists them.
// It reports false when the registry or the webhook does not exist.
func (r *webhookResource) read(ctx context.Context, registry uuid.UUID, name string, data *webhookModel) (found bool, diags diag.Diagnostics) {
	apiResp, err := retryBusy(ctx,
		func() (*v9.ListContainerRegistryWebhooksResp, error) {
			return r.client.ListContainerRegistryWebhooksWithResponse(ctx, registry)
		},
		func(resp *v9.ListContainerRegistryWebhooksResp) []byte { return resp.Body },
	)
	if err != nil {
		diags.AddError("Unable to read container registry webhooks", utils.ErrorDiagnosticDetail(err))
		return false, diags
	}
	if apiResp.StatusCode() == http.StatusNotFound {
		return false, diags
	}
	if apiResp.JSON200 == nil {
		addStatusError(&diags, "Unable to read container registry webhooks", apiResp.Status(), apiResp.Body)
		return false, diags
	}

	for _, hook := range apiResp.JSON200.Webhooks {
		if hook.Name != name {
			continue
		}
		data.ID = types.StringValue(utils.MarshalID(registry.String(), hook.Name))
		data.RegistryID = uuidValue(data.RegistryID, registry)
		data.Name = types.StringValue(hook.Name)
		data.URL = types.StringValue(hook.Url)
		data.Headers = flattenStringMap(hook.Headers)
		data.CreatedAt = timeValue(hook.CreatedAt)
		data.CreatedBy = types.StringPointerValue(hook.CreatedBy)
		data.UpdatedAt = timeValue(hook.UpdatedAt)
		return true, diags
	}
	return false, diags
}
