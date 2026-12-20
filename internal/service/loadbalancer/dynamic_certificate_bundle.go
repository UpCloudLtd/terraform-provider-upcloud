package loadbalancer

import (
	"context"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/utils"

	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &dynamicCertificateBundleResource{}
	_ resource.ResourceWithConfigure   = &dynamicCertificateBundleResource{}
	_ resource.ResourceWithImportState = &dynamicCertificateBundleResource{}
)

func NewDynamicCertificateBundleResource() resource.Resource {
	return &dynamicCertificateBundleResource{certificateBundleBase{kind: "dynamic"}}
}

type dynamicCertificateBundleResource struct {
	certificateBundleBase
}

func (r *dynamicCertificateBundleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_loadbalancer_dynamic_certificate_bundle"
}

type dynamicCertificateBundleModel struct {
	certificateBundleCommonModel

	Hostnames types.List   `tfsdk:"hostnames"`
	KeyType   types.String `tfsdk:"key_type"`
}

func (r *dynamicCertificateBundleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := certificateBundleCommonAttributes("dynamic")
	attributes["hostnames"] = schema.ListAttribute{
		MarkdownDescription: "Certificate hostnames.",
		ElementType:         types.StringType,
		Required:            true,
		Validators: []validator.List{
			listvalidator.SizeBetween(1, 100),
		},
	}
	attributes["key_type"] = schema.StringAttribute{
		MarkdownDescription: "Private key type (`rsa` / `ecdsa`).",
		Required:            true,
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.RequiresReplace(),
		},
		Validators: []validator.String{
			stringvalidator.OneOf("rsa", "ecdsa"),
		},
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "This resource represents dynamic certificate bundle",
		Attributes:          attributes,
	}
}

func setDynamicCertificateBundleValues(ctx context.Context, data *dynamicCertificateBundleModel, bundle *v9.LoadBalancerCertificateBundle, _ bool) diag.Diagnostics {
	var diags, respDiagnostics diag.Diagnostics

	respDiagnostics.Append(setCertificateBundleCommonValues(ctx, &data.certificateBundleCommonModel, bundle)...)

	data.Hostnames, diags = types.ListValueFrom(ctx, data.Hostnames.ElementType(ctx), bundle.Hostnames)
	respDiagnostics.Append(diags...)

	data.KeyType = types.StringPointerValue((*string)(bundle.KeyType))

	return respDiagnostics
}

func (r *dynamicCertificateBundleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data dynamicCertificateBundleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	var hostnames []string
	if !data.Hostnames.IsNull() && !data.Hostnames.IsUnknown() {
		resp.Diagnostics.Append(data.Hostnames.ElementsAs(ctx, &hostnames, false)...)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	labels, diags := certificateBundleLabels(ctx, data.Labels)
	resp.Diagnostics.Append(diags...)

	keyType := utils.ValueStringOrNil(data.KeyType)

	apiReq := v9.CreateLoadBalancerCertificateBundleJSONRequestBody{
		Type:      v9.LoadBalancerCertificateBundleCreateTypeDynamic,
		Name:      data.Name.ValueString(),
		KeyType:   (*v9.LoadBalancerCertificateBundleCreateKeyType)(keyType),
		Hostnames: &hostnames,
		Labels:    &labels,
	}

	bundle, diags := r.create(ctx, apiReq)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ID = types.StringValue(bundle.Uuid.String())

	resp.Diagnostics.Append(setDynamicCertificateBundleValues(ctx, &data, bundle, true)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *dynamicCertificateBundleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	readCertificateBundle(ctx, &r.certificateBundleBase, req, resp, func(m *dynamicCertificateBundleModel) types.String { return m.ID }, setDynamicCertificateBundleValues)
}

func (r *dynamicCertificateBundleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data dynamicCertificateBundleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	var hostnames []string
	if !data.Hostnames.IsNull() && !data.Hostnames.IsUnknown() {
		resp.Diagnostics.Append(data.Hostnames.ElementsAs(ctx, &hostnames, false)...)
	}

	labels, diags := certificateBundleLabels(ctx, data.Labels)
	resp.Diagnostics.Append(diags...)

	modify := v9.LoadBalancerCertificateBundleDynamicModify{
		Name:      utils.ValueStringOrNil(data.Name),
		Hostnames: &hostnames,
		Labels:    &labels,
	}

	var apiReq v9.ModifyLoadBalancerCertificateBundleJSONRequestBody
	err := apiReq.FromLoadBalancerCertificateBundleDynamicModify(modify)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to create API request for loadbalancer dynamic certificate bundle modification",
			utils.ErrorDiagnosticDetail(err),
		)
		return
	}

	bundle, diags := r.modify(ctx, data.ID, apiReq)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(setDynamicCertificateBundleValues(ctx, &data, bundle, true)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
