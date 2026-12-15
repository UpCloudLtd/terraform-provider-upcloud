package containerregistry

import (
	"context"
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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

var (
	_ resource.Resource                = &userResource{}
	_ resource.ResourceWithConfigure   = &userResource{}
	_ resource.ResourceWithImportState = &userResource{}
)

func NewContainerRegistryUserResource() resource.Resource {
	return &userResource{}
}

type userResource struct {
	client *v9.ClientWithResponses
}

type userModel struct {
	ID                types.String `tfsdk:"id"`
	RegistryID        types.String `tfsdk:"registry_id"`
	Username          types.String `tfsdk:"username"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	Permissions       types.Set    `tfsdk:"permissions"`
	Description       types.String `tfsdk:"description"`
	DisplayName       types.String `tfsdk:"display_name"`
	Email             types.String `tfsdk:"email"`
	Managed           types.Bool   `tfsdk:"managed"`
	CreatedAt         types.String `tfsdk:"created_at"`
	UpdatedAt         types.String `tfsdk:"updated_at"`
	LastLoginAt       types.String `tfsdk:"last_login_at"`
}

func (r *userResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_container_registry_user"
}

func (r *userResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client, resp.Diagnostics = utils.GetV9ClientFromProviderData(req.ProviderData)
}

func userSchema() schema.Schema {
	return schema.Schema{
		Description: "Manages a user of a Managed Container Registry. The password is write-only and needs Terraform 1.11 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "ID of the user: the registry UUID and the username, joined by a slash.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"registry_id": schema.StringAttribute{
				Description:   "UUID of the container registry.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"username": schema.StringAttribute{
				Description:   "Username for authentication. Lowercase alphanumerics with dots, dashes and underscores; must start and end alphanumeric. Names beginning with `internal-`, and `upadmin`, are reserved for platform use.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.LengthBetween(2, 255),
					stringvalidator.RegexMatches(regexp.MustCompile("^[a-z0-9][a-z0-9._-]*[a-z0-9]$"), "must be lowercase alphanumerics, dots, dashes and underscores, and start and end alphanumeric"),
				},
			},
			"password_wo": schema.StringAttribute{
				Description: "Password for authentication, 8 to 72 bytes: the registry stores a bcrypt hash. Terraform sends it and never stores it. Pass it from an ephemeral variable or resource: Terraform stores a variable that is only sensitive in the plan. To change it, set the new value and increase password_wo_version.",
				Required:    true,
				WriteOnly:   true,
				Sensitive:   true,
				Validators:  []validator.String{stringvalidator.LengthBetween(8, 72)},
			},
			"password_wo_version": schema.Int64Attribute{
				Description: "Change it to send password_wo to the registry again, also after an import. Any new number works.",
				Optional:    true,
			},
			"permissions": schema.SetAttribute{
				Description: "Registry actions the user may take, on every repository of the service. read: pull images and list repositories and tags. create: upload layers, push to a new tag, and so create new repositories. update: move an existing tag to other content, which includes pushing the same tag again. delete: delete tags, manifests and repositories. read is the minimum: create, update and delete each require it, because registry clients read before they write. update also requires create, because docker and helm upload layers on every push. A set that breaks either rule is rejected with 400 naming the set to send. Valid sets: [read], [read, create], [read, delete], [read, create, update], [read, create, delete], [read, create, update, delete]. Responses list permissions in the order read, create, update, delete.",
				Required:    true,
				ElementType: types.StringType,
			},
			"description": schema.StringAttribute{
				Description:   "Description of the user or their purpose. Set an empty string to clear it.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:    []validator.String{stringvalidator.LengthBetween(0, 1024)},
			},
			"display_name": schema.StringAttribute{
				Description:   "Human-readable display name. Set an empty string to clear it.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:    []validator.String{stringvalidator.LengthBetween(0, 255)},
			},
			"email": schema.StringAttribute{
				Description:   "Email address. Set an empty string to clear it.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"managed": schema.BoolAttribute{
				Description:   "True for the service owner the platform creates (upadmin). It holds every permission and cannot be changed or deleted.",
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				Description:   "Timestamp when the user was created.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			// The API moves updated_at on a password change and last_login_at on a login,
			// so these keep no state value in the plan.
			"updated_at": schema.StringAttribute{
				Description: "Timestamp when the user was last updated.",
				Computed:    true,
			},
			"last_login_at": schema.StringAttribute{
				Description: "Timestamp of the last login, null if never logged in.",
				Computed:    true,
			},
		},
	}
}

func (r *userResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = userSchema()
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data userModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &data.PasswordWO)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registry := parseUUID(data.RegistryID.ValueString(), &resp.Diagnostics)
	body := v9.CreateContainerRegistryUserJSONRequestBody{
		Username:    data.Username.ValueString(),
		Password:    data.PasswordWO.ValueString(),
		Description: stringPointer[string](data.Description),
		DisplayName: stringPointer[string](data.DisplayName),
		Email:       stringPointer[openapi_types.Email](data.Email),
	}
	resp.Diagnostics.Append(data.Permissions.ElementsAs(ctx, &body.Permissions, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := retryBusy(ctx,
		func() (*v9.CreateContainerRegistryUserResp, error) {
			return r.client.CreateContainerRegistryUserWithResponse(ctx, registry, body)
		},
		func(resp *v9.CreateContainerRegistryUserResp) []byte { return resp.Body },
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create container registry user", utils.ErrorDiagnosticDetail(err))
		return
	}
	if apiResp.JSON201 == nil {
		addStatusError(&resp.Diagnostics, "Unable to create container registry user", apiResp.Status(), apiResp.Body)
		return
	}
	username := apiResp.JSON201.Username
	data.ID = types.StringValue(utils.MarshalID(registry.String(), username))
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), data.ID)...)

	resp.Diagnostics.Append(waitForRegistryRunning(ctx, r.client, registry, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.readAndSet(ctx, registry, username, &data, &resp.State, &resp.Diagnostics)
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if data.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	registry, username := splitID(data.ID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	found, diags := r.read(ctx, registry, username, &data)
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

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data, state userModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &data.PasswordWO)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registry, username := splitID(state.ID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	body, changed := buildUserModifyRequest(ctx, &data, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if changed {
		apiResp, err := retryBusy(ctx,
			func() (*v9.ModifyContainerRegistryUserResp, error) {
				return r.client.ModifyContainerRegistryUserWithResponse(ctx, registry, username, body)
			},
			func(resp *v9.ModifyContainerRegistryUserResp) []byte { return resp.Body },
		)
		if err != nil {
			resp.Diagnostics.AddError("Unable to modify container registry user", utils.ErrorDiagnosticDetail(err))
			return
		}
		if !isSuccess(apiResp.StatusCode()) {
			addStatusError(&resp.Diagnostics, "Unable to modify container registry user", apiResp.Status(), apiResp.Body)
			return
		}
		resp.Diagnostics.Append(waitForRegistryRunning(ctx, r.client, registry, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	if isKnown(data.PasswordWOVersion) && !data.PasswordWOVersion.Equal(state.PasswordWOVersion) {
		apiResp, err := retryBusy(ctx,
			func() (*v9.ChangeContainerRegistryUserPasswordResp, error) {
				return r.client.ChangeContainerRegistryUserPasswordWithResponse(ctx, registry, username, v9.ChangeContainerRegistryUserPasswordJSONRequestBody{
					NewPassword: data.PasswordWO.ValueString(),
				})
			},
			func(resp *v9.ChangeContainerRegistryUserPasswordResp) []byte { return resp.Body },
		)
		if err != nil {
			resp.Diagnostics.AddError("Unable to change container registry user password", utils.ErrorDiagnosticDetail(err))
			return
		}
		if !isSuccess(apiResp.StatusCode()) {
			addStatusError(&resp.Diagnostics, "Unable to change container registry user password", apiResp.Status(), apiResp.Body)
			return
		}
		resp.Diagnostics.Append(waitForRegistryRunning(ctx, r.client, registry, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	r.readAndSet(ctx, registry, username, &data, &resp.State, &resp.Diagnostics)
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	registry, username := splitID(data.ID.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := retryBusy(ctx,
		func() (*v9.DeleteContainerRegistryUserResp, error) {
			return r.client.DeleteContainerRegistryUserWithResponse(ctx, registry, username)
		},
		func(resp *v9.DeleteContainerRegistryUserResp) []byte { return resp.Body },
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete container registry user", utils.ErrorDiagnosticDetail(err))
		return
	}
	if status := apiResp.StatusCode(); status != http.StatusNotFound && !isSuccess(status) {
		addStatusError(&resp.Diagnostics, "Unable to delete container registry user", apiResp.Status(), apiResp.Body)
	}
}

func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// buildUserModifyRequest returns the modify request of the attributes that differ between plan
// and state, and whether it holds any change.
func buildUserModifyRequest(ctx context.Context, plan, state *userModel, diags *diag.Diagnostics) (body v9.ModifyContainerRegistryUserJSONRequestBody, changed bool) {
	if isKnown(plan.Description) && !plan.Description.Equal(state.Description) {
		body.Description = stringPointer[string](plan.Description)
		changed = true
	}
	if isKnown(plan.DisplayName) && !plan.DisplayName.Equal(state.DisplayName) {
		body.DisplayName = stringPointer[string](plan.DisplayName)
		changed = true
	}
	if isKnown(plan.Email) && !plan.Email.Equal(state.Email) {
		body.Email = stringPointer[openapi_types.Email](plan.Email)
		changed = true
	}
	if isKnown(plan.Permissions) && !plan.Permissions.Equal(state.Permissions) {
		var perms []string
		diags.Append(plan.Permissions.ElementsAs(ctx, &perms, false)...)
		body.Permissions = &perms
		changed = true
	}
	return body, changed
}

// readAndSet reads the user after a change and saves it in the state without the password.
func (r *userResource) readAndSet(ctx context.Context, registry uuid.UUID, username string, data *userModel, state stateSetter, diags *diag.Diagnostics) {
	found, d := r.read(ctx, registry, username, data)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	if !found {
		diags.AddError("Container registry user not found", "user "+username+" is gone after the change")
		return
	}
	data.PasswordWO = types.StringNull()
	diags.Append(state.Set(ctx, data)...)
}

// read reads the user into data. It reports false when the user does not exist.
func (r *userResource) read(ctx context.Context, registry uuid.UUID, username string, data *userModel) (found bool, diags diag.Diagnostics) {
	apiResp, err := retryBusy(ctx,
		func() (*v9.GetContainerRegistryUserResp, error) {
			return r.client.GetContainerRegistryUserWithResponse(ctx, registry, username)
		},
		func(resp *v9.GetContainerRegistryUserResp) []byte { return resp.Body },
	)
	if err != nil {
		diags.AddError("Unable to read container registry user", utils.ErrorDiagnosticDetail(err))
		return false, diags
	}
	if apiResp.StatusCode() == http.StatusNotFound {
		return false, diags
	}
	if apiResp.JSON200 == nil {
		addStatusError(&diags, "Unable to read container registry user", apiResp.Status(), apiResp.Body)
		return false, diags
	}

	user := apiResp.JSON200
	data.ID = types.StringValue(utils.MarshalID(registry.String(), user.Username))
	data.RegistryID = uuidValue(data.RegistryID, registry)
	data.Username = types.StringValue(user.Username)
	permissions, d := types.SetValueFrom(ctx, types.StringType, user.Permissions)
	diags.Append(d...)
	data.Permissions = permissions
	data.Description = nullableStringValue(user.Description)
	data.DisplayName = nullableStringValue(user.DisplayName)
	data.Email = nullableStringValue(user.Email)
	data.Managed = types.BoolValue(user.Managed)
	data.CreatedAt = timeValue(user.CreatedAt)
	data.UpdatedAt = timeValue(user.UpdatedAt)
	data.LastLoginAt = nullableTimeValue(user.LastLoginAt)
	return true, diags
}
