package loadbalancer

import (
	"context"
	"fmt"
	"net/http"
	"time"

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

type certificateBundleCommonModel struct {
	ID               types.String `tfsdk:"id"`
	Labels           types.Map    `tfsdk:"labels"`
	Name             types.String `tfsdk:"name"`
	NotAfter         types.String `tfsdk:"not_after"`
	NotBefore        types.String `tfsdk:"not_before"`
	OperationalState types.String `tfsdk:"operational_state"`
}

// certificateBundleBase implements the parts of the certificate bundle resources that do not depend on the bundle type.
type certificateBundleBase struct {
	client *v9.ClientWithResponses
	// kind is the bundle type (manual, dynamic, authority) used in diagnostics.
	kind string
}

// Configure adds the provider configured client to the resource.
func (b *certificateBundleBase) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	b.client, resp.Diagnostics = utils.GetV9ClientFromProviderData(req.ProviderData)
}

func (b *certificateBundleBase) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// certificateBundleCommonAttributes returns schema attributes that are shared by all certificate bundle resources.
func certificateBundleCommonAttributes(kind string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			MarkdownDescription: "The UUID of the certificate bundle.",
			Computed:            true,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"labels": utils.LabelsAttribute(kind + " certificate bundle"),
		"name": schema.StringAttribute{
			MarkdownDescription: "The name of the certificate bundle. Must be unique within customer account.",
			Required:            true,
			Validators: []validator.String{
				stringvalidator.RegexMatches(validNameRegexp, validNameMessage),
			},
		},
		"not_after": schema.StringAttribute{
			MarkdownDescription: "The time after which a certificate is no longer valid.",
			Computed:            true,
		},
		"not_before": schema.StringAttribute{
			MarkdownDescription: "The time on which a certificate becomes valid.",
			Computed:            true,
		},
		"operational_state": schema.StringAttribute{
			MarkdownDescription: "The service operational state indicates the service's current operational, effective state. Managed by the system.",
			Computed:            true,
		},
	}
}

func timeStringValue(t *time.Time) types.String {
	if t == nil {
		return types.StringNull()
	}

	return types.StringValue(t.Format(time.RFC3339))
}

func setCertificateBundleCommonValues(ctx context.Context, data *certificateBundleCommonModel, bundle *v9.LoadBalancerCertificateBundle) diag.Diagnostics {
	var diags, d diag.Diagnostics

	data.Name = types.StringValue(bundle.Name)
	data.NotAfter = timeStringValue(bundle.NotAfter)
	data.NotBefore = timeStringValue(bundle.NotBefore)
	data.OperationalState = types.StringValue(string(bundle.OperationalState))

	labelsMap := make(map[string]string)
	if bundle.Labels != nil {
		labelsMap = labelsV9SliceToMap(*bundle.Labels)
	}
	data.Labels, d = types.MapValueFrom(ctx, types.StringType, labelsMap)
	diags.Append(d...)

	return diags
}

// certificateBundleLabels converts the labels from the plan to the API format.
func certificateBundleLabels(ctx context.Context, labels types.Map) ([]v9.LoadBalancerLabelCreate, diag.Diagnostics) {
	var diags diag.Diagnostics

	var labelsMap map[string]string
	if !labels.IsNull() && !labels.IsUnknown() {
		diags.Append(labels.ElementsAs(ctx, &labelsMap, false)...)
	}

	return labelsMapToV9Slice(labelsMap), diags
}

// setCertificateValue sets certificate value from the API response to the state. The configured value is kept, if it matches the API
// response after normalization, as the values may differ only by whitespace and comments. If the values differ, a mismatch is reported
// as an error when verify is true (create and update). Otherwise (read) the state is updated to the API value to record the drift.
func setCertificateValue(field string, value *types.String, apiValue *[]byte, verify bool) diag.Diagnostics {
	var diags diag.Diagnostics

	apiCertificate, d := normalizeCertificate(parseCertificate(apiValue))
	diags.Append(d...)

	if value.IsNull() {
		*value = types.StringValue(apiCertificate)
		return diags
	}

	configCertificate, d := normalizeCertificate(value.ValueString())
	diags.Append(d...)

	if configCertificate == apiCertificate {
		return diags
	}

	if verify {
		diags.AddError(
			fmt.Sprintf("Configured %s does not match the %s in the API response", field, field),
			fmt.Sprintf("Configured:   %s\nAPI response: %s", configCertificate, apiCertificate),
		)
	} else {
		*value = types.StringValue(apiCertificate)
	}

	return diags
}

func (b *certificateBundleBase) errorTitle(action string) string {
	return fmt.Sprintf("Unable to %s loadbalancer %s certificate bundle", action, b.kind)
}

func (b *certificateBundleBase) parseID(id types.String) (uuid.UUID, diag.Diagnostics) {
	var diags diag.Diagnostics

	serviceUUID, err := uuid.Parse(id.ValueString())
	if err != nil {
		diags.AddError("Unable to parse service UUID", utils.ErrorDiagnosticDetail(err))
	}

	return serviceUUID, diags
}

func (b *certificateBundleBase) create(ctx context.Context, apiReq v9.CreateLoadBalancerCertificateBundleJSONRequestBody) (*v9.LoadBalancerCertificateBundle, diag.Diagnostics) {
	var diags diag.Diagnostics

	apiResp, err := b.client.CreateLoadBalancerCertificateBundleWithResponse(ctx, apiReq)
	if err != nil {
		diags.AddError(b.errorTitle("create"), utils.ErrorDiagnosticDetail(err))
		return nil, diags
	}
	if apiResp.StatusCode() != http.StatusCreated || apiResp.JSON201 == nil {
		diags.AddError(
			b.errorTitle("create"),
			fmt.Sprintf("Unexpected API status code %d: %s", apiResp.StatusCode(), string(apiResp.Body)),
		)
		return nil, diags
	}

	return apiResp.JSON201, diags
}

func (b *certificateBundleBase) modify(ctx context.Context, id types.String, apiReq v9.ModifyLoadBalancerCertificateBundleJSONRequestBody) (*v9.LoadBalancerCertificateBundle, diag.Diagnostics) {
	serviceUUID, diags := b.parseID(id)
	if diags.HasError() {
		return nil, diags
	}

	apiResp, err := b.client.ModifyLoadBalancerCertificateBundleWithResponse(ctx, serviceUUID, apiReq)
	if err != nil {
		diags.AddError(b.errorTitle("modify"), utils.ErrorDiagnosticDetail(err))
		return nil, diags
	}
	if apiResp.StatusCode() != http.StatusOK || apiResp.JSON200 == nil {
		diags.AddError(
			b.errorTitle("modify"),
			fmt.Sprintf("Unexpected API status code %d: %s", apiResp.StatusCode(), string(apiResp.Body)),
		)
		return nil, diags
	}

	return apiResp.JSON200, diags
}

// get returns nil bundle without errors, if the bundle does not exist.
func (b *certificateBundleBase) get(ctx context.Context, id types.String) (*v9.LoadBalancerCertificateBundle, diag.Diagnostics) {
	serviceUUID, diags := b.parseID(id)
	if diags.HasError() {
		return nil, diags
	}

	apiResp, err := b.client.GetLoadBalancerCertificateBundleWithResponse(ctx, serviceUUID)
	if err != nil {
		diags.AddError(b.errorTitle("read")+" details", utils.ErrorDiagnosticDetail(err))
		return nil, diags
	}
	if apiResp.StatusCode() == http.StatusNotFound {
		return nil, diags
	}
	if apiResp.StatusCode() != http.StatusOK || apiResp.JSON200 == nil {
		diags.AddError(
			b.errorTitle("read")+" details",
			fmt.Sprintf("Unexpected API status code %d: %s", apiResp.StatusCode(), string(apiResp.Body)),
		)
		return nil, diags
	}

	return apiResp.JSON200, diags
}

func (b *certificateBundleBase) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceUUID, diags := b.parseID(id)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := b.client.DeleteLoadBalancerCertificateBundleWithResponse(ctx, serviceUUID)
	if err != nil {
		resp.Diagnostics.AddError(b.errorTitle("delete"), utils.ErrorDiagnosticDetail(err))
		return
	}

	if apiResp.StatusCode() != http.StatusNoContent && apiResp.StatusCode() != http.StatusAccepted && apiResp.StatusCode() != http.StatusNotFound {
		resp.Diagnostics.AddError(
			b.errorTitle("delete"),
			fmt.Sprintf("Unexpected API status code %d: %s", apiResp.StatusCode(), string(apiResp.Body)),
		)
	}
}

// readCertificateBundle implements Read for certificate bundle resources. Type parameter M is the resource model.
func readCertificateBundle[M any](ctx context.Context, b *certificateBundleBase, req resource.ReadRequest, resp *resource.ReadResponse, getID func(*M) types.String, setValues func(ctx context.Context, data *M, bundle *v9.LoadBalancerCertificateBundle, verify bool) diag.Diagnostics) {
	var data M
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := getID(&data)
	if id.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}

	bundle, diags := b.get(ctx, id)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if bundle == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(setValues(ctx, &data, bundle, false)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
